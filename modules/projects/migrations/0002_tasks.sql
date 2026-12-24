-- Tasks and everything in them, checklists of projects, and what a project shows (EM-58).

-- The parts of a project that its team sees. Hiding one deletes nothing.
ALTER TABLE projects
    ADD COLUMN tabs TEXT[] NOT NULL DEFAULT '{tasks,checklist,notes,activity}'
        CHECK (tabs <@ '{tasks,checklist,notes,activity}'),
    -- Leaves its tasks out of the list of all, never out of that of who does them.
    ADD COLUMN hides_tasks BOOLEAN NOT NULL DEFAULT false;
GRANT UPDATE (tabs, hides_tasks) ON projects TO erp_app;

-- Who may do it has a permission of its own, which the module checks.
GRANT DELETE ON projects TO erp_app;
CREATE POLICY projects_delete ON projects FOR DELETE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, team));

CREATE TABLE tasks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    -- A task belongs to a project, or to a client, or to the agency itself.
    project_id UUID NULL,
    client_id UUID NULL CHECK (project_id IS NULL OR client_id IS NULL),
    title TEXT NOT NULL CHECK (LENGTH(TRIM(title)) > 0),
    description TEXT NOT NULL DEFAULT '', -- a rich text (sdk.Rich)
    status TEXT NOT NULL CHECK (status IN ('todo', 'doing', 'review', 'client', 'done')),
    priority TEXT NOT NULL DEFAULT 'normal' CHECK (priority IN ('low', 'normal', 'high', 'urgent')),
    starts_on DATE NULL,
    due_on DATE NULL CHECK (due_on >= starts_on),
    estimated_minutes INTEGER NOT NULL DEFAULT 0 CHECK (estimated_minutes >= 0),
    -- Memberships. People do the task, and followers only read it, so nobody is both.
    people UUID[] NOT NULL DEFAULT '{}',
    followers UUID[] NOT NULL DEFAULT '{}' CHECK (NOT followers && people),
    everyone BOOLEAN NOT NULL DEFAULT false, -- the whole agency sees it
    done_at TIMESTAMPTZ NULL CHECK ((status = 'done') = (done_at IS NOT NULL)),
    author_id UUID NOT NULL, -- the membership of created_by
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);

-- The lists go by due date, with what is done last.
CREATE INDEX idx_tasks_due ON tasks (tenant_id, (done_at IS NOT NULL), (COALESCE(due_on, DATE 'infinity')), id);
CREATE INDEX idx_tasks_project ON tasks (tenant_id, project_id);
CREATE INDEX idx_tasks_client ON tasks (tenant_id, client_id);
CREATE INDEX idx_tasks_people ON tasks USING GIN (people);
CREATE INDEX idx_tasks_followers ON tasks USING GIN (followers);

-- Whoever takes part in a task sees it. Whoever sees its project or its client does too, and a task of
-- the agency itself stays between who takes part, unless it is for everyone.
CREATE FUNCTION sees_task(project UUID, client UUID, author UUID, people UUID[], followers UUID[], everyone BOOLEAN)
    RETURNS BOOLEAN LANGUAGE sql STABLE AS
$$
    SELECT core.rls_actor() = 'agency_member' AND (
        $6
        OR $3 = core.rls_user_id()
        OR core.rls_membership_id() = ANY($4)
        OR core.rls_membership_id() = ANY($5)
        OR ($2 IS NOT NULL AND core.rls_in_scope($2, $3, '{}'))
        OR ($1 IS NOT NULL AND EXISTS (SELECT 1 FROM mod_projects.projects p WHERE p.id = $1))
    )
$$;

