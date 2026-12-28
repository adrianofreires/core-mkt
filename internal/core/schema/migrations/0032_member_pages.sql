-- The page of each person of the team (EM-83): what the agency knows about them, their photo, and private notes. The
-- name and the e-mail are of the account of the person, in core.users, which no agency changes.

CREATE TABLE core.member_profiles (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    job_title TEXT NOT NULL DEFAULT '' CHECK (LENGTH(job_title) <= 80),
    phone TEXT NOT NULL DEFAULT '' CHECK (LENGTH(phone) <= 40),
    links TEXT[] NOT NULL DEFAULT '{}' CHECK (
        CARDINALITY(links) <= 8 AND ARRAY_POSITION(links, NULL) IS NULL
        AND ARRAY_TO_STRING(links, ' ') ~ '^(https?://\S+( https?://\S+)*)?$'
    ),
    signature TEXT NOT NULL DEFAULT '' CHECK (LENGTH(signature) <= 1000),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, membership_id),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE core.member_photos (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    image BYTEA NOT NULL CHECK (OCTET_LENGTH(image) BETWEEN 1 AND 262144),
    checksum TEXT NOT NULL CHECK (checksum ~ '^[0-9a-f]{64}$'), -- SHA-256; its address has it
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, membership_id),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);

-- What membership_id wrote about about_id, only for themselves.
CREATE TABLE core.member_notes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    about_id UUID NOT NULL,
    membership_id UUID NOT NULL,
    body TEXT NOT NULL CHECK (LENGTH(body) BETWEEN 1 AND 5000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, about_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_member_notes_author ON core.member_notes (tenant_id, membership_id, about_id, id DESC);
CREATE INDEX idx_core_member_notes_about ON core.member_notes (tenant_id, about_id);

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['member_profiles', 'member_photos', 'member_notes']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
    END LOOP;

    -- As with second factors, the Core decides who reaches whom, and only then reads or writes as the system.
    FOREACH tbl IN ARRAY ARRAY['member_profiles', 'member_photos']
    LOOP
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_system', tbl);
    END LOOP;
END
$$;

CREATE POLICY member_notes_own ON core.member_notes
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id());
-- The notes about someone go away with them. PostgreSQL deletes only rows that it may also read.
CREATE POLICY member_notes_system_select ON core.member_notes
    FOR SELECT TO erp_app USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY member_notes_system_delete ON core.member_notes
    FOR DELETE TO erp_app USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
