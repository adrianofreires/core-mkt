-- EM-78: the automations that come ready with the Core and with the modules, what each run did, and what each
-- person already heard. Modules read none of it (EM-74).

CREATE TABLE core.automations (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    rule TEXT NOT NULL CHECK (rule ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$'), -- such as projects.task.due
    enabled BOOLEAN NOT NULL,
    -- What the agency chose, and only that: the rest follows the rule.
    settings JSONB NOT NULL DEFAULT '{}',
    -- The last civil date whose run was done, or that has none because the rule was turned on after its hour.
    done_on DATE NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NULL REFERENCES core.users(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, rule)
);

CREATE TABLE core.automation_runs (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    rule TEXT NOT NULL,
    -- The civil date of a run of the clock, and empty for one that somebody asked for.
    day DATE NULL,
    membership_id UUID NULL, -- who asked for it
    ran_at TIMESTAMPTZ NOT NULL,
    failed BOOLEAN NOT NULL DEFAULT false,
    attempts SMALLINT NOT NULL DEFAULT 1,
    next_at TIMESTAMPTZ NULL CHECK (next_at IS NULL OR failed), -- when a failure is tried again
    error TEXT NULL, -- for whoever takes care of the server, never for a screen
    told JSONB NOT NULL DEFAULT '[]', -- [{"member": "<membership>", "count": 3}]
    already INT NOT NULL DEFAULT 0, -- what stayed out because the person had heard of it
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (membership_id)
);
-- The clock runs a rule once for each day, however many workers there are.
CREATE UNIQUE INDEX idx_core_automation_runs_day ON core.automation_runs (tenant_id, rule, day) WHERE day IS NOT NULL;
CREATE INDEX idx_core_automation_runs_rule ON core.automation_runs (tenant_id, rule, ran_at DESC, id DESC);

-- What each person heard from a rule. It is in the transaction of the notice, so that neither exists alone.
CREATE TABLE core.automation_marks (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    rule TEXT NOT NULL,
    membership_id UUID NOT NULL,
    record_key TEXT NULL,
    record_id UUID NULL CHECK ((record_id IS NULL) = (record_key IS NULL)),
    mark TEXT NOT NULL, -- such as the due date of the record, because another one is news
    told_on DATE NOT NULL,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX idx_core_automation_marks_once ON core.automation_marks (tenant_id, rule, membership_id, record_id, mark) NULLS NOT DISTINCT;
CREATE INDEX idx_core_automation_marks_record ON core.automation_marks (tenant_id, record_key, record_id) WHERE record_id IS NOT NULL;

ALTER TABLE core.notifications DROP CONSTRAINT notifications_kind_check, ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'repeat', 'status', 'due', 'done', 'morning', 'deadline', 'stage', 'reminder', 'mention', 'everyone', 'reply', 'comment', 'timer',
        'automation'));

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['automations', 'automation_runs', 'automation_marks']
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

-- Only whoever sees the whole agency chooses its rules and reads what they did. Only the Core writes the runs, and
-- nobody reads what someone else has heard of.
CREATE POLICY automations_agency ON core.automations
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency())
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());
CREATE POLICY automation_runs_read ON core.automation_runs
    FOR SELECT TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_is_full_agency());
