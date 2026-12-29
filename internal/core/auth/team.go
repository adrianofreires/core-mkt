package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// MembershipStatus is what a person can do in an agency now.
type MembershipStatus string

const (
	MembershipActive    MembershipStatus = "active"
	MembershipSuspended MembershipStatus = "suspended"
	// MembershipDeactivated is someone who left. Only an invitation brings them back.
	MembershipDeactivated MembershipStatus = "deactivated"
)

const (
	manageTeam   = "core.memberships.manage"
	manageRoles  = "core.roles.manage"
	manageAgency = "core.tenants.manage"
)

// MemberKey names the people of the team as records, which have custom fields.
const MemberKey = "core.member"

// withinReach limits p, whose role is $2, to the roles that hold nothing p lacks. Only owners reach
// the owner's role, even when another role holds the same permissions.
const withinReach = `(NOT r.is_system OR r.id::text = $2) AND NOT EXISTS (
	SELECT 1 FROM core.role_permissions rp
	WHERE rp.tenant_id = r.tenant_id AND rp.role_id = r.id AND NOT EXISTS (
		SELECT 1 FROM core.role_permissions mine
		WHERE mine.tenant_id = rp.tenant_id AND mine.role_id::text = $2 AND mine.permission_key = rp.permission_key))`

// Member is a person of the team, as whoever manages it sees them.
type Member struct {
	ID              string // The membership, which exists only in this agency.
	UserID          string
	Name            string
	Email           string
	Role            Role
	DataScope       DataScope // The person's own, which may differ from the default of the role.
	Status          MembershipStatus
	HasSecondFactor bool
	Self            bool
	// Manageable reports that p may change this person: nobody changes their own access, or that of
	// someone whose role holds more than theirs.
	Manageable bool
	// JoinedAt is when they accepted their first invitation, and SeenAt when they last did something, or nil.
	JoinedAt time.Time
	SeenAt   *time.Time
}

const selectMembers = `
	SELECT m.id::text, u.id::text, u.full_name, u.email,
		r.id::text, COALESCE(r.name_key, ''), COALESCE(r.custom_name, ''), r.default_data_scope, r.is_system,
		m.data_scope, m.status,
		EXISTS (SELECT 1 FROM core.user_second_factors f WHERE f.tenant_id = m.tenant_id AND f.user_id = m.user_id),
		m.id::text = $3,
		m.id::text <> $3 AND ` + withinReach + `,
		m.created_at,
		(SELECT MAX(s.last_active_at) FROM core.user_sessions s WHERE s.tenant_id = m.tenant_id AND s.membership_id = m.id AND NOT s.is_preview)
	FROM core.memberships m
	JOIN core.users u ON u.id = m.user_id
	JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id
	WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member' AND m.status IN ('active', 'suspended') AND m.deleted_at IS NULL`

func (m *Member) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&m.ID, &m.UserID, &m.Name, &m.Email,
		&m.Role.ID, &m.Role.NameKey, &m.Role.CustomName, &m.Role.DataScope, &m.Role.System,
		&m.DataScope, &m.Status, &m.HasSecondFactor, &m.Self, &m.Manageable, &m.JoinedAt, &m.SeenAt)
}

// MembersIn returns these people of the team, suspended ones included, by name. tx is of the system, because second
// factors and sessions are visible only to it. The caller checks CanManageTeam.
func MembersIn(ctx context.Context, tx *sql.Tx, p *Principal, ids ...string) ([]Member, error) {
	rows, err := tx.QueryContext(ctx, selectMembers+` AND m.id = ANY($4::uuid[]) ORDER BY LOWER(u.full_name), m.id`, p.TenantID, p.RoleID, p.MembershipID, ids)

	return sdk.Collect(rows, err, func(row sdk.Scanner, m *Member) error { return m.scan(row) })
}

// TeamMember returns one person of the team, or ErrNotFound. The caller checks CanManageTeam.
func (s *SessionStore) TeamMember(ctx context.Context, p *Principal, membershipID string) (*Member, error) {
	var m Member
	err := rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		return m.find(ctx, tx, p, p.RoleID, membershipID)
	})
	if err != nil {
		return nil, err
	}

	return &m, nil
}

func (m *Member) find(ctx context.Context, tx *sql.Tx, p *Principal, roleID, membershipID string) error {
	err := m.scan(tx.QueryRowContext(ctx, selectMembers+` AND m.id::text = $4`, p.TenantID, roleID, p.MembershipID, membershipID))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}

	return err
}

