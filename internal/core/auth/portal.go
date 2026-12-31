package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the people of the clients: who enters the Client Portal, as whom, and what each one sees (EM-89).

// AreaBrand is the brand of the client. An area is a part of the portal that the agency opens to its clients, and then to
// each contact.
const AreaBrand = "brand"

// AreaProjects has the projects and the tasks that the team shows to the client (EM-90).
const AreaProjects = "projects"

// AreaApprovals has the pieces that the client approves (EM-91). A contact who comes by a link has only this one.
const AreaApprovals = "approvals"

// AreaAccesses is where the client sends and changes the passwords of their accounts (EM-94). It exists only while the server
// uses the vault, which auth does not know: ask [modules.Registry.OpensArea].
const AreaAccesses = "accesses"

// AreaContracts has the contracts that the team shows to the client, and those that wait for a signature (EM-113). It is the only
// area with amounts.
const AreaContracts = "contracts"

// AreaCompany has the data of the client, which a contact confirms or asks the agency to correct (EM-117).
const AreaCompany = "company"

// PortalAreas are the areas, in the order of the screens.
var PortalAreas = []string{AreaCompany, AreaBrand, AreaProjects, AreaApprovals, AreaAccesses, AreaContracts}

// PortalPolicy is the key of the choice of the agency about an area.
func PortalPolicy(area string) string { return "core.portal." + area }

// ErrIsContact says that the e-mail enters the portal of this agency. The password and the second factor are of the person
// in the agency, so nobody is on the team and a contact of a client at once.
var ErrIsContact = errors.New("auth: the person already enters the portal")

const (
	permissionPortalAccess   = "core.portal.access"
	permissionPortalContacts = "core.portal.contacts.manage"
	permissionPortalPolicies = "core.portal.policies.manage"
	portalRole               = "portal_contact"
)

// CanManagePortal reports whether the principal chooses what every client may see in the portal.
func (p *Principal) CanManagePortal() bool { return p.canAdminister(permissionPortalPolicies) }

// CanInviteContacts reports whether the principal decides which contacts, of the clients that they see, enter the portal.
func (p *Principal) CanInviteContacts() bool {
	return p.CanSeeClients() && p.HasPermission(permissionPortalContacts)
}

// CanPreviewPortal reports whether the principal may see the portal as one of their clients does.
func (p *Principal) CanPreviewPortal() bool {
	return p.CanSeeClients() && p.HasPermission(PermissionPortalImpersonate)
}

// SeesArea reports whether a contact sees a part of the portal: the agency opened it to its clients, and to this contact.
func (p *Principal) SeesArea(area string) bool {
	return p != nil && (p.ActorType == sdk.ActorClientUser || p.ActorType == sdk.ActorGuestToken) && p.PartyID != "" && slices.Contains(p.Areas, area)
}

