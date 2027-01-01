-- ADR-02 / EM-147: the channels of a client, such as its Instagram, and the address of each one. The same network may be there
-- twice, for two shops of one company. The custom fields are in core.custom_values, with the key core.channel.

CREATE TABLE core.client_channels (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    name TEXT NOT NULL CHECK (CHAR_LENGTH(name) BETWEEN 1 AND 60),
    url TEXT NOT NULL CHECK (CHAR_LENGTH(url) BETWEEN 1 AND 300),
    about TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(about) <= 200),
    -- It starts internal, unless the client wrote it.
    in_portal BOOLEAN NOT NULL DEFAULT FALSE,
    from_client BOOLEAN NOT NULL DEFAULT FALSE,
    -- Each change adds one: whoever saves says which one they saw.
    revision INT NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_client_channels_party ON core.client_channels (tenant_id, party_id);

-- The policies show it to nobody: internal/core/channels asks first who sees the client.
ALTER TABLE core.client_channels ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.client_channels FORCE ROW LEVEL SECURITY;
CREATE POLICY client_channels_block_preview_insert ON core.client_channels AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY client_channels_block_preview_update ON core.client_channels AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY client_channels_block_preview_delete ON core.client_channels AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
CREATE POLICY client_channels_system ON core.client_channels
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- The agency lets the contacts of a client write the channels themselves.
ALTER TABLE core.parties ADD COLUMN fills_channels BOOLEAN NOT NULL DEFAULT FALSE;

-- A contact never reads or writes the history, so the Core writes there what they changed.
CREATE POLICY party_changes_insert_system ON core.party_changes
    FOR INSERT TO erp_app
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- The team hears that the client changed them.
ALTER TABLE core.notifications DROP CONSTRAINT notifications_kind_check, ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'repeat', 'status', 'due', 'done', 'morning', 'deadline', 'stage', 'reminder', 'mention', 'everyone', 'reply', 'comment', 'timer',
        'automation', 'client_wrote', 'client_sent', 'access_sent', 'access_changed', 'access_erased', 'company_asked', 'channels_changed'));
