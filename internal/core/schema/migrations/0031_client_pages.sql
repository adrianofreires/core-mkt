-- EM-82: groups of clients, the main contact, the address, private notes, and what a new client needs.

-- {"kind": "person", "country": "PT", "required": ["document"]}: how a client starts, and what it has to have.
ALTER TABLE core.tenants ADD COLUMN client_rules JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(client_rules) = 'object');
GRANT UPDATE (client_rules) ON core.tenants TO erp_app;

ALTER TABLE core.parties ADD COLUMN website TEXT NULL CHECK (website ~ '^https?://' AND LENGTH(website) <= 300);

-- The same for every country, each part maybe empty. The country is that of the party, and the Core checks no format.
CREATE TABLE core.party_addresses (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    label TEXT NOT NULL DEFAULT 'main' CHECK (label IN ('main')),
    street TEXT NOT NULL DEFAULT '',
    number TEXT NOT NULL DEFAULT '',
    extra TEXT NOT NULL DEFAULT '',
    district TEXT NOT NULL DEFAULT '',
    city TEXT NOT NULL DEFAULT '',
    region TEXT NOT NULL DEFAULT '',
    postal_code TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, party_id, label),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    CHECK (street || number || extra || district || city || region || postal_code <> '')
);

CREATE TABLE core.client_groups (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) BETWEEN 1 AND 60),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX idx_core_client_groups_name ON core.client_groups (tenant_id, core.search_text(name));

CREATE TABLE core.client_group_links (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    group_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, party_id, group_id),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, group_id) REFERENCES core.client_groups (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_client_group_links_group ON core.client_group_links (tenant_id, group_id);

-- Only the author reads a note, and not even an owner does.
CREATE TABLE core.client_notes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    membership_id UUID NOT NULL,
    body TEXT NOT NULL CHECK (LENGTH(body) BETWEEN 1 AND 5000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_client_notes_author ON core.client_notes (tenant_id, membership_id, party_id, id DESC);

-- Each client with contacts has one main contact.
ALTER TABLE core.party_relationships ADD COLUMN is_primary BOOLEAN NOT NULL DEFAULT FALSE CHECK (NOT is_primary OR relation_type = 'contact_of');

-- FORCE RLS also hides rows from erp_migrator, the owner of the table.
ALTER TABLE core.party_relationships NO FORCE ROW LEVEL SECURITY;
UPDATE core.party_relationships r SET is_primary = TRUE
FROM (
    SELECT DISTINCT ON (tenant_id, target_party_id) tenant_id, target_party_id, source_party_id
    FROM core.party_relationships WHERE relation_type = 'contact_of'
    ORDER BY tenant_id, target_party_id, created_at, source_party_id
) first
WHERE r.relation_type = 'contact_of' AND r.tenant_id = first.tenant_id
  AND r.target_party_id = first.target_party_id AND r.source_party_id = first.source_party_id;
ALTER TABLE core.party_relationships FORCE ROW LEVEL SECURITY;

CREATE UNIQUE INDEX idx_core_party_relationships_primary ON core.party_relationships (tenant_id, target_party_id) WHERE is_primary;
GRANT UPDATE (is_primary) ON core.party_relationships TO erp_app;

-- ============================================================================
-- Forced Row-Level Security
-- ============================================================================

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['party_addresses', 'client_groups', 'client_group_links', 'client_notes']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
    END LOOP;

    -- As visible as the client, and changed by whoever sees it. The Core checks the permission.
    FOREACH tbl IN ARRAY ARRAY['party_addresses', 'client_group_links']
    LOOP
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN (''agency_member'', ''api_client'', ''system'')
                AND EXISTS (SELECT 1 FROM core.parties p WHERE p.tenant_id = core.%I.tenant_id AND p.id = core.%I.party_id))
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN (''agency_member'', ''api_client'', ''system'')
                AND EXISTS (SELECT 1 FROM core.parties p WHERE p.tenant_id = core.%I.tenant_id AND p.id = core.%I.party_id))',
            tbl || '_as_party', tbl, tbl, tbl, tbl, tbl);
    END LOOP;
END
$$;

-- The team chooses among the groups, and only who sees the whole agency changes them.
CREATE POLICY client_groups_select ON core.client_groups
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'));
CREATE POLICY client_groups_write ON core.client_groups
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());

CREATE POLICY client_notes_own ON core.client_notes
    FOR ALL TO erp_app
    USING (
        tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id()
        AND EXISTS (SELECT 1 FROM core.parties p WHERE p.tenant_id = core.client_notes.tenant_id AND p.id = core.client_notes.party_id)
    )
    WITH CHECK (
        tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id()
        AND EXISTS (SELECT 1 FROM core.parties p WHERE p.tenant_id = core.client_notes.tenant_id AND p.id = core.client_notes.party_id)
    );
-- Before it takes an import back, the Core asks whether somebody wrote about a client.
CREATE POLICY client_notes_system ON core.client_notes
    FOR SELECT TO erp_app USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
