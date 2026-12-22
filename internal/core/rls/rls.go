package rls

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

// TxFunc executes domain queries inside a PostgreSQL transaction bound to a verified TenantContext.
type TxFunc func(ctx context.Context, tx *sql.Tx) error

// WithTenantTx opens a PostgreSQL transaction and injects all ADR-01/ADR-02 RLS session variables
// strictly scoped to the transaction via `SELECT set_config($1, $2, true)` (EM-34).
//
// Why set_config(..., true) instead of `SET LOCAL ... = $1`:
// PostgreSQL's extended query protocol (used by pgx prepared statements) rejects positional
// parameters ($1) in SET commands. `set_config(key, val, true)` preserves exact SET LOCAL
// semantics—variables automatically expire on COMMIT/ROLLBACK and stay fail-closed (0 rows)
// across pooled connections and PgBouncer transaction pooling.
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