// ChangeMember runs fn, which changes someone's access, in a transaction of the system. It returns
// ErrNotFound for someone who is not on the team, and ErrForbidden for someone p may not change.
func (s *SessionStore) ChangeMember(ctx context.Context, p *Principal, membershipID string, fn func(context.Context, *sql.Tx, *Member) error) error {
	return s.changeMember(ctx, p, membershipID, func(ctx context.Context, tx *sql.Tx, _ string, m *Member) error {
		return fn(ctx, tx, m)
	})
}

// changeMember also gives fn the role that p has now.
func (s *SessionStore) changeMember(ctx context.Context, p *Principal, membershipID string, fn func(ctx context.Context, tx *sql.Tx, mine string, m *Member) error) error {
	return rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		mine, m, err := reachMember(ctx, tx, p, membershipID)
		if err != nil {
			return err
		}

		return fn(ctx, tx, mine, m)
	})
}

// ReachMember checks, in a transaction of the system, that p may change this person now, and keeps the team as it is
// until the end. It returns the errors of [SessionStore.ChangeMember].
func ReachMember(ctx context.Context, tx *sql.Tx, p *Principal, membershipID string) (*Member, error) {
	_, m, err := reachMember(ctx, tx, p, membershipID)

	return m, err
}

func reachMember(ctx context.Context, tx *sql.Tx, p *Principal, membershipID string) (mine string, m *Member, err error) {
	if mine, err = lockTeam(ctx, tx, p, manageTeam); err != nil {
		return "", nil, err
	}
	m = &Member{}
	if err := m.find(ctx, tx, p, mine, membershipID); err != nil {
		return "", nil, err
	}
	if !m.Manageable {
		return "", nil, ErrForbidden
	}

	return mine, m, nil
}

// UpdateMember gives someone another role or data scope, which works at once in their open sessions.
// Owners always see everything. Besides the errors of ChangeMember, it returns ErrRoleUnavailable for
// a role that p may not give.
func (s *SessionStore) UpdateMember(ctx context.Context, p *Principal, membershipID, roleID string, scope DataScope, ip string) error {
	return s.changeMember(ctx, p, membershipID, func(ctx context.Context, tx *sql.Tx, mine string, m *Member) error {
		return giveRole(ctx, tx, p, mine, m, roleID, scope, ip)
	})
}

