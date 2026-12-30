-- EM-103: the services that the agency sells, with the price that each one usually has. A contract keeps a copy of what
-- it took from here, so a change to the catalog never reaches one that exists.

CREATE TABLE core.services (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (LENGTH(name) BETWEEN 1 AND 160),
    includes TEXT NOT NULL DEFAULT '' CHECK (LENGTH(includes) <= 2000),
    excludes TEXT NOT NULL DEFAULT '' CHECK (LENGTH(excludes) <= 2000),
    term TEXT NOT NULL DEFAULT '' CHECK (LENGTH(term) <= 160), -- in words, such as "10 working days"
    needs TEXT NOT NULL DEFAULT '' CHECK (LENGTH(needs) <= 2000), -- what the client has to give first
    bill TEXT NOT NULL CHECK (bill IN ('month', 'once', 'share')),
    money TEXT NOT NULL DEFAULT 'agency' CHECK (money IN ('agency', 'others')), -- of others: never revenue of the agency
    price BIGINT NOT NULL DEFAULT 0 CHECK (price BETWEEN 0 AND 1000000000000),
    currency CHAR(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    percent INTEGER NOT NULL DEFAULT 0 CHECK (percent BETWEEN 0 AND 10000), -- in hundredths, only of a commission
    base TEXT NOT NULL DEFAULT '' CHECK (LENGTH(base) <= 160),
    removed_at TIMESTAMPTZ NULL, -- out of the choices, but not of the contracts that have it
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE (tenant_id, id),
    CONSTRAINT services_commission CHECK ((bill = 'share') = (percent > 0) AND (bill <> 'share' OR (price = 0 AND money = 'agency')))
);
CREATE UNIQUE INDEX idx_core_services_name ON core.services (tenant_id, LOWER(name)) WHERE removed_at IS NULL;

ALTER TABLE core.services ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.services FORCE ROW LEVEL SECURITY;
CREATE POLICY services_block_preview_insert ON core.services AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY services_block_preview_update ON core.services AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY services_block_preview_delete ON core.services AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
-- Prices are not for everybody, so the Core first checks who asks, and only then reads or writes as the system.
CREATE POLICY services_system ON core.services FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

INSERT INTO core.permissions (key, module_id, actor_scope, description_key, is_dangerous)
VALUES ('core.services.manage', 'core', 'agency', 'core.permissions.services_manage', FALSE);

-- Only the owners of the agencies that exist, who decide about the others. FORCE RLS also hides rows from erp_migrator.
ALTER TABLE core.roles NO FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions NO FORCE ROW LEVEL SECURITY;
INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
SELECT r.tenant_id, r.id, 'core.services.manage', 'agency'
FROM core.roles r
WHERE r.actor_scope = 'agency' AND r.deleted_at IS NULL AND r.is_system
ON CONFLICT DO NOTHING;
ALTER TABLE core.roles FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions FORCE ROW LEVEL SECURITY;
