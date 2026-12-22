-- M1.1 (ADR-01 / ADR-02 / ADR-07 / EM-32 / EM-34 / EM-35)
-- Block A: Tenants, verified domains (both / agency_only / portal_only), and per-tenant module state.

CREATE TABLE core.tenants (
    id UUID PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE
        CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$'),
    display_name TEXT NOT NULL CHECK (LENGTH(TRIM(display_name)) > 0),
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'suspended', 'pending_deletion')),
    default_locale TEXT NOT NULL DEFAULT 'en',
    default_timezone TEXT NOT NULL DEFAULT 'UTC',
    default_currency CHAR(3) NOT NULL DEFAULT 'USD'
        CHECK (default_currency ~ '^[A-Z]{3}$'),
    branding JSONB NOT NULL DEFAULT '{}'::jsonb,
    primary_agency_domain_id UUID NULL,
    primary_portal_domain_id UUID NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ NULL
);

CREATE TABLE core.tenant_domains (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    hostname TEXT NOT NULL UNIQUE
        CHECK (hostname = LOWER(hostname) AND LENGTH(TRIM(hostname)) > 0),
    host_scope TEXT NOT NULL
        CHECK (host_scope IN ('both', 'agency_only', 'portal_only')),
    kind TEXT NOT NULL
        CHECK (kind IN ('platform_subdomain', 'custom_domain')),
    verification_status TEXT NOT NULL DEFAULT 'pending'
        CHECK (verification_status IN ('pending', 'verified', 'failed', 'revoked')),
    verification_token TEXT NULL,
    verified_at TIMESTAMPTZ NULL,
    tls_status TEXT NOT NULL DEFAULT 'pending'
        CHECK (tls_status IN ('pending', 'active', 'failed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id)
);

CREATE INDEX idx_core_tenant_domains_tenant_id ON core.tenant_domains (tenant_id);

-- Composite FKs guarantee a tenant's canonical domains always belong to that exact tenant.
ALTER TABLE core.tenants
    ADD CONSTRAINT fk_core_tenants_primary_agency_domain
        FOREIGN KEY (id, primary_agency_domain_id)
        REFERENCES core.tenant_domains (tenant_id, id)
        ON DELETE RESTRICT
        DEFERRABLE INITIALLY DEFERRED,
    ADD CONSTRAINT fk_core_tenants_primary_portal_domain
        FOREIGN KEY (id, primary_portal_domain_id)
        REFERENCES core.tenant_domains (tenant_id, id)
        ON DELETE RESTRICT
        DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE core.tenant_modules (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    module_id TEXT NOT NULL CHECK (module_id ~ '^[a-z][a-z0-9_]{1,47}$'),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    status TEXT NOT NULL DEFAULT 'disabled'
        CHECK (status IN ('disabled', 'active', 'paused_missing_secrets')),
    installed_version TEXT NOT NULL,
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    enabled_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, module_id)
);

-- ============================================================================
-- Forced Row-Level Security (ADR-01 / ADR-02 / EM-34)
-- ============================================================================

-- core.tenants
ALTER TABLE core.tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.tenants FORCE ROW LEVEL SECURITY;

CREATE POLICY tenants_select ON core.tenants
    AS PERMISSIVE FOR SELECT
    USING (
        id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        OR current_setting('app.control_plane', true) = 'true'
        OR EXISTS (
            SELECT 1
            FROM core.tenant_domains td
            WHERE td.tenant_id = core.tenants.id
              AND td.hostname = LOWER(NULLIF(current_setting('app.lookup_hostname', true), ''))
        )
    );

CREATE POLICY tenants_insert_control_plane ON core.tenants
    AS PERMISSIVE FOR INSERT
    WITH CHECK (current_setting('app.control_plane', true) = 'true');

CREATE POLICY tenants_update ON core.tenants
    AS PERMISSIVE FOR UPDATE
    USING (
        id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        OR current_setting('app.control_plane', true) = 'true'
    )
    WITH CHECK (
        id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        OR current_setting('app.control_plane', true) = 'true'
    );

CREATE POLICY tenants_delete_control_plane ON core.tenants
    AS PERMISSIVE FOR DELETE
    USING (current_setting('app.control_plane', true) = 'true');

CREATE POLICY tenants_block_preview_update ON core.tenants
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

-- core.tenant_domains
ALTER TABLE core.tenant_domains ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.tenant_domains FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_domains_select ON core.tenant_domains
    AS PERMISSIVE FOR SELECT
    USING (
        tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        OR hostname = LOWER(NULLIF(current_setting('app.lookup_hostname', true), ''))
        OR current_setting('app.control_plane', true) = 'true'
    );

CREATE POLICY tenant_domains_insert ON core.tenant_domains
    AS PERMISSIVE FOR INSERT
    WITH CHECK (
        tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        OR current_setting('app.control_plane', true) = 'true'
    );

CREATE POLICY tenant_domains_update ON core.tenant_domains
    AS PERMISSIVE FOR UPDATE
    USING (
        tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        OR current_setting('app.control_plane', true) = 'true'
    )
    WITH CHECK (
        tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        OR current_setting('app.control_plane', true) = 'true'
    );

CREATE POLICY tenant_domains_delete ON core.tenant_domains
    AS PERMISSIVE FOR DELETE
    USING (
        tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        OR current_setting('app.control_plane', true) = 'true'
    );

CREATE POLICY tenant_domains_block_preview_insert ON core.tenant_domains
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY tenant_domains_block_preview_update ON core.tenant_domains
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY tenant_domains_block_preview_delete ON core.tenant_domains
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

-- core.tenant_modules
ALTER TABLE core.tenant_modules ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.tenant_modules FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_modules_tenant_isolation ON core.tenant_modules
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY tenant_modules_block_preview_insert ON core.tenant_modules
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY tenant_modules_block_preview_update ON core.tenant_modules
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY tenant_modules_block_preview_delete ON core.tenant_modules
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');
