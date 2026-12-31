-- ADR-01 / EM-117: a contact reads the data of their company in the portal, confirms it, or asks the agency to correct it.
-- Nothing changes until somebody of the team checks what the contact asked for.

ALTER TABLE core.portal_accesses DROP CONSTRAINT portal_accesses_areas_check,
    ADD CONSTRAINT portal_accesses_areas_check CHECK (areas <@ '{company,brand,projects,approvals,accesses,contracts}'::TEXT[]);
INSERT INTO core.portal_policy_definitions (policy_key, module_id, default_enabled, description_key)
VALUES ('core.portal.company', 'core', FALSE, 'core.portal_settings.area_company_about');

-- The last request of a client. What it asked for goes away with the answer: the history of the client has what changed.
CREATE TABLE core.client_corrections (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    id UUID NOT NULL,
    contact_id UUID NULL,
    -- The texts of the client by the names of the form, and the custom fields as somebody wrote them.
    wants JSONB NOT NULL DEFAULT '{}' CHECK (JSONB_TYPEOF(wants) = 'object'),
    note TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(note) <= 1000),
    asked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    answered_at TIMESTAMPTZ NULL,
    answered_by UUID NULL,
    took TEXT[] NOT NULL DEFAULT '{}',
    -- What stayed as it was, with a reason that may be empty: [{"name", "why"}].
    kept JSONB NOT NULL DEFAULT '[]' CHECK (JSONB_TYPEOF(kept) = 'array'),
    PRIMARY KEY (tenant_id, party_id),
    CHECK (answered_at IS NULL OR wants = '{}' AND note = ''),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, contact_id) REFERENCES core.parties (tenant_id, id) ON DELETE SET NULL (contact_id),
    FOREIGN KEY (tenant_id, answered_by) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (answered_by)
);

-- Who said last that everything is right. The fingerprint is that of the data, so it stops counting once something changes.
CREATE TABLE core.client_confirmations (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    contact_id UUID NULL,
    confirmed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    fingerprint TEXT NOT NULL,
    PRIMARY KEY (tenant_id, party_id),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, contact_id) REFERENCES core.parties (tenant_id, id) ON DELETE SET NULL (contact_id)
);

-- The policies show both to nobody: internal/core/corrections asks first who sees the client.
DO $$
DECLARE
    name TEXT;
BEGIN
    FOREACH name IN ARRAY ARRAY['client_corrections', 'client_confirmations'] LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', name);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', name);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', name || '_block_preview_insert', name);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', name || '_block_preview_update', name);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', name || '_block_preview_delete', name);
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', name || '_system', name);
    END LOOP;
END $$;

-- The team hears that a client asked, and the contact that the agency answered.
ALTER TABLE core.notifications DROP CONSTRAINT notifications_kind_check, ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'repeat', 'status', 'due', 'done', 'morning', 'deadline', 'stage', 'reminder', 'mention', 'everyone', 'reply', 'comment', 'timer',
        'automation', 'client_wrote', 'client_sent', 'access_sent', 'access_changed', 'access_erased', 'company_asked'));
ALTER TABLE core.contact_notices DROP CONSTRAINT contact_notices_event_check,
    ADD CONSTRAINT contact_notices_event_check CHECK (event IN ('sent', 'waits', 'replied', 'shown', 'done', 'files', 'asked', 'signs', 'amount', 'ending', 'checked'));
