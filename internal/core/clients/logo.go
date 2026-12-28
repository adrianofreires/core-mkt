package clients

import (
	"bytes"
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
func (s *Store) SetLogo(ctx context.Context, p *auth.Principal, id string, file []byte, ip string) error {
	return s.change(ctx, p, id, func(ctx context.Context, tx *sql.Tx, _ *Client) error {
		if err := saveImage(ctx, tx, p, id, file, picture.Draw); err != nil {
			return err
		}

		return auth.Audit(ctx, tx, p.TenantID, p.UserID, "core.clients.logo_changed", "party", id, ip)
	})
}

// saveImage draws the logo of a client, or the photo of a contact, and keeps it.
func saveImage(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, file []byte, draw func(io.Reader) ([]byte, string, error)) error {
	drawn, checksum, err := draw(bytes.NewReader(file))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO core.party_logos (tenant_id, party_id, image, checksum, updated_by) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, party_id) DO UPDATE SET image = $3, checksum = $4, updated_by = $5, updated_at = NOW()`,
		p.TenantID, id, drawn, checksum, p.UserID)

	return err
}

func dropImage(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM core.party_logos WHERE tenant_id = $1 AND party_id = $2`, p.TenantID, id)

	return err
}

// RemoveLogo leaves a client without an image.
func (s *Store) RemoveLogo(ctx context.Context, p *auth.Principal, id, ip string) error {
	return s.change(ctx, p, id, func(ctx context.Context, tx *sql.Tx, _ *Client) error {
		if err := dropImage(ctx, tx, p, id); err != nil {
			return err
		}

		return auth.Audit(ctx, tx, p.TenantID, p.UserID, "core.clients.logo_removed", "party", id, ip)
	})
}

// Logo returns the image at an address of [LogoPath], as a PNG. The logo of a client also goes to whoever does
// not see the client but works on one of its projects, so the checksum is what gives access. The photo of a
// contact shows a person, so it goes only to whoever sees that contact now, even with its address.
func (s *Store) Logo(ctx context.Context, p *auth.Principal, id, checksum string) (drawn []byte, err error) {
	if !isUUID(id) {
		return nil, auth.ErrNotFound
	}
	find := func(where string) rls.TxFunc {
		return func(ctx context.Context, tx *sql.Tx) error {
			err := tx.QueryRowContext(ctx, `
				SELECT l.image FROM core.party_logos l
				WHERE l.tenant_id = $1 AND l.party_id = $2 AND l.checksum = $3`+where, p.TenantID, id, checksum).Scan(&drawn)
			if errors.Is(err, sql.ErrNoRows) {
				return auth.ErrNotFound
			}

			return err
		}
	}
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, find(`
				AND EXISTS (
					SELECT 1 FROM core.party_roles pr
					WHERE pr.tenant_id = l.tenant_id AND pr.party_id = l.party_id AND pr.role_type = 'client'
				)`))
	if errors.Is(err, auth.ErrNotFound) && p.CanSeeClients() {
		err = s.read(ctx, p, find(""))
	}

	return drawn, err
}
