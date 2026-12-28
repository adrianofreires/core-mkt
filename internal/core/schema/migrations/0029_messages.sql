-- EM-79: the texts that each agency wrote for its e-mails, the e-mails that it turned off, and the notices that
-- also go by e-mail. Modules read none of it (EM-74).

CREATE TABLE core.mail_templates (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    template TEXT NOT NULL CHECK (template ~ '^[a-z][a-z_]{0,31}$'), -- such as reset: see internal/core/messages
    locale TEXT NOT NULL CHECK (CHAR_LENGTH(locale) BETWEEN 2 AND 16),
    -- With the fields by their names in the code, such as {agency}, whatever the language.
    subject TEXT NOT NULL CHECK (CHAR_LENGTH(subject) BETWEEN 1 AND 300),
    body TEXT NOT NULL CHECK (CHAR_LENGTH(body) BETWEEN 1 AND 4000),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, template, locale)
);

ALTER TABLE core.mail_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.mail_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY mail_templates_block_preview_insert ON core.mail_templates AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY mail_templates_block_preview_update ON core.mail_templates AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY mail_templates_block_preview_delete ON core.mail_templates AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
-- The worker reads them to write an e-mail, and only whoever sees the whole agency changes them.
CREATE POLICY mail_templates_system ON core.mail_templates
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY mail_templates_agency ON core.mail_templates
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());

-- The database itself refuses to turn off the e-mails that let people in.
ALTER TABLE core.tenants
    ADD COLUMN mails_off TEXT[] NOT NULL DEFAULT '{}'
        CHECK (mails_off <@ '{assigned,mention,morning,reminder,reminder_from}'::TEXT[]);
GRANT UPDATE (mails_off) ON core.tenants TO erp_app; -- As in 0007, erp_app changes only some columns of the agency.

ALTER TABLE core.notification_preferences
    ADD COLUMN mail_assigned BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN mail_mention BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN mail_morning BOOLEAN NOT NULL DEFAULT false;

-- As in core.reminders: when to try the e-mail next, and empty when there is nothing to send.
ALTER TABLE core.notifications
    ADD COLUMN mail_at TIMESTAMPTZ NULL,
    ADD COLUMN mail_tries SMALLINT NOT NULL DEFAULT 0;
CREATE INDEX idx_core_notifications_mail ON core.notifications (tenant_id, mail_at) WHERE mail_at IS NOT NULL;
