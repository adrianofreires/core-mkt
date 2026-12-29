package portal

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/twofactor"
	"github.com/adrianofreires/core-mkt/sdk"
)

// MaxNote is how long the note of an invitation may be.
const MaxNote = 500

// Store changes who enters the portal.
type Store struct {
	DB   *sql.DB
	Door Door
}

func (s *Store) sessions() *auth.SessionStore { return auth.NewSessionStore(s.DB) }

func (s *Store) as(ctx context.Context, p *auth.Principal, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.DB, nil, fn)
}

// Of returns the accesses of the contacts of a client, by the ID of the contact. The caller has read those contacts as p.
func (s *Store) Of(ctx context.Context, p *auth.Principal, client string, contacts ...string) (map[string]auth.PortalContact, error) {
	found := map[string]auth.PortalContact{}
	err := s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		var all []auth.PortalContact
		err := rls.AsSystem(ctx, tx, func() (err error) {
			all, err = s.sessions().PortalContacts(ctx, tx, p.TenantID, client, contacts...)

			return err
		})
		if err != nil {
			return err
		}
		var others []string
		for i := range all {
			others = append(others, all[i].OtherClientIDs()...)
		}
		names, err := namesOf(ctx, tx, p, others) // Only those of clients that p sees.
		if err != nil {
			return err
		}
		for _, one := range all {
			for _, id := range one.OtherClientIDs() {
				if names[id] != "" {
					one.Others = append(one.Others, names[id])
				}
			}
			found[one.Contact] = one
		}

		return nil
	})

	return found, err
}

func namesOf(ctx context.Context, tx *sql.Tx, p *auth.Principal, ids []string) (map[string]string, error) {
	type named struct{ id, name string }
	names := map[string]string{}
	if len(ids) == 0 {
		return names, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id::text, display_name FROM core.parties WHERE tenant_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL`, p.TenantID, ids)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *named) error { return row.Scan(&one.id, &one.name) })
	for _, one := range all {
		names[one.id] = one.name
	}

	return names, err
}

// Invite asks a contact into the portal, and returns the ID of the invitation. An e-mail that the contact does not have yet is
// saved in their record, by whoever may change it. It returns a [sdk.FieldError] for what it does not take.
func (s *Store) Invite(ctx context.Context, p *auth.Principal, one auth.PortalInvitation, ip string) (id string, err error) {
	one.Note = strings.TrimSpace(strings.ReplaceAll(one.Note, "\r\n", "\n"))
	if utf8.RuneCountInString(one.Note) > MaxNote {
		return "", wrong("note", "core.portal_access.note_long", map[string]any{"max": MaxNote})
	}
	if one.Areas, err = areasOf(one.Areas); err != nil {
		return "", err
	}
	err = s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		contact, err := clients.FindContact(ctx, tx, p, one.Client, one.Contact)
		if err != nil {
			return err
		}
		if err := active(ctx, tx, p, one.Client); err != nil {
			return err
		}
		if contact.Email != "" {
			one.Email = contact.Email
		}
		one.Email = strings.ToLower(strings.TrimSpace(one.Email))
		if address, err := mail.ParseAddress(one.Email); err != nil || address.Address != one.Email || len(one.Email) > 254 {
			return wrong("email", "core.portal_access.email_invalid", nil)
		}
		if !s.Door.Lets(one.Email) {
			return wrong("email", "core.portal_access.not_tester", nil)
		}
		if contact.Email == "" {
			if !p.CanEditClients() {
				return wrong("email", "core.portal_access.email_missing", nil)
			}
			params := contact.ContactParams
			params.Email = one.Email
			if err := clients.UpdateContact(ctx, tx, p, one.Client, one.Contact, params, ip); err != nil {
				return err
			}
		}
		// The policies of the database show a client to its own people only when the agency shares it.
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.parties SET visibility = 'client_visible' WHERE tenant_id = $1 AND id = $2 AND visibility <> 'client_visible'`, p.TenantID, one.Client); err != nil {
			return err
		}

		return rls.AsSystem(ctx, tx, func() (err error) {
			id, err = s.sessions().InviteContact(ctx, tx, p, one, ip)
			switch {
			case errors.Is(err, auth.ErrAlreadyMember):
				return wrong("email", "core.portal_access.is_member", nil)
			case errors.Is(err, auth.ErrAlreadyInvited):
				return wrong("email", "core.portal_access.email_taken", nil)
			case errors.Is(err, auth.ErrIsContact):
				return wrong("form", "core.portal_access.has_access", nil)
			}

			return err
		})
	})

	return id, err
}

