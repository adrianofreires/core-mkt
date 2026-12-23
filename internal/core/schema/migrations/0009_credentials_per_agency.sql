-- M1 "Secure foundation" (ADR-01 / EM-44)
--
-- One password per agency. The person stays a single global identity (core.users), but each agency
-- holds its own credential: a reset or leak at one agency never opens the account at another.

ALTER TABLE core.user_credentials
    ADD COLUMN tenant_id UUID NULL REFERENCES core.tenants(id) ON DELETE CASCADE;

ALTER TABLE core.user_credentials DROP CONSTRAINT user_credentials_pkey;

-- FORCE RLS also hides rows from erp_migrator, the table owner.
ALTER TABLE core.user_credentials NO FORCE ROW LEVEL SECURITY;
ALTER TABLE core.memberships NO FORCE ROW LEVEL SECURITY;

-- Everyone keeps the current password at each agency they belong to, until they change it there.
INSERT INTO core.user_credentials (tenant_id, user_id, password_hash, password_changed_at, created_at)
SELECT DISTINCT m.tenant_id, c.user_id, c.password_hash, c.password_changed_at, c.created_at
FROM core.user_credentials c
JOIN core.memberships m ON m.user_id = c.user_id
WHERE c.tenant_id IS NULL;

-- What remains without an agency could never sign in anywhere.
DELETE FROM core.user_credentials WHERE tenant_id IS NULL;

ALTER TABLE core.memberships FORCE ROW LEVEL SECURITY;
ALTER TABLE core.user_credentials FORCE ROW LEVEL SECURITY;

ALTER TABLE core.user_credentials
    ALTER COLUMN tenant_id SET NOT NULL,
    ADD PRIMARY KEY (tenant_id, user_id);

CREATE INDEX idx_core_user_credentials_user ON core.user_credentials (user_id);

-- Core authentication only, for the current agency's credential of its own members.
DROP POLICY user_credentials_system ON core.user_credentials;

CREATE POLICY user_credentials_system ON core.user_credentials
    FOR ALL TO erp_app
    USING (
        tenant_id = core.rls_tenant_id()
        AND core.rls_actor() = 'system'
        AND EXISTS (
            SELECT 1 FROM core.memberships m
            WHERE m.tenant_id = core.user_credentials.tenant_id AND m.user_id = core.user_credentials.user_id
        )
    );
