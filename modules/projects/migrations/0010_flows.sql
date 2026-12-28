-- Workflows: subtasks that follow one another (EM-72).

ALTER TABLE templates
    DROP CONSTRAINT templates_kind_check,
    ADD CONSTRAINT templates_kind_check CHECK (kind IN ('project', 'task', 'flow', 'checklist'));

ALTER TABLE tasks
    -- Of a main task: the workflow that its subtasks came from, with the name that it had. Someone may have
    -- deleted the template since.
    ADD COLUMN flow_id UUID NULL,
    ADD COLUMN flow_name TEXT NULL,
    -- Each step has dates of its own.
    ADD COLUMN flow_dated BOOLEAN NOT NULL DEFAULT false,
    -- The step that ended late, or that ends later now, and the date, until someone decides about the next ones.
    ADD COLUMN slip_step UUID NULL,
    ADD COLUMN slip_day DATE NULL,
    -- Of a step: the one before it that is still open. Without it, its turn has come.
    ADD COLUMN waits_on UUID NULL,
    -- Someone let it start before its turn.
    ADD COLUMN freed BOOLEAN NOT NULL DEFAULT false,
    -- Who sent it back, a membership, and why. Finishing it forgets both.
    ADD COLUMN back_by UUID NULL,
    ADD COLUMN back_why TEXT NULL,
    ADD CHECK (parent_id IS NULL OR flow_id IS NULL AND flow_name IS NULL AND NOT flow_dated AND slip_step IS NULL),
    ADD CHECK ((flow_id IS NULL) = (flow_name IS NULL)),
    ADD CHECK ((slip_step IS NULL) = (slip_day IS NULL)),
    ADD CHECK (parent_id IS NOT NULL OR waits_on IS NULL AND NOT freed AND back_by IS NULL),
    ADD CHECK ((back_by IS NULL) = (back_why IS NULL)),
    -- Nobody works on a step that waits.
    ADD CHECK (waits_on IS NULL OR status = 'todo' AND NOT freed),
    ADD FOREIGN KEY (tenant_id, waits_on) REFERENCES tasks (tenant_id, id) ON DELETE SET NULL (waits_on);
CREATE INDEX idx_tasks_waits ON tasks (tenant_id, waits_on) WHERE waits_on IS NOT NULL;
GRANT UPDATE (flow_id, flow_name, flow_dated, slip_step, slip_day, waits_on, freed, back_by, back_why) ON tasks TO erp_app;
