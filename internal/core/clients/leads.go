package clients

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has who is not a client yet, but has a contract to sign (EM-104). A lead is a core.parties with the role
// "lead": the clients, their lists, and everything about them leave it out.

// CreateLead adds one and returns its ID. As with a client, someone who does not see all of them starts to work with it.
// The caller checks the permission, and the document with the Country Pack.
func CreateLead(ctx context.Context, tx *sql.Tx, p *auth.Principal, params Params, ip string) (string, error) {
	params = params.clean()
	if params.Name == "" {
		return "", &sdk.FieldError{Field: "name", Key: "core.form.required"}
	}
	if err := params.check(ctx, tx, p); err != nil {
		return "", err
	}
	id := sdk.NewID()
	if err := rls.AsSystem(ctx, tx, func() error {
		if err := insertParty(ctx, tx, p, id, params); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.party_roles (tenant_id, party_id, role_type, created_by) VALUES ($1, $2, 'lead', $3)`,
			p.TenantID, id, p.UserID); err != nil {
			return err
		}
		if p.DataScope != auth.DataScopeAll {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.party_assignments (tenant_id, party_id, membership_id, created_by) VALUES ($1, $2, $3, $4)`,
				p.TenantID, id, p.MembershipID, p.UserID); err != nil {
				return err
			}
		}

		return saveDocument(ctx, tx, p, id, "", params)
	}); err != nil {
		return "", err
	}

	return id, auth.Audit(ctx, tx, p.TenantID, p.UserID, "core.leads.created", "party", id, ip)
}

