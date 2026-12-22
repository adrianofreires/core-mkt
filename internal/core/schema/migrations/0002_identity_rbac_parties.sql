-- M1.1 (ADR-01 / ADR-02 / EM-03 / EM-04 / EM-11 / EM-34)
-- Block B & C: Global identity, scoped RBAC (agency vs portal structurally enforced), unified parties, and memberships.

-- Global identity table (users can hold memberships across multiple agencies without duplicating accounts).
CREATE TABLE core.users (
    id UUID PRIMARY KEY,
    email TEXT NOT NULL CHECK (LENGTH(TRIM(email)) > 0),
    password_hash TEXT NULL,
    full_name TEXT NOT NULL CHECK (LENGTH(TRIM(full_name)) > 0),
    avatar_attachment_id UUID NULL,
    email_verified_at TIMESTAMPTZ NULL,
    mfa_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    preferred_locale TEXT NOT NULL DEFAULT 'en',
    preferred_timezone TEXT NOT NULL DEFAULT 'UTC',
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'suspended', 'deactivated')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ NULL
);

CREATE UNIQUE INDEX idx_core_users_email_lower ON core.users (LOWER(email));

-- Global permission catalog synced from Core + registered module manifests.
CREATE TABLE core.permissions (
    key TEXT PRIMARY KEY,
    module_id TEXT NOT NULL,
    actor_scope TEXT NOT NULL CHECK (actor_scope IN ('agency', 'portal')),
    description_key TEXT NOT NULL,
    is_dangerous BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (key, actor_scope)
);

-- Tenant-scoped roles with explicit actor_scope ('agency' | 'portal').
CREATE TABLE core.roles (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    slug TEXT NOT NULL CHECK (slug ~ '^[a-z][a-z0-9_-]{1,47}$'),
    name_key TEXT NULL,
    custom_name TEXT NULL,
    actor_scope TEXT NOT NULL CHECK (actor_scope IN ('agency', 'portal')),
    default_data_scope TEXT NOT NULL DEFAULT 'all'
        CHECK (default_data_scope IN ('all', 'assigned_accounts', 'assigned_records', 'own_only')),
    is_system BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    deleted_at TIMESTAMPTZ NULL,
    UNIQUE (tenant_id, slug),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, id, actor_scope),
    CHECK (name_key IS NOT NULL OR custom_name IS NOT NULL)
);

-- Composite FKs structurally prevent assigning an 'agency' permission to a 'portal' role (or vice versa).
CREATE TABLE core.role_permissions (
    tenant_id UUID NOT NULL,
    role_id UUID NOT NULL,
    permission_key TEXT NOT NULL,
    actor_scope TEXT NOT NULL CHECK (actor_scope IN ('agency', 'portal')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, role_id, permission_key),
    FOREIGN KEY (tenant_id, role_id, actor_scope)
        REFERENCES core.roles (tenant_id, id, actor_scope)
        ON DELETE CASCADE,
    FOREIGN KEY (permission_key, actor_scope)
        REFERENCES core.permissions (key, actor_scope)
        ON DELETE RESTRICT
);

-- Unified Master Data entity (organizations and people: clients, suppliers, contractors, partners, leads).
CREATE TABLE core.parties (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('organization', 'person')),
    display_name TEXT NOT NULL CHECK (LENGTH(TRIM(display_name)) > 0),
    legal_name TEXT NULL,
    country_code CHAR(2) NULL CHECK (country_code IS NULL OR country_code ~ '^[A-Z]{2}$'),
    tax_id TEXT NULL,
    tax_id_type TEXT NULL,
    primary_email TEXT NULL,
    primary_phone TEXT NULL,
    locale TEXT NULL,
    timezone TEXT NULL,
    default_currency CHAR(3) NULL CHECK (default_currency IS NULL OR default_currency ~ '^[A-Z]{3}$'),
    visibility TEXT NOT NULL DEFAULT 'internal_only'
        CHECK (visibility IN ('internal_only', 'client_visible')),
    custom_fields JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'inactive')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    deleted_at TIMESTAMPTZ NULL,
    UNIQUE (tenant_id, id)
);

