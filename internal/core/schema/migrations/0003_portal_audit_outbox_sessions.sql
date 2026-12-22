-- M1.1 (ADR-01 / ADR-02 / ADR-06 / ADR-07 / EM-04 / EM-24 / EM-30 / EM-34)
-- Block D & F: Portal transparency policies, append-only audit logs, transactional outbox, and user sessions.

-- Global catalog of closed-by-default Client Portal policies declared by Core and modules.
CREATE TABLE core.portal_policy_definitions (
    policy_key TEXT PRIMARY KEY,
    module_id TEXT NOT NULL,
    default_enabled BOOLEAN NOT NULL DEFAULT FALSE
        CHECK (default_enabled = FALSE),
    description_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Per-tenant (party_id IS NULL) and per-client-account (party_id IS NOT NULL) portal policy overrides.
CREATE TABLE core.portal_policy_values (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    policy_key TEXT NOT NULL REFERENCES core.portal_policy_definitions(policy_key) ON DELETE RESTRICT,
    party_id UUID NULL,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE NULLS NOT DISTINCT (tenant_id, policy_key, party_id),
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE
);

-- Append-only audit log (impersonator_user_id is never exposed to portal/client actors).
CREATE TABLE core.audit_logs (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    actor_type TEXT NOT NULL
        CHECK (actor_type IN ('agency_member', 'client_user', 'guest_token', 'api_client', 'system')),
    actor_user_id UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    guest_link_id UUID NULL,
    impersonator_user_id UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    is_preview BOOLEAN NOT NULL DEFAULT FALSE,
    action TEXT NOT NULL CHECK (LENGTH(TRIM(action)) > 0),
    module_id TEXT NOT NULL DEFAULT 'core',
    entity_type TEXT NOT NULL,
    entity_id UUID NULL,
    request_id TEXT NULL,
    ip_address INET NULL,
    diff_redacted JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX idx_core_audit_logs_tenant_occurred ON core.audit_logs (tenant_id, occurred_at DESC);

-- Transactional Outbox for cross-module domain events and webhook fan-out (SKIP LOCKED).
CREATE TABLE core.outbox_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    event_name TEXT NOT NULL CHECK (LENGTH(TRIM(event_name)) > 0),
    module_id TEXT NOT NULL DEFAULT 'core',
    aggregate_type TEXT NOT NULL,
    aggregate_id UUID NOT NULL,
    party_id UUID NULL,
    idempotency_key TEXT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'processing', 'dispatched', 'failed', 'dead_letter')),
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    attempts INT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error TEXT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ NULL,
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE SET NULL
);

CREATE INDEX idx_core_outbox_pending ON core.outbox_events (available_at, id) WHERE status = 'pending';
CREATE INDEX idx_core_outbox_tenant_created ON core.outbox_events (tenant_id, created_at DESC);

-- Active session registry supporting device listing, Step-Up Auth, SSO expiry, and immediate revocation (EM-30).
CREATE TABLE core.user_sessions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    membership_id UUID NULL,
    actor_type TEXT NOT NULL CHECK (actor_type IN ('agency_member', 'client_user')),
    party_id UUID NULL,
    hostname TEXT NOT NULL CHECK (hostname = LOWER(hostname) AND LENGTH(TRIM(hostname)) > 0),
    token_hash TEXT NOT NULL UNIQUE,
    is_preview BOOLEAN NOT NULL DEFAULT FALSE,
    impersonator_user_id UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    auth_method TEXT NOT NULL DEFAULT 'password'
        CHECK (auth_method IN ('password', 'sso_oidc', 'handoff_preview')),
    step_up_verified_at TIMESTAMPTZ NULL,
    ip_address INET NULL,
    user_agent TEXT NULL,
    last_active_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, membership_id)
        REFERENCES core.memberships (tenant_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE
);

CREATE INDEX idx_core_user_sessions_tenant_user_active
    ON core.user_sessions (tenant_id, user_id)
    WHERE revoked_at IS NULL;

-- ============================================================================
-- Forced Row-Level Security (ADR-01 / ADR-02 / ADR-07 / EM-34)
-- ============================================================================

-- core.portal_policy_values
ALTER TABLE core.portal_policy_values ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.portal_policy_values FORCE ROW LEVEL SECURITY;

CREATE POLICY portal_policy_values_tenant_isolation ON core.portal_policy_values
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY portal_policy_values_block_preview_insert ON core.portal_policy_values
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY portal_policy_values_block_preview_update ON core.portal_policy_values
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY portal_policy_values_block_preview_delete ON core.portal_policy_values
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

-- core.audit_logs (append-only: SELECT restricted to agency_member/api_client, INSERT allowed for tenant, zero UPDATE/DELETE)
ALTER TABLE core.audit_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.audit_logs FORCE ROW LEVEL SECURITY;

CREATE POLICY audit_logs_select ON core.audit_logs
    AS PERMISSIVE FOR SELECT
    USING (
        tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        AND current_setting('app.actor_type', true) IN ('agency_member', 'api_client')
    );

CREATE POLICY audit_logs_insert ON core.audit_logs
    AS PERMISSIVE FOR INSERT
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- core.outbox_events (Portal Preview must never emit activity/webhook events)
ALTER TABLE core.outbox_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.outbox_events FORCE ROW LEVEL SECURITY;

CREATE POLICY outbox_events_tenant_isolation ON core.outbox_events
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY outbox_events_block_preview_insert ON core.outbox_events
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY outbox_events_block_preview_update ON core.outbox_events
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY outbox_events_block_preview_delete ON core.outbox_events
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

-- core.user_sessions
ALTER TABLE core.user_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.user_sessions FORCE ROW LEVEL SECURITY;

CREATE POLICY user_sessions_tenant_isolation ON core.user_sessions
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
