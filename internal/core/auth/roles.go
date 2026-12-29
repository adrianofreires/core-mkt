package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
)

// Role is an access level that a team member can have.
type Role struct {
	ID         string
	NameKey    string // Translation key of a role that comes with the system, until someone renames it.
	CustomName string
	// DataScope is what a person with this role sees unless someone chooses otherwise for them.
	DataScope DataScope
	// System marks the owner's role, which nobody edits.
	System bool
}

// RoleDetails is a role as whoever manages roles sees it.
type RoleDetails struct {
	Role
	Permissions []string
	Members     int
	// Holders are who keeps the role from being deleted: the names of its people, and the e-mails of those
	// who were invited with it.
	Holders []string
	Invited []string
	// Editable reports that p may change it: not the owner's, not p's own, which would change p's own
	// access, and not one that holds more than p does.
	Editable bool
}

// Permission is something that a role can allow.
type Permission struct {
	Key            string
	DescriptionKey string
	Module         string
	// Dangerous permissions make the second factor required.
	Dangerous bool
}

// RoleParams is what someone chose for a role.
type RoleParams struct {
	Name        string // Empty keeps the translated name of a role that comes with the system.
	DataScope   DataScope
	Permissions []string
}

const assignableRole = `r.actor_scope = 'agency' AND r.deleted_at IS NULL AND ` + withinReach

// AssignableRoles lists the roles that p may give to someone. The caller checks CanManageTeam.
func (s *SessionStore) AssignableRoles(ctx context.Context, p *Principal) ([]Role, error) {
	var roles []Role
	err := s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT r.id::text, COALESCE(r.name_key, ''), COALESCE(r.custom_name, ''), r.default_data_scope, r.is_system
			FROM core.roles r WHERE r.tenant_id = $1 AND `+assignableRole+`
			ORDER BY r.is_system DESC, r.created_at, r.slug`, p.TenantID, p.RoleID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r Role
			if err := rows.Scan(&r.ID, &r.NameKey, &r.CustomName, &r.DataScope, &r.System); err != nil {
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

// findAssignableRole returns the role if someone whose own role is mine may give it, or
// ErrRoleUnavailable.
func findAssignableRole(ctx context.Context, tx *sql.Tx, tenantID, mine, roleID string) (*Role, error) {
	var r Role
	err := tx.QueryRowContext(ctx, `
		SELECT r.id::text, r.default_data_scope, r.is_system FROM core.roles r
		WHERE r.tenant_id = $1 AND `+assignableRole+` AND r.id::text = $3`, tenantID, mine, roleID).Scan(&r.ID, &r.DataScope, &r.System)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRoleUnavailable
	}

	return &r, err
}

const selectRoles = `
	SELECT r.id::text, COALESCE(r.name_key, ''), COALESCE(r.custom_name, ''), r.default_data_scope, r.is_system,
		COALESCE((SELECT array_to_string(array_agg(rp.permission_key ORDER BY rp.permission_key), ',')
			FROM core.role_permissions rp WHERE rp.tenant_id = r.tenant_id AND rp.role_id = r.id), ''),
		(SELECT count(*) FROM core.memberships m
			WHERE m.tenant_id = r.tenant_id AND m.role_id = r.id AND m.status <> 'deactivated' AND m.deleted_at IS NULL),
		COALESCE((SELECT json_agg(u.full_name ORDER BY LOWER(u.full_name)) FROM core.memberships m JOIN core.users u ON u.id = m.user_id
			WHERE m.tenant_id = r.tenant_id AND m.role_id = r.id AND m.status <> 'deactivated' AND m.deleted_at IS NULL), '[]'),
		COALESCE((SELECT json_agg(i.email ORDER BY i.email) FROM core.invitations i
			WHERE i.tenant_id = r.tenant_id AND i.role_id = r.id AND i.accepted_at IS NULL AND i.revoked_at IS NULL), '[]'),
		NOT r.is_system AND r.id::text <> $2 AND ` + withinReach + `
	FROM core.roles r
	WHERE r.tenant_id = $1 AND r.actor_scope = 'agency' AND r.deleted_at IS NULL`

func (r *RoleDetails) scan(row interface{ Scan(...any) error }) error {
	var permissions string
	var holders, invited []byte
	if err := row.Scan(&r.ID, &r.NameKey, &r.CustomName, &r.DataScope, &r.System, &permissions, &r.Members, &holders, &invited, &r.Editable); err != nil {
		return err
	}
	if err := errors.Join(json.Unmarshal(holders, &r.Holders), json.Unmarshal(invited, &r.Invited)); err != nil {
		return err
	}
	if permissions != "" {
		r.Permissions = strings.Split(permissions, ",")
	}

	return nil
}

// Roles lists the roles of the team. The caller checks CanManageRoles, here and in the other methods
// about roles.
func (s *SessionStore) Roles(ctx context.Context, p *Principal) ([]RoleDetails, error) {
	var roles []RoleDetails
	err := s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, selectRoles+` ORDER BY r.is_system DESC, r.created_at, r.slug`, p.TenantID, p.RoleID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RoleDetails
			if err := r.scan(rows); err != nil {
				return err
			}
			roles = append(roles, r)
		}

		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("auth: list roles: %w", err)
	}

	return roles, nil
}

// RoleByID returns one role of the team, or ErrNotFound.
func (s *SessionStore) RoleByID(ctx context.Context, p *Principal, id string) (*RoleDetails, error) {
	var r RoleDetails
	err := s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		return r.find(ctx, tx, p, p.RoleID, id)
	})
	if err != nil {
		return nil, err
	}

	return &r, nil
}

func (r *RoleDetails) find(ctx context.Context, tx *sql.Tx, p *Principal, mine, id string) error {
	err := r.scan(tx.QueryRowContext(ctx, selectRoles+` AND r.id::text = $3`, p.TenantID, mine, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}

	return err
}

// moduleOn, about core.permissions pm, leaves out those of modules that the agency $1 has turned off, unless the
// module is a fixed part of the system.
// Roles keep them for when the module comes back.
const moduleOn = `(pm.module_id = 'core' OR pm.always_on OR EXISTS (
	SELECT 1 FROM core.tenant_modules tm
	WHERE tm.tenant_id = $1 AND tm.module_id = pm.module_id AND tm.enabled AND tm.status = 'active'))`

// modulesOn lists the modules that the agency $1 turned on, with a space between them.
const modulesOn = `ARRAY_TO_STRING(ARRAY(
	SELECT tm.module_id FROM core.tenant_modules tm WHERE tm.tenant_id = $1 AND tm.enabled AND tm.status = 'active'), ' ')`

// withoutScreen are the permissions of what nobody can do yet. The screens that come with them take them out
// of here. Roles that already have them keep them.
var withoutScreen = []string{
	"core.audit_logs.read", "core.domains.manage", "core.guest_links.manage", "core.secrets.manage",
}

// Permissions lists everything that a role of the team can allow and that already has an effect.
func (s *SessionStore) Permissions(ctx context.Context, p *Principal) ([]Permission, error) {
	var permissions []Permission
	err := s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT pm.key, pm.description_key, pm.module_id, pm.is_dangerous FROM core.permissions pm
			WHERE pm.actor_scope = 'agency' AND pm.key <> ALL ($2) AND `+moduleOn+` ORDER BY pm.is_dangerous, pm.module_id <> 'core', pm.key`,
			p.TenantID, withoutScreen)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var permission Permission
			if err := rows.Scan(&permission.Key, &permission.DescriptionKey, &permission.Module, &permission.Dangerous); err != nil {
				return err
			}
			permissions = append(permissions, permission)
		}

		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("auth: list permissions: %w", err)
	}

	return permissions, nil
}

