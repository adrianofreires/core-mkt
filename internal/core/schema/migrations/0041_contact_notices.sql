-- ADR-01 / EM-92: what the contacts of the clients hear of, in the portal and by e-mail, and what each one wants to receive.

-- A notice has only IDs: the names and the situation are read again, as the contact, when somebody looks at it and when its
-- e-mail goes.
CREATE TABLE core.contact_notices (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL, -- the client
    contact_id UUID NOT NULL,
    relation_type TEXT NOT NULL DEFAULT 'contact_of' CHECK (relation_type = 'contact_of'),
    kind TEXT NOT NULL CHECK (kind IN ('pieces', 'reminder', 'talk', 'news')),
    event TEXT NOT NULL CHECK (event IN ('sent', 'waits', 'replied', 'shown', 'done', 'files')),
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    sending_id UUID NULL, -- what the contact is to answer
    files UUID[] NOT NULL DEFAULT '{}',
    asked_by UUID NULL, -- a membership, for a reminder that somebody asked for
    happened_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    read_at TIMESTAMPTZ NULL,
    -- As in core.notifications: when to try the e-mail next, and empty when there is nothing to send.
    mail_at TIMESTAMPTZ NULL,
    mail_tries SMALLINT NOT NULL DEFAULT 0,
    mailed_at TIMESTAMPTZ NULL,
    -- Why it did not go: the server refused the address, or it failed too many times.
    mail_failed TEXT NULL CHECK (mail_failed IN ('refused', 'failed')),
    CHECK ((kind IN ('pieces', 'reminder')) = (sending_id IS NOT NULL)),
    CHECK (asked_by IS NULL OR kind = 'reminder'),
    FOREIGN KEY (tenant_id, contact_id, party_id, relation_type)
        REFERENCES core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, sending_id) REFERENCES core.review_sendings (tenant_id, id),
    FOREIGN KEY (tenant_id, asked_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_core_contact_notices_contact ON core.contact_notices (tenant_id, contact_id, party_id, happened_at DESC, id DESC);
CREATE INDEX idx_core_contact_notices_sending ON core.contact_notices (tenant_id, sending_id) WHERE sending_id IS NOT NULL;
CREATE INDEX idx_core_contact_notices_mail ON core.contact_notices (tenant_id, mail_at) WHERE mail_at IS NOT NULL;

-- What a person receives by e-mail, from any client of theirs. Without a row it is the usual choice. One that they turned
-- off themselves is 'refused', and only they turn it on again.
CREATE TABLE core.contact_mails (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contact_id UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('pieces', 'reminder', 'talk', 'news')),
    state TEXT NOT NULL CHECK (state IN ('on', 'off', 'refused')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, contact_id, kind),
    FOREIGN KEY (tenant_id, contact_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE
);

-- The link at the end of each e-mail, which opens only those choices, without signing in.
CREATE TABLE core.contact_mail_links (
    token_hash TEXT PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contact_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, contact_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_contact_mail_links_contact ON core.contact_mail_links (tenant_id, contact_id);

-- Only the Core knows what a contact sees, so it asks first, as them, and then works as the system.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['contact_notices', 'contact_mails', 'contact_mail_links']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_system', tbl);
    END LOOP;
END
$$;

ALTER TABLE core.tenants DROP CONSTRAINT tenants_mails_off_check,
    ADD CONSTRAINT tenants_mails_off_check
        CHECK (mails_off <@ '{assigned,mention,morning,reminder,reminder_from,client_pieces,client_reminder,client_news}'::TEXT[]);
