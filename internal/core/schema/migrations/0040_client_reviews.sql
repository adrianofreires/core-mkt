-- ADR-01 / EM-91: what the team sends to a client to approve, who answers, and each answer. Nobody changes or deletes an
-- answer, not even the agency: the database refuses it, as it does for the decisions of the team.

ALTER TABLE core.portal_accesses DROP CONSTRAINT portal_accesses_areas_check,
    ADD CONSTRAINT portal_accesses_areas_check CHECK (areas <@ '{brand,projects,approvals}'::TEXT[]);
INSERT INTO core.portal_policy_definitions (policy_key, module_id, default_enabled, description_key)
VALUES ('core.portal.approvals', 'core', FALSE, 'core.portal_settings.area_approvals_about');

-- The contacts who may answer for a client, with or without an account in its portal.
CREATE TABLE core.review_approvers (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL, -- the client
    contact_id UUID NOT NULL,
    relation_type TEXT NOT NULL DEFAULT 'contact_of' CHECK (relation_type = 'contact_of'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, party_id, contact_id),
    FOREIGN KEY (tenant_id, contact_id, party_id, relation_type)
        REFERENCES core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type) ON DELETE CASCADE
);

-- A version that went to the client. Taking it back leaves the row, and nothing else of it ever changes.
CREATE TABLE core.review_sendings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    version_id UUID NOT NULL,
    party_id UUID NOT NULL,
    author_id UUID NOT NULL, -- a membership
    needs_all BOOLEAN NOT NULL,
    due_on DATE NULL,
    message TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(message) <= 2000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    withdrawn_at TIMESTAMPTZ NULL,
    withdrawn_by UUID NULL,
    UNIQUE (tenant_id, id),
    CHECK ((withdrawn_at IS NULL) = (withdrawn_by IS NULL)),
    -- Without ON DELETE: a version that the client saw does not go away.
    FOREIGN KEY (tenant_id, version_id) REFERENCES core.review_versions (tenant_id, id),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id),
    FOREIGN KEY (tenant_id, withdrawn_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_core_review_sendings_version ON core.review_sendings (tenant_id, version_id, id);
CREATE INDEX idx_core_review_sendings_party ON core.review_sendings (tenant_id, party_id, id DESC) WHERE withdrawn_at IS NULL;

-- Who was asked. The name is that of the day, because a contact may go away for good.
CREATE TABLE core.review_recipients (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    sending_id UUID NOT NULL,
    contact_id UUID NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (tenant_id, sending_id, contact_id),
    FOREIGN KEY (tenant_id, sending_id) REFERENCES core.review_sendings (tenant_id, id)
);

CREATE TABLE core.review_answers (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    sending_id UUID NOT NULL,
    contact_id UUID NOT NULL,
    -- Who answered, as they were then.
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    email TEXT NOT NULL DEFAULT '',
    answer TEXT NOT NULL CHECK (answer IN ('approve', 'change')),
    -- The approval was complete with this one.
    final BOOLEAN NOT NULL DEFAULT FALSE CHECK (NOT final OR answer = 'approve'),
    reasons TEXT[] NOT NULL DEFAULT '{}' CHECK (answer = 'change' OR reasons = '{}'),
    message TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(message) <= 2000),
    -- With the account of the portal, with a code sent to the e-mail, or written down by someone of the team.
    via TEXT NOT NULL CHECK (via IN ('portal', 'link', 'team')),
    recorded_by UUID NULL, -- a membership of the team
    ip_address INET NULL,
    -- What was answered about, as in core.review_decisions.
    fingerprint TEXT NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    contents JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    CHECK ((via = 'team') = (recorded_by IS NOT NULL)),
    CHECK (via <> 'team' OR message <> ''),
    -- One answer of each person to each sending, and only of whoever was asked.
    UNIQUE (tenant_id, sending_id, contact_id),
    FOREIGN KEY (tenant_id, sending_id, contact_id) REFERENCES core.review_recipients (tenant_id, sending_id, contact_id),
    FOREIGN KEY (tenant_id, recorded_by) REFERENCES core.memberships (tenant_id, id)
);

