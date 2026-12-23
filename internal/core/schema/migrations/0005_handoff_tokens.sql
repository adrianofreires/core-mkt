-- M1.3 (ADR-01 / ADR-02 / EM-04 / EM-34)
-- Single-use, short-lived cross-domain handoff tokens for Portal Preview.

CREATE TABLE core.handoff_tokens (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    impersonator_user_id UUID NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    impersonator_membership_id UUID NOT NULL,
    target_user_id UUID NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    target_membership_id UUID NOT NULL,
    target_party_id UUID NOT NULL,
    target_hostname TEXT NOT NULL
        CHECK (target_hostname = LOWER(target_hostname) AND LENGTH(TRIM(target_hostname)) > 0),
    return_path TEXT NOT NULL DEFAULT '/portal'
        CHECK (return_path LIKE '/portal%' AND return_path NOT LIKE '//%'),
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, impersonator_membership_id)
        REFERENCES core.memberships (tenant_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, target_membership_id)
        REFERENCES core.memberships (tenant_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, target_party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE
);

CREATE INDEX idx_core_handoff_tokens_active
    ON core.handoff_tokens (tenant_id, expires_at)
    WHERE consumed_at IS NULL;

-- ============================================================================
-- Forced Row-Level Security (ADR-01 / ADR-02 / EM-34)
-- ============================================================================

ALTER TABLE core.handoff_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.handoff_tokens FORCE ROW LEVEL SECURITY;

CREATE POLICY handoff_tokens_tenant_isolation ON core.handoff_tokens
    AS PERMISSIVE FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- Preview sessions must never issue, modify, or chain handoff tokens.
CREATE POLICY handoff_tokens_block_preview_insert ON core.handoff_tokens
    AS RESTRICTIVE FOR INSERT
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY handoff_tokens_block_preview_update ON core.handoff_tokens
    AS RESTRICTIVE FOR UPDATE
    USING (true)
    WITH CHECK (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');

CREATE POLICY handoff_tokens_block_preview_delete ON core.handoff_tokens
    AS RESTRICTIVE FOR DELETE
    USING (COALESCE(NULLIF(current_setting('app.is_preview', true), ''), 'false') <> 'true');
