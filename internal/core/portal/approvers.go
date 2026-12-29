package portal

import (
	"context"
	"database/sql"
	"errors"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has which contacts answer about what the agency sends to approve, and how (EM-91).

// How a contact answers.
const (
	ByPortal = "portal"
	ByLink   = "link"
)

// Approver is a contact whom the agency chose to answer for a client.
type Approver struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	JobTitle string `json:"jobTitle"`
	// Way is ByPortal, ByLink, or empty for one who cannot answer now: Why is then links_off, no_email, or closed.
	Way string `json:"way"`
	Why string `json:"why,omitempty"`
	// Email is where the code of a link goes.
	Email string `json:"-"`
}

// Approvers returns those of a client, for an area of the portal. tx is of the system.
func (d Door) Approvers(ctx context.Context, tx *sql.Tx, tenantID, client, area string) ([]Approver, error) {
	links, err := guest.PolicyEnabledTx(ctx, tx, tenantID, client)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT k.id::text, k.display_name, COALESCE(r.job_title, ''), COALESCE(k.primary_email, ''), COALESCE(u.email, '')
		FROM core.review_approvers v
		JOIN core.party_relationships r ON r.tenant_id = v.tenant_id AND r.source_party_id = v.contact_id AND r.target_party_id = v.party_id AND r.relation_type = v.relation_type
		JOIN core.parties k ON k.tenant_id = v.tenant_id AND k.id = v.contact_id AND k.deleted_at IS NULL
		LEFT JOIN core.portal_accesses a ON a.tenant_id = v.tenant_id AND a.party_id = v.party_id AND a.contact_id = v.contact_id AND $3 = ANY(a.areas)
		LEFT JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.id = a.membership_id AND m.status = 'active' AND m.deleted_at IS NULL
		LEFT JOIN core.users u ON u.id = m.user_id
		WHERE v.tenant_id = $1 AND v.party_id = $2
		ORDER BY r.is_primary DESC, LOWER(k.display_name), k.id`, tenantID, client, area)

	return sdk.Collect(rows, err, func(row sdk.Scanner, one *Approver) error {
		var account string
		if err := row.Scan(&one.ID, &one.Name, &one.JobTitle, &one.Email, &account); err != nil {
			return err
		}
		switch {
		case account != "" && d.Lets(account):
			one.Way = ByPortal
		case !links:
			one.Why = "links_off"
		case one.Email == "":
			one.Why = "no_email"
		case !d.Lets(one.Email):
			one.Why = "closed"
		default:
			one.Way = ByLink
		}

		return nil
	})
}

// Approves reports whether a contact still answers for a client. tx is of the system.
func Approves(ctx context.Context, tx *sql.Tx, tenantID, client, contact string) (is bool, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM core.review_approvers v JOIN core.parties k ON k.tenant_id = v.tenant_id AND k.id = v.contact_id AND k.deleted_at IS NULL
			WHERE v.tenant_id = $1 AND v.party_id = $2 AND v.contact_id::text = $3)`, tenantID, client, contact).Scan(&is)

	return is, err
}

// NameOf returns the name of a client that a person sees, or an empty one. tx is of the person.
func NameOf(ctx context.Context, tx *sql.Tx, p *auth.Principal, client string) (string, error) {
	if !p.CanSeeClients() || client == "" {
		return "", nil
	}
	names, err := namesOf(ctx, tx, p, []string{client})

	return names[client], err
}

// Answering is what the tab of the contacts says about who answers.
type Answering struct {
	// Contacts are the IDs of those who may.
	Contacts []string `json:"contacts"`
	// Allowed is the choice of the agency about links, and Links that of this client.
	Allowed bool `json:"allowed"`
	Links   bool `json:"links"`
}

// Answering returns that of a client that p sees.
func (s *Store) Answering(ctx context.Context, p *auth.Principal, client string) (a Answering, err error) {
	a.Contacts = []string{}
	err = s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		return rls.AsSystem(ctx, tx, func() error {
			if a.Allowed, a.Links, err = linksOf(ctx, tx, p.TenantID, client); err != nil {
				return err
			}
			rows, err := tx.QueryContext(ctx, `SELECT contact_id::text FROM core.review_approvers WHERE tenant_id = $1 AND party_id = $2`, p.TenantID, client)
			found, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
			a.Contacts = append(a.Contacts, found...)

			return err
		})
	})

	return a, err
}

