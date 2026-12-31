-- The areas of the agency, such as Social or Design, to know how much each one spends. An agency without areas has no rows
-- here, and nobody hears of them.

CREATE TABLE areas (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    position INTEGER NOT NULL,
    off BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id)
);
ALTER TABLE areas ENABLE ROW LEVEL SECURITY;
ALTER TABLE areas FORCE ROW LEVEL SECURITY;

CREATE POLICY areas_all ON areas FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system') AND updated_by = core.rls_user_id());

ALTER TABLE entries
    ADD COLUMN area_id UUID NULL,
    ADD CONSTRAINT entries_area_check CHECK (area_id IS NULL OR kind = 'out'),
    ADD CONSTRAINT entries_area_fkey FOREIGN KEY (tenant_id, area_id) REFERENCES areas (tenant_id, id);
CREATE INDEX idx_entries_area ON entries (tenant_id, area_id) WHERE area_id IS NOT NULL;
