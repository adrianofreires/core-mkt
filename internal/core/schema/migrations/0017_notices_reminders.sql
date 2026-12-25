-- ADR-02 / EM-63: notices for each person, what they chose to receive, and reminders.

CREATE TABLE core.notifications (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL, -- who receives it
    kind TEXT NOT NULL CHECK (kind IN ('assigned', 'repeat', 'status', 'due', 'done', 'morning', 'deadline', 'reminder')),
    -- The record, such as projects.task. A notice about many has only the key. Its name is never here: the
    -- screen reads it as the person, who may not see the record any more.
    record_key TEXT NULL,
    record_id UUID NULL CHECK (record_id IS NULL OR record_key IS NOT NULL),
    details JSONB NOT NULL DEFAULT '{}',
    happened_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    read_at TIMESTAMPTZ NULL,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_notifications_person ON core.notifications (tenant_id, membership_id, happened_at DESC, id DESC);
CREATE INDEX idx_core_notifications_unread ON core.notifications (tenant_id, membership_id) WHERE read_at IS NULL;
CREATE INDEX idx_core_notifications_record ON core.notifications (tenant_id, record_key, record_id) WHERE record_id IS NOT NULL;

-- Whoever has no row here has the defaults.
CREATE TABLE core.notification_preferences (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    on_repeat BOOLEAN NOT NULL DEFAULT true,
    on_status BOOLEAN NOT NULL DEFAULT true,
    on_due BOOLEAN NOT NULL DEFAULT true,
    on_done BOOLEAN NOT NULL DEFAULT true,
    morning BOOLEAN NOT NULL DEFAULT true,
    morning_hour SMALLINT NOT NULL DEFAULT 8 CHECK (morning_hour BETWEEN 6 AND 10),
    every_day BOOLEAN NOT NULL DEFAULT false, -- also on Saturday and Sunday
    with_tomorrow BOOLEAN NOT NULL DEFAULT false,
    deadline_days SMALLINT NOT NULL DEFAULT 7 CHECK (deadline_days IN (0, 3, 7, 15, 30)),
    morning_on DATE NULL, -- the last day whose summary was made, so that there is one for each day
    PRIMARY KEY (tenant_id, membership_id),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE core.notification_mutes (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, membership_id, record_key, record_id),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_notification_mutes_record ON core.notification_mutes (tenant_id, record_key, record_id);

CREATE TABLE core.reminders (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    author_id UUID NOT NULL,
    membership_id UUID NOT NULL, -- who receives it
    record_key TEXT NULL, -- empty for one that is about no record
    record_id UUID NULL CHECK ((record_id IS NULL) = (record_key IS NULL)),
    text TEXT NOT NULL CHECK (LENGTH(TRIM(text)) > 0 AND LENGTH(text) <= 200),
    -- The clock of the agency, and not an instant, so that 9 AM is still 9 AM after a change of the clocks.
    day DATE NOT NULL,
    clock TIME NOT NULL,
    before_days SMALLINT NULL CHECK (before_days IS NULL OR before_days BETWEEN 0 AND 365 AND record_id IS NOT NULL), -- follows the date of the record
    by_email BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    sent_at TIMESTAMPTZ NULL,
    -- The e-mail goes after the notice. mail_at is when to try next, and empty when there is nothing to send.
    mail_at TIMESTAMPTZ NULL,
    mail_tries SMALLINT NOT NULL DEFAULT 0,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_reminders_next ON core.reminders (tenant_id, day, clock) WHERE sent_at IS NULL;
CREATE INDEX idx_core_reminders_mail ON core.reminders (tenant_id, mail_at) WHERE mail_at IS NOT NULL;
CREATE INDEX idx_core_reminders_record ON core.reminders (tenant_id, record_key, record_id) WHERE record_id IS NOT NULL;

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['notifications', 'notification_preferences', 'notification_mutes', 'reminders']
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

-- Nobody reads what someone else receives, not even an owner. Only the Core writes a notice.
CREATE POLICY notifications_read ON core.notifications
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id());
CREATE POLICY notifications_mark ON core.notifications
    FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id());

CREATE POLICY notification_preferences_person ON core.notification_preferences
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id());
CREATE POLICY notification_mutes_person ON core.notification_mutes
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND membership_id = core.rls_membership_id());

-- A reminder is of who wrote it and of who receives it, and nobody writes one in the name of someone else.
CREATE POLICY reminders_read ON core.reminders
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND core.rls_membership_id() IN (author_id, membership_id));
CREATE POLICY reminders_write ON core.reminders
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND author_id = core.rls_membership_id());
CREATE POLICY reminders_drop ON core.reminders
    FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'agency_member' AND core.rls_membership_id() IN (author_id, membership_id));

-- The worker first asks which agencies have something to do, before it opens a transaction in each one. This
-- actor reads only that, and writes nothing.
CREATE POLICY tenants_scheduler ON core.tenants
    FOR SELECT TO erp_app USING (core.rls_actor() = 'scheduler' AND core.rls_tenant_id() IS NULL AND status = 'active');
CREATE POLICY outbox_events_scheduler ON core.outbox_events
    FOR SELECT TO erp_app USING (core.rls_actor() = 'scheduler' AND core.rls_tenant_id() IS NULL AND status = 'pending');

-- The next task or project of a repetition takes the tags of the one before, and the system creates it.
ALTER POLICY tags_insert ON core.tags
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'));
ALTER POLICY tag_links_team ON core.tag_links
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'))
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() IN ('agency_member', 'api_client', 'system'));