// enterPortal fills what a session of the portal needs, or returns ErrUnauthenticated when the contact, the client, or the
// permission of who previews is not there anymore. contact is the one of a preview, or empty.
func (p *Principal) enterPortal(ctx context.Context, tx *sql.Tx, contact string) error {
	if p.IsPreview {
		if !p.HasPermission(PermissionPortalImpersonate) || !p.HasPermission("core.parties.read") {
			return ErrUnauthenticated
		}
		person := *p
		person.ActorType, person.PartyID, person.IsPreview = sdk.ActorAgencyMember, "", false
		var sees bool // Somebody may have taken the client from them since the preview began.
		if err := rls.AsPerson(ctx, tx, person.ToTenantContext(), func() error {
			return tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.parties WHERE tenant_id = $1 AND id = $2)`, p.TenantID, p.PartyID).Scan(&sees)
		}); err != nil {
			return fmt.Errorf("auth: ask whether they still see the client: %w", err)
		}
		if !sees {
			return ErrUnauthenticated
		}
		p.Permissions = map[string]struct{}{permissionPortalAccess: {}}
		p.ActorScope, p.DataScope, p.Theme = ActorScopePortal, DataScopeOwnOnly, Themes[0]
		p.HasSecondFactor = false
	}
	var areas, name string
	err := tx.QueryRowContext(ctx, `
		SELECT c.display_name, t.portal_second_factor, COALESCE(a.contact_id::text, ''), COALESCE(k.display_name, ''),
			ARRAY_TO_STRING(ARRAY(
				SELECT area FROM UNNEST(CASE WHEN $4 AND $5 = '' THEN $6::text[] ELSE a.areas END) area
				WHERE (SELECT v.enabled FROM core.portal_policy_values v
					WHERE v.tenant_id = c.tenant_id AND v.policy_key = 'core.portal.' || area AND (v.party_id = c.id OR v.party_id IS NULL)
					ORDER BY v.party_id IS NULL LIMIT 1)), ' ')
		FROM core.parties c
		JOIN core.party_roles r ON r.tenant_id = c.tenant_id AND r.party_id = c.id AND r.role_type = 'client'
		JOIN core.tenants t ON t.id = c.tenant_id
		LEFT JOIN core.portal_accesses a ON a.tenant_id = c.tenant_id AND a.party_id = c.id
			AND CASE WHEN $4 THEN a.contact_id::text = $5 ELSE a.membership_id = $3 END
		LEFT JOIN core.parties k ON k.tenant_id = a.tenant_id AND k.id = a.contact_id
		WHERE c.tenant_id = $1 AND c.id = $2 AND c.deleted_at IS NULL AND c.status = 'active'
			AND (a.contact_id IS NOT NULL AND ($4 OR c.visibility = 'client_visible') OR $4 AND $5 = '')`,
		p.TenantID, p.PartyID, p.MembershipID, p.IsPreview, contact, PortalAreas).
		Scan(&p.ClientName, &p.RequiresSecondFactor, &p.ContactID, &name, &areas)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUnauthenticated
	}
	if err != nil {
		return fmt.Errorf("auth: enter the portal: %w", err)
	}
	p.Areas = strings.Fields(areas)
	if p.IsPreview {
		p.FullName, p.Email, p.RequiresSecondFactor = name, "", false
	}

	return nil
}

// entering finds the membership of someone who is of the portal of an agency: that of the client that they opened last.
const entering = `
	JOIN core.portal_accesses a ON a.tenant_id = m.tenant_id AND a.membership_id = m.id
	JOIN core.parties p ON p.tenant_id = m.tenant_id AND p.id = m.party_id AND p.deleted_at IS NULL AND p.status = 'active' AND p.visibility = 'client_visible'`

// ClientOption is a client whose portal someone also enters.
type ClientOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OtherClients lists the other clients of this agency whose portal p enters.
func (s *SessionStore) OtherClients(ctx context.Context, p *Principal) (others []ClientOption, err error) {
	others = []ClientOption{}
	if p.IsPreview {
		return others, nil
	}
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT p.id::text, p.display_name FROM core.memberships m`+entering+`
			WHERE m.tenant_id = $1 AND m.user_id = $2 AND m.party_id <> $3 AND m.actor_type = 'client_user' AND m.status = 'active' AND m.deleted_at IS NULL
			ORDER BY LOWER(p.display_name), p.id`, p.TenantID, p.UserID, p.PartyID)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *ClientOption) error { return row.Scan(&one.ID, &one.Name) })
		others = append(others, found...)

		return err
	})

	return others, err
}

