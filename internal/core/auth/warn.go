package auth

import (
	"context"
	"database/sql"
	"errors"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Warned is who receives a warning about their own account, or about the vault of the agency.
type Warned struct {
	Email, Name, Locale, Agency, TimeZone string
}

const selectWarned = `
	SELECT u.email, u.full_name, u.preferred_locale, t.display_name, COALESCE(u.preferred_timezone, t.default_timezone)
	FROM core.users u
	JOIN core.memberships m ON m.user_id = u.id AND m.deleted_at IS NULL
	JOIN core.tenants t ON t.id = m.tenant_id
	WHERE m.tenant_id = $1 AND u.deleted_at IS NULL`

func scanWarned(row sdk.Scanner, w *Warned) error {
	return row.Scan(&w.Email, &w.Name, &w.Locale, &w.Agency, &w.TimeZone)
}

// PersonToWarn finds someone of the agency by the ID of the account or of the membership, or by the e-mail. It
// returns ErrNotFound.
func (s *SessionStore) PersonToWarn(ctx context.Context, tenantID, id, email string) (*Warned, error) {
	var w Warned
	err := rls.WithSystemTx(ctx, s.db, tenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		return scanWarned(tx.QueryRowContext(ctx, selectWarned+`
			AND (u.id::text = $2 OR m.id::text = $2 OR ($3 <> '' AND LOWER(u.email) = $3)) LIMIT 1`, tenantID, id, normalizeEmail(email)), &w)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}

	return &w, err
}

// OwnersToWarn returns the active owners of the agency.
func (s *SessionStore) OwnersToWarn(ctx context.Context, tenantID string) (owners []Warned, err error) {
	err = rls.WithSystemTx(ctx, s.db, tenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, selectWarned+`
			AND m.actor_type = 'agency_member' AND m.status = 'active' AND u.status = 'active'
			AND EXISTS (SELECT 1 FROM core.roles r WHERE r.tenant_id = m.tenant_id AND r.id = m.role_id AND r.is_system AND r.slug = 'owner')
			ORDER BY u.email`, tenantID)
		owners, err = sdk.Collect(rows, err, scanWarned)

		return err
	})

	return owners, err
}
