-- The page of a contract gets what a project has: tasks, private notes, and checklists (EM-112).

-- Tasks of another module that somebody linked, by ID. One that somebody deleted counts as none. The person who sees the contract
-- learns that there is a task, and its name only from the other module.
CREATE TABLE tasks (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    task_id UUID NOT NULL,
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, contract_id, task_id),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_tasks_task ON tasks (tenant_id, task_id);

-- Only the author reads a note, not even an owner.
CREATE TABLE notes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    author_id UUID NOT NULL, -- a membership
    title TEXT NOT NULL CHECK (LENGTH(TRIM(title)) > 0),
    body TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_notes_author ON notes (tenant_id, contract_id, author_id, id);

-- What somebody removes stays for a day, to be able to undo it.
CREATE TABLE checklists (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    removed_at TIMESTAMPTZ NULL,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_checklists_contract ON checklists (tenant_id, contract_id);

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

ALTER TABLE tasks ENABLE ROW LEVEL SECURITY;
ALTER TABLE tasks FORCE ROW LEVEL SECURITY;
ALTER TABLE notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE notes FORCE ROW LEVEL SECURITY;
ALTER TABLE checklists ENABLE ROW LEVEL SECURITY;
ALTER TABLE checklists FORCE ROW LEVEL SECURITY;
ALTER TABLE checklist_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE checklist_items FORCE ROW LEVEL SECURITY;

-- Whoever sees the contract. The module asks for contracts.write before a change.
CREATE POLICY tasks_select ON tasks FOR SELECT TO erp_app
    USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = tasks.tenant_id AND c.id = tasks.contract_id));
CREATE POLICY tasks_insert ON tasks FOR INSERT TO erp_app
    WITH CHECK (author_id = core.rls_membership_id() AND EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = tasks.tenant_id AND c.id = tasks.contract_id));
CREATE POLICY tasks_delete ON tasks FOR DELETE TO erp_app
    USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = tasks.tenant_id AND c.id = tasks.contract_id));

CREATE POLICY notes_author ON notes FOR ALL TO erp_app
    USING (author_id = core.rls_membership_id() AND EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = notes.tenant_id AND c.id = notes.contract_id))
    WITH CHECK (author_id = core.rls_membership_id() AND EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = notes.tenant_id AND c.id = notes.contract_id));

CREATE POLICY checklists_all ON checklists FOR ALL TO erp_app
    USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = checklists.tenant_id AND c.id = checklists.contract_id))
    WITH CHECK (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = checklists.tenant_id AND c.id = checklists.contract_id));
CREATE POLICY checklist_items_all ON checklist_items FOR ALL TO erp_app
    USING (EXISTS (SELECT 1 FROM checklists l WHERE l.tenant_id = checklist_items.tenant_id AND l.id = checklist_items.checklist_id))
    WITH CHECK (EXISTS (SELECT 1 FROM checklists l WHERE l.tenant_id = checklist_items.tenant_id AND l.id = checklist_items.checklist_id));