// CreateRole adds a role and, unless member is empty, gives it to that person, who keeps their data scope. It returns
// ErrRoleNameTaken, ErrForbidden for a permission that p lacks or a person out of p's reach, or ErrNotFound for someone
// who is not on the team.
func (s *SessionStore) CreateRole(ctx context.Context, p *Principal, params RoleParams, member, ip string) error {
	id, err := NewUUIDv7()
	if err != nil {
		return err
	}

	return s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		mine, err := lockTeam(ctx, tx, p, manageRoles)
		if err != nil {
			return err
		}
		if err := checkRole(ctx, tx, p, mine, id, params); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.roles (id, tenant_id, slug, custom_name, actor_scope, default_data_scope, created_by)
			VALUES ($1, $2, $3, $4, 'agency', $5, $6)`,
			id, p.TenantID, "custom-"+strings.ReplaceAll(id, "-", ""), params.Name, params.DataScope, p.UserID); err != nil {
			return err
		}
		if err := addPermissions(ctx, tx, p, id, params.Permissions); err != nil {
			return err
		}

		if err := AuditChange(ctx, tx, p, "core.roles.created", "role", id, ip, map[string]any{
			"name": params.Name, "data_scope": params.DataScope, "permissions": params.Permissions,
		}); err != nil || member == "" {
			return err
		}

		return rls.AsSystem(ctx, tx, func() error {
			mine, m, err := reachMember(ctx, tx, p, member)
			if err != nil {
				return err
			}

			return giveRole(ctx, tx, p, mine, m, id, m.DataScope, ip)
		})
	})
}

// UpdateRole changes a role, which works at once for everyone who has it. A new data scope applies
// only to people who get the role later. It returns ErrNotFound, ErrRoleNameTaken, or ErrForbidden
// for a role or a permission out of p's reach.
func (s *SessionStore) UpdateRole(ctx context.Context, p *Principal, id string, params RoleParams, ip string) error {
	return s.changeRole(ctx, p, id, func(ctx context.Context, tx *sql.Tx, mine string, role *RoleDetails) error {
		if err := checkRole(ctx, tx, p, mine, id, params); err != nil {
			return err
		}
		// Only what is new: a role that already read the vault changes as before.
		if !slices.ContainsFunc(role.Permissions, func(key string) bool { return slices.Contains(vaultPermissions, key) }) {
			if err := rls.AsSystem(ctx, tx, func() error { return vaultWaits(ctx, tx, p.TenantID, "", params.Permissions, id) }); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.roles SET custom_name = NULLIF($3, ''), default_data_scope = $4, updated_at = NOW(), updated_by = $5
			WHERE tenant_id = $1 AND id = $2`, p.TenantID, id, params.Name, params.DataScope, p.UserID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM core.role_permissions
			WHERE tenant_id = $1 AND role_id = $2 AND permission_key <> ALL (COALESCE($3::text[], '{}'))`,
			p.TenantID, id, params.Permissions); err != nil {
			return err
		}
		if err := addPermissions(ctx, tx, p, id, params.Permissions); err != nil {
			return err
		}

		return AuditChange(ctx, tx, p, "core.roles.changed", "role", id, ip, map[string]any{
			"name":        Change{role.CustomName, params.Name},
			"data_scope":  Change{role.DataScope, params.DataScope},
			"permissions": Change{role.Permissions, params.Permissions},
		})
	})
}

// DeleteRole removes a role that nobody has. It returns ErrNotFound, ErrForbidden, or ErrRoleInUse
// when a person or an open invitation has it.
func (s *SessionStore) DeleteRole(ctx context.Context, p *Principal, id, ip string) error {
	return s.changeRole(ctx, p, id, func(ctx context.Context, tx *sql.Tx, _ string, role *RoleDetails) error {
		// In this order: an invitation accepted in between is a member by the second query. Expired
		// ones count too, because someone can send them again.
		var invited, used bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM core.invitations
				WHERE tenant_id = $1 AND role_id = $2 AND accepted_at IS NULL AND revoked_at IS NULL)`, p.TenantID, id).Scan(&invited); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM core.memberships
				WHERE tenant_id = $1 AND role_id = $2 AND status <> 'deactivated' AND deleted_at IS NULL)`, p.TenantID, id).Scan(&used); err != nil {
			return err
		}
		if invited || used {
			return ErrRoleInUse
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.roles SET deleted_at = NOW(), updated_at = NOW(), updated_by = $3 WHERE tenant_id = $1 AND id = $2`,
			p.TenantID, id, p.UserID); err != nil {
			return err
		}

		return Audit(ctx, tx, p.TenantID, p.UserID, "core.roles.deleted", "role", id, ip)
	})
}

