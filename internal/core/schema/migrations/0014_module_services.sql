-- ADR-02 / EM-57: what the Core offers to the records of every module: readable codes, tags, the logo
-- of a client, and one definition of what each data scope sees.

-- Who sees a record of a module: the policies of the modules call it, so that a data scope means the
-- same everywhere. A record belongs to a client (or to none), someone created it, and it has a team
-- (core.memberships). Being on the team of a record shows it, except to who sees only their own.
CREATE FUNCTION core.rls_in_scope(client_id UUID, author_id UUID, team UUID[]) RETURNS BOOLEAN LANGUAGE sql STABLE AS
$$
    SELECT core.rls_actor() = 'agency_member' AND CASE core.rls_data_scope()
        WHEN 'all' THEN true
        WHEN 'own_only' THEN $2 = core.rls_user_id()
        WHEN 'assigned_records' THEN $2 = core.rls_user_id() OR core.rls_membership_id() = ANY($3)
        WHEN 'assigned_accounts' THEN core.rls_membership_id() = ANY($3) OR EXISTS (
            SELECT 1 FROM core.party_assignments pa
            WHERE pa.tenant_id = core.rls_tenant_id() AND pa.membership_id = core.rls_membership_id() AND pa.party_id = $1
        )
        ELSE false
    END
$$;

-- Readable codes, such as PRJ-2026-0042 (EM-18). A code never changes, so nobody deletes a sequence.
CREATE TABLE core.sequences (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    scope_key TEXT NOT NULL CHECK (LENGTH(TRIM(scope_key)) > 0), -- such as projects.project
    period_key TEXT NOT NULL, -- the year, or empty for a sequence that never starts again
    prefix_template TEXT NOT NULL, -- {period} stands for period_key
    next_value BIGINT NOT NULL DEFAULT 1 CHECK (next_value > 0),
    padding SMALLINT NOT NULL DEFAULT 4 CHECK (padding BETWEEN 1 AND 12),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, scope_key, period_key)
);
REVOKE DELETE ON core.sequences FROM erp_app;

-- Labels that the whole agency shares. The color is a token of the design system, never a color.
CREATE TABLE core.tags (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    color_token TEXT NOT NULL DEFAULT 'neutral'
        CHECK (color_token IN ('neutral', 'blue', 'teal', 'amber', 'orange', 'rose', 'green', 'brown')),
    visibility TEXT NOT NULL DEFAULT 'internal_only' CHECK (visibility IN ('internal_only', 'client_visible')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX idx_core_tags_name ON core.tags (tenant_id, LOWER(name));

-- Which records have a tag. The Core does not know who sees each record, so a module reads the links
-- only of those that its own policies show.
CREATE TABLE core.tag_links (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    tag_id UUID NOT NULL,
    entity_type TEXT NOT NULL CHECK (LENGTH(TRIM(entity_type)) > 0), -- such as projects.project
    entity_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, entity_type, entity_id, tag_id),
    FOREIGN KEY (tenant_id, tag_id) REFERENCES core.tags (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_tag_links_tag ON core.tag_links (tenant_id, tag_id, entity_type);
REVOKE UPDATE ON core.tag_links FROM erp_app;

-- A small PNG that the server drew from what the agency sent, never the file itself.
CREATE TABLE core.party_logos (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    image BYTEA NOT NULL CHECK (OCTET_LENGTH(image) BETWEEN 1 AND 262144),
    checksum TEXT NOT NULL CHECK (checksum ~ '^[0-9a-f]{64}$'), -- SHA-256; its address has it
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, party_id),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE
);

-- ============================================================================
-- Forced Row-Level Security (EM-38)
-- ============================================================================

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['sequences', 'tags', 'tag_links', 'party_logos'] LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
    END LOOP;
END
$$;

CREATE POLICY sequences_team ON core.sequences
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'));

CREATE POLICY tags_select ON core.tags
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'));
CREATE POLICY tags_insert ON core.tags
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client'));
-- Renaming or deleting a tag reaches records that the person may not see.
CREATE POLICY tags_update ON core.tags
    FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());
CREATE POLICY tags_delete ON core.tags
    FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());

CREATE POLICY tag_links_team ON core.tag_links
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client'))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client'));

-- A logo is as visible as its client. The Core shows it also to who works on a record of that client.
CREATE POLICY party_logos_select ON core.party_logos
    FOR SELECT TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND CASE
            WHEN core.rls_actor() = 'system' THEN true
            WHEN core.rls_actor() IN ('agency_member', 'api_client') THEN EXISTS (
                SELECT 1 FROM core.parties p
                WHERE p.tenant_id = core.party_logos.tenant_id AND p.id = core.party_logos.party_id
            )
            ELSE false
        END
    );
CREATE POLICY party_logos_write ON core.party_logos
    FOR ALL TO erp_app
    USING (
        tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client')
        AND EXISTS (SELECT 1 FROM core.parties p WHERE p.tenant_id = core.party_logos.tenant_id AND p.id = core.party_logos.party_id)
    )
    WITH CHECK (
        tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client')
        AND EXISTS (SELECT 1 FROM core.parties p WHERE p.tenant_id = core.party_logos.tenant_id AND p.id = core.party_logos.party_id)
    );
