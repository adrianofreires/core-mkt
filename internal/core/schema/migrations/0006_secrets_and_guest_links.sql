-- M1.4 (ADR-01 / ADR-02 / ADR-07 / EM-04 / EM-10 / EM-30 / EM-34)
-- Tenant Secrets Vault (AEAD envelope encryption) and anti-unfurling Guest Links (/g/*).

INSERT INTO core.permissions (key, module_id, actor_scope, description_key, is_dangerous)
VALUES
    ('core.secrets.manage',     'core', 'agency', 'core.permissions.secrets_manage',     TRUE),
    ('core.guest_links.manage', 'core', 'agency', 'core.permissions.guest_links_manage', FALSE)
ON CONFLICT (key) DO NOTHING;

-- Per-tenant write-only encrypted secrets vault (envelope encryption: KEK wraps per-secret DEK, DEK encrypts payload).
CREATE TABLE core.tenant_secrets (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    namespace TEXT NOT NULL CHECK (namespace ~ '^[a-z][a-z0-9_.-]{1,63}$'),
    secret_key TEXT NOT NULL CHECK (secret_key ~ '^[a-z][a-z0-9_.-]{1,63}$'),
    kek_id TEXT NOT NULL CHECK (LENGTH(TRIM(kek_id)) > 0),
    key_version INT NOT NULL DEFAULT 1 CHECK (key_version >= 1),
    wrapped_dek BYTEA NOT NULL CHECK (OCTET_LENGTH(wrapped_dek) >= 60),
    ciphertext BYTEA NOT NULL CHECK (OCTET_LENGTH(ciphertext) >= 28),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    rotated_at TIMESTAMPTZ NULL,
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE (tenant_id, namespace, secret_key)
);

CREATE INDEX idx_core_tenant_secrets_tenant_ns ON core.tenant_secrets (tenant_id, namespace);

-- Scoped external guest links (/g/*) with anti-unfurling gate, optional OTP, and single/bounded use counts.
CREATE TABLE core.guest_links (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    module_id TEXT NOT NULL CHECK (module_id ~ '^[a-z][a-z0-9_]{1,47}$'),
    resource_type TEXT NOT NULL CHECK (LENGTH(TRIM(resource_type)) > 0),
    resource_id UUID NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    allowed_actions TEXT[] NOT NULL DEFAULT ARRAY['view']::TEXT[]
        CHECK (CARDINALITY(allowed_actions) > 0),
    require_otp BOOLEAN NOT NULL DEFAULT FALSE,
    otp_channel TEXT NULL CHECK (otp_channel IS NULL OR otp_channel IN ('email', 'sms', 'whatsapp')),
    otp_recipient_hint TEXT NULL,
    otp_code_hash TEXT NULL,
    otp_expires_at TIMESTAMPTZ NULL,
    otp_attempts INT NOT NULL DEFAULT 0 CHECK (otp_attempts >= 0),
    otp_max_attempts INT NOT NULL DEFAULT 5 CHECK (otp_max_attempts BETWEEN 1 AND 10),
    max_uses INT NULL CHECK (max_uses IS NULL OR max_uses >= 1),
    use_count INT NOT NULL DEFAULT 0 CHECK (use_count >= 0),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ NULL,
    last_used_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE (tenant_id, id),
    CHECK (max_uses IS NULL OR use_count <= max_uses),
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE
);

CREATE INDEX idx_core_guest_links_tenant_party ON core.guest_links (tenant_id, party_id) WHERE revoked_at IS NULL;

-- Short-lived, host-locked guest sessions established strictly after human POST confirmation (+ optional OTP).
CREATE TABLE core.guest_sessions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    guest_link_id UUID NOT NULL,
    party_id UUID NOT NULL,
    module_id TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id UUID NOT NULL,
    hostname TEXT NOT NULL CHECK (hostname = LOWER(hostname) AND LENGTH(TRIM(hostname)) > 0),
    token_hash TEXT NOT NULL UNIQUE,
    allowed_actions TEXT[] NOT NULL CHECK (CARDINALITY(allowed_actions) > 0),
    ip_address INET NULL,
    user_agent TEXT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, guest_link_id)
        REFERENCES core.guest_links (tenant_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE
);

CREATE INDEX idx_core_guest_sessions_link_active
    ON core.guest_sessions (tenant_id, guest_link_id)
    WHERE revoked_at IS NULL;

-- ============================================================================
-- Forced Row-Level Security (ADR-01 / ADR-02 / ADR-07 / EM-34)
-- ============================================================================

-- core.tenant_secrets: agency/api_client only, zero client_user/guest_token access, zero preview writes.
ALTER TABLE core.tenant_secrets ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.tenant_secrets FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_secrets_tenant_isolation ON core.tenant_secrets
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY tenant_secrets_actor_guard ON core.tenant_secrets
    AS RESTRICTIVE FOR ALL
    USING (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'))
    WITH CHECK (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY tenant_secrets_block_preview_insert ON core.tenant_secrets
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY tenant_secrets_block_preview_update ON core.tenant_secrets
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY tenant_secrets_block_preview_delete ON core.tenant_secrets
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

-- core.guest_links: agency/api_client manage; client_user blocked; guest_token read-only for own resource.
ALTER TABLE core.guest_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.guest_links FORCE ROW LEVEL SECURITY;

CREATE POLICY guest_links_tenant_isolation ON core.guest_links
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY guest_links_actor_select ON core.guest_links
    AS RESTRICTIVE FOR SELECT
    USING (
        CASE current_setting('app.actor_type', true)
            WHEN 'agency_member' THEN true
            WHEN 'api_client' THEN true
            WHEN 'guest_token' THEN
                party_id = NULLIF(current_setting('app.current_party_id', true), '')::uuid
                AND resource_id = NULLIF(current_setting('app.current_resource_id', true), '')::uuid
                AND module_id = NULLIF(current_setting('app.guest_module_id', true), '')
            ELSE false
        END
    );

CREATE POLICY guest_links_actor_insert ON core.guest_links
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY guest_links_actor_update ON core.guest_links
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY guest_links_actor_delete ON core.guest_links
    AS RESTRICTIVE FOR DELETE
    USING (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY guest_links_block_preview_insert ON core.guest_links
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY guest_links_block_preview_update ON core.guest_links
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY guest_links_block_preview_delete ON core.guest_links
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

-- core.guest_sessions: managed by Core; client_user blocked; guest_token read-only for own resource.
ALTER TABLE core.guest_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.guest_sessions FORCE ROW LEVEL SECURITY;

CREATE POLICY guest_sessions_tenant_isolation ON core.guest_sessions
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY guest_sessions_actor_select ON core.guest_sessions
    AS RESTRICTIVE FOR SELECT
    USING (
        CASE current_setting('app.actor_type', true)
            WHEN 'agency_member' THEN true
            WHEN 'api_client' THEN true
            WHEN 'guest_token' THEN
                party_id = NULLIF(current_setting('app.current_party_id', true), '')::uuid
                AND resource_id = NULLIF(current_setting('app.current_resource_id', true), '')::uuid
                AND module_id = NULLIF(current_setting('app.guest_module_id', true), '')
            ELSE false
        END
    );

CREATE POLICY guest_sessions_actor_insert ON core.guest_sessions
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY guest_sessions_actor_update ON core.guest_sessions
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY guest_sessions_actor_delete ON core.guest_sessions
    AS RESTRICTIVE FOR DELETE
    USING (current_setting('app.actor_type', true) IN ('agency_member', 'api_client'));

CREATE POLICY guest_sessions_block_preview_insert ON core.guest_sessions
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY guest_sessions_block_preview_update ON core.guest_sessions
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY guest_sessions_block_preview_delete ON core.guest_sessions
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');
