-- M1 "Secure foundation" (ADR-01 / ADR-02 / EM-38 .. EM-42)
--
-- Migrations 0001-0006 isolated TENANTS from each other, but most tables trusted ANY actor inside
-- the tenant: a client_user could read another client's events and update the agency itself.
-- This migration replaces every Core policy with an explicit actor x operation matrix.
-- tests/arch/isolation_matrix_test.go asserts that matrix on every table of the `core` schema.
--
-- Actors (app.actor_type):
--   agency_member / api_client  restricted by app.data_scope (missing scope = no access)
--   client_user / guest_token   restricted to their own client_visible party
--   system                      trusted Core services only, set by rls.WithSystemTx (never by modules)
-- Database roles:
--   erp_app      application and workers, always inside one tenant
--   erp_control  super admin control plane; owns tenants/domains/users, no access to business data

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_control') THEN
        RAISE EXCEPTION 'role erp_control does not exist'
            USING HINT = 'Re-run database/init/01-bootstrap.sql as superuser (make db-roles); it is idempotent.';
    END IF;
END
$$;

-- ============================================================================
-- 1. Transaction context helpers (fail closed: unset or empty settings become NULL / false)
-- ============================================================================

CREATE FUNCTION core.rls_tenant_id() RETURNS UUID LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT NULLIF(current_setting('app.current_tenant_id', true), '')::uuid $$;

CREATE FUNCTION core.rls_actor() RETURNS TEXT LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT COALESCE(current_setting('app.actor_type', true), '') $$;

CREATE FUNCTION core.rls_data_scope() RETURNS TEXT LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT COALESCE(current_setting('app.data_scope', true), '') $$;

CREATE FUNCTION core.rls_user_id() RETURNS UUID LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT NULLIF(current_setting('app.current_user_id', true), '')::uuid $$;

CREATE FUNCTION core.rls_membership_id() RETURNS UUID LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT NULLIF(current_setting('app.current_membership_id', true), '')::uuid $$;

CREATE FUNCTION core.rls_party_id() RETURNS UUID LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT NULLIF(current_setting('app.current_party_id', true), '')::uuid $$;

CREATE FUNCTION core.rls_is_preview() RETURNS BOOLEAN LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') = 'true' $$;

-- Agency staff with access to the whole portfolio: the only human actor allowed to touch
-- agency-wide administration (roles, team, modules, policies, secrets, audit trail).
CREATE FUNCTION core.rls_is_full_agency() RETURNS BOOLEAN LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT core.rls_actor() = 'agency_member' AND core.rls_data_scope() = 'all' $$;

-- ============================================================================
-- 2. Schema corrections
-- ============================================================================

-- Password hashes leave core.users, so listing the team can never expose them (EM-39).
CREATE TABLE core.user_credentials (
    user_id UUID PRIMARY KEY REFERENCES core.users(id) ON DELETE CASCADE,
    password_hash TEXT NOT NULL CHECK (LENGTH(password_hash) > 0),
    password_changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO core.user_credentials (user_id, password_hash)
SELECT id, password_hash FROM core.users WHERE COALESCE(password_hash, '') <> '';

ALTER TABLE core.users DROP COLUMN password_hash;

-- Client accounts assigned to a team member; backs the assigned_accounts data scope (EM-41).
CREATE TABLE core.party_assignments (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    membership_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, membership_id, party_id),
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id)
        REFERENCES core.memberships (tenant_id, id)
        ON DELETE CASCADE
);

CREATE INDEX idx_core_party_assignments_party ON core.party_assignments (tenant_id, party_id);

-- ON DELETE SET NULL on the composite key also tried to null tenant_id (NOT NULL), so deleting a
-- party with events always failed. Only party_id must be cleared; aggregate_id keeps the trace.
ALTER TABLE core.outbox_events
    DROP CONSTRAINT outbox_events_tenant_id_party_id_fkey,
    ADD CONSTRAINT outbox_events_tenant_id_party_id_fkey
        FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE SET NULL (party_id);

-- ============================================================================
-- 3. Drop every legacy policy (all were granted TO PUBLIC, and several trusted app.control_plane,
--    a setting that erp_app could turn on by itself)
-- ============================================================================

ALTER TABLE core.users ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.users FORCE ROW LEVEL SECURITY;
ALTER TABLE core.user_credentials ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.user_credentials FORCE ROW LEVEL SECURITY;
ALTER TABLE core.party_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.party_assignments FORCE ROW LEVEL SECURITY;

DO $$
DECLARE
    pol RECORD;
