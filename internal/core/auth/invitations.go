package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// InvitationTTL is how long an invitation works after it is created or sent again.
const InvitationTTL = 7 * 24 * time.Hour

const maxListedInvitations = 200

// Role is an access level that a team member can have.
type Role struct {
	ID         string
	NameKey    string // Translation key of a role that comes with the system.
	CustomName string
}

// Invitation is an open invitation, as the team sees it.
type Invitation struct {
	ID        string
	Email     string
	Role      Role
	SentAt    *time.Time // nil until the e-mail leaves
	ExpiresAt time.Time
}

// assignableRole limits people to roles that give nothing they do not have themselves.
const assignableRole = `r.actor_scope = 'agency' AND r.deleted_at IS NULL AND NOT EXISTS (
	SELECT 1 FROM core.role_permissions rp
	WHERE rp.tenant_id = r.tenant_id AND rp.role_id = r.id AND rp.permission_key <> ALL (COALESCE($2::text[], '{}')))`

// AssignableRoles lists the roles that p may give to someone. The caller checks CanManageTeam, here
// and in the other methods that take a Principal.
func (s *SessionStore) AssignableRoles(ctx context.Context, p *Principal) ([]Role, error) {
	var roles []Role
	err := s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT r.id::text, COALESCE(r.name_key, ''), COALESCE(r.custom_name, '')
			FROM core.roles r WHERE r.tenant_id = $1 AND `+assignableRole+`
			ORDER BY r.is_system DESC, r.created_at, r.id`, p.TenantID, permissionKeys(p))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r Role
			if err := rows.Scan(&r.ID, &r.NameKey, &r.CustomName); err != nil {
				return err
			}
			roles = append(roles, r)
		}

		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("auth: list assignable roles: %w", err)
	}

	return roles, nil
}

// OpenInvitations lists the invitations that nobody accepted or revoked, expired ones included, the
// newest first.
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
// needs to write the e-mail. It returns ErrNotFound for a role that p may not give, ErrAlreadyMember,
// or ErrAlreadyInvited.
func (s *SessionStore) Invite(ctx context.Context, p *Principal, email, roleID string) (string, error) {
	id, err := NewUUIDv7()
	if err != nil {
		return "", err
	}
	email = normalizeEmail(email)

	err = s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		var member bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM core.users u JOIN core.memberships m ON m.user_id = u.id
				WHERE LOWER(u.email) = $1 AND m.tenant_id = $2 AND m.actor_type = 'agency_member'
				  AND m.status <> 'deactivated' AND m.deleted_at IS NULL)`, email, p.TenantID).Scan(&member); err != nil {
			return err
		}
		if member {
			return ErrAlreadyMember
		}

		var scope string
		err := tx.QueryRowContext(ctx, `
			SELECT r.default_data_scope FROM core.roles r
			WHERE r.tenant_id = $1 AND `+assignableRole+` AND r.id::text = $3`,
			p.TenantID, permissionKeys(p), roleID).Scan(&scope)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}

		result, err := tx.ExecContext(ctx, `
			INSERT INTO core.invitations (id, tenant_id, email, actor_type, actor_scope, role_id, data_scope, expires_at, created_by)
			VALUES ($1, $2, $3, 'agency_member', 'agency', $4, $5, $6, $7)
			ON CONFLICT DO NOTHING`, id, p.TenantID, email, roleID, scope, s.now().Add(InvitationTTL), p.UserID)
		if err != nil {
			return err
		}
		if inserted, err := result.RowsAffected(); err != nil || inserted == 0 {
			return errors.Join(err, ErrAlreadyInvited)
		}

		return audit(ctx, tx, p.TenantID, p.UserID, "core.auth.invitation_created", "invitation", id, "")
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

		return audit(ctx, tx, p.TenantID, p.UserID, action, "invitation", id, "")
	})
}

