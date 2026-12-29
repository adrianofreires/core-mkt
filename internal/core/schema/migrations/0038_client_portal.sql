-- ADR-01 / EM-89: how the contacts of a client enter the Client Portal, and what each one sees there.

-- One row for each contact that somebody invited. A contact without one, or whose row went away with the contact, enters
-- nowhere: every request of the portal looks for it. The membership is of the person, and the row says of which contact.
CREATE TABLE core.portal_accesses (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    party_id UUID NOT NULL, -- the client
    contact_id UUID NOT NULL,
    relation_type TEXT NOT NULL DEFAULT 'contact_of' CHECK (relation_type = 'contact_of'),
    -- What this contact sees, if the agency also shows it to its clients.
    areas TEXT[] NOT NULL DEFAULT '{}' CHECK (areas <@ '{brand}'::TEXT[]),
    -- The address that signs in. That of the contact may change later without changing who enters.
    email TEXT NOT NULL CHECK (email = LOWER(TRIM(email)) AND LENGTH(email) > 0),
    -- What the agency wrote for the invitation, above its button.
    note TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(note) <= 500),
    invitation_id UUID NOT NULL REFERENCES core.invitations (id) ON DELETE CASCADE,
    -- NULL until somebody accepts the invitation.
    membership_id UUID NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, party_id, contact_id),
    UNIQUE (tenant_id, party_id, email),
    UNIQUE (tenant_id, membership_id),
    FOREIGN KEY (tenant_id, contact_id, party_id, relation_type)
        REFERENCES core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_portal_accesses_invitation ON core.portal_accesses (tenant_id, invitation_id);

ALTER TABLE core.portal_accesses ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.portal_accesses FORCE ROW LEVEL SECURITY;
CREATE POLICY portal_accesses_block_preview_insert ON core.portal_accesses AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY portal_accesses_block_preview_update ON core.portal_accesses AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY portal_accesses_block_preview_delete ON core.portal_accesses AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
-- The Core first asks, as the person, whether they see the client and the contact, and then works as the system.
CREATE POLICY portal_accesses_system ON core.portal_accesses
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- A contact changes their own photo, which is the one that the agency has of them.
CREATE POLICY party_logos_system ON core.party_logos
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- What the agency chose for the portal of all of its clients.
ALTER TABLE core.tenants
    ADD COLUMN portal_second_factor BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN portal_message TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(portal_message) <= 1000),
    ADD COLUMN portal_email TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(portal_email) <= 254),
    ADD COLUMN portal_phone TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(portal_phone) <= 40);
GRANT UPDATE (portal_second_factor, portal_message, portal_email, portal_phone) ON core.tenants TO erp_app;

INSERT INTO core.portal_policy_definitions (policy_key, module_id, default_enabled, description_key)
VALUES ('core.portal.brand', 'core', FALSE, 'core.portal_settings.area_brand_about');

-- A preview is of the person of the agency who asked for it, so it ends with their access. It simulates one contact, or,
-- without one, somebody with every area. Nobody has used this table yet.
DELETE FROM core.handoff_tokens;
ALTER TABLE core.handoff_tokens
    DROP COLUMN target_user_id,
    DROP COLUMN target_membership_id,
    ADD COLUMN target_contact_id UUID NULL,
    ADD CONSTRAINT handoff_tokens_contact_fkey FOREIGN KEY (tenant_id, target_contact_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE;
ALTER TABLE core.user_sessions
    ADD COLUMN preview_contact_id UUID NULL CHECK (preview_contact_id IS NULL OR is_preview),
    ADD CONSTRAINT user_sessions_preview_contact_fkey FOREIGN KEY (tenant_id, preview_contact_id) REFERENCES core.parties (tenant_id, id) ON DELETE CASCADE;

INSERT INTO core.permissions (key, module_id, actor_scope, description_key, is_dangerous)
VALUES ('core.portal.contacts.manage', 'core', 'agency', 'core.permissions.portal_contacts_manage', TRUE);

-- The owners and the administrators start with it. FORCE RLS also hides rows from erp_migrator, the owner of the tables.
ALTER TABLE core.roles NO FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions NO FORCE ROW LEVEL SECURITY;
INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
SELECT r.tenant_id, r.id, 'core.portal.contacts.manage', 'agency'
FROM core.roles r
WHERE r.actor_scope = 'agency' AND r.deleted_at IS NULL AND (r.is_system OR r.slug = 'admin')
ON CONFLICT DO NOTHING;
ALTER TABLE core.roles FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions FORCE ROW LEVEL SECURITY;
