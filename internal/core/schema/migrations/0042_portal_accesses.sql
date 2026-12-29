-- ADR-01 / EM-94: the client sends, changes, and erases the passwords of their own accounts in the portal, and the agency
-- asks for them there. No column here brings a password back.

ALTER TABLE core.portal_accesses DROP CONSTRAINT portal_accesses_areas_check,
    ADD CONSTRAINT portal_accesses_areas_check CHECK (areas <@ '{brand,projects,approvals,accesses}'::TEXT[]);
INSERT INTO core.portal_policy_definitions (policy_key, module_id, default_enabled, description_key)
VALUES ('core.portal.accesses', 'core', FALSE, 'core.portal_settings.area_accesses_about');

-- The account that a client invites when a service gives access without a password.
ALTER TABLE core.tenants ADD COLUMN portal_invite TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(portal_invite) <= 200);
GRANT UPDATE (portal_invite) ON core.tenants TO erp_app;

-- An access may wait for the client, or have lost its password because the client took it back. It starts internal.
ALTER TABLE core.client_accesses
    DROP CONSTRAINT client_accesses_check,
    ADD COLUMN state TEXT NOT NULL DEFAULT 'kept' CHECK (state IN ('waiting', 'kept', 'erased')),
    ADD COLUMN in_portal BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT client_accesses_password_check CHECK ((password_since IS NOT NULL) = (way = 'password' AND state = 'kept'));

ALTER TABLE core.client_access_log DROP CONSTRAINT client_access_log_deed_check, ADD CONSTRAINT client_access_log_deed_check
    CHECK (deed IN ('stored', 'changed', 'password_changed', 'audience_changed', 'seen', 'copied', 'deleted',
        'asked', 'ask_canceled', 'shown', 'hidden', 'invited', 'erased', 'uninvited'));

-- What the agency asked of the client about an access, one thing at a time. It goes away when the client does it.
CREATE TABLE core.client_access_asks (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    access_id UUID NOT NULL,
    what TEXT NOT NULL CHECK (what IN ('send', 'change')),
    contacts UUID[] NOT NULL CHECK (CARDINALITY(contacts) > 0), -- who hears of it
    note TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(note) <= 500),
    asked_by UUID NULL,
    asked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- For a while, whoever canceled it may bring it back.
    canceled_at TIMESTAMPTZ NULL,
    PRIMARY KEY (tenant_id, access_id),
    FOREIGN KEY (tenant_id, access_id) REFERENCES core.client_accesses (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, asked_by) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (asked_by)
);

-- The policies show it to nobody, as with the accesses.
ALTER TABLE core.client_access_asks ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.client_access_asks FORCE ROW LEVEL SECURITY;
CREATE POLICY client_access_asks_block_preview_insert ON core.client_access_asks AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY client_access_asks_block_preview_update ON core.client_access_asks AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY client_access_asks_block_preview_delete ON core.client_access_asks AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY client_access_asks_system ON core.client_access_asks
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- The client writes a secret field that the agency opened, and nobody in the portal reads one.
ALTER TABLE core.custom_fields DROP CONSTRAINT custom_fields_portal_check,
    ADD CONSTRAINT custom_fields_portal_check CHECK (NOT in_portal OR NOT restricted AND kind NOT IN ('person', 'people', 'record'));

-- What the team hears of the client, and the client of the team.
ALTER TABLE core.notifications DROP CONSTRAINT notifications_kind_check, ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'repeat', 'status', 'due', 'done', 'morning', 'deadline', 'stage', 'reminder', 'mention', 'everyone', 'reply', 'comment', 'timer',
        'automation', 'client_wrote', 'client_sent', 'access_sent', 'access_changed', 'access_erased'));
ALTER TABLE core.contact_notices
    DROP CONSTRAINT contact_notices_kind_check,
    ADD CONSTRAINT contact_notices_kind_check CHECK (kind IN ('pieces', 'reminder', 'talk', 'news', 'access')),
    DROP CONSTRAINT contact_notices_event_check,
    ADD CONSTRAINT contact_notices_event_check CHECK (event IN ('sent', 'waits', 'replied', 'shown', 'done', 'files', 'asked'));
ALTER TABLE core.contact_mails DROP CONSTRAINT contact_mails_kind_check,
    ADD CONSTRAINT contact_mails_kind_check CHECK (kind IN ('pieces', 'reminder', 'talk', 'news', 'access'));
ALTER TABLE core.tenants DROP CONSTRAINT tenants_mails_off_check,
    ADD CONSTRAINT tenants_mails_off_check
        CHECK (mails_off <@ '{assigned,mention,morning,reminder,reminder_from,client_pieces,client_reminder,client_news,client_access}'::TEXT[]);
