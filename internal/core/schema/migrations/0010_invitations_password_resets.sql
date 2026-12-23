-- ADR-01 / ADR-02 / EM-49: links that arrive by e-mail. Only the hash of each token is stored.

CREATE TABLE core.invitations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    email TEXT NOT NULL CHECK (email = LOWER(TRIM(email)) AND LENGTH(email) > 0),
    actor_type TEXT NOT NULL CHECK (actor_type IN ('agency_member', 'client_user')),
    actor_scope TEXT NOT NULL CHECK (actor_scope IN ('agency', 'portal')),
    party_id UUID NULL,
    role_id UUID NOT NULL,
    data_scope TEXT NOT NULL CHECK (data_scope IN ('all', 'assigned_accounts', 'assigned_records', 'own_only')),
    -- NULL until the worker writes the e-mail, which is the only place that ever holds the token.
    token_hash TEXT NULL UNIQUE,
    sent_at TIMESTAMPTZ NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    accepted_at TIMESTAMPTZ NULL,
    revoked_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    CHECK (
        (actor_type = 'agency_member' AND actor_scope = 'agency' AND party_id IS NULL)
        OR (actor_type = 'client_user' AND actor_scope = 'portal' AND party_id IS NOT NULL)
    ),
    FOREIGN KEY (tenant_id, role_id, actor_scope)
        REFERENCES core.roles (tenant_id, id, actor_scope)
        ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE
);

-- One open invitation per person: a new e-mail renews it instead of adding another.
CREATE UNIQUE INDEX idx_core_invitations_open
    ON core.invitations (tenant_id, email, actor_type, party_id) NULLS NOT DISTINCT
    WHERE accepted_at IS NULL AND revoked_at IS NULL;

-- One link per person and agency: a new request replaces the link, and using it removes the row.
CREATE TABLE core.password_resets (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, user_id)
);

ALTER TABLE core.invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.invitations FORCE ROW LEVEL SECURITY;
ALTER TABLE core.password_resets ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.password_resets FORCE ROW LEVEL SECURITY;

CREATE POLICY invitations_access ON core.invitations
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND (core.rls_actor() = 'system' OR core.rls_is_full_agency()))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND (core.rls_actor() = 'system' OR core.rls_is_full_agency()));

-- Invitations are revoked, never erased.
REVOKE DELETE ON core.invitations FROM erp_app;

-- Core authentication only, and only for people of the current agency.
CREATE POLICY password_resets_system ON core.password_resets
    FOR ALL TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND core.rls_actor() = 'system'
        AND EXISTS (
            SELECT 1 FROM core.memberships m
            WHERE m.tenant_id = core.password_resets.tenant_id AND m.user_id = core.password_resets.user_id
        )
    );

CREATE POLICY invitations_block_preview_insert ON core.invitations
    AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY invitations_block_preview_update ON core.invitations
    AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY password_resets_block_preview_insert ON core.password_resets
    AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY password_resets_block_preview_update ON core.password_resets
    AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY password_resets_block_preview_delete ON core.password_resets
    AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