// SwitchClient ends the session of p and opens one with another client of the same person, which has proved as much and
// lasts no longer. It returns ErrNotFound for a client whose portal they do not enter.
func (s *SessionStore) SwitchClient(ctx context.Context, p *Principal, client, ip, userAgent string) (string, error) {
	if p.ActorType != sdk.ActorClientUser || p.IsPreview {
		return "", ErrNotFound
	}
	var membership string
	err := rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT m.id::text FROM core.memberships m`+entering+`
			WHERE m.tenant_id = $1 AND m.user_id = $2 AND m.party_id::text = $3 AND m.actor_type = 'client_user' AND m.status = 'active' AND m.deleted_at IS NULL`,
			p.TenantID, p.UserID, client).Scan(&membership)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}

		return err
	})
	if err != nil {
		return "", err
	}
	token, _, err := s.CreateSession(ctx, CreateSessionParams{
		TenantID: p.TenantID, UserID: p.UserID, MembershipID: membership, ActorType: sdk.ActorClientUser, PartyID: client, Hostname: p.Hostname,
		AuthMethod: p.AuthMethod, IPAddress: ip, UserAgent: cleanUserAgent(userAgent), TTL: p.ExpiresAt.Sub(s.now()), follows: p.SessionID,
		precondition: func(ctx context.Context, tx *sql.Tx, sessionID string) error {
			// It is still the same person in the same browser, so its notifications go on. Ending a session stops them (EM-98).
			if _, err := tx.ExecContext(ctx, `UPDATE core.push_devices SET session_id = $3 WHERE tenant_id = $1 AND session_id = $2`, p.TenantID, p.SessionID, sessionID); err != nil {
				return err
			}
			result, err := tx.ExecContext(ctx, `
				UPDATE core.user_sessions SET revoked_at = $3 WHERE tenant_id = $1 AND id = $2 AND revoked_at IS NULL`, p.TenantID, p.SessionID, s.now())
			if err != nil {
				return err
			}
			if ended, err := result.RowsAffected(); err != nil || ended == 0 {
				return errors.Join(err, ErrSessionRevoked)
			}

			return AuditBy(ctx, tx, p, "core.portal.client_switched", "session", sessionID, ip)
		},
	})

	return token, err
}

// lockPerson makes entering the team and entering the portal of an agency happen one at a time for each person.
func lockPerson(ctx context.Context, tx *sql.Tx, tenantID, email string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.person:' || $1::text || ':' || $2::text, 0))`, tenantID, normalizeEmail(email))

	return err
}

// enters reports whether an e-mail is of someone with this kind of access to the agency, also while it is suspended.
func enters(ctx context.Context, tx *sql.Tx, tenantID, email string, as sdk.ActorType) (found bool, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM core.users u JOIN core.memberships m ON m.user_id = u.id
			WHERE LOWER(u.email) = $1 AND m.tenant_id = $2 AND m.actor_type = $3 AND m.status <> 'deactivated' AND m.deleted_at IS NULL)`,
		normalizeEmail(email), tenantID, as).Scan(&found)

	return found, err
}

// PortalInvitation is what somebody chose for a contact.
type PortalInvitation struct {
	Client, Contact, Email, Note string
	Areas                        []string
}

// InviteContact opens an invitation to the portal, or replaces one that nobody accepted, and returns its ID. tx is of the
// system: the caller has checked that p sees the contact of this client and may invite. It returns ErrAlreadyMember for an
// e-mail of the team, ErrIsContact when the contact has already accepted one, and ErrAlreadyInvited for the e-mail of another contact.
func (s *SessionStore) InviteContact(ctx context.Context, tx *sql.Tx, p *Principal, one PortalInvitation, ip string) (string, error) {
	one.Email = normalizeEmail(one.Email)
	if err := lockPerson(ctx, tx, p.TenantID, one.Email); err != nil {
		return "", err
	}
	if member, err := enters(ctx, tx, p.TenantID, one.Email, sdk.ActorAgencyMember); err != nil || member {
		return "", errors.Join(err, onlyIf(member, ErrAlreadyMember))
	}
	// An invitation that somebody canceled does not hold its address.
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM core.portal_accesses a USING core.invitations i
		WHERE a.tenant_id = $1 AND a.party_id = $2 AND a.contact_id <> $3 AND a.email = $4 AND a.membership_id IS NULL AND i.id = a.invitation_id AND i.revoked_at IS NOT NULL`,
		p.TenantID, one.Client, one.Contact, one.Email); err != nil {
		return "", err
	}
	var taken, entered bool
	if err := tx.QueryRowContext(ctx, `
		SELECT
			EXISTS (SELECT 1 FROM core.portal_accesses WHERE tenant_id = $1 AND party_id = $2 AND contact_id <> $3 AND email = $4),
			EXISTS (SELECT 1 FROM core.portal_accesses a JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.id = a.membership_id
				WHERE a.tenant_id = $1 AND a.party_id = $2 AND a.contact_id = $3 AND (m.status = 'active' OR m.status = 'suspended' AND a.email = $4))`,
		p.TenantID, one.Client, one.Contact, one.Email).Scan(&taken, &entered); err != nil {
		return "", err
	}
	switch {
	case taken:
		return "", ErrAlreadyInvited
	case entered:
		return "", ErrIsContact
	}
	role, err := contactRole(ctx, tx, p.TenantID)
	if err != nil {
		return "", err
	}
	// Another address may have been invited before, or may have entered and been suspended.
	if err := EndPortalAccess(ctx, tx, p.TenantID, one.Contact, []string{one.Client}); err != nil {
		return "", err
	}
	id, err := NewUUIDv7()
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.invitations (id, tenant_id, email, actor_type, actor_scope, party_id, role_id, data_scope, expires_at, created_by)
		VALUES ($1, $2, $3, 'client_user', 'portal', $4, $5, 'own_only', $6, $7)`,
		id, p.TenantID, one.Email, one.Client, role, s.now().Add(InvitationTTL), p.UserID); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.portal_accesses (tenant_id, party_id, contact_id, areas, email, note, invitation_id) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (tenant_id, party_id, contact_id) DO UPDATE SET areas = EXCLUDED.areas, email = EXCLUDED.email, note = EXCLUDED.note,
			invitation_id = EXCLUDED.invitation_id, membership_id = NULL, created_at = NOW()`,
		p.TenantID, one.Client, one.Contact, one.Areas, one.Email, one.Note, id); err != nil {
		return "", err
	}

	return id, AuditChange(ctx, tx, p, "core.portal.contact_invited", "party", one.Contact, ip, map[string]any{"client_id": one.Client, "areas": one.Areas})
}

