-- EM-104: the text of the records that become a document, such as a contract, who signs it, and the letterhead of the
-- agency. A text is of a record of any module, by its key, as a comment is.

-- The text that is there now. A record without a row has none.
CREATE TABLE core.papers (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    body TEXT NOT NULL CHECK (OCTET_LENGTH(body) <= 200000), -- the small HTML of sdk.PaperText
    revision INTEGER NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, record_key, record_id)
);

-- Every text that somebody saved, to compare and to go back. Nobody changes one.
CREATE TABLE core.paper_versions (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    revision INTEGER NOT NULL,
    body TEXT NOT NULL CHECK (OCTET_LENGTH(body) <= 200000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    author_id UUID NOT NULL, -- a membership
    PRIMARY KEY (tenant_id, record_key, record_id, revision),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);

-- Who signs a record, when somebody chose it. Without a row, those that the company and the client usually have.
CREATE TABLE core.paper_signers (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    position INTEGER NOT NULL CHECK (position BETWEEN 0 AND 20),
    side TEXT NOT NULL CHECK (side IN ('agency', 'client', 'witness')),
    -- For the agency, one of core.company_signers, whose data is always read there.
    signer_id UUID NULL,
    -- For the client: of which client, so that another one starts again, and the contact that it is, if there is one.
    party_id UUID NULL,
    contact_id UUID NULL,
    name TEXT NOT NULL DEFAULT '' CHECK (LENGTH(name) <= 160),
    job TEXT NOT NULL DEFAULT '' CHECK (LENGTH(job) <= 160),
    email TEXT NOT NULL DEFAULT '' CHECK (LENGTH(email) <= 254),
    document TEXT NOT NULL DEFAULT '' CHECK (LENGTH(document) <= 40),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, record_key, record_id, position),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, contact_id) REFERENCES core.parties (tenant_id, id) ON DELETE SET NULL (contact_id),
    CONSTRAINT paper_signers_known CHECK (CASE side WHEN 'agency' THEN signer_id IS NOT NULL ELSE LENGTH(name) > 0 END)
);

-- How the documents of an agency look. One without a row has the usual one.
CREATE TABLE core.paper_looks (
    tenant_id UUID PRIMARY KEY REFERENCES core.tenants(id) ON DELETE CASCADE,
    logo BYTEA NULL CHECK (OCTET_LENGTH(logo) BETWEEN 1 AND 1048576), -- a PNG that the server drew, wide or not
    checksum TEXT NOT NULL DEFAULT '' CHECK (checksum ~ '^([0-9a-f]{64})?$'),
    place TEXT NOT NULL DEFAULT 'start' CHECK (place IN ('start', 'center', 'none')),
    every_page BOOLEAN NOT NULL DEFAULT FALSE,
    numbers TEXT NOT NULL DEFAULT 'words' CHECK (numbers IN ('words', 'plain', 'none')),
    justified BOOLEAN NOT NULL DEFAULT TRUE,
    footer TEXT NOT NULL DEFAULT '' CHECK (LENGTH(footer) <= 160),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    CONSTRAINT paper_looks_logo CHECK ((logo IS NULL) = (checksum = ''))
);

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['papers', 'paper_versions', 'paper_signers', 'paper_looks']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
        -- Only the module knows who sees a record and its values, so the Core asks it first, as the person, and only then
        -- reads or writes as the system.
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_system', tbl);
    END LOOP;
END
$$;
REVOKE UPDATE ON core.paper_versions FROM erp_app;
