-- ADR-01 / EM-95: what the agency announces to its team and to the contacts of its clients.

-- Whoever takes care of them writes one text, says for whom, and from when until when. Nobody receives a copy: each
-- person sees those that are for them at that moment, so who joins later sees them too, and who leaves stops.
CREATE TABLE core.announcements (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    author_id UUID NULL,
    title TEXT NOT NULL CHECK (CHAR_LENGTH(TRIM(title)) BETWEEN 1 AND 120),
    html TEXT NOT NULL DEFAULT '',
    -- NULL is nobody of that side. The lists are only of the choice beside them.
    for_team TEXT NULL CHECK (for_team IN ('all', 'roles', 'people')),
    team_roles UUID[] NOT NULL DEFAULT '{}',
    team_people UUID[] NOT NULL DEFAULT '{}', -- memberships
    for_clients TEXT NULL CHECK (for_clients IN ('all', 'groups', 'clients')),
    client_groups UUID[] NOT NULL DEFAULT '{}',
    client_ids UUID[] NOT NULL DEFAULT '{}',
    -- A draft may still have no start, which is the moment when somebody publishes it.
    draft BOOLEAN NOT NULL DEFAULT FALSE,
    starts_at TIMESTAMPTZ NULL,
    ends_at TIMESTAMPTZ NULL,
    -- When somebody ended it before. For a while, they may take it back.
    ended_at TIMESTAMPTZ NULL,
    loud BOOLEAN NOT NULL DEFAULT FALSE, -- above every page, until the person closes it
    confirms BOOLEAN NOT NULL DEFAULT FALSE, -- the person says that they read it, and the agency sees who did
    by_mail BOOLEAN NOT NULL DEFAULT FALSE,
    told_at TIMESTAMPTZ NULL, -- when its e-mails entered the queue
    reminded_on DATE NULL, -- on the clock of the agency
    revision INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    CHECK (draft OR starts_at IS NOT NULL AND (for_team IS NOT NULL OR for_clients IS NOT NULL)),
    CHECK (draft OR ends_at IS NULL OR ends_at > starts_at),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (author_id)
);
CREATE INDEX idx_core_announcements_live ON core.announcements (tenant_id, starts_at DESC) WHERE NOT draft AND ended_at IS NULL;

-- What each person did with one, and its e-mail. Somebody without a row has not read it. The contacts of the clients
-- have a membership too.
CREATE TABLE core.announcement_people (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    announcement_id UUID NOT NULL,
    membership_id UUID NOT NULL,
    read_at TIMESTAMPTZ NULL, -- closed or confirmed
    reminded_at TIMESTAMPTZ NULL,
    -- As in core.contact_notices: when to try the e-mail next, and empty when there is nothing to send.
    mail_at TIMESTAMPTZ NULL,
    mail_tries SMALLINT NOT NULL DEFAULT 0,
    mailed_at TIMESTAMPTZ NULL,
    PRIMARY KEY (tenant_id, announcement_id, membership_id),
    FOREIGN KEY (tenant_id, announcement_id) REFERENCES core.announcements (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_announcement_people_member ON core.announcement_people (tenant_id, membership_id);
CREATE INDEX idx_core_announcement_people_mail ON core.announcement_people (tenant_id, mail_at) WHERE mail_at IS NOT NULL;

-- Only the Core knows for whom each one is, so it asks first who the person is, and then reads as the system.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['announcements', 'announcement_people']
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

-- The agency opens them to its clients, and until then no contact sees one.
INSERT INTO core.portal_policy_definitions (policy_key, module_id, default_enabled, description_key)
VALUES ('core.announcements.portal', 'core', FALSE, 'core.portal_settings.announcements_about');

-- What a person receives by e-mail.
ALTER TABLE core.notification_preferences ADD COLUMN mail_announcement BOOLEAN NOT NULL DEFAULT TRUE;
ALTER TABLE core.contact_mails DROP CONSTRAINT contact_mails_kind_check,
    ADD CONSTRAINT contact_mails_kind_check CHECK (kind IN ('pieces', 'reminder', 'talk', 'news', 'access', 'announcement'));
ALTER TABLE core.tenants DROP CONSTRAINT tenants_mails_off_check,
    ADD CONSTRAINT tenants_mails_off_check
        CHECK (mails_off <@ '{assigned,mention,morning,announcement,reminder,reminder_from,client_pieces,client_reminder,client_news,client_access,client_announcement}'::TEXT[]);

INSERT INTO core.permissions (key, module_id, actor_scope, description_key, is_dangerous)
VALUES ('core.announcements.manage', 'core', 'agency', 'core.permissions.announcements_manage', FALSE);

-- The owners and the administrators of the agencies that exist, as in a new one. FORCE RLS also hides rows from
-- erp_migrator, the owner of the tables.
ALTER TABLE core.roles NO FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions NO FORCE ROW LEVEL SECURITY;
INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
SELECT r.tenant_id, r.id, 'core.announcements.manage', 'agency'
FROM core.roles r
WHERE r.actor_scope = 'agency' AND r.deleted_at IS NULL
  AND (r.is_system OR r.name_key = 'core.roles.admin'
    -- An agency may have made another thing of that role.
    AND EXISTS (SELECT 1 FROM core.role_permissions m
      WHERE m.tenant_id = r.tenant_id AND m.role_id = r.id AND m.permission_key = 'core.memberships.manage'))
ON CONFLICT DO NOTHING;
ALTER TABLE core.roles FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions FORCE ROW LEVEL SECURITY;
