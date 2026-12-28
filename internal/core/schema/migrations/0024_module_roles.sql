-- 0024: what a module reads from the Core (EM-74).
-- The statements of a module run as a role of its own, a member of erp_module, which database/init creates.
-- erp_module writes nothing here, and reads only what this file grants: a new table is closed to modules until
-- a migration opens it. Passwords, sessions, second factors, secrets, e-mails of people, comments, hours, and
-- the audit trail stay out. What a module needs from them goes through sdk.Tx.

GRANT SELECT ON
    core.tenants, core.memberships, core.roles, core.parties, core.party_roles, core.party_relationships, core.party_assignments
    TO erp_module;
GRANT SELECT (id, full_name, avatar_attachment_id, preferred_locale, preferred_timezone, status, created_at, deleted_at) ON core.users TO erp_module;
-- The policy of core.tenants asks for these.
GRANT SELECT (tenant_id, hostname) ON core.tenant_domains TO erp_module;

-- The same policies say which rows, as for erp_app. That of the scheduler reaches every agency, and stays out.
DO $$
DECLARE
    policy RECORD;
BEGIN
    FOR policy IN
        SELECT p.polname, p.polrelid::regclass AS target FROM pg_policy p
        WHERE p.polrelid = ANY(ARRAY['core.tenants', 'core.memberships', 'core.roles', 'core.parties', 'core.party_roles',
                'core.party_relationships', 'core.party_assignments', 'core.users', 'core.tenant_domains']::regclass[])
          AND p.polcmd IN ('r', '*') AND p.polroles = ARRAY['erp_app'::regrole::oid] AND p.polname <> 'tenants_scheduler'
    LOOP
        EXECUTE format('ALTER POLICY %I ON %s TO erp_app, erp_module', policy.polname, policy.target);
    END LOOP;
END $$;
