-- What the clients see of projects and tasks (EM-90).

-- Everything starts internal. A record is shown to one client, and not to whoever it is of later: one that goes to
-- another client is internal again.
ALTER TABLE projects ADD COLUMN shown_to UUID NULL;
-- What is inside a task never leaves the agency.
ALTER TABLE tasks ADD COLUMN shown_to UUID NULL CHECK (shown_to IS NULL OR parent_id IS NULL);
GRANT UPDATE (shown_to) ON projects TO erp_app;
GRANT UPDATE (shown_to) ON tasks TO erp_app;
CREATE INDEX idx_projects_shown ON projects (tenant_id, shown_to) WHERE shown_to IS NOT NULL;
CREATE INDEX idx_tasks_shown ON tasks (tenant_id, shown_to) WHERE shown_to IS NOT NULL;

-- A contact reads what the agency showed to their own client. A task inside a project also needs the project: the
-- query below obeys the policy of projects for the same contact.
CREATE POLICY projects_portal ON projects FOR SELECT TO erp_app
    USING (core.rls_actor() = 'client_user' AND shown_to = core.rls_party_id() AND client_id = shown_to);
CREATE POLICY tasks_portal ON tasks FOR SELECT TO erp_app
    USING (core.rls_actor() = 'client_user' AND parent_id IS NULL AND shown_to = core.rls_party_id()
        AND CASE WHEN project_id IS NULL THEN client_id = shown_to ELSE EXISTS (SELECT 1 FROM projects p WHERE p.id = project_id) END);

-- Those are the only two rows that a contact reaches, and they change nothing. Without this, whoever sees a task would
-- also see its subtasks, its checklists, its links, and its history, whose policies only ask whether the task is there.
DO $$
DECLARE
    one RECORD;
BEGIN
    FOR one IN SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r' LOOP
        IF one.relname IN ('projects', 'tasks') THEN
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (core.rls_actor() <> ''client_user'')', one.relname || '_team_inserts', one.relname);
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR UPDATE TO erp_app USING (core.rls_actor() <> ''client_user'')', one.relname || '_team_updates', one.relname);
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR DELETE TO erp_app USING (core.rls_actor() <> ''client_user'')', one.relname || '_team_deletes', one.relname);
        ELSE
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR ALL TO erp_app USING (core.rls_actor() <> ''client_user'')', one.relname || '_team_only', one.relname);
        END IF;
    END LOOP;
END $$;
-- The same for the subtasks.
CREATE POLICY tasks_portal_main ON tasks AS RESTRICTIVE FOR SELECT TO erp_app
    USING (core.rls_actor() <> 'client_user' OR parent_id IS NULL AND shown_to = core.rls_party_id());
