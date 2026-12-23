-- ADR-07 / EM-50: one second factor per person and agency, as with the password (EM-44).

ALTER TABLE core.users DROP COLUMN mfa_enabled;

-- When this session passed the second factor. NULL keeps a person who has one out of every page.
ALTER TABLE core.user_sessions ADD COLUMN second_factor_at TIMESTAMPTZ NULL;

-- The key of the authenticator app, encrypted with the master key of the installation.
CREATE TABLE core.user_second_factors (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    kek_id TEXT NOT NULL CHECK (LENGTH(kek_id) > 0),
    wrapped_dek BYTEA NOT NULL,
    ciphertext BYTEA NOT NULL,
    -- The 30-second step of the last code accepted: that code and the ones before it never work again.
    last_step BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, user_id)
);

-- Only hashes. Using a code removes its row.
CREATE TABLE core.recovery_codes (
    tenant_id UUID NOT NULL,
    user_id UUID NOT NULL,
    code_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, user_id, code_hash),
    FOREIGN KEY (tenant_id, user_id) REFERENCES core.user_second_factors (tenant_id, user_id) ON DELETE CASCADE
);

ALTER TABLE core.user_second_factors ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.user_second_factors FORCE ROW LEVEL SECURITY;
ALTER TABLE core.recovery_codes ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.recovery_codes FORCE ROW LEVEL SECURITY;

-- Core authentication only, and only for people of the current agency.
CREATE POLICY user_second_factors_system ON core.user_second_factors
    FOR ALL TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND core.rls_actor() = 'system'
        AND EXISTS (
            SELECT 1 FROM core.memberships m
            WHERE m.tenant_id = core.user_second_factors.tenant_id AND m.user_id = core.user_second_factors.user_id
        )
    );
CREATE POLICY recovery_codes_system ON core.recovery_codes
    FOR ALL TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND core.rls_actor() = 'system'
        AND EXISTS (
            SELECT 1 FROM core.memberships m
            WHERE m.tenant_id = core.recovery_codes.tenant_id AND m.user_id = core.recovery_codes.user_id
        )
    );

CREATE POLICY user_second_factors_block_preview_insert ON core.user_second_factors
    AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY user_second_factors_block_preview_update ON core.user_second_factors
    AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY user_second_factors_block_preview_delete ON core.user_second_factors
    AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY recovery_codes_block_preview_insert ON core.recovery_codes
    AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY recovery_codes_block_preview_update ON core.recovery_codes
    AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY recovery_codes_block_preview_delete ON core.recovery_codes
    AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