// giveRole gives a role to someone within the reach of p, whose own role is mine. tx is of the system.
func giveRole(ctx context.Context, tx *sql.Tx, p *Principal, mine string, m *Member, roleID string, scope DataScope, ip string) error {
	role, err := findAssignableRole(ctx, tx, p.TenantID, mine, roleID)
	if err != nil {
		return err
	}
	if role.System {
		scope = DataScopeAll
	}
	if role.ID == m.Role.ID && scope == m.DataScope {
		return nil
	}
	if role.ID != m.Role.ID && !m.HasSecondFactor {
		if err := vaultWaits(ctx, tx, p.TenantID, role.ID, nil, ""); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.memberships SET role_id = $3, data_scope = $4, updated_at = NOW(), updated_by = $5
		WHERE tenant_id = $1 AND id = $2`, p.TenantID, m.ID, role.ID, scope, p.UserID); err != nil {
		return err
	}

	return AuditChange(ctx, tx, p, "core.team.member_changed", "membership", m.ID, ip, map[string]any{
		"role_id": Change{m.Role.ID, role.ID}, "data_scope": Change{m.DataScope, scope},
	})
}

// SetMemberStatus suspends someone, lets them back in, or removes them from the team. Suspending and
// removing end their sessions. Removing also takes away their client accounts, and what the agency kept about them, which
// nobody could see any more.
func (s *SessionStore) SetMemberStatus(ctx context.Context, p *Principal, membershipID string, status MembershipStatus, ip string) error {
	action, known := map[MembershipStatus]string{
		MembershipActive:      "core.team.member_reactivated",
		MembershipSuspended:   "core.team.member_suspended",
		MembershipDeactivated: "core.team.member_removed",
	}[status]
	if !known {
		return fmt.Errorf("auth: unknown membership status %q", status)
	}

	return s.ChangeMember(ctx, p, membershipID, func(ctx context.Context, tx *sql.Tx, m *Member) error {
		if m.Status == status {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.memberships SET status = $3, updated_at = NOW(), updated_by = $4
			WHERE tenant_id = $1 AND id = $2`, p.TenantID, m.ID, status, p.UserID); err != nil {
			return err
		}
		if status != MembershipActive {
			// Checking the status keeps them out already. This keeps the sessions from coming back.
			if _, err := tx.ExecContext(ctx, `
				UPDATE core.user_sessions SET revoked_at = $1
				WHERE tenant_id = $2 AND (user_id = $3 OR impersonator_user_id = $3) AND revoked_at IS NULL`,
				s.now(), p.TenantID, m.UserID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM core.password_resets WHERE tenant_id = $1 AND user_id = $2`, p.TenantID, m.UserID); err != nil {
				return err
			}
		}
		if status == MembershipDeactivated {
			for _, statement := range []string{
				`DELETE FROM core.party_assignments WHERE tenant_id = $1 AND membership_id = $2`,
				`DELETE FROM core.member_profiles WHERE tenant_id = $1 AND membership_id = $2`,
				`DELETE FROM core.member_photos WHERE tenant_id = $1 AND membership_id = $2`,
				`DELETE FROM core.member_notes WHERE tenant_id = $1 AND about_id = $2`,
				`DELETE FROM core.custom_values WHERE tenant_id = $1 AND record_key = '` + MemberKey + `' AND record_id = $2`,
				`DELETE FROM core.custom_changes WHERE tenant_id = $1 AND record_key = '` + MemberKey + `' AND record_id = $2`,
			} {
				if _, err := tx.ExecContext(ctx, statement, p.TenantID, m.ID); err != nil {
					return err
				}
			}
		}

		return Audit(ctx, tx, p.TenantID, p.UserID, action, "membership", m.ID, ip)
	})
}

// LockSettings makes changes to the settings of one agency happen one at a time, and returns
// ErrForbidden unless p may still make them.
func LockSettings(ctx context.Context, tx *sql.Tx, p *Principal) error {
	_, err := lockTeam(ctx, tx, p, manageAgency)

	return err
}

// LockPortal is [LockSettings] for what the clients see in the portal.
func LockPortal(ctx context.Context, tx *sql.Tx, p *Principal) error {
	_, err := lockTeam(ctx, tx, p, permissionPortalPolicies)

	return err
}

// lockTeam makes changes to the team and its roles of one agency happen one at a time, and checks
// again, after waiting, that p still holds the permission. Without it, two owners could remove each
// other at the same time and leave the agency without any. It returns the role that p has now, or
// ErrForbidden.
func lockTeam(ctx context.Context, tx *sql.Tx, p *Principal, permission string) (roleID string, err error) {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.team:' || $1::text, 0))`, p.TenantID); err != nil {
		return "", err
	}
	err = tx.QueryRowContext(ctx, `
		SELECT r.id::text
		FROM core.memberships m
		JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id AND r.deleted_at IS NULL
		JOIN core.role_permissions rp ON rp.tenant_id = r.tenant_id AND rp.role_id = r.id AND rp.permission_key = $3
		WHERE m.tenant_id = $1 AND m.id = $2 AND m.actor_type = 'agency_member' AND m.data_scope = 'all'
		  AND m.status = 'active' AND m.deleted_at IS NULL`, p.TenantID, p.MembershipID, permission).Scan(&roleID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrForbidden
	}

	return roleID, err
}

// vaultPermissions open the passwords of the clients.
var vaultPermissions = []string{"core.accesses.read", "core.accesses.write"}

// vaultWaits returns ErrSecondFactorFirst when a role reads the vault, or would with the permissions in wanted, and
// someone would get there without a second factor: the person who receives the role, or whoever has the role in
// holders. A second factor that starts after the permission could be of whoever knows only the password.
func vaultWaits(ctx context.Context, tx *sql.Tx, tenantID, roleID string, wanted []string, holders string) error {
	var waits bool
	err := tx.QueryRowContext(ctx, `
		SELECT (EXISTS (SELECT 1 FROM core.role_permissions rp WHERE rp.tenant_id = $1 AND rp.role_id::text = $2 AND rp.permission_key = ANY ($3))
		        OR COALESCE($4::text[], '{}') && $3)
		   AND ($5 = '' OR EXISTS (SELECT 1 FROM core.memberships m
		        WHERE m.tenant_id = $1 AND m.role_id::text = $5 AND m.status <> 'deactivated' AND m.deleted_at IS NULL
		          AND NOT EXISTS (SELECT 1 FROM core.user_second_factors f WHERE f.tenant_id = m.tenant_id AND f.user_id = m.user_id)))`,
		tenantID, roleID, vaultPermissions, wanted, holders).Scan(&waits)
	if err != nil {
		return err
	}
	if waits {
		return ErrSecondFactorFirst
	}

	return nil
}