-- Checklists of a task or of a project. What someone removes stays for a day, to be able to undo it.
CREATE TABLE checklists (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    project_id UUID NULL,
    task_id UUID NULL CHECK (num_nonnulls(project_id, task_id) = 1),
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    removed_at TIMESTAMPTZ NULL,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, task_id) REFERENCES tasks (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_checklists_project ON checklists (tenant_id, project_id) WHERE project_id IS NOT NULL;
CREATE INDEX idx_checklists_task ON checklists (tenant_id, task_id) WHERE task_id IS NOT NULL;

CREATE TABLE checklist_items (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    checklist_id UUID NOT NULL,
    position INTEGER NOT NULL,
    text TEXT NOT NULL CHECK (LENGTH(TRIM(text)) > 0),
    about TEXT NOT NULL DEFAULT '',
    done_by UUID NULL, -- a membership
    done_at TIMESTAMPTZ NULL CHECK ((done_by IS NULL) = (done_at IS NULL)),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    removed_at TIMESTAMPTZ NULL,
    FOREIGN KEY (tenant_id, checklist_id) REFERENCES checklists (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, done_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_checklist_items_list ON checklist_items (tenant_id, checklist_id, position);

CREATE TABLE links (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    task_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (LENGTH(TRIM(title)) > 0),
    url TEXT NOT NULL CHECK (url ~* '^(https?|mailto):'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    FOREIGN KEY (tenant_id, task_id) REFERENCES tasks (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_links_task ON links (tenant_id, task_id);

-- Notes and activity belong to a project or to a task.
ALTER TABLE notes
    ALTER COLUMN project_id DROP NOT NULL,
    ADD COLUMN task_id UUID NULL,
    ADD CHECK (num_nonnulls(project_id, task_id) = 1),
    ADD FOREIGN KEY (tenant_id, task_id) REFERENCES tasks (tenant_id, id) ON DELETE CASCADE;
CREATE INDEX idx_notes_task ON notes (tenant_id, task_id, author_id) WHERE task_id IS NOT NULL;
ALTER TABLE activity
    ALTER COLUMN project_id DROP NOT NULL,
    ADD COLUMN task_id UUID NULL,
    ADD CHECK (num_nonnulls(project_id, task_id) = 1),
    ADD FOREIGN KEY (tenant_id, task_id) REFERENCES tasks (tenant_id, id) ON DELETE CASCADE;
CREATE INDEX idx_activity_task ON activity (tenant_id, task_id, id) WHERE task_id IS NOT NULL;

-- Descriptions and notes were plain texts, and become rich ones. FORCE hides every row from their owner.
ALTER TABLE projects NO FORCE ROW LEVEL SECURITY;
ALTER TABLE notes NO FORCE ROW LEVEL SECURITY;
UPDATE projects SET description = '<p>' || REPLACE(REPLACE(REPLACE(REPLACE(REPLACE(
        description, '&', '&amp;'), '<', '&lt;'), '>', '&gt;'), E'\r', ''), E'\n', '<br>') || '</p>'
    WHERE description <> '';
UPDATE notes SET body = '<p>' || REPLACE(REPLACE(REPLACE(REPLACE(REPLACE(
        body, '&', '&amp;'), '<', '&lt;'), '>', '&gt;'), E'\r', ''), E'\n', '<br>') || '</p>'
    WHERE body <> '';
ALTER TABLE projects FORCE ROW LEVEL SECURITY;
ALTER TABLE notes FORCE ROW LEVEL SECURITY;

ALTER TABLE tasks ENABLE ROW LEVEL SECURITY;
ALTER TABLE tasks FORCE ROW LEVEL SECURITY;
ALTER TABLE checklists ENABLE ROW LEVEL SECURITY;
ALTER TABLE checklists FORCE ROW LEVEL SECURITY;
ALTER TABLE checklist_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE checklist_items FORCE ROW LEVEL SECURITY;
ALTER TABLE links ENABLE ROW LEVEL SECURITY;
ALTER TABLE links FORCE ROW LEVEL SECURITY;

CREATE POLICY tasks_select ON tasks FOR SELECT TO erp_app
    USING (sees_task(project_id, client_id, created_by, people, followers, everyone));
-- Nobody puts a task in a project, or in a client, that they do not see.
CREATE POLICY tasks_insert ON tasks FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND author_id = core.rls_membership_id() AND core.rls_actor() = 'agency_member'
        AND (project_id IS NULL OR EXISTS (SELECT 1 FROM projects p WHERE p.id = project_id))
        AND (client_id IS NULL OR core.rls_in_scope(client_id, created_by, '{}')));
CREATE POLICY tasks_update ON tasks FOR UPDATE TO erp_app
    USING (sees_task(project_id, client_id, created_by, people, followers, everyone))
    WITH CHECK (sees_task(project_id, client_id, created_by, people, followers, everyone));
CREATE POLICY tasks_delete ON tasks FOR DELETE TO erp_app
    USING (sees_task(project_id, client_id, created_by, people, followers, everyone));
REVOKE UPDATE ON tasks FROM erp_app;
GRANT UPDATE (project_id, client_id, title, description, status, priority, starts_on, due_on, estimated_minutes,
    people, followers, everyone, done_at, updated_at, updated_by) ON tasks TO erp_app;

CREATE POLICY checklists_all ON checklists FOR ALL TO erp_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = checklists.task_id)
        OR EXISTS (SELECT 1 FROM projects p WHERE p.id = checklists.project_id))
    WITH CHECK (EXISTS (SELECT 1 FROM tasks t WHERE t.id = checklists.task_id)
        OR EXISTS (SELECT 1 FROM projects p WHERE p.id = checklists.project_id));
CREATE POLICY checklist_items_all ON checklist_items FOR ALL TO erp_app
    USING (EXISTS (SELECT 1 FROM checklists c WHERE c.id = checklist_id))
    WITH CHECK (EXISTS (SELECT 1 FROM checklists c WHERE c.id = checklist_id));
CREATE POLICY links_all ON links FOR ALL TO erp_app
    USING (EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id))
    WITH CHECK (created_by = core.rls_user_id() AND EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_id));

DROP POLICY notes_author ON notes;
CREATE POLICY notes_author ON notes FOR ALL TO erp_app
    USING (author_id = core.rls_membership_id() AND (
        EXISTS (SELECT 1 FROM projects p WHERE p.id = notes.project_id)
        OR EXISTS (SELECT 1 FROM tasks t WHERE t.id = notes.task_id)))
    WITH CHECK (author_id = core.rls_membership_id() AND (
        EXISTS (SELECT 1 FROM projects p WHERE p.id = notes.project_id)
        OR EXISTS (SELECT 1 FROM tasks t WHERE t.id = notes.task_id)));

DROP POLICY activity_select ON activity;
DROP POLICY activity_insert ON activity;
CREATE POLICY activity_select ON activity FOR SELECT TO erp_app
    USING (EXISTS (SELECT 1 FROM projects p WHERE p.id = activity.project_id)
        OR EXISTS (SELECT 1 FROM tasks t WHERE t.id = activity.task_id));
-- Nobody writes in the name of someone else.
CREATE POLICY activity_insert ON activity FOR INSERT TO erp_app
    WITH CHECK (actor_id = core.rls_membership_id() AND (
        EXISTS (SELECT 1 FROM projects p WHERE p.id = activity.project_id)
        OR EXISTS (SELECT 1 FROM tasks t WHERE t.id = activity.task_id)));