BEGIN
    FOR pol IN
        SELECT tablename, policyname
        FROM pg_policies
        WHERE schemaname = 'core'
          AND tablename IN (
              'tenants', 'tenant_domains', 'tenant_modules', 'roles', 'role_permissions', 'parties',
              'memberships', 'portal_policy_values', 'audit_logs', 'outbox_events', 'user_sessions',
              'handoff_tokens', 'tenant_secrets', 'guest_links', 'guest_sessions'
          )
    LOOP
        EXECUTE format('DROP POLICY %I ON core.%I', pol.policyname, pol.tablename);
    END LOOP;
END
$$;

-- Portal Preview is read-only on every table. audit_logs is the single exception: the hidden
-- trail of the preview itself must still be recorded.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'tenants', 'tenant_domains', 'tenant_modules', 'users', 'user_credentials', 'roles',
        'role_permissions', 'parties', 'party_assignments', 'memberships', 'portal_policy_values',
        'outbox_events', 'user_sessions', 'handoff_tokens', 'tenant_secrets', 'guest_links',
        'guest_sessions'
    ]
    LOOP
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
    END LOOP;
END
$$;

-- ============================================================================
-- 4. Tenant administration
-- ============================================================================

-- core.tenants: only erp_control creates, suspends, or deletes an agency. Column grants keep
-- status, slug, and deleted_at out of the agency's reach (a suspended agency cannot reactivate itself).
CREATE POLICY tenants_select ON core.tenants
    FOR SELECT TO erp_app
    USING (
        id = core.rls_tenant_id()
        OR EXISTS (
            SELECT 1
            FROM core.tenant_domains td
            WHERE td.tenant_id = core.tenants.id
              AND td.hostname = LOWER(NULLIF(current_setting('app.lookup_hostname', true), ''))
        )
    );

CREATE POLICY tenants_update ON core.tenants
    FOR UPDATE TO erp_app
    USING (id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (id = core.rls_tenant_id() AND core.rls_is_full_agency());

REVOKE INSERT, UPDATE, DELETE ON core.tenants FROM erp_app;
GRANT UPDATE (
    display_name, default_locale, default_timezone, default_currency, branding,
    primary_agency_domain_id, primary_portal_domain_id, updated_at
) ON core.tenants TO erp_app;

-- core.tenant_domains: the agency requests or removes a domain; only Core marks it as verified.
CREATE POLICY tenant_domains_select ON core.tenant_domains
    FOR SELECT TO erp_app
    USING (
        (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'))
        OR hostname = LOWER(NULLIF(current_setting('app.lookup_hostname', true), ''))
    );

CREATE POLICY tenant_domains_insert ON core.tenant_domains
    FOR INSERT TO erp_app
    WITH CHECK (
        tenant_id = core.rls_tenant_id()
        AND core.rls_is_full_agency()
        AND kind = 'custom_domain'
        AND verification_status = 'pending'
        AND verified_at IS NULL
        AND tls_status = 'pending'
    );

CREATE POLICY tenant_domains_update ON core.tenant_domains
    FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

CREATE POLICY tenant_domains_delete ON core.tenant_domains
    FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());

-- core.tenant_modules
CREATE POLICY tenant_modules_select ON core.tenant_modules
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'));

CREATE POLICY tenant_modules_write ON core.tenant_modules
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());

-- ============================================================================
-- 5. Client accounts and data scope
-- ============================================================================

CREATE POLICY parties_select ON core.parties
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id());

CREATE POLICY parties_insert ON core.parties
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client'));

CREATE POLICY parties_update ON core.parties
    FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client'))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client'));

CREATE POLICY parties_delete ON core.parties
    FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client'));

-- Applies to every command, on top of the policies above. An unknown actor or scope sees nothing.
CREATE POLICY parties_scope ON core.parties
    AS RESTRICTIVE FOR ALL TO erp_app
    USING (
        CASE
            WHEN core.rls_actor() = 'system' THEN true
            WHEN core.rls_actor() IN ('client_user', 'guest_token') THEN
                id = core.rls_party_id() AND visibility = 'client_visible' AND deleted_at IS NULL
            WHEN core.rls_actor() IN ('agency_member', 'api_client') THEN
                CASE core.rls_data_scope()
                    WHEN 'all' THEN true
                    WHEN 'own_only' THEN created_by = core.rls_user_id()
                    WHEN 'assigned_accounts' THEN EXISTS (
                        SELECT 1 FROM core.party_assignments pa
                        WHERE pa.tenant_id = core.parties.tenant_id
                          AND pa.party_id = core.parties.id
                          AND pa.membership_id = core.rls_membership_id()
                    )
                    WHEN 'assigned_records' THEN created_by = core.rls_user_id() OR EXISTS (
                        SELECT 1 FROM core.party_assignments pa
                        WHERE pa.tenant_id = core.parties.tenant_id
                          AND pa.party_id = core.parties.id
                          AND pa.membership_id = core.rls_membership_id()
                    )
                    ELSE false
                END
            ELSE false
        END
    );