func onlyIf(so bool, err error) error {
	if so {
		return err
	}

	return nil
}

// contactRole returns the role of every contact, and creates it for the first one. What each contact sees is in
// core.portal_accesses.
func contactRole(ctx context.Context, tx *sql.Tx, tenantID string) (id string, err error) {
	if id, err = NewUUIDv7(); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.roles (id, tenant_id, slug, name_key, actor_scope, default_data_scope, is_system)
		VALUES ($1, $2, $3, 'core.roles.portal_contact', 'portal', 'own_only', TRUE) ON CONFLICT (tenant_id, slug) DO NOTHING`, id, tenantID, portalRole); err != nil {
		return "", err
	}
	if err := tx.QueryRowContext(ctx, `SELECT id::text FROM core.roles WHERE tenant_id = $1 AND slug = $2 AND actor_scope = 'portal'`, tenantID, portalRole).Scan(&id); err != nil {
		return "", fmt.Errorf("auth: find the role of the contacts: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope) VALUES ($1, $2, $3, 'portal') ON CONFLICT DO NOTHING`,
		tenantID, id, permissionPortalAccess)

	return id, err
}

// EndPortalAccess takes a contact out of the portal of these clients at once: the invitation stops working, and the sessions
// end. tx is of the system. A new invitation brings them back.
func EndPortalAccess(ctx context.Context, tx *sql.Tx, tenantID, contact string, clients []string) error {
	const theirs = `SELECT %s FROM core.portal_accesses WHERE tenant_id = $1 AND contact_id = $2 AND party_id = ANY($3::uuid[])`
	for _, statement := range []string{
		`UPDATE core.invitations SET revoked_at = NOW(), token_hash = NULL
			WHERE tenant_id = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND id IN (` + fmt.Sprintf(theirs, "invitation_id") + `)`,
		`UPDATE core.user_sessions SET revoked_at = NOW()
			WHERE tenant_id = $1 AND revoked_at IS NULL AND membership_id IN (` + fmt.Sprintf(theirs, "membership_id") + `)`,
		`UPDATE core.memberships SET status = 'deactivated', updated_at = NOW()
			WHERE tenant_id = $1 AND id IN (` + fmt.Sprintf(theirs, "membership_id") + `)`,
	} {
		if _, err := tx.ExecContext(ctx, statement, tenantID, contact, clients); err != nil {
			return fmt.Errorf("auth: end the access to the portal: %w", err)
		}
	}

	return nil
}

