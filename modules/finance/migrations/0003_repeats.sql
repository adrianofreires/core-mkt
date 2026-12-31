-- Expenses that come back every month or every year. Each time is an entry of its own, so that what was paid never changes
-- when the next ones do.

CREATE TABLE repeats (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    entry_id UUID NOT NULL, -- the last one that exists, which the next one copies
    months SMALLINT NOT NULL CHECK (months IN (1, 12)),
    day SMALLINT NOT NULL CHECK (day BETWEEN 1 AND 31), -- what is due on the 31st comes back to it after February
    base DATE NOT NULL, -- the day that the rule gave to the last one, which somebody may have put off
    lag SMALLINT NOT NULL DEFAULT 0, -- the months from that of the money to that of the work
    until DATE NULL,
    born_on DATE NULL, -- when the next one is created, or nothing after the last one
    set_by UUID NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, entry_id),
    FOREIGN KEY (tenant_id, entry_id) REFERENCES entries (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, set_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_repeats_born ON repeats (tenant_id, born_on) WHERE born_on IS NOT NULL;
ALTER TABLE repeats ENABLE ROW LEVEL SECURITY;
ALTER TABLE repeats FORCE ROW LEVEL SECURITY;

ALTER TABLE entries
    ADD COLUMN series_id UUID NULL,
    ADD CONSTRAINT entries_series_check CHECK (series_id IS NULL OR kind = 'out'),
    ADD CONSTRAINT entries_series_fkey FOREIGN KEY (tenant_id, series_id) REFERENCES repeats (tenant_id, id) ON DELETE SET NULL (series_id);
CREATE INDEX idx_entries_series ON entries (tenant_id, series_id) WHERE series_id IS NOT NULL;

-- Whoever sees one of its entries. Only the module writes them, after it let the person write the entry.
CREATE POLICY repeats_select ON repeats FOR SELECT TO erp_app
    USING (core.rls_actor() = 'system' OR EXISTS (SELECT 1 FROM entries e WHERE e.tenant_id = repeats.tenant_id AND e.series_id = repeats.id));
CREATE POLICY repeats_insert ON repeats FOR INSERT TO erp_app WITH CHECK (core.rls_actor() = 'system');
CREATE POLICY repeats_update ON repeats FOR UPDATE TO erp_app USING (core.rls_actor() = 'system') WITH CHECK (core.rls_actor() = 'system');
CREATE POLICY repeats_delete ON repeats FOR DELETE TO erp_app USING (core.rls_actor() = 'system');

-- The next one is created by the system, in the name of who made the expense repeat.
DROP POLICY entries_insert ON entries;
CREATE POLICY entries_insert ON entries FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND (bill_on IS NULL AND core.rls_in_scope(client_id, created_by, ARRAY[]::uuid[])
        OR (bill_on IS NOT NULL OR series_id IS NOT NULL) AND core.rls_actor() = 'system'));