func wrong(field, key string, values map[string]any) error {
	return &sdk.FieldError{Field: field, Key: key, Values: values}
}

func areasOf(sent []string) ([]string, error) {
	areas := []string{}
	for _, area := range auth.PortalAreas {
		if slices.Contains(sent, area) {
			areas = append(areas, area)
		}
	}
	for _, area := range sent {
		if !slices.Contains(auth.PortalAreas, area) {
			return nil, wrong("areas", "core.form.choose", nil)
		}
	}

	return areas, nil
}

func active(ctx context.Context, tx *sql.Tx, p *auth.Principal, client string) error {
	var archived bool
	if err := tx.QueryRowContext(ctx, `SELECT status <> 'active' FROM core.parties WHERE tenant_id = $1 AND id = $2`, p.TenantID, client).Scan(&archived); err != nil {
		return err
	}
	if archived {
		return wrong("form", "core.portal_access.archived", nil)
	}

	return nil
}

// change finds the access of a contact that p sees, and runs fn as the system. It returns auth.ErrNotFound for one that
// nobody invited.
func (s *Store) change(ctx context.Context, p *auth.Principal, client, contact, action, ip string, fn func(ctx context.Context, tx *sql.Tx, c *auth.PortalContact) (map[string]any, error)) error {
	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := clients.FindContact(ctx, tx, p, client, contact); err != nil {
			return err
		}

		return rls.AsSystem(ctx, tx, func() error {
			found, err := s.sessions().PortalContacts(ctx, tx, p.TenantID, client, contact)
			if err != nil {
				return err
			}
			if len(found) == 0 {
				return auth.ErrNotFound
			}
			details, err := fn(ctx, tx, &found[0])
			if err != nil {
				return err
			}
			if details == nil {
				details = map[string]any{}
			}
			details["client_id"] = client

			return auth.AuditChange(ctx, tx, p, action, "party", contact, ip, details)
		})
	})
}

// SetAreas changes what a contact sees, at once.
func (s *Store) SetAreas(ctx context.Context, p *auth.Principal, client, contact string, areas []string, ip string) error {
	areas, err := areasOf(areas)
	if err != nil {
		return err
	}

	return s.change(ctx, p, client, contact, "core.portal.areas_changed", ip, func(ctx context.Context, tx *sql.Tx, c *auth.PortalContact) (map[string]any, error) {
		if c.Status == auth.PortalNone {
			return nil, auth.ErrNotFound
		}
		_, err := tx.ExecContext(ctx, `UPDATE core.portal_accesses SET areas = $4 WHERE tenant_id = $1 AND party_id = $2 AND contact_id = $3`, p.TenantID, client, contact, areas)

		return map[string]any{"areas": auth.Change{From: c.Areas, To: areas}}, err
	})
}

// Renew gives an invitation its full time again, and returns its ID. The link before stops working.
func (s *Store) Renew(ctx context.Context, p *auth.Principal, client, contact, ip string) (id string, err error) {
	return id, s.change(ctx, p, client, contact, "core.portal.invitation_renewed", ip, func(ctx context.Context, tx *sql.Tx, c *auth.PortalContact) (map[string]any, error) {
		if c.Status != auth.PortalInvited && c.Status != auth.PortalExpired {
			return nil, auth.ErrNotFound
		}
		if !s.Door.Lets(c.Email) {
			return nil, wrong("form", "core.portal_access.not_tester", nil)
		}
		if err := active(ctx, tx, p, client); err != nil {
			return nil, err
		}
		id = c.Invitation

		return nil, s.sessions().ReplaceContactInvitation(ctx, tx, p.TenantID, c.Invitation)
	})
}

// Cancel stops an invitation, or, with undo, makes the same link work again.
func (s *Store) Cancel(ctx context.Context, p *auth.Principal, client, contact string, undo bool, ip string) error {
	action := "core.portal.invitation_canceled"
	if undo {
		action = "core.portal.invitation_restored"
	}

	return s.change(ctx, p, client, contact, action, ip, func(ctx context.Context, tx *sql.Tx, c *auth.PortalContact) (map[string]any, error) {
		return nil, s.sessions().CancelContactInvitation(ctx, tx, p.TenantID, c.Invitation, undo)
	})
}