CREATE POLICY party_assignments_select ON core.party_assignments
    FOR SELECT TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND (
            core.rls_actor() = 'system'
            OR core.rls_is_full_agency()
            OR (core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id())
        )
    );

CREATE POLICY party_assignments_write ON core.party_assignments
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());

-- ============================================================================
-- 6. Identity and RBAC
-- ============================================================================

-- core.memberships: client contacts follow the visibility of their client account.
CREATE POLICY memberships_select ON core.memberships
    FOR SELECT TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND (
            core.rls_actor() = 'system'
            OR (
                core.rls_actor() IN ('agency_member', 'api_client')
                AND core.rls_data_scope() <> ''
                AND (
                    party_id IS NULL
                    OR EXISTS (
                        SELECT 1 FROM core.parties p
                        WHERE p.tenant_id = core.memberships.tenant_id AND p.id = core.memberships.party_id
                    )
                )
            )
        )
    );

CREATE POLICY memberships_write ON core.memberships
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND (core.rls_actor() = 'system' OR core.rls_is_full_agency()))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND (core.rls_actor() = 'system' OR core.rls_is_full_agency()));

CREATE POLICY roles_select ON core.roles
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'));

CREATE POLICY roles_write ON core.roles
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND (core.rls_actor() = 'system' OR core.rls_is_full_agency()))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND (core.rls_actor() = 'system' OR core.rls_is_full_agency()));

CREATE POLICY role_permissions_select ON core.role_permissions
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'));

CREATE POLICY role_permissions_write ON core.role_permissions
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND (core.rls_actor() = 'system' OR core.rls_is_full_agency()))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND (core.rls_actor() = 'system' OR core.rls_is_full_agency()));

-- core.users is global (one person, many agencies), so the tenant boundary is the membership.
-- Only Core writes identities: an agency admin must not edit an account other agencies also use.
CREATE POLICY users_select ON core.users
    FOR SELECT TO erp_app
    USING (
        id = core.rls_user_id()
        OR (
            core.rls_actor() IN ('agency_member', 'api_client', 'system')
            AND EXISTS (
                SELECT 1 FROM core.memberships m
                WHERE m.tenant_id = core.rls_tenant_id() AND m.user_id = core.users.id
            )
        )
        OR (
            core.rls_actor() = 'system'
            AND LOWER(email) = LOWER(NULLIF(current_setting('app.lookup_email', true), ''))
        )
    );

CREATE POLICY users_insert ON core.users
    FOR INSERT TO erp_app
    WITH CHECK (core.rls_actor() = 'system' AND core.rls_tenant_id() IS NOT NULL);

CREATE POLICY users_update ON core.users
    FOR UPDATE TO erp_app
    USING (
        core.rls_actor() = 'system'
        AND EXISTS (
            SELECT 1 FROM core.memberships m
            WHERE m.tenant_id = core.rls_tenant_id() AND m.user_id = core.users.id
        )
    )
    WITH CHECK (core.rls_actor() = 'system');

REVOKE DELETE ON core.users FROM erp_app;

-- core.user_credentials: Core authentication only, and only for members of the current tenant.
CREATE POLICY user_credentials_system ON core.user_credentials
    FOR ALL TO erp_app
    USING (
        core.rls_actor() = 'system'
        AND EXISTS (
            SELECT 1 FROM core.memberships m
            WHERE m.tenant_id = core.rls_tenant_id() AND m.user_id = core.user_credentials.user_id
        )
    );

REVOKE DELETE ON core.user_credentials FROM erp_app;

-- core.user_sessions: token hashes are never readable outside the Core session store.
CREATE POLICY user_sessions_system ON core.user_sessions
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- core.handoff_tokens: agency staff issue a token in their own name; only Core redeems it.
CREATE POLICY handoff_tokens_system ON core.handoff_tokens
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

CREATE POLICY handoff_tokens_issue ON core.handoff_tokens
    FOR INSERT TO erp_app
    WITH CHECK (
        tenant_id = core.rls_tenant_id()
        AND core.rls_actor() = 'agency_member'
        AND impersonator_user_id = core.rls_user_id()
        AND impersonator_membership_id = core.rls_membership_id()
        AND EXISTS (
            SELECT 1 FROM core.parties p
            WHERE p.tenant_id = core.handoff_tokens.tenant_id AND p.id = core.handoff_tokens.target_party_id
        )
    );

-- ============================================================================
-- 7. Portal policies, secrets, and guest access
-- ============================================================================

