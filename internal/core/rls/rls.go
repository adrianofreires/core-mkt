package rls

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// TxFunc executes domain queries inside a PostgreSQL transaction bound to a verified isolation context.
type TxFunc func(ctx context.Context, tx *sql.Tx) error

// actorSystem marks trusted Core services in app.actor_type. It is deliberately absent from sdk/,
// so modules can neither name it nor obtain it through WithTenantTx.
const actorSystem = "system"

// actorScheduler marks the worker while it asks which agencies have something to do. It belongs to no agency,
// and its policies let it read only that.
const actorScheduler = "scheduler"

// ErrNotControlPlane is returned when WithControlPlaneTx receives a pool that is not logged in as erp_control.
var ErrNotControlPlane = errors.New("rls: control plane requires a connection authenticated as erp_control")

// WithTenantTx opens a PostgreSQL transaction and injects all ADR-01/ADR-02 RLS session variables
// strictly scoped to the transaction via `SELECT set_config($1, $2, true)` (EM-34).
//
// Using set_config(key, val, true) guarantees pgx extended-query prepared statement compatibility
// while preserving transaction-local expiration on COMMIT/ROLLBACK (fail-closed across pooled
// connections and PgBouncer transaction pooling).
//
// Only the four official actors are accepted. An agency_member or api_client without a DataScope
// sees no client account (EM-41).
func WithTenantTx(ctx context.Context, db *sql.DB, opts *sql.TxOptions, fn TxFunc) error {
	tc, err := sdk.MustTenantContext(ctx)
	if err != nil {
		return err
	}
	switch tc.ActorType {
	case sdk.ActorAgencyMember, sdk.ActorClientUser, sdk.ActorGuestToken, sdk.ActorAPIClient:
	default:
		return fmt.Errorf("rls: unsupported actor_type %q", tc.ActorType)
	}

	return runTx(ctx, db, opts, [][2]string{
		// The policies make every plan look expensive, and compiling one takes seconds more than running it.
		{"jit", "off"},
		{"app.current_tenant_id", tc.TenantID},
		{"app.actor_type", string(tc.ActorType)},
		{"app.data_scope", string(tc.DataScope)},
		{"app.current_user_id", tc.UserID},
		{"app.current_membership_id", tc.MembershipID},
		{"app.current_party_id", tc.PartyID},
		{"app.is_preview", strconv.FormatBool(tc.IsPreview)},
		{"app.current_resource_id", tc.GuestResourceID},
		{"app.guest_module_id", tc.GuestModuleID},
	}, fn)
}

// WithSystemTx opens a transaction for trusted Core services (authentication, guest token redemption,
// outbox relay) that must act before, or independently of, an authenticated actor. It is still confined
// to a single tenant. Never exposed via sdk/, and never to be used on behalf of a user request that
// already has a Principal, unless the caller has performed the authorization itself.
func WithSystemTx(ctx context.Context, db *sql.DB, tenantID string, opts *sql.TxOptions, fn TxFunc) error {
	return withSystemTx(ctx, db, tenantID, "", opts, fn)
}

// AsSystem runs fn as a trusted Core service inside a transaction of WithTenantTx, for an answer that the
// person may have although Row-Level Security hides where it comes from, such as the name of a client.
// The caller decides what to reveal. After an error, roll the transaction back.
func AsSystem(ctx context.Context, tx *sql.Tx, fn func() error) error {
	return withSettings(ctx, tx, [][2]string{{"app.actor_type", actorSystem}}, fn)
}

// WithWholeScope runs fn as the same person, but as if they saw every record of the agency, for a rule
// that also depends on those that they do not see. The caller must not reveal what fn finds, only what the
// rule says.
func WithWholeScope(ctx context.Context, tx *sql.Tx, fn func() error) error {
	return withSettings(ctx, tx, [][2]string{{"app.data_scope", string(sdk.DataScopeAll)}}, fn)
}

// AsPerson runs fn with the policies of someone of the team inside a transaction of WithSystemTx, to know
// what they see before the Core tells them about it. person is of the same agency, and the caller has read
// their role from the database.
func AsPerson(ctx context.Context, tx *sql.Tx, person sdk.TenantContext, fn func() error) error {
	if person.ActorType != sdk.ActorAgencyMember || person.IsPreview {
		return fmt.Errorf("rls: %q is not someone of the team", person.ActorType)
	}

	return withSettings(ctx, tx, [][2]string{
		{"app.actor_type", string(person.ActorType)},
		{"app.data_scope", string(person.DataScope)},
		{"app.current_user_id", person.UserID},
		{"app.current_membership_id", person.MembershipID},
	}, fn)
}

