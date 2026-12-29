package auth

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// InvitationTTL is how long an invitation works after it is created or sent again.
const InvitationTTL = 7 * 24 * time.Hour

const maxListedInvitations = 200

// Invitation is an open invitation, as the team sees it.
type Invitation struct {
	ID        string
	Email     string
	Role      Role
	SentAt    *time.Time // nil until the e-mail leaves
	ExpiresAt time.Time
}

// OpenInvitations lists the invitations that nobody accepted or revoked, expired ones included, the
// newest first. The caller checks CanManageTeam, here and in the other methods that take a Principal.
func (s *SessionStore) OpenInvitations(ctx context.Context, p *Principal) ([]Invitation, error) {
	var invitations []Invitation
	err := s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT i.id::text, i.email, r.id::text, COALESCE(r.name_key, ''), COALESCE(r.custom_name, ''), i.sent_at, i.expires_at
			FROM core.invitations i
			JOIN core.roles r ON r.tenant_id = i.tenant_id AND r.id = i.role_id
			WHERE i.tenant_id = $1 AND i.actor_type = 'agency_member' AND i.accepted_at IS NULL AND i.revoked_at IS NULL
			ORDER BY i.created_at DESC, i.id DESC LIMIT $2`, p.TenantID, maxListedInvitations)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var i Invitation
			if err := rows.Scan(&i.ID, &i.Email, &i.Role.ID, &i.Role.NameKey, &i.Role.CustomName, &i.SentAt, &i.ExpiresAt); err != nil {
				return err
			}
			invitations = append(invitations, i)
		}

		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("auth: list invitations: %w", err)
	}

	return invitations, nil
}

// Invite opens an invitation to the team and returns its ID, which [SessionStore.IssueInvitation]
// needs to write the e-mail. It returns ErrRoleUnavailable for a role that p may not give,
// ErrAlreadyMember, ErrIsContact, or ErrAlreadyInvited.
func (s *SessionStore) Invite(ctx context.Context, p *Principal, email, roleID string) (string, error) {
	id, err := NewUUIDv7()
	if err != nil {
		return "", err
	}
	email = normalizeEmail(email)

	err = s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		mine, err := lockTeam(ctx, tx, p, manageTeam)
		if err != nil {
			return err
		}
		if member, err := enters(ctx, tx, p.TenantID, email, sdk.ActorAgencyMember); err != nil || member {
			return errors.Join(err, onlyIf(member, ErrAlreadyMember))
		}
		if contact, err := enters(ctx, tx, p.TenantID, email, sdk.ActorClientUser); err != nil || contact {
			return errors.Join(err, onlyIf(contact, ErrIsContact))
		}

		role, err := findAssignableRole(ctx, tx, p.TenantID, mine, roleID)
		if err != nil {
			return err
		}

		result, err := tx.ExecContext(ctx, `
			INSERT INTO core.invitations (id, tenant_id, email, actor_type, actor_scope, role_id, data_scope, expires_at, created_by)
			VALUES ($1, $2, $3, 'agency_member', 'agency', $4, $5, $6, $7)
			ON CONFLICT DO NOTHING`, id, p.TenantID, email, role.ID, role.DataScope, s.now().Add(InvitationTTL), p.UserID)
		if err != nil {
			return err
		}
		if inserted, err := result.RowsAffected(); err != nil || inserted == 0 {
			return errors.Join(err, ErrAlreadyInvited)
		}

		return Audit(ctx, tx, p.TenantID, p.UserID, "core.auth.invitation_created", "invitation", id, "")
	})
	if err != nil {
		return "", err
	}

	return id, nil
}

// RenewInvitation gives an open invitation its full time again and cancels the link sent before. It
// returns ErrNotFound when the invitation is not open.
func (s *SessionStore) RenewInvitation(ctx context.Context, p *Principal, id string) error {
	return s.changeInvitation(ctx, p, id, "core.auth.invitation_renewed", `token_hash = NULL, sent_at = NULL, expires_at = $3`, s.now().Add(InvitationTTL))
}

// RevokeInvitation cancels an open invitation at once. It returns ErrNotFound when it is not open.
func (s *SessionStore) RevokeInvitation(ctx context.Context, p *Principal, id string) error {
	return s.changeInvitation(ctx, p, id, "core.auth.invitation_revoked", `token_hash = NULL, revoked_at = $3`, s.now())
}

func (s *SessionStore) changeInvitation(ctx context.Context, p *Principal, id, action, change string, at time.Time) error {
	return s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			UPDATE core.invitations SET `+change+`
			WHERE tenant_id = $1 AND id::text = $2 AND accepted_at IS NULL AND revoked_at IS NULL`, p.TenantID, id, at)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrNotFound
		}

		return Audit(ctx, tx, p.TenantID, p.UserID, action, "invitation", id, "")
	})
}