// joinPortal gives the person of an invitation the access of its contact. tx is that of the invitation.
func (s *SessionStore) joinPortal(ctx context.Context, tx *sql.Tx, tenantID, userID string, i *ReceivedInvitation) error {
	id, err := NewUUIDv7()
	if err != nil {
		return err
	}
	var membership string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO core.memberships AS m (id, tenant_id, user_id, actor_type, actor_scope, party_id, role_id, data_scope, created_by)
		VALUES ($1, $2, $3, 'client_user', 'portal', $4, $5, 'own_only', NULLIF($6, '')::uuid)
		ON CONFLICT (tenant_id, user_id, actor_type, party_id)
		DO UPDATE SET role_id = EXCLUDED.role_id, status = 'active', deleted_at = NULL, updated_at = NOW()
		WHERE m.status = 'deactivated' OR m.deleted_at IS NOT NULL
		RETURNING id::text`, id, tenantID, userID, i.partyID, i.roleID, i.invitedBy).Scan(&membership)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLinkInvalid
	}
	if err != nil {
		return err
	}
	// Somebody who was a contact before may have left this membership with another one, that is gone from the portal.
	if _, err := tx.ExecContext(ctx, `UPDATE core.portal_accesses SET membership_id = NULL WHERE tenant_id = $1 AND membership_id = $2`, tenantID, membership); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE core.portal_accesses SET membership_id = $3 WHERE tenant_id = $1 AND invitation_id = $2 AND membership_id IS NULL`, tenantID, i.id, membership)
	if err != nil {
		return err
	}
	if joined, err := result.RowsAffected(); err != nil || joined == 0 {
		return errors.Join(err, ErrLinkInvalid)
	}

	return nil
}

// PortalStatus is what a contact can do in the portal now.
type PortalStatus string

// The states of a contact in the portal.
const (
	PortalNone      PortalStatus = "none"
	PortalInvited   PortalStatus = "invited"
	PortalExpired   PortalStatus = "expired"
	PortalActive    PortalStatus = "active"
	PortalSuspended PortalStatus = "suspended"
)

// PortalContact is the access of a contact of a client.
type PortalContact struct {
	Contact string       `json:"contact"`
	Status  PortalStatus `json:"status"`
	Email   string       `json:"email"`
	Areas   []string     `json:"areas"`
	// Until is when an invitation stops working, and Seen when they were last there, or nil.
	Until *time.Time `json:"until"`
	Seen  *time.Time `json:"seen"`
	// Others are the names of the other clients whose portal the same person enters. Only those that who asks may know go to
	// the browser.
	Others          []string `json:"others"`
	HasSecondFactor bool     `json:"hasSecondFactor"`

	Invitation, Membership, User string `json:"-"`
	otherIDs                     []string
}

