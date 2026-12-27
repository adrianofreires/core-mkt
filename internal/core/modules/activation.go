package modules

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// State is a module as one agency sees it.
type State struct {
	Manifest sdk.Manifest
	Enabled  bool
}

// DependencyError lists the modules that must change first: those to turn on before this one, or
// those to turn off before it.
type DependencyError struct{ Modules []sdk.Manifest }

func (e *DependencyError) Error() string {
	return fmt.Sprintf("modules: %d other modules must change first", len(e.Modules))
}

// List returns the modules that an agency may turn on or off. The caller checks CanManageAgency.
func (r *Registry) List(ctx context.Context, db *sql.DB, p *auth.Principal) ([]State, error) {
	var states []State
	err := asMember(ctx, db, p, func(ctx context.Context, tx *sql.Tx) error {
		enabled, err := r.enabled(ctx, tx, p.TenantID)
		for _, m := range r.modules {
			if m.fixed {
				continue
			}
			states = append(states, State{m.manifest, slices.Contains(enabled, m.manifest.ID)})
		}

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("modules: list: %w", err)
	}

	return states, nil
}

// Enable turns a module on for p's agency. It returns auth.ErrNotFound for a module that the binary
// does not have or that is fixed, auth.ErrForbidden, or a *DependencyError with the modules it requires that are off.
func (r *Registry) Enable(ctx context.Context, db *sql.DB, p *auth.Principal, id, ip string) error {
	return r.change(ctx, db, p, id, func(ctx context.Context, tx *sql.Tx, m module, enabled []string) error {
		if slices.Contains(enabled, id) {
			return nil
		}
		if err := r.blockedBy(func(other sdk.Manifest) bool {
			return slices.Contains(m.manifest.Requires, other.ID) && !slices.Contains(enabled, other.ID)
		}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.tenant_modules (tenant_id, module_id, enabled, status, installed_version, enabled_at)
			VALUES ($1, $2, TRUE, 'active', $3, NOW())
			ON CONFLICT (tenant_id, module_id) DO UPDATE
			SET enabled = TRUE, status = 'active', installed_version = $3, enabled_at = NOW(), updated_at = NOW()`,
			p.TenantID, id, m.manifest.Version); err != nil {
			return err
		}
		if err := m.OnTenantEnable(ctx, p.TenantID); err != nil {
			return fmt.Errorf("modules: %s refused to start: %w", id, err)
		}

		return audit(ctx, tx, p, "core.modules.enabled", id, ip)
	})
}

// Disable turns a module off, which hides its screens and keeps its data and what roles allow in it.
// It returns auth.ErrNotFound, auth.ErrForbidden, or a *DependencyError with the modules that are on
// and require it.
func (r *Registry) Disable(ctx context.Context, db *sql.DB, p *auth.Principal, id, ip string) error {
	return r.change(ctx, db, p, id, func(ctx context.Context, tx *sql.Tx, _ module, enabled []string) error {
		if !slices.Contains(enabled, id) {
			return nil
		}
		if err := r.blockedBy(func(other sdk.Manifest) bool {
			return slices.Contains(other.Requires, id) && slices.Contains(enabled, other.ID)
		}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.tenant_modules SET enabled = FALSE, status = 'disabled', updated_at = NOW()
			WHERE tenant_id = $1 AND module_id = $2`, p.TenantID, id); err != nil {
			return err
		}

		return audit(ctx, tx, p, "core.modules.disabled", id, ip)
	})
}

func (r *Registry) change(ctx context.Context, db *sql.DB, p *auth.Principal, id string, fn func(context.Context, *sql.Tx, module, []string) error) error {
	m, ok := r.find(id)
	if !ok || m.fixed {
		return auth.ErrNotFound
	}

	return asMember(ctx, db, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}
		enabled, err := r.enabled(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}

		return fn(ctx, tx, m, enabled)
	})
}

func (r *Registry) blockedBy(blocks func(sdk.Manifest) bool) error {
	var others []sdk.Manifest
	for _, m := range r.modules {
		if blocks(m.manifest) {
			others = append(others, m.manifest)
		}
	}
	if len(others) > 0 {
		return &DependencyError{others}
	}

	return nil
}

// enabled lists the modules that an agency uses: those that it turned on, and the fixed ones.
func (r *Registry) enabled(ctx context.Context, tx *sql.Tx, tenantID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT module_id FROM core.tenant_modules WHERE tenant_id = $1 AND enabled`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := r.fixed()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

func audit(ctx context.Context, tx *sql.Tx, p *auth.Principal, action, id, ip string) error {
	return auth.AuditChange(ctx, tx, p, action, "module", "", ip, map[string]any{"module": id})
}

func asMember(ctx context.Context, db *sql.DB, p *auth.Principal, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), db, nil, fn)
}
