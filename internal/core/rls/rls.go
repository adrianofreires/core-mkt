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

// WithTenantTx opens a PostgreSQL transaction and injects all ADR-01/ADR-02 RLS session variables
// strictly scoped to the transaction via `SELECT set_config($1, $2, true)` (EM-34).
//
// Using set_config(key, val, true) guarantees pgx extended-query prepared statement compatibility
// while preserving transaction-local expiration on COMMIT/ROLLBACK (fail-closed across pooled
// connections and PgBouncer transaction pooling).
func WithTenantTx(ctx context.Context, db *sql.DB, opts *sql.TxOptions, fn TxFunc) error {
	tc, err := sdk.MustTenantContext(ctx)
	if err != nil {
		return err
	}

	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("rls: begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	settings := [][2]string{
		{"app.current_tenant_id", tc.TenantID},
		{"app.actor_type", string(tc.ActorType)},
		{"app.current_membership_id", tc.MembershipID},
		{"app.current_party_id", tc.PartyID},
		{"app.is_preview", strconv.FormatBool(tc.IsPreview)},
		{"app.current_resource_id", tc.GuestResourceID},
		{"app.guest_module_id", tc.GuestModuleID},
	}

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

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("rls: begin host lookup tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.lookup_hostname', $1, true)`, normalized); err != nil {
		return fmt.Errorf("rls: set_config app.lookup_hostname: %w", err)
	}

	if err := fn(ctx, tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("rls: commit host lookup tx: %w", err)
	}
	return nil
}

// WithControlPlaneTx opens a PostgreSQL transaction for explicit Core control-plane operations
// such as provisioning a new tenant or audited tenant offboarding. Never exposed via sdk/.
func WithControlPlaneTx(ctx context.Context, db *sql.DB, opts *sql.TxOptions, fn TxFunc) error {
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("rls: begin control plane tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.control_plane', 'true', true)`); err != nil {
		return fmt.Errorf("rls: set_config app.control_plane: %w", err)
	}

	if err := fn(ctx, tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("rls: commit control plane tx: %w", err)
	}
	return nil
}