// PortalContacts returns the accesses of the contacts of a client that somebody invited. tx is of the system, and the caller
// leaves out the contacts that the person does not see.
func (s *SessionStore) PortalContacts(ctx context.Context, tx *sql.Tx, tenantID, client string, contacts ...string) ([]PortalContact, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT a.contact_id::text, a.email, ARRAY_TO_STRING(a.areas, ' '), i.id::text, COALESCE(m.id::text, ''), COALESCE(m.user_id::text, ''),
			CASE
				WHEN m.status = 'active' THEN 'active'
				WHEN m.status = 'suspended' THEN 'suspended'
				WHEN m.id IS NOT NULL OR i.accepted_at IS NOT NULL OR i.revoked_at IS NOT NULL THEN 'none'
				WHEN i.expires_at <= $4 THEN 'expired'
				ELSE 'invited'
			END, i.expires_at,
			(SELECT MAX(s.last_active_at) FROM core.user_sessions s WHERE s.tenant_id = a.tenant_id AND s.membership_id = m.id AND NOT s.is_preview),
			ARRAY_TO_STRING(ARRAY(SELECT o.party_id::text FROM core.memberships o
				WHERE o.tenant_id = m.tenant_id AND o.user_id = m.user_id AND o.id <> m.id AND o.actor_type = 'client_user' AND o.status = 'active' AND o.deleted_at IS NULL), ' '),
			EXISTS (SELECT 1 FROM core.user_second_factors f WHERE f.tenant_id = m.tenant_id AND f.user_id = m.user_id)
		FROM core.portal_accesses a
		JOIN core.invitations i ON i.id = a.invitation_id
		LEFT JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.id = a.membership_id AND m.deleted_at IS NULL
		WHERE a.tenant_id = $1 AND a.party_id = $2 AND a.contact_id = ANY($3::uuid[])`, tenantID, client, append([]string{}, contacts...), s.now())

	return sdk.Collect(rows, err, func(row sdk.Scanner, one *PortalContact) error {
		var areas, others string
		var until time.Time
		if err := row.Scan(&one.Contact, &one.Email, &areas, &one.Invitation, &one.Membership, &one.User, &one.Status, &until, &one.Seen, &others, &one.HasSecondFactor); err != nil {
			return err
		}
		one.Areas, one.otherIDs, one.Others = append([]string{}, strings.Fields(areas)...), strings.Fields(others), []string{}
		if one.Status == PortalInvited || one.Status == PortalExpired {
			one.Until = &until
		}

		return nil
	})
}

// OtherClientIDs are those of [PortalContact.Others].
func (c *PortalContact) OtherClientIDs() []string { return c.otherIDs }

// ReplaceContactInvitation gives an invitation its full time again. The link sent before stops working. tx is of the system.
func (s *SessionStore) ReplaceContactInvitation(ctx context.Context, tx *sql.Tx, tenantID, id string) error {
	return touch(tx.ExecContext(ctx, `
		UPDATE core.invitations SET token_hash = NULL, sent_at = NULL, expires_at = $3
		WHERE tenant_id = $1 AND id = $2 AND accepted_at IS NULL AND revoked_at IS NULL`, tenantID, id, s.now().Add(InvitationTTL)))
}

// CancelContactInvitation stops an invitation, or, with undo, lets the same link work again. tx is of the system.
func (s *SessionStore) CancelContactInvitation(ctx context.Context, tx *sql.Tx, tenantID, id string, undo bool) error {
	return touch(tx.ExecContext(ctx, `
		UPDATE core.invitations SET revoked_at = CASE WHEN $3 THEN NULL ELSE $4::timestamptz END
		WHERE tenant_id = $1 AND id = $2 AND accepted_at IS NULL AND (revoked_at IS NOT NULL) = $3`, tenantID, id, undo, s.now()))
}

// SuspendContact closes the portal of one client to a person, in every place where they are signed in, or, with back, lets
// them enter again. Their access to other clients stays. tx is of the system.
func (s *SessionStore) SuspendContact(ctx context.Context, tx *sql.Tx, p *Principal, c *PortalContact, back bool) error {
	from, to := MembershipActive, MembershipSuspended
	if back {
		from, to = to, from
	}
	if err := touch(tx.ExecContext(ctx, `
		UPDATE core.memberships SET status = $3, updated_at = NOW(), updated_by = $4 WHERE tenant_id = $1 AND id = $2 AND status = $5`,
		p.TenantID, c.Membership, to, p.UserID, from)); err != nil || back {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE core.user_sessions SET revoked_at = $3 WHERE tenant_id = $1 AND membership_id = $2 AND revoked_at IS NULL`, p.TenantID, c.Membership, s.now())

	return err
}

// touch returns ErrNotFound when a change found nothing to change.
func touch(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil || changed == 0 {
		return errors.Join(err, onlyIf(changed == 0, ErrNotFound))
	}

	return nil
}