// InNameOf runs fn inside a transaction of WithSystemTx, still as the Core, for work that someone of the
// team set up before, such as a repetition. What fn creates has them as its author.
func InNameOf(ctx context.Context, tx *sql.Tx, person sdk.TenantContext, fn func() error) error {
	return withSettings(ctx, tx, [][2]string{
		{"app.current_user_id", person.UserID},
		{"app.current_membership_id", person.MembershipID},
	}, fn)
}

func withSettings(ctx context.Context, tx *sql.Tx, settings [][2]string, fn func() error) (err error) {
	set := func(name, value string) error {
		_, err := tx.ExecContext(ctx, `SELECT set_config($1, $2, true)`, name, value)

		return err
	}
	before := make([]string, len(settings))
	for i, one := range settings {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(current_setting($1, true), '')`, one[0]).Scan(&before[i]); err != nil {
			return fmt.Errorf("rls: read %s: %w", one[0], err)
		}
	}
	defer func() {
		for i, one := range settings {
			if restoreErr := set(one[0], before[i]); restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("rls: restore %s: %w", one[0], restoreErr))

				return
			}
		}
	}()
	for _, one := range settings {
		if err := set(one[0], one[1]); err != nil {
			return fmt.Errorf("rls: set %s: %w", one[0], err)
		}
	}

	return fn()
}

// WithSchedulerTx opens a read-only transaction that belongs to no agency, for the worker to ask which ones
// have something to do. It sees the active agencies and the events that wait, and nothing else.
func WithSchedulerTx(ctx context.Context, db *sql.DB, fn TxFunc) error {
	return runTx(ctx, db, &sql.TxOptions{ReadOnly: true}, [][2]string{{"app.actor_type", actorScheduler}}, fn)
}

// WithIdentityLookupTx is WithSystemTx plus visibility of the single global identity that owns email,
// even when it does not belong to tenantID yet (for example, inviting someone who works at another agency).
func WithIdentityLookupTx(ctx context.Context, db *sql.DB, tenantID, email string, opts *sql.TxOptions, fn TxFunc) error {
	normalized := strings.ToLower(strings.TrimSpace(email))
	if normalized == "" {
		return errors.New("rls: email cannot be empty for identity lookup")
	}
	return withSystemTx(ctx, db, tenantID, normalized, opts, fn)
}

func withSystemTx(ctx context.Context, db *sql.DB, tenantID, lookupEmail string, opts *sql.TxOptions, fn TxFunc) error {
	if tenantID == "" {
		return sdk.ErrMissingTenantContext
	}
	return runTx(ctx, db, opts, [][2]string{
		{"app.current_tenant_id", tenantID},
		{"app.actor_type", actorSystem},
		{"app.lookup_email", lookupEmail},
	}, fn)
}

// runTx applies transaction-local settings, executes fn, and commits. Any error rolls back.
func runTx(ctx context.Context, db *sql.DB, opts *sql.TxOptions, settings [][2]string, fn TxFunc) error {
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("rls: begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	for _, kv := range settings {
		if _, err := tx.ExecContext(ctx, `SELECT set_config($1, $2, true)`, kv[0], kv[1]); err != nil {
			return fmt.Errorf("rls: set_config %s: %w", kv[0], err)
		}
	}

	if err := fn(ctx, tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("rls: commit tx: %w", err)
	}
	return nil
}

// WithHostLookupTx opens a read-only PostgreSQL transaction scoped strictly to resolving a single
// incoming HTTP Host header against core.tenant_domains and core.tenants before tenant context exists.
func WithHostLookupTx(ctx context.Context, db *sql.DB, hostname string, fn TxFunc) error {
	normalized := strings.ToLower(strings.TrimSpace(hostname))
	if normalized == "" {
		return errors.New("rls: hostname cannot be empty for host lookup")
	}

	return runTx(ctx, db, &sql.TxOptions{ReadOnly: true}, [][2]string{
		{"app.lookup_hostname", normalized},
	}, fn)
}

// WithControlPlaneTx opens a transaction for super admin operations such as provisioning, suspending,
// or offboarding a tenant. controlDB must be authenticated as erp_control (DATABASE_CONTROL_URL): the
// privilege comes from the database login, so no setting can grant it to the application pool (EM-40).
// Never exposed via sdk/.
func WithControlPlaneTx(ctx context.Context, controlDB *sql.DB, opts *sql.TxOptions, fn TxFunc) error {
	return runTx(ctx, controlDB, opts, nil, func(txCtx context.Context, tx *sql.Tx) error {
		var isControl bool
		if err := tx.QueryRowContext(txCtx, `SELECT current_user = 'erp_control'`).Scan(&isControl); err != nil {
			return fmt.Errorf("rls: verify control plane role: %w", err)
		}
		if !isControl {
			return ErrNotControlPlane
		}
		return fn(txCtx, tx)
	})
}
