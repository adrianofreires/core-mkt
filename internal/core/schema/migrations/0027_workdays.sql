-- EM-77: the days on which each agency works, its holidays, and after how many hours in one day the screen asks
-- whether they are right. Modules read none of it: they ask sdk.Tx.Calendar (EM-74).

ALTER TABLE core.tenants
    -- From 0 on Monday to 6 on Sunday, as in sdk.RepeatRule. A country may rest on Friday and Saturday.
    ADD COLUMN work_days SMALLINT[] NOT NULL DEFAULT '{0,1,2,3,4}'
        CHECK (CARDINALITY(work_days) BETWEEN 1 AND 7 AND work_days <@ '{0,1,2,3,4,5,6}'::SMALLINT[]),
    -- 0 never asks.
    ADD COLUMN long_day_hours SMALLINT NOT NULL DEFAULT 12 CHECK (long_day_hours BETWEEN 0 AND 23);

-- As in 0007, erp_app changes only some columns of the agency.
GRANT UPDATE (work_days, long_day_hours) ON core.tenants TO erp_app;

CREATE TABLE core.holidays (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (CHAR_LENGTH(name) BETWEEN 1 AND 80),
    first_day DATE NOT NULL,
    last_day DATE NOT NULL,
    -- On the same dates of every year.
    yearly BOOLEAN NOT NULL DEFAULT false,
    -- The module that brought it, or empty for one that somebody typed.
    source TEXT NOT NULL DEFAULT '' CHECK (source ~ '^([a-z][a-z0-9_]{0,62})?$'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    CHECK (last_day - first_day BETWEEN 0 AND 59)
);
CREATE INDEX idx_core_holidays_tenant ON core.holidays (tenant_id, first_day);

ALTER TABLE core.holidays ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.holidays FORCE ROW LEVEL SECURITY;
CREATE POLICY holidays_block_preview_insert ON core.holidays AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY holidays_block_preview_update ON core.holidays AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY holidays_block_preview_delete ON core.holidays AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());

-- Everyone in the agency counts on them, and only whoever sees the whole agency changes them.
CREATE POLICY holidays_select ON core.holidays
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'));
CREATE POLICY holidays_write ON core.holidays
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());