// Suspend closes the portal of a client to a contact at once, or, with back, opens it again.
func (s *Store) Suspend(ctx context.Context, p *auth.Principal, client, contact string, back bool, ip string) error {
	action := "core.portal.contact_suspended"
	if back {
		action = "core.portal.contact_restored"
	}

	return s.change(ctx, p, client, contact, action, ip, func(ctx context.Context, tx *sql.Tx, c *auth.PortalContact) (map[string]any, error) {
		if c.Membership == "" {
			return nil, auth.ErrNotFound
		}

		if err := s.sessions().SuspendContact(ctx, tx, p, c, back); err != nil || back {
			return nil, err
		}
		// Nothing reaches them from now on: no link opens, and what waited to go by e-mail does not go, not even later.
		if err := endLinks(ctx, tx, p.TenantID, client, contact); err != nil {
			return nil, err
		}
		_, err := tx.ExecContext(ctx, `UPDATE core.contact_notices SET mail_at = NULL WHERE tenant_id = $1 AND party_id = $2 AND contact_id = $3 AND mail_at IS NOT NULL`, p.TenantID, client, contact)

		return nil, err
	})
}

// ResetSecondFactor takes away the second factor of a contact who lost it, and ends their sessions. It returns their account, for
// whoever warns them.
func (s *Store) ResetSecondFactor(ctx context.Context, p *auth.Principal, factors *twofactor.Store, client, contact, ip string) (user string, err error) {
	err = s.change(ctx, p, client, contact, "core.portal.second_factor_reset", ip, func(ctx context.Context, tx *sql.Tx, c *auth.PortalContact) (map[string]any, error) {
		if c.User == "" || !c.HasSecondFactor {
			return nil, auth.ErrNotFound
		}

		user = c.User

		return nil, factors.ResetContact(ctx, tx, p, c.User, ip)
	})

	return user, err
}

// Reader is a contact who sees an area of the portal of their client.
type Reader struct {
	Contact string `json:"contact"`
	Name    string `json:"name"`
}

// Readers returns who of a client sees an area now, for someone of the team who sees that client. known is false for whoever
// does not. tx is of p.
func (s *Store) Readers(ctx context.Context, tx *sql.Tx, p *auth.Principal, client, area string) (readers []Reader, known bool, err error) {
	if !p.CanSeeClients() || client == "" {
		return nil, false, nil
	}
	seen, err := namesOf(ctx, tx, p, []string{client})
	if err != nil || len(seen) == 0 {
		return nil, false, err
	}
	readers = []Reader{}
	err = rls.AsSystem(ctx, tx, func() error {
		type access struct {
			Reader
			email string
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT a.contact_id::text, k.display_name, u.email
			FROM core.portal_accesses a
			JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.id = a.membership_id AND m.status = 'active' AND m.deleted_at IS NULL
			JOIN core.users u ON u.id = m.user_id
			JOIN core.parties k ON k.tenant_id = a.tenant_id AND k.id = a.contact_id AND k.deleted_at IS NULL
			JOIN core.parties c ON c.tenant_id = a.tenant_id AND c.id = a.party_id AND c.deleted_at IS NULL AND c.status = 'active' AND c.visibility = 'client_visible'
			WHERE a.tenant_id = $1 AND a.party_id = $2 AND $3 = ANY(a.areas) AND (
				SELECT v.enabled FROM core.portal_policy_values v
				WHERE v.tenant_id = a.tenant_id AND v.policy_key = $4 AND (v.party_id = a.party_id OR v.party_id IS NULL)
				ORDER BY v.party_id IS NULL LIMIT 1)
			ORDER BY LOWER(k.display_name), k.id`, p.TenantID, client, area, auth.PortalPolicy(area))
		all, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *access) error { return row.Scan(&one.Contact, &one.Name, &one.email) })
		for _, one := range all {
			if s.Door.Lets(one.email) {
				readers = append(readers, one.Reader)
			}
		}

		return err
	})

	return readers, true, err
}