CREATE INDEX idx_core_parties_tenant_visibility ON core.parties (tenant_id, visibility) WHERE deleted_at IS NULL;

-- Tenant memberships binding global users to an agency (and optionally a client party_id for client_user).
CREATE TABLE core.memberships (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES core.users(id) ON DELETE RESTRICT,
    actor_type TEXT NOT NULL CHECK (actor_type IN ('agency_member', 'client_user')),
    actor_scope TEXT NOT NULL CHECK (actor_scope IN ('agency', 'portal')),
    party_id UUID NULL,
    role_id UUID NOT NULL,
    data_scope TEXT NOT NULL DEFAULT 'all'
        CHECK (data_scope IN ('all', 'assigned_accounts', 'assigned_records', 'own_only')),
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'invited', 'suspended', 'deactivated')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    deleted_at TIMESTAMPTZ NULL,
    UNIQUE (tenant_id, id),
    UNIQUE NULLS NOT DISTINCT (tenant_id, user_id, actor_type, party_id),
    CHECK (
        (actor_type = 'agency_member' AND actor_scope = 'agency')
        OR (actor_type = 'client_user' AND actor_scope = 'portal' AND party_id IS NOT NULL)
    ),
    FOREIGN KEY (tenant_id, role_id, actor_scope)
        REFERENCES core.roles (tenant_id, id, actor_scope)
        ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE RESTRICT
);

CREATE INDEX idx_core_memberships_tenant_user ON core.memberships (tenant_id, user_id) WHERE deleted_at IS NULL;

-- ============================================================================
-- Forced Row-Level Security (ADR-01 / ADR-02 / EM-11 / EM-34)
-- ============================================================================

-- core.roles
ALTER TABLE core.roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.roles FORCE ROW LEVEL SECURITY;

CREATE POLICY roles_tenant_isolation ON core.roles
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY roles_block_preview_insert ON core.roles
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY roles_block_preview_update ON core.roles
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY roles_block_preview_delete ON core.roles
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

-- core.role_permissions
ALTER TABLE core.role_permissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions FORCE ROW LEVEL SECURITY;

CREATE POLICY role_permissions_tenant_isolation ON core.role_permissions
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY role_permissions_block_preview_insert ON core.role_permissions
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY role_permissions_block_preview_update ON core.role_permissions
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY role_permissions_block_preview_delete ON core.role_permissions
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

-- core.parties
ALTER TABLE core.parties ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.parties FORCE ROW LEVEL SECURITY;

CREATE POLICY parties_tenant_isolation ON core.parties
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- Portal/Guest transparency guard: client_user & guest_token can ONLY read their own client_visible party.
CREATE POLICY parties_actor_select ON core.parties
    AS RESTRICTIVE FOR SELECT
    USING (
        CASE current_setting('app.actor_type', true)
            WHEN 'agency_member' THEN true
            WHEN 'api_client' THEN true
            WHEN 'client_user' THEN
                id = NULLIF(current_setting('app.current_party_id', true), '')::uuid
                AND visibility = 'client_visible'
                AND deleted_at IS NULL
            WHEN 'guest_token' THEN
                id = NULLIF(current_setting('app.current_party_id', true), '')::uuid
                AND visibility = 'client_visible'
                AND deleted_at IS NULL
            ELSE false
        END
    );

CREATE POLICY parties_actor_insert ON core.parties
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY parties_actor_update ON core.parties
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY parties_actor_delete ON core.parties
    AS RESTRICTIVE FOR DELETE
    USING (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY parties_block_preview_insert ON core.parties
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY parties_block_preview_update ON core.parties
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY parties_block_preview_delete ON core.parties
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

-- core.memberships
ALTER TABLE core.memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.memberships FORCE ROW LEVEL SECURITY;

CREATE POLICY memberships_tenant_isolation ON core.memberships
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY memberships_block_preview_insert ON core.memberships
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY memberships_block_preview_update ON core.memberships
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY memberships_block_preview_delete ON core.memberships
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');
