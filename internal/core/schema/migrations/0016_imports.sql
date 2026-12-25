-- ADR-03 / EM-62: what each person brought from a file, to be able to take it back for some days.

CREATE TABLE core.imports (
    id UUID PRIMARY KEY, -- the browser chooses it, so that a request sent twice imports once
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    list_key TEXT NOT NULL CHECK (LENGTH(TRIM(list_key)) > 0), -- such as projects.task
    file_name TEXT NOT NULL CHECK (LENGTH(file_name) BETWEEN 1 AND 200),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    undone_at TIMESTAMPTZ NULL,
    UNIQUE (tenant_id, id, membership_id),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_imports_person ON core.imports (tenant_id, membership_id, created_at);

-- The records that came, also those of other kinds, such as a client that did not exist.
CREATE TABLE core.import_records (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    import_id UUID NOT NULL,
    membership_id UUID NOT NULL,
    list_key TEXT NOT NULL CHECK (LENGTH(TRIM(list_key)) > 0),
    record_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, import_id, list_key, record_id),
    FOREIGN KEY (tenant_id, import_id, membership_id) REFERENCES core.imports (tenant_id, id, membership_id) ON DELETE CASCADE
);

-- After an import, PostgreSQL still believes that the tables are almost empty, until it counts them on its own
-- a minute or more later. Until then it may compare each new record with every other, which takes minutes. Only
-- the owner of a table may count it, so the application asks for the tables of clients and of one module.
CREATE FUNCTION core.count_after_import(module_schema TEXT) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS
$$
DECLARE
    found RECORD;
BEGIN
    FOR found IN
        SELECT t.schemaname, t.tablename FROM pg_catalog.pg_tables t
        WHERE t.tableowner = current_user AND (
            t.schemaname = 'core' AND t.tablename IN ('import_records', 'legal_identifiers', 'parties', 'party_relationships', 'party_roles', 'tag_links')
            OR t.schemaname = module_schema AND (t.schemaname LIKE 'mod\_%' OR t.schemaname LIKE 'pack\_%'))
        ORDER BY t.schemaname, t.tablename -- two imports at once wait for each other in the same order
    LOOP
        EXECUTE format('ANALYZE %I.%I', found.schemaname, found.tablename);
    END LOOP;
END
$$;
REVOKE ALL ON FUNCTION core.count_after_import(TEXT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION core.count_after_import(TEXT) TO erp_app;

-- Only who imported sees it, and not even an owner, because the name of a file may tell too much.

ALTER TABLE core.imports ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.imports FORCE ROW LEVEL SECURITY;
CREATE POLICY imports_block_preview_insert ON core.imports AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY imports_block_preview_update ON core.imports AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY imports_block_preview_delete ON core.imports AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY imports_person ON core.imports
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id());

ALTER TABLE core.import_records ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.import_records FORCE ROW LEVEL SECURITY;
CREATE POLICY import_records_block_preview_insert ON core.import_records AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY import_records_block_preview_update ON core.import_records AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY import_records_block_preview_delete ON core.import_records AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY import_records_person ON core.import_records
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id());