func linksOf(ctx context.Context, tx *sql.Tx, tenantID, client string) (agency, here bool, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(BOOL_OR(enabled) FILTER (WHERE party_id IS NULL), FALSE), COALESCE(BOOL_OR(enabled) FILTER (WHERE party_id::text = $3), FALSE)
		FROM core.portal_policy_values WHERE tenant_id = $1 AND policy_key = $2`, tenantID, guest.PolicyGuestLinksEnabled, client).Scan(&agency, &here)

	return agency, here, err
}

// SetApprover lets a contact answer for a client, or stops that at once. What they answered stays. It returns their name.
func (s *Store) SetApprover(ctx context.Context, p *auth.Principal, client, contact string, on bool, ip string) (name string, err error) {
	err = s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		found, err := clients.FindContact(ctx, tx, p, client, contact)
		if err != nil {
			return err
		}
		name = found.Name
		if on {
			if err := active(ctx, tx, p, client); err != nil {
				return err
			}
		}

		return rls.AsSystem(ctx, tx, func() error {
			change := `DELETE FROM core.review_approvers WHERE tenant_id = $1 AND party_id = $2 AND contact_id = $3`
			args := []any{p.TenantID, client, contact}
			if on {
				change = `INSERT INTO core.review_approvers (tenant_id, party_id, contact_id, created_by) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`
				args = append(args, p.UserID)
			}
			changed, err := tx.ExecContext(ctx, change, args...)
			if err != nil {
				return err
			}
			if count, err := changed.RowsAffected(); err != nil || count == 0 {
				return err
			}
			if on { // Whoever answers has to see what they answer about.
				_, err = tx.ExecContext(ctx, `
					UPDATE core.portal_accesses SET areas = ARRAY_APPEND(areas, $4)
					WHERE tenant_id = $1 AND party_id = $2 AND contact_id = $3 AND NOT $4 = ANY(areas)`, p.TenantID, client, contact, auth.AreaApprovals)
			} else {
				err = endLinks(ctx, tx, p.TenantID, client, contact)
			}
			if err != nil {
				return err
			}

			return auth.AuditChange(ctx, tx, p, "core.portal.approver_changed", "party", contact, ip, map[string]any{"client_id": client, "on": on})
		})
	})

	return name, err
}

// endLinks stops the links that work now, and whoever is in by one of them. client and contact may be empty, for all.
func endLinks(ctx context.Context, tx *sql.Tx, tenantID, client, contact string) error {
	const of = ` WHERE tenant_id = $1 AND contact_id IS NOT NULL AND ($2 = '' OR party_id::text = $2) AND ($3 = '' OR contact_id::text = $3)`
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.guest_sessions SET revoked_at = NOW() WHERE tenant_id = $1 AND revoked_at IS NULL
			AND guest_link_id IN (SELECT id FROM core.guest_links`+of+`)`, tenantID, client, contact); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE core.guest_links SET revoked_at = NOW(), otp_code_hash = NULL, updated_at = NOW()`+of+` AND revoked_at IS NULL`, tenantID, client, contact)

	return err
}

// SetClientLinks lets the contacts of a client answer by a link and a code, or ends every link of theirs at once.
func (s *Store) SetClientLinks(ctx context.Context, p *auth.Principal, client string, on bool, ip string) error {
	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if name, err := NameOf(ctx, tx, p, client); err != nil || name == "" {
			return errors.Join(err, missing(name))
		}

		return s.setLinks(ctx, tx, p, client, on, ip)
	})
}

func missing(name string) error {
	if name == "" {
		return auth.ErrNotFound
	}

	return nil
}

// SetLinks allows links for the agency, where somebody still allows them for each client, or ends all of them at once.
func (s *Store) SetLinks(ctx context.Context, p *auth.Principal, on bool, ip string) error {
	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockPortal(ctx, tx, p); err != nil {
			return err
		}

		return s.setLinks(ctx, tx, p, "", on, ip)
	})
}

func (s *Store) setLinks(ctx context.Context, tx *sql.Tx, p *auth.Principal, client string, on bool, ip string) error {
	return rls.AsSystem(ctx, tx, func() error {
		if client != "" && on {
			if allowed, _, err := linksOf(ctx, tx, p.TenantID, client); err != nil || !allowed {
				return errors.Join(err, wrong("form", "core.portal_access.links_off", nil))
			}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.portal_policy_values (id, tenant_id, policy_key, party_id, enabled, created_by, updated_by) VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, $6)
			ON CONFLICT (tenant_id, policy_key, party_id) DO UPDATE SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
			sdk.NewID(), p.TenantID, guest.PolicyGuestLinksEnabled, client, on, p.UserID); err != nil {
			return err
		}
		if !on {
			if err := endLinks(ctx, tx, p.TenantID, client, ""); err != nil {
				return err
			}
		}
		of, id := "tenant", p.TenantID
		if client != "" {
			of, id = "party", client
		}

		return auth.AuditChange(ctx, tx, p, "core.portal.links_turned", of, id, ip, map[string]any{"on": on})
	})
}
