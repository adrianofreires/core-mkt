package clients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
)

// ContactParams is what the agency writes about a contact. Only the name is required.
type ContactParams struct {
	Name     string
	JobTitle string
	Email    string
	Phone    string
}

// Contact is a person who speaks for a client. Being one gives no access to the Client Portal.
type Contact struct {
	ID string
	ContactParams
}

const selectContacts = `
	SELECT c.id::text, c.display_name, COALESCE(r.job_title, ''), COALESCE(c.primary_email, ''), COALESCE(c.primary_phone, '')
	FROM core.party_relationships r
	JOIN core.parties c ON c.tenant_id = r.tenant_id AND c.id = r.source_party_id
	WHERE r.tenant_id = $1 AND r.target_party_id = $2 AND r.relation_type = 'contact_of' AND c.deleted_at IS NULL`

func (c *Contact) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&c.ID, &c.Name, &c.JobTitle, &c.Email, &c.Phone)
}

// Contacts lists the contacts of a client in the order of their names.
func (s *Store) Contacts(ctx context.Context, p *auth.Principal, clientID string) ([]Contact, error) {
	var contacts []Contact
	err := s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := new(Client).find(ctx, tx, p, clientID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, selectContacts+` ORDER BY LOWER(c.display_name), c.id`, p.TenantID, clientID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Contact
			if err := c.scan(rows); err != nil {
				return err
			}
			contacts = append(contacts, c)
		}

		return rows.Err()
	})

	return contacts, err
}

// Contact returns a contact of a client.
func (s *Store) Contact(ctx context.Context, p *auth.Principal, clientID, id string) (*Contact, error) {
	var c Contact
	err := s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error { return c.find(ctx, tx, p, clientID, id) })
	if err != nil {
		return nil, err
	}

	return &c, nil
}

func (c *Contact) find(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID, id string) error {
	if !isUUID(id) {
		return auth.ErrNotFound
	}
	// Someone may see a contact that they added to a client that is no longer theirs.
	if err := new(Client).find(ctx, tx, p, clientID); err != nil {
		return err
	}
	err := c.scan(tx.QueryRowContext(ctx, selectContacts+` AND c.id = $3`, p.TenantID, clientID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return auth.ErrNotFound
	}

	return err
}

// AddContact adds a person to a client.
func (s *Store) AddContact(ctx context.Context, p *auth.Principal, clientID string, params ContactParams, ip string) error {
	if _, err := s.Find(ctx, p, clientID); err != nil {
		return err
	}
	params = params.clean()
	id, err := auth.NewUUIDv7()
	if err != nil {
		return err
	}
	// The person now sees the client, but not yet a contact without one, so the system creates it.
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		if err := insertParty(ctx, tx, p, id, params.party()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type, job_title, created_by, updated_by)
			VALUES ($1, $2, $3, 'contact_of', NULLIF($4, ''), $5, $5)`,
			p.TenantID, id, clientID, params.JobTitle, p.UserID); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.contacts.created", "party", id, ip, map[string]any{"client_id": clientID})
	})
	if err != nil {
		return fmt.Errorf("clients: add a contact: %w", err)
	}

	return nil
}

// UpdateContact changes a contact.
func (s *Store) UpdateContact(ctx context.Context, p *auth.Principal, clientID, id string, params ContactParams, ip string) error {
	params = params.clean()

	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := lockParty(ctx, tx, p, id); err != nil {
			return err
		}
		var before Contact
		if err := before.find(ctx, tx, p, clientID, id); err != nil {
			return err
		}
		changed := before.party().changes(params.party())
		if before.JobTitle != params.JobTitle {
			changed = append(changed, "job_title")
		}
		if len(changed) == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.parties SET display_name = $3, primary_email = NULLIF($4, ''), primary_phone = NULLIF($5, ''), updated_at = NOW(), updated_by = $6
			WHERE tenant_id = $1 AND id = $2`, p.TenantID, id, params.Name, params.Email, params.Phone, p.UserID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.party_relationships SET job_title = NULLIF($4, ''), updated_at = NOW(), updated_by = $5
			WHERE tenant_id = $1 AND source_party_id = $2 AND target_party_id = $3 AND relation_type = 'contact_of'`,
			p.TenantID, id, clientID, params.JobTitle, p.UserID); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.contacts.changed", "party", id, ip, map[string]any{"client_id": clientID, "fields": changed})
	})
}

// RemoveContact deletes a contact for good. A person who is still something else to the agency, such
// as a contact of another client, only leaves this one.
func (s *Store) RemoveContact(ctx context.Context, p *auth.Principal, clientID, id, ip string) error {
	if _, err := s.Contact(ctx, p, clientID, id); err != nil {
		return err
	}
	// The rest of what the person is may be out of p's sight.
	err := rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM core.party_relationships
			WHERE tenant_id = $1 AND source_party_id = $2 AND target_party_id = $3 AND relation_type = 'contact_of'`,
			p.TenantID, id, clientID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM core.parties p
			WHERE p.tenant_id = $1 AND p.id = $2
			  AND NOT EXISTS (SELECT 1 FROM core.party_roles r WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id)
			  AND NOT EXISTS (SELECT 1 FROM core.party_relationships r WHERE r.tenant_id = p.tenant_id AND p.id IN (r.source_party_id, r.target_party_id))`,
			p.TenantID, id); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.contacts.removed", "party", id, ip, map[string]any{"client_id": clientID})
	})
	if err != nil {
		return fmt.Errorf("clients: remove a contact: %w", err)
	}

	return nil
}

func (params ContactParams) clean() ContactParams {
	for _, field := range []*string{&params.Name, &params.JobTitle, &params.Email, &params.Phone} {
		*field = strings.TrimSpace(*field)
	}

	return params
}

func (params ContactParams) party() Params {
	return Params{Kind: Person, Name: params.Name, Email: params.Email, Phone: params.Phone}
}
