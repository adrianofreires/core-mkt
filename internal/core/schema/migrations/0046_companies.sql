-- EM-102: the companies with which the agency signs contracts, and who answers for each one. The Core knows no country,
-- so the numbers are texts that a Country Pack checks. The rows of core.legal_identifiers without a party, which nothing
-- fills in, stay as they are.

CREATE TABLE core.companies (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (LENGTH(name) BETWEEN 1 AND 160), -- the trade name, by which the team knows it
    legal_name TEXT NOT NULL CHECK (LENGTH(legal_name) BETWEEN 1 AND 160),
    country_code TEXT NOT NULL DEFAULT '' CHECK (country_code ~ '^([A-Z]{2})?$'),
    document TEXT NOT NULL DEFAULT '' CHECK (LENGTH(document) <= 40),
    -- [{"name": "Municipal registration", "number": "123"}]
    records JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(records) = 'array'),
    email TEXT NOT NULL DEFAULT '' CHECK (LENGTH(email) <= 254),
    phone TEXT NOT NULL DEFAULT '' CHECK (LENGTH(phone) <= 40),
    street TEXT NOT NULL DEFAULT '',
    number TEXT NOT NULL DEFAULT '',
    extra TEXT NOT NULL DEFAULT '',
    district TEXT NOT NULL DEFAULT '',
    city TEXT NOT NULL DEFAULT '',
    region TEXT NOT NULL DEFAULT '',
    postal_code TEXT NOT NULL DEFAULT '',
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    archived_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE (tenant_id, id),
    CONSTRAINT companies_default_in_use CHECK (NOT is_default OR archived_at IS NULL)
);
CREATE UNIQUE INDEX idx_core_companies_default ON core.companies (tenant_id) WHERE is_default;

-- Who answers for a company. Most of it is personal data, which goes into the text of the contracts.
CREATE TABLE core.company_signers (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    company_id UUID NOT NULL,
    membership_id UUID NULL, -- empty for whoever has no account in the team
    name TEXT NOT NULL CHECK (LENGTH(name) BETWEEN 1 AND 160),
    position TEXT NOT NULL DEFAULT '' CHECK (LENGTH(position) <= 160),
    email TEXT NOT NULL DEFAULT '' CHECK (LENGTH(email) <= 254),
    signs BOOLEAN NOT NULL DEFAULT TRUE, -- already chosen in a new contract
    signs_until DATE NULL,
    document TEXT NOT NULL DEFAULT '' CHECK (LENGTH(document) <= 40),
    identity_card TEXT NOT NULL DEFAULT '' CHECK (LENGTH(identity_card) <= 40),
    identity_issuer TEXT NOT NULL DEFAULT '' CHECK (LENGTH(identity_issuer) <= 40),
    nationality TEXT NOT NULL DEFAULT '' CHECK (LENGTH(nationality) <= 160),
    marital_status TEXT NOT NULL DEFAULT '' CHECK (LENGTH(marital_status) <= 160),
    profession TEXT NOT NULL DEFAULT '' CHECK (LENGTH(profession) <= 160),
    address TEXT NOT NULL DEFAULT '' CHECK (LENGTH(address) <= 300),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    FOREIGN KEY (tenant_id, company_id) REFERENCES core.companies (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (membership_id)
);
CREATE INDEX idx_core_company_signers_company ON core.company_signers (tenant_id, company_id, id);
-- The same person is not twice in a company.
CREATE UNIQUE INDEX idx_core_company_signers_member ON core.company_signers (tenant_id, company_id, membership_id) WHERE membership_id IS NOT NULL;

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['companies', 'company_signers']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
        -- The Core first checks that the person manages the agency, and only then reads or writes as the system.
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_system', tbl);
    END LOOP;
END
$$;
