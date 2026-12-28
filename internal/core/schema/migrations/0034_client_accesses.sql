-- EM-85: how the agency enters the accounts of its clients. Everything that opens an account is in
-- core.client_access_secrets, encrypted by the application, and who saw it is in core.client_access_log.

CREATE TABLE core.client_accesses (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    name TEXT NOT NULL CHECK (LENGTH(name) BETWEEN 1 AND 120),
    kind TEXT NOT NULL CHECK (kind IN ('social', 'ads', 'site', 'hosting', 'domain', 'email', 'server', 'other')),
    way TEXT NOT NULL CHECK (way IN ('password', 'invitation')),
    url TEXT NOT NULL DEFAULT '' CHECK (url = '' OR url ~ '^https?://' AND LENGTH(url) <= 500),
    host TEXT NOT NULL DEFAULT '' CHECK (LENGTH(host) <= 255),
    port INT NULL CHECK (port BETWEEN 1 AND 65535),
    username TEXT NOT NULL DEFAULT '' CHECK (LENGTH(username) <= 255),
    holder TEXT NOT NULL DEFAULT '' CHECK (LENGTH(holder) <= 255), -- who received an invitation
    second_factor TEXT NOT NULL DEFAULT '' CHECK (LENGTH(second_factor) <= 300), -- who receives the code, never the code
    only_some BOOLEAN NOT NULL DEFAULT FALSE,
    password_since TIMESTAMPTZ NULL CHECK ((password_since IS NOT NULL) = (way = 'password')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE (tenant_id, id),
    -- Without ON DELETE: a client with an access does not go away.
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id)
);
CREATE INDEX idx_core_client_accesses_party ON core.client_accesses (tenant_id, party_id);

-- Who sees an access with only_some, besides the owners.
CREATE TABLE core.client_access_people (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    access_id UUID NOT NULL,
    membership_id UUID NOT NULL,
    PRIMARY KEY (tenant_id, access_id, membership_id),
    FOREIGN KEY (tenant_id, access_id) REFERENCES core.client_accesses (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_client_access_people_member ON core.client_access_people (tenant_id, membership_id);

-- AES-256-GCM, each one with a key of its own, which the master key of the server encrypts. A new value takes the
-- place of the old one, and a custom field that goes away takes its values along.
CREATE TABLE core.client_access_secrets (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    access_id UUID NOT NULL,
    slot TEXT NOT NULL CHECK (slot = COALESCE(field_id::text, slot) AND (field_id IS NOT NULL OR slot IN ('password', 'note'))),
    field_id UUID NULL,
    record_key TEXT NOT NULL DEFAULT 'core.access' CHECK (record_key = 'core.access'),
    kek_id TEXT NOT NULL,
    wrapped_dek BYTEA NOT NULL,
    ciphertext BYTEA NOT NULL,
    PRIMARY KEY (tenant_id, access_id, slot),
    FOREIGN KEY (tenant_id, access_id) REFERENCES core.client_accesses (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, field_id, record_key) REFERENCES core.custom_fields (tenant_id, id, record_key) ON DELETE CASCADE
);
CREATE INDEX idx_core_client_access_secrets_field ON core.client_access_secrets (tenant_id, field_id, record_key) WHERE field_id IS NOT NULL;

-- Nobody changes or deletes a line, and it outlives its access. A client changes a password too, in the portal to come.
CREATE TABLE core.client_access_log (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL,
    access_id UUID NOT NULL,
    access_name TEXT NOT NULL,
    deed TEXT NOT NULL CHECK (deed IN ('stored', 'changed', 'password_changed', 'audience_changed', 'seen', 'copied', 'deleted')),
    only_some BOOLEAN NOT NULL, -- as the access was then
    actor_type TEXT NOT NULL CHECK (actor_type IN ('agency_member', 'client_user')),
    user_id UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    ip_address INET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    FOREIGN KEY (tenant_id, party_id) REFERENCES core.parties (tenant_id, id)
);
CREATE INDEX idx_core_client_access_log_access ON core.client_access_log (tenant_id, access_id, id DESC);
CREATE INDEX idx_core_client_access_log_party ON core.client_access_log (tenant_id, party_id, id DESC);
CREATE INDEX idx_core_client_access_log_user ON core.client_access_log (tenant_id, user_id, id DESC);

-- The policies show the tables to nobody: the Core first finds out who sees the client and the access.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['client_accesses', 'client_access_people', 'client_access_secrets', 'client_access_log']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
    END LOOP;
    FOREACH tbl IN ARRAY ARRAY['client_accesses', 'client_access_people', 'client_access_secrets']
    LOOP
        EXECUTE format('CREATE POLICY %I ON core.%I FOR ALL TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')
            WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_system', tbl);
    END LOOP;
END
$$;
CREATE POLICY client_access_log_read ON core.client_access_log
    FOR SELECT TO erp_app USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY client_access_log_append ON core.client_access_log
    FOR INSERT TO erp_app WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
REVOKE UPDATE, DELETE ON core.client_access_log FROM erp_app;

-- A custom field whose values are encrypted, which only an access has.
ALTER TABLE core.custom_fields ADD COLUMN secret BOOLEAN NOT NULL DEFAULT FALSE
    CHECK (NOT secret OR record_key = 'core.access' AND kind IN ('text', 'long') AND NOT in_list AND default_value = '{}');

INSERT INTO core.permissions (key, module_id, actor_scope, description_key, is_dangerous)
VALUES
    ('core.accesses.read', 'core', 'agency', 'core.permissions.accesses_read', TRUE),
    ('core.accesses.write', 'core', 'agency', 'core.permissions.accesses_write', TRUE);

-- Only the owners start with them. FORCE RLS also hides rows from erp_migrator, the owner of the tables.
ALTER TABLE core.roles NO FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions NO FORCE ROW LEVEL SECURITY;
INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
SELECT r.tenant_id, r.id, p.key, 'agency'
FROM core.roles r CROSS JOIN (VALUES ('core.accesses.read'), ('core.accesses.write')) p (key)
WHERE r.actor_scope = 'agency' AND r.deleted_at IS NULL AND r.is_system
ON CONFLICT DO NOTHING;
ALTER TABLE core.roles FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions FORCE ROW LEVEL SECURITY;