// IssuedInvitation is what the e-mail with the link needs.
type IssuedInvitation struct {
	Token     string
	Email     string
	InvitedBy string
	Locale    string
	Agency    string
	// Contact, Client, and Note are of an invitation to the portal: the names, and what the agency wrote for this person.
	Contact, Client, Note string
	Portal                bool
}

// IssueInvitation creates the link of an open invitation and replaces an earlier one. It returns
// ErrNotFound when the invitation was accepted, revoked, or expired in the meantime.
func (s *SessionStore) IssueInvitation(ctx context.Context, tenantID, id string) (*IssuedInvitation, error) {
	token, hash, err := GenerateOpaqueToken(32)
	if err != nil {
		return nil, err
	}
	issued := IssuedInvitation{Token: token}

	err = rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			UPDATE core.invitations i SET token_hash = $3
			FROM core.tenants t LEFT JOIN core.portal_accesses a ON a.tenant_id = t.id AND a.invitation_id::text = $2
				LEFT JOIN core.parties k ON k.tenant_id = a.tenant_id AND k.id = a.contact_id
				LEFT JOIN core.parties c ON c.tenant_id = a.tenant_id AND c.id = a.party_id
			WHERE i.tenant_id = $1 AND i.id::text = $2 AND i.expires_at > $4 AND t.id = i.tenant_id
			  AND i.accepted_at IS NULL AND i.revoked_at IS NULL
			  AND (i.actor_type = 'agency_member' OR a.contact_id IS NOT NULL)
			RETURNING i.email, t.display_name, COALESCE(k.locale, c.locale, t.default_locale), COALESCE(k.display_name, ''), COALESCE(c.display_name, ''),
				COALESCE(a.note, ''), i.actor_type = 'client_user',
				COALESCE((SELECT u.full_name FROM core.users u WHERE u.id = i.created_by), '')`,
			tenantID, id, hash, s.now()).
			Scan(&issued.Email, &issued.Agency, &issued.Locale, &issued.Contact, &issued.Client, &issued.Note, &issued.Portal, &issued.InvitedBy)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}

		return err
	})
	if err != nil {
		return nil, err
	}

	return &issued, nil
}

// MarkInvitationSent records that the e-mail with the token left.
func (s *SessionStore) MarkInvitationSent(ctx context.Context, tenantID, token string) error {
	return rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.invitations SET sent_at = $3 WHERE tenant_id = $1 AND token_hash = $2`, tenantID, HashToken(token), s.now())

		return err
	})
}

// ReceivedInvitation is what the invited person sees.
type ReceivedInvitation struct {
	Email string
	// Known reports that the person already uses this installation at another agency. Their name stays.
	Known bool
	// HasPassword reports that a contact already enters the portal of this agency, for another client. They go on with the
	// same password.
	HasPassword bool
	// Client is the name of the client, for a contact.
	Client string

	id, roleID, dataScope, invitedBy, userID, partyID, contact string
}

// ReadInvitation returns the invitation of a link to the team, or to the portal, or ErrLinkInvalid when it no longer works.
func (s *SessionStore) ReadInvitation(ctx context.Context, tenantID, token string, as sdk.ActorType) (received *ReceivedInvitation, err error) {
	err = s.withInvitation(ctx, tenantID, token, as, &sql.TxOptions{ReadOnly: true}, "", func(_ context.Context, _ *sql.Tx, i *ReceivedInvitation) error {
		received = i

		return nil
	})

	return received, err
}

