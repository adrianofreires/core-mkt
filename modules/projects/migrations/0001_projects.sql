-- Projects, the private notes of each person about them, and what happened to them.

CREATE TABLE projects (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    code TEXT NOT NULL,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    description TEXT NOT NULL DEFAULT '',
    client_id UUID NULL, -- empty for a project of the agency itself
    status TEXT NOT NULL CHECK (status IN ('planned', 'active', 'paused', 'done', 'cancelled')),
    starts_on DATE NULL,
    due_on DATE NULL CHECK (due_on >= starts_on), -- empty for continuous work
    estimated_minutes INTEGER NOT NULL DEFAULT 0 CHECK (estimated_minutes >= 0),
    -- Memberships. An array, and not a table, because the policy below reads it, and PostgreSQL refuses
    -- two tables whose policies read each other.
    lead_id UUID NOT NULL,
    team UUID[] NOT NULL CHECK (lead_id = ANY(team)),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, code),
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id),
    FOREIGN KEY (tenant_id, lead_id) REFERENCES core.memberships (tenant_id, id)
);

-- The list goes by due date, and what has none comes last.
CREATE INDEX idx_projects_due ON projects (tenant_id, (COALESCE(due_on, DATE 'infinity')), id);
CREATE INDEX idx_projects_client ON projects (tenant_id, client_id);

-- A note belongs to who wrote it. Nobody else reads it, not even the owner of the agency.
CREATE TABLE notes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    project_id UUID NOT NULL,
    author_id UUID NOT NULL, -- a membership
    title TEXT NOT NULL CHECK (LENGTH(TRIM(title)) > 0),
    body TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_notes_author ON notes (tenant_id, project_id, author_id, id);

-- What the team sees in the tab Activity. The audit trail of the Core is another thing: it serves
-- security, and only who sees the whole agency reads it.
CREATE TABLE activity (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    project_id UUID NOT NULL,
    actor_id UUID NOT NULL, -- a membership
    action TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, actor_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_activity_project ON activity (tenant_id, project_id, id);

ALTER TABLE projects ENABLE ROW LEVEL SECURITY;
ALTER TABLE projects FORCE ROW LEVEL SECURITY;
ALTER TABLE notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE notes FORCE ROW LEVEL SECURITY;
ALTER TABLE activity ENABLE ROW LEVEL SECURITY;
ALTER TABLE activity FORCE ROW LEVEL SECURITY;

CREATE POLICY projects_select ON projects FOR SELECT TO erp_app
    USING (core.rls_in_scope(client_id, created_by, team));
-- Nobody creates a project that they would not see.
CREATE POLICY projects_insert ON projects FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND core.rls_in_scope(client_id, created_by, team));
CREATE POLICY projects_update ON projects FOR UPDATE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, team))
    WITH CHECK (core.rls_in_scope(client_id, created_by, team));

-- The code and the author never change, and a project is cancelled, not deleted.
REVOKE UPDATE, DELETE ON projects FROM erp_app;
GRANT UPDATE (name, description, client_id, status, starts_on, due_on, estimated_minutes, lead_id, team, updated_at, updated_by)
    ON projects TO erp_app;

CREATE POLICY notes_author ON notes FOR ALL TO erp_app
    USING (author_id = core.rls_membership_id() AND EXISTS (SELECT 1 FROM projects p WHERE p.id = project_id))
    WITH CHECK (author_id = core.rls_membership_id() AND EXISTS (SELECT 1 FROM projects p WHERE p.id = project_id));

CREATE POLICY activity_select ON activity FOR SELECT TO erp_app
    USING (EXISTS (SELECT 1 FROM projects p WHERE p.id = project_id));
-- Nobody writes in the name of someone else.
CREATE POLICY activity_insert ON activity FOR INSERT TO erp_app
    WITH CHECK (actor_id = core.rls_membership_id() AND EXISTS (SELECT 1 FROM projects p WHERE p.id = project_id));
REVOKE UPDATE, DELETE ON activity FROM erp_app;
