-- ADR-01 / EM-90: the projects and the tasks that the agency shows to a client, and what the two write and send there.

ALTER TABLE core.portal_accesses DROP CONSTRAINT portal_accesses_areas_check,
    ADD CONSTRAINT portal_accesses_areas_check CHECK (areas <@ '{brand,projects}'::TEXT[]);
INSERT INTO core.portal_policy_definitions (policy_key, module_id, default_enabled, description_key)
VALUES ('core.portal.projects', 'core', FALSE, 'core.portal_settings.area_projects_about');

-- What the contacts may do with what they see, and whether they learn who works on it.
ALTER TABLE core.tenants
    ADD COLUMN portal_replies BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN portal_uploads BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN portal_names BOOLEAN NOT NULL DEFAULT FALSE;
GRANT UPDATE (portal_replies, portal_uploads, portal_names) ON core.tenants TO erp_app;

-- The conversation with the client is not in core.comments, so that no mistake in a query shows what the team writes for
-- itself. The client of each message stays with it: a record that goes to another client starts a new conversation.
CREATE TABLE core.client_messages (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL, -- the client
    record_key TEXT NOT NULL, -- the kind of the record, such as projects.task
    record_id UUID NOT NULL,
    author_id UUID NULL, -- a membership, of the team or of a contact
    from_client BOOLEAN NOT NULL,
    body TEXT NOT NULL CHECK (CHAR_LENGTH(body) <= 5000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- What somebody erased keeps its place, and not its text.
    erased_at TIMESTAMPTZ NULL,
    CHECK ((erased_at IS NOT NULL) = (body = '')),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (author_id)
);
CREATE INDEX idx_core_client_messages_record ON core.client_messages (tenant_id, record_key, record_id, id);

ALTER TABLE core.client_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.client_messages FORCE ROW LEVEL SECURITY;
CREATE POLICY client_messages_block_preview_insert ON core.client_messages AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY client_messages_block_preview_update ON core.client_messages AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY client_messages_block_preview_delete ON core.client_messages AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
-- As core.comments: only the module knows who sees a record, so the Core asks it first and then works as the system.
CREATE POLICY client_messages_system ON core.client_messages
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- A file starts internal. It is shown to one client, and not to whoever the record is of later.
ALTER TABLE core.attachments
    DROP COLUMN visibility,
    ADD COLUMN shown_to UUID NULL,
    ADD COLUMN visibility TEXT NOT NULL GENERATED ALWAYS AS (CASE WHEN shown_to IS NULL THEN 'internal_only' ELSE 'client_visible' END) STORED,
    -- A contact of the client sent it.
    ADD COLUMN from_client BOOLEAN NOT NULL DEFAULT FALSE,
    ADD FOREIGN KEY (tenant_id, shown_to) REFERENCES core.parties (tenant_id, id) ON DELETE SET NULL (shown_to);

-- A custom field that the clients also see. The agency chooses each one, and a restricted field is never one of them.
ALTER TABLE core.custom_fields
    ADD COLUMN in_portal BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT custom_fields_portal_check CHECK (NOT in_portal OR NOT restricted AND NOT secret AND kind NOT IN ('person', 'people', 'record'));

-- A client wrote, or sent a file.
ALTER TABLE core.notifications DROP CONSTRAINT notifications_kind_check, ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'repeat', 'status', 'due', 'done', 'morning', 'deadline', 'stage', 'reminder', 'mention', 'everyone', 'reply', 'comment', 'timer',
        'automation', 'client_wrote', 'client_sent'));
