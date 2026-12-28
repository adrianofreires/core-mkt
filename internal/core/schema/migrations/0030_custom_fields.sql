-- EM-81: the fields that each agency adds to its records, their values, and the history of the values. A record is of
-- the Core or of any module, so nothing here refers to it: entity.Forget takes the values away with it. Modules read
-- none of it (EM-74).

CREATE TABLE core.custom_fields (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL CHECK (record_key ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'), -- such as projects.task
    name TEXT NOT NULL CHECK (LENGTH(name) BETWEEN 1 AND 60),
    kind TEXT NOT NULL CHECK (kind IN ('text', 'long', 'rich', 'email', 'phone', 'link', 'number', 'money', 'percent', 'duration', 'rating',
        'date', 'time', 'moment', 'period', 'check', 'choice', 'choices', 'color', 'country', 'person', 'people', 'record')),
    -- [{"id": "<uuid>", "name": "Retail", "off": true}]. One that some record has goes off, and never away.
    options JSONB NOT NULL DEFAULT '[]',
    target TEXT NULL CHECK ((target IS NOT NULL) = (kind = 'record')), -- the kind of the other record
    currency CHAR(3) NULL CHECK ((currency IS NOT NULL) = (kind = 'money') AND currency ~ '^[A-Z]{3}$'),
    help TEXT NOT NULL DEFAULT '' CHECK (LENGTH(help) <= 200),
    default_value TEXT[] NOT NULL DEFAULT '{}',
    position INT NOT NULL,
    width SMALLINT NOT NULL DEFAULT 6 CHECK (width IN (3, 4, 6, 8, 9, 12)),
    required BOOLEAN NOT NULL DEFAULT FALSE,
    restricted BOOLEAN NOT NULL DEFAULT FALSE,
    in_list BOOLEAN NOT NULL DEFAULT FALSE,
    disabled_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    UNIQUE (tenant_id, id, record_key)
);
CREATE UNIQUE INDEX idx_core_custom_fields_name ON core.custom_fields (tenant_id, record_key, core.search_text(name));

-- A record has a row only for the fields that somebody filled in. Every kind keeps texts: money in minor units,
-- numbers with a point, people by membership, and a choice by its ID.
CREATE TABLE core.custom_values (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_id UUID NOT NULL,
    field_id UUID NOT NULL,
    record_key TEXT NOT NULL,
    value TEXT[] NOT NULL CHECK (CARDINALITY(value) > 0 AND ARRAY_POSITION(value, NULL) IS NULL),
    PRIMARY KEY (tenant_id, record_id, field_id),
    FOREIGN KEY (tenant_id, field_id, record_key) REFERENCES core.custom_fields (tenant_id, id, record_key) ON DELETE CASCADE
);
CREATE INDEX idx_core_custom_values_field ON core.custom_values (tenant_id, field_id, record_key);

CREATE TABLE core.custom_changes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_id UUID NOT NULL,
    field_id UUID NOT NULL,
    record_key TEXT NOT NULL,
    membership_id UUID NULL,
    value_from TEXT[] NOT NULL,
    value_to TEXT[] NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, field_id, record_key) REFERENCES core.custom_fields (tenant_id, id, record_key) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (membership_id)
);
CREATE INDEX idx_core_custom_changes_record ON core.custom_changes (tenant_id, record_id, created_at DESC);
CREATE INDEX idx_core_custom_changes_field ON core.custom_changes (tenant_id, field_id, record_key);

-- The policies show the tables to nobody: whoever sees the record sees its fields, and only its module knows who does.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['custom_fields', 'custom_values', 'custom_changes']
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

INSERT INTO core.permissions (key, module_id, actor_scope, description_key, is_dangerous)
VALUES ('core.fields.restricted', 'core', 'agency', 'core.permissions.fields_restricted', FALSE);

-- The owners and the administrators of the agencies that exist, as in a new one. FORCE RLS also hides rows from
-- erp_migrator, the owner of the tables.
ALTER TABLE core.roles NO FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions NO FORCE ROW LEVEL SECURITY;
INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
SELECT r.tenant_id, r.id, 'core.fields.restricted', 'agency'
FROM core.roles r
WHERE r.actor_scope = 'agency' AND r.deleted_at IS NULL
  AND (r.is_system OR r.name_key = 'core.roles.admin'
    -- An agency may have made another thing of that role.
    AND EXISTS (SELECT 1 FROM core.role_permissions m
      WHERE m.tenant_id = r.tenant_id AND m.role_id = r.id AND m.permission_key = 'core.memberships.manage'))
ON CONFLICT DO NOTHING;
ALTER TABLE core.roles FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions FORCE ROW LEVEL SECURITY;
