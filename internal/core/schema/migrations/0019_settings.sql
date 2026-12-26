-- M3 "Settings" (EM-65): the brand of the agency, and tags of any color.

-- A tag may have any color. The screens calibrate what they write in it, so that it can always be read.
-- The version before this one still runs while this migration does, and reads color_token: that column stays
-- until a later migration drops it, and nothing here uses it anymore.
ALTER TABLE core.tags ADD COLUMN color TEXT NOT NULL DEFAULT '#737373' CHECK (color ~ '^#[0-9A-F]{6}$');

-- FORCE RLS also hides rows from erp_migrator, the owner of the table.
ALTER TABLE core.tags NO FORCE ROW LEVEL SECURITY;
UPDATE core.tags SET color = CASE color_token
    WHEN 'blue' THEN '#2563EB'
    WHEN 'teal' THEN '#0D9488'
    WHEN 'green' THEN '#16A34A'
    WHEN 'amber' THEN '#D97706'
    WHEN 'orange' THEN '#EA580C'
    WHEN 'rose' THEN '#E11D48'
    WHEN 'brown' THEN '#8B5E3C'
    ELSE '#737373'
END;
ALTER TABLE core.tags FORCE ROW LEVEL SECURITY;

-- Two tags that become one, or a tag that goes away, also change the filters that people saved. Only the
-- system does it: still nobody else reads the filters of a person.
CREATE POLICY saved_filters_system ON core.saved_filters
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- The symbol of the agency: a small PNG that the server drew, as in core.party_logos. Its checksum is also
-- in core.tenants.branding, which every request reads, so that only its own address reads the image.
CREATE TABLE core.tenant_logos (
    tenant_id UUID PRIMARY KEY REFERENCES core.tenants(id) ON DELETE CASCADE,
    image BYTEA NOT NULL CHECK (OCTET_LENGTH(image) BETWEEN 1 AND 262144),
    checksum TEXT NOT NULL CHECK (checksum ~ '^[0-9a-f]{64}$'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL
);

ALTER TABLE core.tenant_logos ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.tenant_logos FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_logos_block_preview_insert ON core.tenant_logos AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY tenant_logos_block_preview_update ON core.tenant_logos AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY tenant_logos_block_preview_delete ON core.tenant_logos AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());

-- It is on the sign-in page, which anyone opens: the system shows it there.
CREATE POLICY tenant_logos_select ON core.tenant_logos
    FOR SELECT TO erp_app USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY tenant_logos_write ON core.tenant_logos
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());
