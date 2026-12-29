-- ADR-07 / EM-98: notices in the browser, also with the ERP closed.

-- A browser where somebody turned them on. It is of a person, and lives as long as nobody ends the session that turned
-- it on: signing out, a new password, and leaving the agency end it. A session that only gets old does not.
CREATE TABLE core.push_devices (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES core.users(id) ON DELETE CASCADE,
    -- Deferred, because the client of a contact changes together with the session.
    session_id UUID NOT NULL REFERENCES core.user_sessions(id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    -- Where the browser receives. Whoever knows it can only knock, because the keys are here.
    endpoint TEXT NOT NULL CHECK (endpoint LIKE 'https://%' AND LENGTH(endpoint) <= 1024),
    p256dh BYTEA NOT NULL CHECK (OCTET_LENGTH(p256dh) = 65),
    auth BYTEA NOT NULL CHECK (OCTET_LENGTH(auth) = 16),
    user_agent TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    used_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), -- the last day on which the person entered there
    stopped_at TIMESTAMPTZ NULL, -- the person stopped it from another device, and for a while may take that back
    UNIQUE (tenant_id, endpoint)
);
CREATE INDEX idx_core_push_devices_user ON core.push_devices (tenant_id, user_id);
CREATE INDEX idx_core_push_devices_session ON core.push_devices (session_id);

-- What each person chose, of the team or of a client. Nobody without a row has chosen.
CREATE TABLE core.push_choices (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    kinds TEXT[] NULL -- NULL is what is usual
        CHECK (kinds <@ '{assigned,mention,reply,client,morning,announcement,reminder,pieces,talk,access,news}'::TEXT[]),
    -- Only at these hours of the days with work, on the clock of the agency.
    in_hours BOOLEAN NOT NULL DEFAULT FALSE,
    from_hour SMALLINT NOT NULL DEFAULT 8,
    until_hour SMALLINT NOT NULL DEFAULT 18,
    dismissed BOOLEAN NOT NULL DEFAULT FALSE, -- the offer in the bell
    PRIMARY KEY (tenant_id, membership_id),
    CHECK (0 <= from_hour AND from_hour < until_hour AND until_hour <= 24),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);

-- What waits a moment, because whoever is at the computer reads the bell first. It says only which notice it is about,
-- and the worker reads everything again before anything leaves.
CREATE TABLE core.push_waiting (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('notice', 'contact', 'announcement')),
    source_id UUID NOT NULL,
    kind TEXT NOT NULL,
    send_at TIMESTAMPTZ NOT NULL,
    tries SMALLINT NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, membership_id, source, source_id),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_push_waiting_due ON core.push_waiting (tenant_id, send_at);

-- Only the person has these, and nobody of the agency sees them. The Core asks who they are, and reads as the system.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['push_devices', 'push_choices', 'push_waiting']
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

-- Whatever ends a session also ends what it turned on, in the same transaction, so that no code can forget it. Some
-- sessions end by the hand of the person and others by the system, and only the system sees the devices.
CREATE FUNCTION core.push_ends_with_session() RETURNS TRIGGER LANGUAGE plpgsql SET search_path = pg_catalog, core AS $$
DECLARE
    tenant TEXT := current_setting('app.current_tenant_id', TRUE);
    actor TEXT := current_setting('app.actor_type', TRUE);
    preview TEXT := current_setting('app.is_preview', TRUE);
BEGIN
    PERFORM set_config('app.current_tenant_id', NEW.tenant_id::text, TRUE), set_config('app.actor_type', 'system', TRUE), set_config('app.is_preview', 'false', TRUE);
    DELETE FROM core.push_devices WHERE session_id = NEW.id;
    PERFORM set_config('app.current_tenant_id', COALESCE(tenant, ''), TRUE), set_config('app.actor_type', COALESCE(actor, ''), TRUE),
        set_config('app.is_preview', COALESCE(preview, ''), TRUE);

    RETURN NULL;
END
$$;
CREATE TRIGGER push_ends_with_session AFTER UPDATE OF revoked_at ON core.user_sessions
    FOR EACH ROW WHEN (OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL) EXECUTE FUNCTION core.push_ends_with_session();

-- The key with which each agency signs what it sends to the browsers. The Core makes it when the first person turns them
-- on, who may be anyone, and it writes no other secret on its own.
CREATE POLICY tenant_secrets_push_insert ON core.tenant_secrets
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND namespace = 'core.push');

-- When the worker told the browsers about an announcement. Those that have already started stay quiet. FORCE RLS also
-- hides rows from erp_migrator, the owner of the table.
ALTER TABLE core.announcements ADD COLUMN pushed_at TIMESTAMPTZ NULL;
ALTER TABLE core.announcements NO FORCE ROW LEVEL SECURITY;
UPDATE core.announcements SET pushed_at = NOW() WHERE NOT draft AND starts_at <= NOW();
ALTER TABLE core.announcements FORCE ROW LEVEL SECURITY;
