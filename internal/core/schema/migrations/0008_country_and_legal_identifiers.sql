-- M1 "Secure foundation" (ADR-02 / EM-43)
--
-- Country-neutral identity for the agency and its clients. Core stores which country a document
-- belongs to and what it is called there; it never validates formats or knows any national rule.
-- Validation, masks, and tax meaning live in Country Packs (pack_<region>).

-- The country drives which Country Pack applies. NULL means "not configured yet".
ALTER TABLE core.tenants
    ADD COLUMN legal_name TEXT NULL CHECK (legal_name IS NULL OR LENGTH(TRIM(legal_name)) > 0),
    ADD COLUMN country_code CHAR(2) NULL CHECK (country_code IS NULL OR country_code ~ '^[A-Z]{2}$');

GRANT UPDATE (legal_name, country_code) ON core.tenants TO erp_app;

-- One row per document: a company may hold a federal, a state, and several municipal registrations,
-- and may be registered in more than one country.
CREATE TABLE core.legal_identifiers (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NULL, -- NULL = the agency itself
    country_code CHAR(2) NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'), -- ISO 3166-1; ZZ = unknown
    region_code TEXT NULL CHECK (region_code IS NULL OR LENGTH(TRIM(region_code)) > 0), -- issuing state or city
    kind TEXT NOT NULL CHECK (kind ~ '^[a-z][a-z0-9_]{1,47}$'), -- named by the Country Pack, e.g. vat, ein, cnpj
    value TEXT NOT NULL CHECK (LENGTH(TRIM(value)) > 0),
    -- Search key without punctuation. Letters are kept: many national identifiers are alphanumeric.
    value_normalized TEXT NOT NULL
        GENERATED ALWAYS AS (UPPER(REGEXP_REPLACE(value, '[[:space:][:punct:]]', '', 'g'))) STORED
        CHECK (value_normalized <> ''),
    is_primary BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE (tenant_id, id),
    UNIQUE NULLS NOT DISTINCT (tenant_id, party_id, country_code, region_code, kind, value_normalized),
    FOREIGN KEY (tenant_id, party_id)
        REFERENCES core.parties (tenant_id, id)
        ON DELETE CASCADE
);

-- At most one primary document per owner and country.
CREATE UNIQUE INDEX idx_core_legal_identifiers_primary
    ON core.legal_identifiers (tenant_id, party_id, country_code) NULLS NOT DISTINCT
    WHERE is_primary;

-- Duplicate detection. Not unique: two client accounts may legitimately share one legal entity.
CREATE INDEX idx_core_legal_identifiers_lookup
    ON core.legal_identifiers (tenant_id, value_normalized);

-- Move the single document of each party. FORCE RLS also hides rows from erp_migrator, the table
-- owner, so without lifting it this copy would silently move nothing.
ALTER TABLE core.parties NO FORCE ROW LEVEL SECURITY;

INSERT INTO core.legal_identifiers (id, tenant_id, party_id, country_code, kind, value, is_primary, created_at)
SELECT
    -- UUIDv7 (ADR-02): millisecond timestamp over the first 48 bits, then version 4 -> 7.
    ENCODE(SET_BIT(SET_BIT(OVERLAY(
        UUID_SEND(gen_random_uuid())
        PLACING SUBSTRING(INT8SEND((EXTRACT(EPOCH FROM clock_timestamp()) * 1000)::BIGINT) FROM 3)
        FROM 1 FOR 6
    ), 52, 1), 53, 1), 'hex')::UUID,
    tenant_id,
    id,
    COALESCE(country_code, 'ZZ'),
    CASE
        WHEN LOWER(TRIM(tax_id_type)) ~ '^[a-z][a-z0-9_]{1,47}$' THEN LOWER(TRIM(tax_id_type))
        ELSE 'unknown'
    END,
    TRIM(tax_id),
    TRUE,
    created_at
FROM core.parties
WHERE REGEXP_REPLACE(COALESCE(tax_id, ''), '[[:space:][:punct:]]', '', 'g') <> '';

ALTER TABLE core.parties FORCE ROW LEVEL SECURITY;

ALTER TABLE core.parties
    DROP COLUMN tax_id,
    DROP COLUMN tax_id_type;

-- ============================================================================
-- Forced Row-Level Security (EM-38 / EM-41)
-- ============================================================================

ALTER TABLE core.legal_identifiers ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.legal_identifiers FORCE ROW LEVEL SECURITY;

-- A document is as visible as its owner. The agency's own documents are for its staff only.
CREATE POLICY legal_identifiers_select ON core.legal_identifiers
    FOR SELECT TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND CASE
            WHEN core.rls_actor() = 'system' THEN true
            WHEN party_id IS NULL THEN
                core.rls_actor() IN ('agency_member', 'api_client') AND core.rls_data_scope() <> ''
            WHEN core.rls_actor() IN ('agency_member', 'api_client', 'client_user') THEN EXISTS (
                SELECT 1 FROM core.parties p
                WHERE p.tenant_id = core.legal_identifiers.tenant_id AND p.id = core.legal_identifiers.party_id
            )
            ELSE false
        END
    );

CREATE POLICY legal_identifiers_write ON core.legal_identifiers
    FOR ALL TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND CASE
            WHEN party_id IS NULL THEN core.rls_is_full_agency()
            WHEN core.rls_actor() IN ('agency_member', 'api_client') THEN EXISTS (
                SELECT 1 FROM core.parties p
                WHERE p.tenant_id = core.legal_identifiers.tenant_id AND p.id = core.legal_identifiers.party_id
            )
            ELSE false
        END
    );

CREATE POLICY legal_identifiers_block_preview_insert ON core.legal_identifiers
    AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY legal_identifiers_block_preview_update ON core.legal_identifiers
    AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY legal_identifiers_block_preview_delete ON core.legal_identifiers
    AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
