-- M1.1 (ADR-01 / ADR-02 / EM-02 / EM-04 / EM-12)
-- Baseline Core permissions and closed-by-default Client Portal policy definitions.

INSERT INTO core.permissions (key, module_id, actor_scope, description_key, is_dangerous)
VALUES
    ('core.tenants.manage',        'core', 'agency', 'core.permissions.tenants_manage',        TRUE),
    ('core.domains.manage',        'core', 'agency', 'core.permissions.domains_manage',        TRUE),
    ('core.memberships.manage',    'core', 'agency', 'core.permissions.memberships_manage',    TRUE),
    ('core.roles.manage',          'core', 'agency', 'core.permissions.roles_manage',          TRUE),
    ('core.parties.read',          'core', 'agency', 'core.permissions.parties_read',          FALSE),
    ('core.parties.write',         'core', 'agency', 'core.permissions.parties_write',         FALSE),
    ('core.portal.policies.manage','core', 'agency', 'core.permissions.portal_policies_manage',FALSE),
    ('core.portal.impersonate',    'core', 'agency', 'core.permissions.portal_impersonate',    FALSE),
    ('core.audit_logs.read',       'core', 'agency', 'core.permissions.audit_logs_read',       FALSE),
    ('core.portal.access',         'core', 'portal', 'core.permissions.portal_access',         FALSE)
ON CONFLICT (key) DO NOTHING;

INSERT INTO core.portal_policy_definitions (policy_key, module_id, default_enabled, description_key)
VALUES
    ('core.guest_links.enabled',   'core', FALSE, 'core.portal_policy.guest_links_enabled'),
    ('core.portal.show_assignees', 'core', FALSE, 'core.portal_policy.show_assignees')
ON CONFLICT (policy_key) DO NOTHING;