// IssuedInvitation is what the e-mail with the link needs.
type IssuedInvitation struct {
	Token     string
	Email     string
	InvitedBy string
	Locale    string
	Agency    string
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
			FROM core.tenants t
			WHERE i.tenant_id = $1 AND i.id::text = $2 AND i.expires_at > $4 AND t.id = i.tenant_id
			  AND i.accepted_at IS NULL AND i.revoked_at IS NULL
			RETURNING i.email, t.display_name, t.default_locale,
				COALESCE((SELECT u.full_name FROM core.users u WHERE u.id = i.created_by), '')`,
			tenantID, id, hash, s.now()).Scan(&issued.Email, &issued.Agency, &issued.Locale, &issued.InvitedBy)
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

	id, roleID, dataScope, invitedBy, userID string
}

// ReadInvitation returns the invitation of a link, or ErrLinkInvalid when it no longer works.
func (s *SessionStore) ReadInvitation(ctx context.Context, tenantID, token string) (received *ReceivedInvitation, err error) {
	err = s.withInvitation(ctx, tenantID, token, &sql.TxOptions{ReadOnly: true}, "", func(_ context.Context, _ *sql.Tx, i *ReceivedInvitation) error {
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
}

// AcceptInvitation uses up the link: it adds the person to the team with a password for this agency.
// It returns ErrLinkInvalid for a link that no longer works.
func (s *SessionStore) AcceptInvitation(ctx context.Context, params AcceptInvitationParams) error {
	// Before the expensive hash, which nobody without a link may ask for.
	if _, err := s.ReadInvitation(ctx, params.TenantID, params.Token); err != nil {
		return err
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

	return s.withInvitation(ctx, params.TenantID, params.Token, nil, " FOR UPDATE OF i", func(ctx context.Context, tx *sql.Tx, i *ReceivedInvitation) error {
		userID := i.userID
		if !i.Known {
			userID = newUserID
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.users (id, email, full_name, preferred_locale, preferred_timezone) VALUES ($1, $2, $3, $4, $5)`,
				userID, i.Email, params.Name, params.Locale, params.Timezone); err != nil {
				return err
			}
		}

		// Someone who left the team comes back. A suspended person does not.
		result, err := tx.ExecContext(ctx, `
			INSERT INTO core.memberships AS m (id, tenant_id, user_id, actor_type, actor_scope, role_id, data_scope, created_by)
			VALUES ($1, $2, $3, 'agency_member', 'agency', $4, $5, NULLIF($6, '')::uuid)
			ON CONFLICT (tenant_id, user_id, actor_type, party_id)
			DO UPDATE SET role_id = EXCLUDED.role_id, data_scope = EXCLUDED.data_scope, status = 'active', deleted_at = NULL, updated_at = NOW()
			WHERE m.status = 'deactivated' OR m.deleted_at IS NOT NULL`,
			membershipID, params.TenantID, userID, i.roleID, i.dataScope, i.invitedBy)
		if err != nil {
			return err
		}
		if joined, err := result.RowsAffected(); err != nil || joined == 0 {
			return errors.Join(err, ErrLinkInvalid)
		}

		if err := s.replacePassword(ctx, tx, params.TenantID, userID, hash); err != nil {
			return err
		}
		if err := confirmEmail(ctx, tx, userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.invitations SET accepted_at = $1 WHERE tenant_id = $2 AND id = $3`,
			s.now(), params.TenantID, i.id); err != nil {
			return err
		}

		return audit(ctx, tx, params.TenantID, userID, "core.auth.invitation_accepted", "invitation", i.id, params.IPAddress)
	})
}

// withInvitation runs fn in a transaction that also sees the global identity with the invited e-mail.
func (s *SessionStore) withInvitation(ctx context.Context, tenantID, token string, opts *sql.TxOptions, lock string, fn func(context.Context, *sql.Tx, *ReceivedInvitation) error) error {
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
			SELECT i.id::text, i.role_id::text, i.data_scope, COALESCE(i.created_by::text, '')
			FROM core.invitations i
			JOIN core.roles r ON r.tenant_id = i.tenant_id AND r.id = i.role_id AND r.deleted_at IS NULL
			WHERE i.tenant_id = $1 AND i.token_hash = $2 AND i.expires_at > $3 AND i.actor_type = 'agency_member'
			  AND i.accepted_at IS NULL AND i.revoked_at IS NULL`+lock,
			tenantID, HashToken(token), s.now()).Scan(&i.id, &i.roleID, &i.dataScope, &i.invitedBy)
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

		return fn(ctx, tx, &i)
	})
}

// asMember runs fn with the isolation of a team member.
func (s *SessionStore) asMember(ctx context.Context, p *Principal, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, nil, fn)
}

func permissionKeys(p *Principal) []string { return slices.Sorted(maps.Keys(p.Permissions)) }
