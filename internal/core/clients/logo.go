package clients

import (
	"context"
	"database/sql"
	"errors"
	"io"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
)

// Path is the list of clients.
const Path = "/app/clients"

// LogosPath serves the logos. The address of each one has the checksum of the image, which nobody can
// guess: whoever has it received it in a page that shows the client.
const LogosPath = "/app/logos"

// LogoPath returns the address of a logo, or nothing without one.
func LogoPath(clientID, checksum string) string {
	if checksum == "" {
		return ""
	}

	return LogosPath + "/" + clientID + "/" + checksum
}

// SetLogo gives a client the image of a file, or returns [picture.ErrInvalid].
func (s *Store) SetLogo(ctx context.Context, p *auth.Principal, id string, file io.Reader, ip string) error {
	drawn, checksum, err := picture.Draw(file)
	if err != nil {
		return err
	}

	return s.change(ctx, p, id, func(ctx context.Context, tx *sql.Tx, _ *Client) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.party_logos (tenant_id, party_id, image, checksum, updated_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, party_id) DO UPDATE SET image = $3, checksum = $4, updated_by = $5, updated_at = NOW()`,
			p.TenantID, id, drawn, checksum, p.UserID); err != nil {
			return err
		}

		return auth.Audit(ctx, tx, p.TenantID, p.UserID, "core.clients.logo_changed", "party", id, ip)
	})
}

// RemoveLogo leaves a client without an image.
func (s *Store) RemoveLogo(ctx context.Context, p *auth.Principal, id, ip string) error {
	return s.change(ctx, p, id, func(ctx context.Context, tx *sql.Tx, _ *Client) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.party_logos WHERE tenant_id = $1 AND party_id = $2`, p.TenantID, id); err != nil {
			return err
		}

		return auth.Audit(ctx, tx, p.TenantID, p.UserID, "core.clients.logo_removed", "party", id, ip)
	})
}

// Logo returns the image at an address of [LogoPath], as a PNG. It also serves whoever does not see the
// client but works on one of its projects, so the checksum is what gives access.
func (s *Store) Logo(ctx context.Context, p *auth.Principal, id, checksum string) (drawn []byte, err error) {
	if !isUUID(id) {
		return nil, auth.ErrNotFound
	}
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT image FROM core.party_logos WHERE tenant_id = $1 AND party_id = $2 AND checksum = $3`, p.TenantID, id, checksum).Scan(&drawn)
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrNotFound
		}

		return err
	})

	return drawn, err
}