// AcceptInvitationParams is what the invited person chose.
type AcceptInvitationParams struct {
	TenantID  string
	Token     string
	Name      string // Used only for someone who is new to the installation.
	Password  string
	Locale    string
	Timezone  string
	IPAddress string
	// As is who enters: the team, when it is empty, or a contact of a client.
	As sdk.ActorType
}

// AcceptInvitation uses up the link: it adds the person to the team with a password for this agency.
// It returns ErrLinkInvalid for a link that no longer works.
func (s *SessionStore) AcceptInvitation(ctx context.Context, params AcceptInvitationParams) error {
	// Before the expensive hash, which nobody without a link may ask for.
	as := cmp.Or(params.As, sdk.ActorAgencyMember)
	if received, err := s.ReadInvitation(ctx, params.TenantID, params.Token, as); err != nil {
		return err
	} else if received.HasPassword {
		return s.withInvitation(ctx, params.TenantID, params.Token, as, nil, " FOR UPDATE OF i", func(ctx context.Context, tx *sql.Tx, i *ReceivedInvitation) error {
			if !i.HasPassword {
				return ErrLinkInvalid
			}
			if err := s.joinPortal(ctx, tx, params.TenantID, i.userID, i); err != nil {
				return err
			}

			return s.accepted(ctx, tx, params, as, i.userID, i)
		})
	}
	hash, err := NewPasswordHasher(0).Hash(params.Password)
	if err != nil {
		return err
	}
	newUserID, err := NewUUIDv7()
	if err != nil {
		return err
	}
	membershipID, err := NewUUIDv7()
	if err != nil {
		return err
	}

	return s.withInvitation(ctx, params.TenantID, params.Token, as, nil, " FOR UPDATE OF i", func(ctx context.Context, tx *sql.Tx, i *ReceivedInvitation) error {
		userID := i.userID
		if !i.Known {
			userID = newUserID
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.users (id, email, full_name, preferred_locale, preferred_timezone) VALUES ($1, $2, $3, $4, $5)`,
				userID, i.Email, cmp.Or(params.Name, i.contact), params.Locale, params.Timezone); err != nil {
				return err
			}
		}

		if as == sdk.ActorClientUser {
			if err := s.joinPortal(ctx, tx, params.TenantID, userID, i); err != nil {
				return err
			}
		} else if err := joinTeam(ctx, tx, params.TenantID, membershipID, userID, i); err != nil {
			return err
		}
		if err := s.replacePassword(ctx, tx, params.TenantID, userID, hash); err != nil {
			return err
		}

		return s.accepted(ctx, tx, params, as, userID, i)
	})
}

// accepted uses up the link.
func (s *SessionStore) accepted(ctx context.Context, tx *sql.Tx, params AcceptInvitationParams, as sdk.ActorType, userID string, i *ReceivedInvitation) error {
	if err := confirmEmail(ctx, tx, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE core.invitations SET accepted_at = $1 WHERE tenant_id = $2 AND id = $3`,
		s.now(), params.TenantID, i.id); err != nil {
		return err
	}

	return auditAs(ctx, tx, as, params.TenantID, userID, "core.auth.invitation_accepted", "invitation", i.id, params.IPAddress)
}

// joinTeam adds a person to the team. Someone who left it comes back. A suspended person does not.
func joinTeam(ctx context.Context, tx *sql.Tx, tenantID, membershipID, userID string, i *ReceivedInvitation) error {
	result, err := tx.ExecContext(ctx, `
			INSERT INTO core.memberships AS m (id, tenant_id, user_id, actor_type, actor_scope, role_id, data_scope, created_by)
			VALUES ($1, $2, $3, 'agency_member', 'agency', $4, $5, NULLIF($6, '')::uuid)
			ON CONFLICT (tenant_id, user_id, actor_type, party_id)
			DO UPDATE SET role_id = EXCLUDED.role_id, data_scope = EXCLUDED.data_scope, status = 'active', deleted_at = NULL, updated_at = NOW()
			WHERE m.status = 'deactivated' OR m.deleted_at IS NOT NULL`,
		membershipID, tenantID, userID, i.roleID, i.dataScope, i.invitedBy)
	if err != nil {
		return err
	}
	if joined, err := result.RowsAffected(); err != nil || joined == 0 {
		return errors.Join(err, ErrLinkInvalid)
	}

	return nil
}

// withInvitation runs fn in a transaction that also sees the global identity with the invited e-mail.
func (s *SessionStore) withInvitation(ctx context.Context, tenantID, token string, as sdk.ActorType, opts *sql.TxOptions, lock string, fn func(context.Context, *sql.Tx, *ReceivedInvitation) error) error {
	var email string
	err := rls.WithSystemTx(ctx, s.db, tenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT email FROM core.invitations WHERE tenant_id = $1 AND token_hash = $2`,
			tenantID, HashToken(token)).Scan(&email)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLinkInvalid
	}
	if err != nil {
		return fmt.Errorf("auth: find the invitation: %w", err)
	}

	return rls.WithIdentityLookupTx(ctx, s.db, tenantID, email, opts, func(ctx context.Context, tx *sql.Tx) error {
		i := ReceivedInvitation{Email: email}
		err := tx.QueryRowContext(ctx, `
			SELECT i.id::text, i.role_id::text, i.data_scope, COALESCE(i.created_by::text, ''), COALESCE(i.party_id::text, ''),
				COALESCE(c.display_name, ''), COALESCE(k.display_name, '')
			FROM core.invitations i
			JOIN core.roles r ON r.tenant_id = i.tenant_id AND r.id = i.role_id AND r.deleted_at IS NULL
			LEFT JOIN core.portal_accesses a ON a.tenant_id = i.tenant_id AND a.invitation_id = i.id
			LEFT JOIN core.parties k ON k.tenant_id = a.tenant_id AND k.id = a.contact_id AND k.deleted_at IS NULL
			LEFT JOIN core.parties c ON c.tenant_id = a.tenant_id AND c.id = a.party_id AND c.deleted_at IS NULL AND c.status = 'active' AND c.visibility = 'client_visible'
			WHERE i.tenant_id = $1 AND i.token_hash = $2 AND i.expires_at > $3 AND i.actor_type = $4
			  AND (i.actor_type = 'agency_member' OR k.id IS NOT NULL AND c.id IS NOT NULL)
			  AND i.accepted_at IS NULL AND i.revoked_at IS NULL`+lock,
			tenantID, HashToken(token), s.now(), as).Scan(&i.id, &i.roleID, &i.dataScope, &i.invitedBy, &i.partyID, &i.Client, &i.contact)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrLinkInvalid
		}
		if err != nil {
			return err
		}

		var status string
		err = tx.QueryRowContext(ctx, `
			SELECT id::text, CASE WHEN deleted_at IS NULL THEN status ELSE 'deleted' END
			FROM core.users WHERE LOWER(email) = $1`, email).Scan(&i.userID, &status)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		i.Known = err == nil
		if i.Known && status != "active" {
			return ErrLinkInvalid
		}
		// Nobody is on the team and a contact at once, whichever link they open first.
		other := sdk.ActorClientUser
		if as == sdk.ActorClientUser {
			other = sdk.ActorAgencyMember
		}
		if lock != "" {
			if err := lockPerson(ctx, tx, tenantID, email); err != nil {
				return err
			}
		}
		if both, err := enters(ctx, tx, tenantID, email, other); err != nil || both {
			return errors.Join(err, onlyIf(both, ErrLinkInvalid))
		}
		if as == sdk.ActorClientUser && i.Known {
			if err := tx.QueryRowContext(ctx, `
				SELECT EXISTS (SELECT 1 FROM core.user_credentials c JOIN core.memberships m ON m.tenant_id = c.tenant_id AND m.user_id = c.user_id
					WHERE c.tenant_id = $1 AND c.user_id = $2 AND m.actor_type = 'client_user' AND m.status = 'active' AND m.deleted_at IS NULL)`,
				tenantID, i.userID).Scan(&i.HasPassword); err != nil {
				return err
			}
		}

		return fn(ctx, tx, &i)
	})
}

// asMember runs fn with the isolation of a team member.
func (s *SessionStore) asMember(ctx context.Context, p *Principal, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, nil, fn)
}
