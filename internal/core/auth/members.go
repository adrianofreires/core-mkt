package auth

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Members returns people of the team by membership, as they are now and without a session, for what the Core
// does for them while they are away, such as a notice. Without ids it returns the whole team. Whoever left, or
// is suspended, is not there. tx belongs to a trusted service (rls.WithSystemTx).
func Members(ctx context.Context, tx *sql.Tx, tenantID string, ids ...string) (map[string]*Principal, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT m.id::text, u.id::text, u.full_name, u.email, u.preferred_locale, m.data_scope, r.id::text, r.slug,
			ARRAY_TO_STRING(ARRAY(SELECT rp.permission_key FROM core.role_permissions rp JOIN core.permissions pm ON pm.key = rp.permission_key
				WHERE rp.tenant_id = r.tenant_id AND rp.role_id = r.id AND `+moduleOn+`), ' '),
			`+modulesOn+`
		FROM core.memberships m
		JOIN core.users u ON u.id = m.user_id AND u.deleted_at IS NULL AND u.status = 'active'
		JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id AND r.deleted_at IS NULL
		WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL
		  AND (cardinality($2::uuid[]) = 0 OR m.id = ANY($2::uuid[]))
		ORDER BY m.id`, tenantID, append([]string{}, ids...))
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, p *Principal) error {
		var permissions, modules string
		p.TenantID, p.ActorType, p.ActorScope = tenantID, sdk.ActorAgencyMember, ActorScopeAgency
		if err := row.Scan(&p.MembershipID, &p.UserID, &p.FullName, &p.Email, &p.Locale, &p.DataScope, &p.RoleID, &p.RoleSlug, &permissions, &modules); err != nil {
			return err
		}
		p.Modules = strings.Fields(modules)
		p.Permissions = map[string]struct{}{}
		for _, key := range strings.Fields(permissions) {
			p.Permissions[key] = struct{}{}
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("auth: read the team: %w", err)
	}
	people := map[string]*Principal{}
	for i := range found {
		people[found[i].MembershipID] = &found[i]
	}

	return people, nil
}