// SameDocument returns the active client that already has a document, or an empty ID. It finds one that the person does
// not see too: the caller decides what to say.
func SameDocument(ctx context.Context, tx *sql.Tx, p *auth.Principal, document string) (id string, err error) {
	if DocumentKey(document) == "" {
		return "", nil
	}
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT p.id::text, d.value FROM core.parties p
			JOIN core.party_roles r ON r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'client'
			JOIN core.legal_identifiers d ON d.tenant_id = p.tenant_id AND d.party_id = p.id AND d.is_primary
			WHERE p.tenant_id = $1 AND p.deleted_at IS NULL AND p.status = 'active'
			  AND REGEXP_REPLACE(UPPER(d.value), '[^A-Z0-9]', '', 'g') = REGEXP_REPLACE(UPPER($2), '[^A-Z0-9]', '', 'g') ORDER BY p.id LIMIT 1`, p.TenantID, document)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, value *[2]string) error { return row.Scan(&value[0], &value[1]) })
		if len(found) > 0 {
			id = found[0][0]
		}

		return err
	})

	return id, err
}

// UpdateLead changes one. The caller has checked that the person may change the record that is about them, which is what
// gives access to a lead.
func UpdateLead(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, params Params, ip string) error {
	params = params.clean()

	return rls.WithWholeScope(ctx, tx, func() error {
		if err := lockParty(ctx, tx, p, id); err != nil {
			return err
		}
		before, lead, err := Anyone(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if !lead {
			return auth.ErrNotFound
		}
		if params.Name == "" {
			return &sdk.FieldError{Field: "name", Key: "core.form.required"}
		}
		params.Groups, params.Tags = nil, nil
		if err := params.check(ctx, tx, p, before.Currency); err != nil {
			return err
		}
		changed := before.changes(params)
		if len(changed) == 0 {
			return nil
		}
		if err := errors.Join(updateParty(ctx, tx, p, id, params), saveAddress(ctx, tx, p, id, params.Address), saveDocument(ctx, tx, p, id, before.Country, params)); err != nil {
			return err
		}

		return changed.record(ctx, tx, p, "core.leads.changed", id, "", ip)
	})
}

// TakeLead makes a client of a lead, with everything that is known about them, and reports whether it did: a client stays as
// it is. What the agency asks of a new client does not stop it, because the contract is signed. The caller checks the
// permission. The role "lead" stays next to the new one, and says where the client came from.
func TakeLead(ctx context.Context, tx *sql.Tx, p *auth.Principal, id, ip string) (taken bool, err error) {
	if err := rls.AsSystem(ctx, tx, func() error {
		result, err := tx.ExecContext(ctx, `
			INSERT INTO core.party_roles (tenant_id, party_id, role_type, created_by)
			SELECT r.tenant_id, r.party_id, 'client', $3 FROM core.party_roles r WHERE r.tenant_id = $1 AND r.party_id = $2 AND r.role_type = 'lead'
			ON CONFLICT DO NOTHING`, p.TenantID, id, p.UserID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		taken = n > 0

		return err
	}); err != nil || !taken {
		return false, err
	}
	if err := publish(ctx, tx, p, id, sdk.TopicCreated, nil); err != nil {
		return false, err
	}

	return true, auth.Audit(ctx, tx, p.TenantID, p.UserID, "core.clients.created", "party", id, ip)
}

// DropLeads forgets those of these who are only leads. The caller has checked that nothing is about them.
func DropLeads(ctx context.Context, tx *sql.Tx, p *auth.Principal, ids ...string) error {
	return rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `
			DELETE FROM core.parties p WHERE p.tenant_id = $1 AND p.id = ANY($2::uuid[])
			  AND EXISTS (SELECT 1 FROM core.party_roles r WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'lead')
			  AND NOT EXISTS (SELECT 1 FROM core.party_roles r WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type <> 'lead')`, p.TenantID, ids)

		return err
	})
}

// Anyone returns a client or a lead, without its tags and groups, as far as the transaction sees it.
func Anyone(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) (c *Client, lead bool, err error) {
	if !isUUID(id) {
		return nil, false, auth.ErrNotFound
	}
	c = &Client{}
	err = c.scan(tx.QueryRowContext(ctx, selectClients+` AND p.id = $2`, p.TenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		lead = true
		err = c.scan(tx.QueryRowContext(ctx, strings.Replace(selectClients, "pr.role_type = 'client'", "pr.role_type = 'lead'", 1)+` AND p.id = $2`, p.TenantID, id))
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, auth.ErrNotFound
	}

	return c, lead, err
}

// Representative is a contact who may sign for a client.
type Representative struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Job      string `json:"job"`
	Email    string `json:"email"`
	Document string `json:"document"`
	Main     bool   `json:"main"`
}

// Representatives lists the contacts of a client for a document, the main one first. It reads whatever the transaction
// sees, so the caller decides who learns their documents.
func Representatives(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID string) ([]Representative, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT c.id::text, c.display_name, COALESCE(r.job_title, ''), COALESCE(c.primary_email, ''),
			COALESCE((SELECT d.value FROM core.legal_identifiers d WHERE d.tenant_id = c.tenant_id AND d.party_id = c.id AND d.is_primary ORDER BY d.updated_at DESC LIMIT 1), ''), r.is_primary
		FROM core.party_relationships r JOIN core.parties c ON c.tenant_id = r.tenant_id AND c.id = r.source_party_id AND c.deleted_at IS NULL
		WHERE r.tenant_id = $1 AND r.target_party_id = $2 AND r.relation_type = 'contact_of'
		ORDER BY r.is_primary DESC, LOWER(c.display_name), c.id`, p.TenantID, clientID)

	return sdk.Collect(rows, err, func(row sdk.Scanner, one *Representative) error {
		return row.Scan(&one.ID, &one.Name, &one.Job, &one.Email, &one.Document, &one.Main)
	})
}

// SaveRepresentative keeps the job and the document of a contact for the next documents of its client, which has country.
// The caller checks CanEditClients. An empty value takes nothing away.
func SaveRepresentative(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID, country string, now Representative, kind, ip string) error {
	if err := lockParty(ctx, tx, p, now.ID); err != nil {
		return err
	}
	all, err := Representatives(ctx, tx, p, clientID)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(one Representative) bool { return one.ID == now.ID })
	if at < 0 {
		return auth.ErrNotFound
	}
	before, changed := all[at], changes{}
	if now.Job != "" && now.Job != before.Job {
		changed["job_title"] = auth.Change{From: before.Job, To: now.Job}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.party_relationships SET job_title = $4, updated_at = NOW(), updated_by = $5
			WHERE tenant_id = $1 AND source_party_id = $2 AND target_party_id = $3 AND relation_type = 'contact_of'`, p.TenantID, now.ID, clientID, now.Job, p.UserID); err != nil {
			return err
		}
	}
	if now.Document != "" && DocumentKey(now.Document) != DocumentKey(before.Document) {
		changed["document"] = auth.Change{From: before.Document, To: now.Document}
		if err := saveDocument(ctx, tx, p, now.ID, country, Params{Country: country, Document: now.Document, DocumentKind: kind}); err != nil {
			return err
		}
	}
	if len(changed) == 0 {
		return nil
	}

	return changed.record(ctx, tx, p, "core.contacts.changed", now.ID, clientID, ip)
}
