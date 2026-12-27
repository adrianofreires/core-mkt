-- ADR-02 / ADR-03 / EM-67: modules that are a fixed part of the system, and what clients and contacts had
-- before each change.

-- A fixed module is on in every agency, which cannot turn it off. erp:migrate writes it from modules.yaml.
ALTER TABLE core.permissions ADD COLUMN always_on BOOLEAN NOT NULL DEFAULT FALSE;

-- The audit trail outlives a client and nobody can erase it, so it has only the names of the fields. The
-- values are here, and leave with the client or the contact when someone deletes them for good.
CREATE TABLE core.party_changes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    client_id UUID NULL, -- of a contact: the client whose page the person used
    changes JSONB NOT NULL CHECK (jsonb_typeof(changes) = 'object'), -- {"phone": {"from": "…", "to": "…"}}
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id) ON DELETE SET NULL (client_id)
);
CREATE INDEX idx_core_party_changes_party ON core.party_changes (tenant_id, party_id, id DESC);
CREATE INDEX idx_core_party_changes_client ON core.party_changes (tenant_id, client_id) WHERE client_id IS NOT NULL;
REVOKE UPDATE, DELETE ON core.party_changes FROM erp_app;

ALTER TABLE core.party_changes ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.party_changes FORCE ROW LEVEL SECURITY;
CREATE POLICY party_changes_block_preview_insert ON core.party_changes
    AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());

-- As visible as the client or the contact, and never to a client.
CREATE POLICY party_changes_select ON core.party_changes
    FOR SELECT TO erp_app
    USING (
        tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client')
        AND EXISTS (SELECT 1 FROM core.parties p WHERE p.tenant_id = core.party_changes.tenant_id AND p.id = core.party_changes.party_id)
    );
CREATE POLICY party_changes_insert ON core.party_changes
    FOR INSERT TO erp_app
    WITH CHECK (
        tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client')
        AND EXISTS (SELECT 1 FROM core.parties p WHERE p.tenant_id = core.party_changes.tenant_id AND p.id = core.party_changes.party_id)
    );
