-- ADR-02 / EM-52: clients and their contacts.
--
-- Both are core.parties. A client has the role "client"; a contact is a person with a "contact_of"
-- relationship to a client, and is as visible as that client.

-- What a party is to the agency.
CREATE TABLE core.party_roles (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    role_type TEXT NOT NULL CHECK (role_type IN ('client', 'supplier', 'contractor', 'partner', 'lead')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, party_id, role_type),
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE
);

-- "source is <relation_type> target": Maria is contact_of Acme.
CREATE TABLE core.party_relationships (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    source_party_id UUID NOT NULL,
    target_party_id UUID NOT NULL CHECK (target_party_id <> source_party_id),
    relation_type TEXT NOT NULL CHECK (relation_type IN ('contact_of', 'subsidiary_of', 'billing_entity_for')),
    job_title TEXT NULL CHECK (job_title IS NULL OR LENGTH(TRIM(job_title)) > 0), -- of a contact, at this client
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, source_party_id, target_party_id, relation_type),
    FOREIGN KEY (tenant_id, source_party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, target_party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE
);

CREATE INDEX idx_core_party_relationships_target ON core.party_relationships (tenant_id, target_party_id, relation_type);

-- Whoever could change the two ends would reach any contact by tying it to a client of theirs.
REVOKE UPDATE ON core.party_relationships FROM erp_app;
GRANT UPDATE (job_title, updated_at, updated_by) ON core.party_relationships TO erp_app;

-- Every party that existed before was a client account. FORCE RLS would hide them from the owner.
ALTER TABLE core.parties NO FORCE ROW LEVEL SECURITY;

INSERT INTO core.party_roles (tenant_id, party_id, role_type, created_at, created_by)
SELECT tenant_id, id, 'client', created_at, created_by FROM core.parties;

ALTER TABLE core.parties FORCE ROW LEVEL SECURITY;

-- Clients are listed by name, a page at a time.
CREATE INDEX idx_core_parties_tenant_name ON core.parties (tenant_id, LOWER(display_name), id) WHERE deleted_at IS NULL;

-- Text without case or accents, so that "joao" finds "João".
CREATE FUNCTION core.search_text(value TEXT) RETURNS TEXT LANGUAGE sql IMMUTABLE PARALLEL SAFE AS
$$ SELECT REGEXP_REPLACE(NORMALIZE(LOWER(COALESCE(value, '')), NFD), '[\u0300-\u036f]', '', 'g') $$;

-- ============================================================================
-- Forced Row-Level Security (EM-38 / EM-41)
-- ============================================================================

ALTER TABLE core.party_roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.party_roles FORCE ROW LEVEL SECURITY;
ALTER TABLE core.party_relationships ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.party_relationships FORCE ROW LEVEL SECURITY;

-- Applies to every command, on top of the policies below. It repeats the scopes of parties_scope
-- instead of asking core.parties, whose policy reads this table: PostgreSQL refuses policies that
-- depend on each other.
CREATE POLICY party_relationships_scope ON core.party_relationships
    AS RESTRICTIVE FOR ALL TO erp_app
    USING (
        CASE
            WHEN core.rls_actor() = 'system' THEN true
            WHEN core.rls_actor() IN ('agency_member', 'api_client') THEN
                CASE core.rls_data_scope()
                    WHEN 'all' THEN true
                    WHEN 'own_only' THEN created_by = core.rls_user_id()
                    WHEN 'assigned_accounts' THEN EXISTS (
                        SELECT 1 FROM core.party_assignments pa
                        WHERE pa.tenant_id = core.party_relationships.tenant_id
                          AND pa.party_id = core.party_relationships.target_party_id
                          AND pa.membership_id = core.rls_membership_id()
                    )
                    WHEN 'assigned_records' THEN created_by = core.rls_user_id() OR EXISTS (
                        SELECT 1 FROM core.party_assignments pa
                        WHERE pa.tenant_id = core.party_relationships.tenant_id
                          AND pa.party_id = core.party_relationships.target_party_id
                          AND pa.membership_id = core.rls_membership_id()
                    )
                    ELSE false
                END
            ELSE false
        END
    );

CREATE POLICY party_relationships_select ON core.party_relationships
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id());

CREATE POLICY party_relationships_update ON core.party_relationships
    FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client'))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client'));

-- Only the Core creates and removes them, after checking that the person sees the client.
CREATE POLICY party_relationships_system ON core.party_relationships
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

CREATE POLICY party_roles_select ON core.party_roles
    FOR SELECT TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND CASE
            WHEN core.rls_actor() = 'system' THEN true
            WHEN core.rls_actor() IN ('agency_member', 'api_client') THEN EXISTS (
                SELECT 1 FROM core.parties p
                WHERE p.tenant_id = core.party_roles.tenant_id AND p.id = core.party_roles.party_id
            )
            ELSE false
        END
    );

CREATE POLICY party_roles_system_insert ON core.party_roles
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['party_roles', 'party_relationships'] LOOP
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
    END LOOP;
END
$$;

-- As before, plus the contacts of the assigned clients.
DROP POLICY parties_scope ON core.parties;
CREATE POLICY parties_scope ON core.parties
    AS RESTRICTIVE FOR ALL TO erp_app
    USING (
        CASE
            WHEN core.rls_actor() = 'system' THEN true
            WHEN core.rls_actor() IN ('client_user', 'guest_token') THEN
                id = core.rls_party_id() AND visibility = 'client_visible' AND deleted_at IS NULL
            WHEN core.rls_actor() IN ('agency_member', 'api_client') THEN
                CASE
                    WHEN core.rls_data_scope() = 'all' THEN true
                    WHEN core.rls_data_scope() = 'own_only' THEN created_by = core.rls_user_id()
                    WHEN core.rls_data_scope() IN ('assigned_accounts', 'assigned_records') THEN
                        (core.rls_data_scope() = 'assigned_records' AND created_by = core.rls_user_id())
                        OR EXISTS (
                            SELECT 1 FROM core.party_assignments pa
                            WHERE pa.tenant_id = core.parties.tenant_id
                              AND pa.party_id = core.parties.id
                              AND pa.membership_id = core.rls_membership_id()
                        )
                        OR EXISTS ( -- Only the relationships that this person sees.
                            SELECT 1 FROM core.party_relationships r
                            WHERE r.tenant_id = core.parties.tenant_id
                              AND r.source_party_id = core.parties.id
                              AND r.relation_type = 'contact_of'
                        )
                    ELSE false
                END
            ELSE false
        END
    );

-- Someone limited to the assigned clients could not create one, because it is assigned only after it
-- exists. The Core does both, and stores its document, in one transaction. It also deletes a contact who is left without clients.
CREATE POLICY parties_system_insert ON core.parties
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY parties_system_delete ON core.parties
    FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY party_assignments_system_insert ON core.party_assignments
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY legal_identifiers_system_insert ON core.legal_identifiers
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