-- The conversation with the client about a version. It is not in core.comments, so that no mistake in a query shows what
-- the team writes for itself.
CREATE TABLE core.review_notes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    version INT NOT NULL CHECK (version > 0),
    root_id UUID NULL,
    number INT NULL CHECK (number > 0),
    place JSONB NULL CHECK (LENGTH(place::text) <= 60000),
    contact_id UUID NULL, -- of the client, or else the membership of the team
    member_id UUID NULL,
    name TEXT NOT NULL, -- as they were then
    body TEXT NOT NULL CHECK (CHAR_LENGTH(body) BETWEEN 1 AND 5000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMPTZ NULL,
    resolved_by UUID NULL,
    UNIQUE (tenant_id, id),
    CHECK ((contact_id IS NULL) <> (member_id IS NULL)),
    CHECK ((root_id IS NULL) = (number IS NOT NULL) AND (place IS NULL OR root_id IS NULL) AND (resolved_at IS NULL OR root_id IS NULL)),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, root_id) REFERENCES core.review_notes (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, member_id) REFERENCES core.memberships (tenant_id, id),
    FOREIGN KEY (tenant_id, resolved_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_core_review_notes_record ON core.review_notes (tenant_id, record_key, record_id, id);
CREATE UNIQUE INDEX uq_core_review_notes_number ON core.review_notes (tenant_id, record_key, record_id, number) WHERE number IS NOT NULL;

-- As the decisions of the team: only the module knows who sees a record, so the Core asks it first, as the person or as the
-- contact, and then works as the system.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['review_approvers', 'review_sendings', 'review_recipients', 'review_answers', 'review_notes']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I FOR SELECT TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_read', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I FOR INSERT TO erp_app
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_write', tbl);
    END LOOP;
END
$$;
CREATE POLICY review_approvers_end ON core.review_approvers
    FOR DELETE TO erp_app USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
REVOKE UPDATE ON core.review_approvers FROM erp_app;

-- Only taking it back, once, and never after somebody answered.
REVOKE UPDATE, DELETE ON core.review_sendings FROM erp_app;
GRANT UPDATE (withdrawn_at, withdrawn_by) ON core.review_sendings TO erp_app;
CREATE POLICY review_sendings_withdraw ON core.review_sendings
    FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND withdrawn_at IS NULL AND NOT EXISTS (
        SELECT 1 FROM core.review_answers a WHERE a.tenant_id = review_sendings.tenant_id AND a.sending_id = review_sendings.id))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND withdrawn_at IS NOT NULL);

REVOKE UPDATE, DELETE ON core.review_recipients FROM erp_app;
REVOKE UPDATE, DELETE ON core.review_answers FROM erp_app;
-- Nobody answers what the team took back.
CREATE POLICY review_answers_out ON core.review_answers AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (EXISTS (
        SELECT 1 FROM core.review_sendings s WHERE s.tenant_id = review_answers.tenant_id AND s.id = review_answers.sending_id AND s.withdrawn_at IS NULL));

-- A comment is marked as done, or its author takes it back. Its text never changes.
REVOKE UPDATE ON core.review_notes FROM erp_app;
GRANT UPDATE (resolved_at, resolved_by) ON core.review_notes TO erp_app;
CREATE POLICY review_notes_resolve ON core.review_notes
    FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY review_notes_erase ON core.review_notes
    FOR DELETE TO erp_app USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- A link is of one contact, who proves with a code that the e-mail is theirs. It ends with the contact.
ALTER TABLE core.guest_links
    ADD COLUMN contact_id UUID NULL,
    ADD COLUMN otp_sent INT NOT NULL DEFAULT 0 CHECK (otp_sent >= 0), -- codes in the hour that began at otp_since
    ADD COLUMN otp_since TIMESTAMPTZ NULL,
    ADD CONSTRAINT guest_links_contact_fkey FOREIGN KEY (tenant_id, contact_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE;
CREATE INDEX idx_core_guest_links_contact ON core.guest_links (tenant_id, contact_id) WHERE contact_id IS NOT NULL;

-- The Core turns the links on and off in the same transaction that ends those which work now.
CREATE POLICY portal_policy_values_links ON core.portal_policy_values
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND policy_key = 'core.guest_links.enabled')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND policy_key = 'core.guest_links.enabled');
