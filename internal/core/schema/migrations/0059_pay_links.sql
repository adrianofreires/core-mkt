-- EM-148: a client reads an invoice on a page of the agency, by a link and without an account.

-- Who received the page of a record. An empty e-mail is the link that a person of the team copied, to send in another way.
CREATE TABLE core.pay_links (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL CHECK (record_key <> ''), -- such as finance.invoice
    record_id UUID NOT NULL,
    client_id UUID NOT NULL, -- so that the next record goes to the same address
    email TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(email) <= 254),
    locale TEXT NOT NULL CHECK (locale <> ''),
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    stopped_at TIMESTAMPTZ NULL,
    -- When somebody had the page on their screen. Nothing says who it was.
    opened_at TIMESTAMPTZ NULL,
    seen_at TIMESTAMPTZ NULL,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE UNIQUE INDEX idx_core_pay_links_email ON core.pay_links (tenant_id, record_key, record_id, email) WHERE stopped_at IS NULL;
CREATE INDEX idx_core_pay_links_client ON core.pay_links (tenant_id, client_id, created_at);

-- Each e-mail and each copy has an address of its own. The database never has what it says.
CREATE TABLE core.pay_tokens (
    token_hash TEXT PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    link_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, link_id) REFERENCES core.pay_links (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_pay_tokens_link ON core.pay_tokens (tenant_id, link_id);

-- The e-mails, as in core.sign_mails: when to try next, and empty when there is nothing to send.
CREATE TABLE core.pay_mails (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    link_id UUID NOT NULL,
    said TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(said) <= 500), -- what somebody wrote for this client
    asked_by UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    mail_at TIMESTAMPTZ NULL DEFAULT NOW(),
    mail_tries SMALLINT NOT NULL DEFAULT 0,
    mailed_at TIMESTAMPTZ NULL,
    mail_failed TEXT NULL CHECK (mail_failed IN ('refused', 'failed')),
    FOREIGN KEY (tenant_id, link_id) REFERENCES core.pay_links (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, asked_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_core_pay_mails_link ON core.pay_mails (tenant_id, link_id, created_at);
CREATE INDEX idx_core_pay_mails_due ON core.pay_mails (tenant_id, mail_at) WHERE mail_at IS NOT NULL;

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['pay_links', 'pay_tokens', 'pay_mails']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
        -- The module says who sees a record, so the Core asks it first and then works as the system.
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_system', tbl);
        EXECUTE format('REVOKE TRUNCATE ON core.%I FROM erp_app', tbl);
    END LOOP;
END
$$;
REVOKE UPDATE, DELETE ON core.pay_tokens FROM erp_app;
REVOKE DELETE ON core.pay_links, core.pay_mails FROM erp_app; -- They go with their client.