CREATE POLICY portal_policy_values_select ON core.portal_policy_values
    FOR SELECT TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND core.rls_actor() IN ('agency_member', 'api_client', 'system')
        AND (
            party_id IS NULL
            OR EXISTS (
                SELECT 1 FROM core.parties p
                WHERE p.tenant_id = core.portal_policy_values.tenant_id AND p.id = core.portal_policy_values.party_id
            )
        )
    );

CREATE POLICY portal_policy_values_write ON core.portal_policy_values
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());

-- core.tenant_secrets: external API tokens lose the access they had to the encrypted vault.
CREATE POLICY tenant_secrets_select ON core.tenant_secrets
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND (core.rls_actor() = 'system' OR core.rls_is_full_agency()));

CREATE POLICY tenant_secrets_write ON core.tenant_secrets
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());

-- core.guest_links / core.guest_sessions: guests never read these rows (they hold token and OTP
-- hashes); Core validates the token and hands the guest a scoped context instead.
CREATE POLICY guest_links_access ON core.guest_links
    FOR ALL TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND (
            core.rls_actor() = 'system'
            OR (
                core.rls_actor() IN ('agency_member', 'api_client')
                AND EXISTS (
                    SELECT 1 FROM core.parties p
                    WHERE p.tenant_id = core.guest_links.tenant_id AND p.id = core.guest_links.party_id
                )
            )
        )
    );

CREATE POLICY guest_sessions_system ON core.guest_sessions
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- The agency can list and revoke guest sessions, but never create one.
CREATE POLICY guest_sessions_select ON core.guest_sessions
    FOR SELECT TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND core.rls_actor() IN ('agency_member', 'api_client')
        AND EXISTS (
            SELECT 1 FROM core.parties p
            WHERE p.tenant_id = core.guest_sessions.tenant_id AND p.id = core.guest_sessions.party_id
        )
    );

CREATE POLICY guest_sessions_revoke ON core.guest_sessions
    FOR UPDATE TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND core.rls_actor() IN ('agency_member', 'api_client')
        AND EXISTS (
            SELECT 1 FROM core.parties p
            WHERE p.tenant_id = core.guest_sessions.tenant_id AND p.id = core.guest_sessions.party_id
        )
    )
    WITH CHECK (tenant_id = core.rls_tenant_id() AND revoked_at IS NOT NULL);

-- ============================================================================
-- 8. Audit trail and outbox
-- ============================================================================

CREATE POLICY audit_logs_select ON core.audit_logs
    FOR SELECT TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND core.rls_actor() IN ('agency_member', 'api_client')
        AND core.rls_data_scope() = 'all'
    );

-- Nobody can sign an entry as someone else.
CREATE POLICY audit_logs_insert ON core.audit_logs
    FOR INSERT TO erp_app
    WITH CHECK (
        tenant_id = core.rls_tenant_id()
        AND (
            core.rls_actor() = 'system'
            OR (
                actor_type = core.rls_actor()
                AND actor_user_id IS NOT DISTINCT FROM core.rls_user_id()
                AND is_preview = core.rls_is_preview()
            )
        )
    );

REVOKE UPDATE, DELETE ON core.audit_logs FROM erp_app;

-- core.outbox_events: any actor may emit, only the Core relay may read.
CREATE POLICY outbox_events_system ON core.outbox_events
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

CREATE POLICY outbox_events_emit ON core.outbox_events
    FOR INSERT TO erp_app
    WITH CHECK (
        tenant_id = core.rls_tenant_id()
        AND (
            core.rls_actor() IN ('agency_member', 'api_client')
            OR (core.rls_actor() IN ('client_user', 'guest_token') AND party_id = core.rls_party_id())
        )
    );

-- ============================================================================
-- 9. Global catalogs are read-only at runtime
-- ============================================================================

REVOKE INSERT, UPDATE, DELETE ON
    core.permissions, core.portal_policy_definitions, core.schema_migrations
FROM erp_app;

-- ============================================================================
-- 10. Control plane: a separate login, not a setting. It has no grant on parties, sessions,
--     credentials, secrets, or any other business table.
-- ============================================================================

GRANT SELECT, INSERT, UPDATE, DELETE ON core.tenants, core.tenant_domains TO erp_control;
GRANT SELECT, INSERT, DELETE ON core.users TO erp_control;
GRANT UPDATE (status, updated_at, deleted_at) ON core.users TO erp_control;

CREATE POLICY tenants_control_plane ON core.tenants
    FOR ALL TO erp_control USING (true) WITH CHECK (true);
CREATE POLICY tenant_domains_control_plane ON core.tenant_domains
    FOR ALL TO erp_control USING (true) WITH CHECK (true);
CREATE POLICY users_control_plane ON core.users
    FOR ALL TO erp_control USING (true) WITH CHECK (true);