func (s *SessionStore) changeRole(ctx context.Context, p *Principal, id string, fn func(ctx context.Context, tx *sql.Tx, mine string, role *RoleDetails) error) error {
	return s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		mine, err := lockTeam(ctx, tx, p, manageRoles)
		if err != nil {
			return err
		}
		var role RoleDetails
		if err := role.find(ctx, tx, p, mine, id); err != nil {
			return err
		}
		if !role.Editable {
			return ErrForbidden
		}

		return fn(ctx, tx, mine, &role)
	})
}

// checkRole refuses a name that another role has and permissions that p does not hold.
func checkRole(ctx context.Context, tx *sql.Tx, p *Principal, mine, id string, params RoleParams) error {
	var taken, beyond bool
	err := tx.QueryRowContext(ctx, `
		SELECT
			EXISTS (SELECT 1 FROM core.roles
				WHERE tenant_id = $1 AND actor_scope = 'agency' AND deleted_at IS NULL AND id::text <> $2
				  AND LOWER(custom_name) = LOWER($3)),
			EXISTS (SELECT 1 FROM UNNEST($4::text[]) wanted (key)
				WHERE NOT EXISTS (SELECT 1 FROM core.role_permissions
					WHERE tenant_id = $1 AND role_id::text = $5 AND permission_key = wanted.key))`,
		p.TenantID, id, params.Name, params.Permissions, mine).Scan(&taken, &beyond)
	switch {
	case err != nil:
		return err
	case beyond:
		return ErrForbidden
	case taken:
		return ErrRoleNameTaken
	}

	return nil
}

func addPermissions(ctx context.Context, tx *sql.Tx, p *Principal, roleID string, permissions []string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope, created_by)
		SELECT $1, $2, key, 'agency', $4 FROM UNNEST($3::text[]) wanted (key)
		ON CONFLICT DO NOTHING`, p.TenantID, roleID, slices.Compact(slices.Sorted(slices.Values(permissions))), p.UserID)

	return err
}
