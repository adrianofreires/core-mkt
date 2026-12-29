-- ADR-02 / EM-87: the brand of a client, one row for each part of it, so that two people may change two parts at once.
-- Its files are in core.attachments and its custom fields in core.custom_values, both with the key core.brand and the ID
-- of the client. Modules read none of it (EM-74).

CREATE TABLE core.client_brands (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    section TEXT NOT NULL CHECK (section IN ('logos', 'rules', 'colors', 'fonts', 'style', 'voice', 'more')),
    content JSONB NOT NULL,
    -- What was there before the last change, which the person may take back.
    before JSONB NULL,
    -- Each change adds one: whoever saves says which one they saw.
    revision INT NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL,
    PRIMARY KEY (tenant_id, party_id, section),
    CHECK (OCTET_LENGTH(content::text) <= 4194304),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, updated_by) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (updated_by)
);

ALTER TABLE core.client_brands ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.client_brands FORCE ROW LEVEL SECURITY;
CREATE POLICY client_brands_block_preview_insert ON core.client_brands AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY client_brands_block_preview_update ON core.client_brands AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY client_brands_block_preview_delete ON core.client_brands AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
-- Also whoever works on a task of the client reads its brand, and only the module knows who that is. So the Core asks
-- first, as the person, and then works as the system.
CREATE POLICY client_brands_system ON core.client_brands
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
