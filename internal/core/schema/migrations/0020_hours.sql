-- M3 "Hours" (EM-66): the time that people spend on records, what it is worth, and how much work they take.

-- Time that someone worked. The rate is the one of the day it was logged, so that a new one never changes
-- the past on its own.
CREATE TABLE core.time_entries (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    record_key TEXT NOT NULL, -- the kind of the record, such as projects.task
    record_id UUID NOT NULL,
    day DATE NOT NULL,
    minutes INTEGER NOT NULL CHECK (minutes BETWEEN 1 AND 1440),
    note TEXT NOT NULL DEFAULT '' CHECK (LENGTH(note) <= 200),
    billable BOOLEAN NOT NULL,
    rate BIGINT NOT NULL DEFAULT 0 CHECK (rate >= 0), -- of an hour, in minor units. 0 has no value yet
    currency CHAR(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    rate_from TEXT NOT NULL CHECK (rate_from IN ('record', 'group', 'person')),
    from_timer BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    -- One that somebody deleted waits a day for whoever regrets it, and then goes away.
    deleted_at TIMESTAMPTZ NULL,
    deleted_by UUID NULL,
    CHECK ((deleted_at IS NULL) = (deleted_by IS NULL)),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_time_entries_record ON core.time_entries (tenant_id, record_key, record_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_core_time_entries_person ON core.time_entries (tenant_id, membership_id, day) WHERE deleted_at IS NULL;
CREATE INDEX idx_core_time_entries_day ON core.time_entries (tenant_id, day DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX idx_core_time_entries_deleted ON core.time_entries (tenant_id, deleted_at) WHERE deleted_at IS NOT NULL;

-- A person works on one thing at a time.
CREATE TABLE core.timers (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    told_at TIMESTAMPTZ NULL, -- when the person heard that they may have forgotten it
    PRIMARY KEY (tenant_id, membership_id),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_timers_record ON core.timers (tenant_id, record_key, record_id);

-- Whether the hours of a record are charged, and its own rate, such as that of a task or of a project. A
-- record without a row is charged, at the rate of the next one up.
CREATE TABLE core.hour_values (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL,
    record_id UUID NOT NULL,
    billable BOOLEAN NOT NULL DEFAULT TRUE,
    rate BIGINT NOT NULL DEFAULT 0 CHECK (rate >= 0),
    currency CHAR(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    PRIMARY KEY (tenant_id, record_key, record_id)
);

-- The hours of a week of each person, and what the agency charges for one. Whoever has no row works 40.
CREATE TABLE core.work_terms (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    membership_id UUID NOT NULL,
    weekly_minutes INTEGER NOT NULL DEFAULT 2400 CHECK (weekly_minutes BETWEEN 0 AND 4800),
    rate BIGINT NOT NULL DEFAULT 0 CHECK (rate >= 0),
    currency CHAR(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    PRIMARY KEY (tenant_id, membership_id),
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);

-- As with comments, only the Core reads and writes them, after it asked the module whether the person sees
-- the record, and checked what they may know of the hours of others.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['time_entries', 'timers', 'hour_values', 'work_terms']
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

-- What the agency charges is only for whoever the owners choose.
INSERT INTO core.permissions (key, module_id, actor_scope, description_key, is_dangerous)
VALUES
    ('core.hours.team',   'core', 'agency', 'core.permissions.hours_team',   FALSE),
    ('core.hours.manage', 'core', 'agency', 'core.permissions.hours_manage', FALSE),
    ('core.hours.values', 'core', 'agency', 'core.permissions.hours_values', FALSE);

-- The roles that every agency starts with get them as in a new one. FORCE RLS also hides rows from
-- erp_migrator, the owner of the tables.
ALTER TABLE core.roles NO FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions NO FORCE ROW LEVEL SECURITY;
INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
SELECT r.tenant_id, r.id, p.key, p.actor_scope
FROM core.roles r CROSS JOIN core.permissions p
WHERE p.key LIKE 'core.hours.%' AND r.actor_scope = 'agency' AND r.deleted_at IS NULL
  AND (r.is_system OR r.name_key = 'core.roles.admin' AND p.key <> 'core.hours.values'
    -- An agency may have made another thing of that role.
    AND EXISTS (SELECT 1 FROM core.role_permissions m
      WHERE m.tenant_id = r.tenant_id AND m.role_id = r.id AND m.permission_key = 'core.memberships.manage'))
ON CONFLICT DO NOTHING;
ALTER TABLE core.roles FORCE ROW LEVEL SECURITY;
ALTER TABLE core.role_permissions FORCE ROW LEVEL SECURITY;

ALTER TABLE core.notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE core.notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'repeat', 'status', 'due', 'done', 'morning', 'deadline', 'reminder', 'mention', 'everyone', 'reply', 'comment', 'timer'));
