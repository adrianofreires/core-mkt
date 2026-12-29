-- The pieces that the team approves (EM-88). The Core keeps their versions, the comments, and the decisions.

CREATE TABLE pieces (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    client_id UUID NOT NULL,
    -- The record of another module that asked for it, such as a task. It may no longer exist.
    record_key TEXT NULL,
    record_id UUID NULL,
    channel TEXT NOT NULL DEFAULT '',
    due_on DATE NULL, -- of the review
    reviewers UUID[] NOT NULL DEFAULT '{}', -- memberships
    needs_all BOOLEAN NOT NULL DEFAULT false,
    -- What the Core says of the versions and of the decisions, for the lists. Nothing else writes it.
    state TEXT NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'review', 'changes', 'approved')),
    version INTEGER NOT NULL DEFAULT 0,
    approved UUID[] NOT NULL DEFAULT '{}',
    decided BOOLEAN NOT NULL DEFAULT false,
    archived_at TIMESTAMPTZ NULL,
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL REFERENCES core.users(id),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    UNIQUE (tenant_id, id),
    CHECK ((record_key IS NULL) = (record_id IS NULL)),
    FOREIGN KEY (tenant_id, client_id) REFERENCES core.parties (tenant_id, id),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_pieces_list ON pieces (tenant_id, id DESC);
CREATE INDEX idx_pieces_client ON pieces (tenant_id, client_id);
CREATE INDEX idx_pieces_record ON pieces (tenant_id, record_id) WHERE record_id IS NOT NULL;
CREATE INDEX idx_pieces_waiting ON pieces USING gin (reviewers) WHERE state = 'review' AND archived_at IS NULL;

ALTER TABLE pieces ENABLE ROW LEVEL SECURITY;
ALTER TABLE pieces FORCE ROW LEVEL SECURITY;
CREATE POLICY pieces_select ON pieces FOR SELECT TO erp_app
    USING (core.rls_in_scope(client_id, created_by, reviewers));
CREATE POLICY pieces_insert ON pieces FOR INSERT TO erp_app
    WITH CHECK (created_by = core.rls_user_id() AND core.rls_in_scope(client_id, created_by, reviewers));
CREATE POLICY pieces_update ON pieces FOR UPDATE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, reviewers))
    WITH CHECK (core.rls_in_scope(client_id, created_by, reviewers));
CREATE POLICY pieces_delete ON pieces FOR DELETE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, reviewers));

-- What somebody changed in a piece, besides its versions.
CREATE TABLE piece_changes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    piece_id UUID NOT NULL,
    actor_id UUID NOT NULL, -- a membership
    field TEXT NOT NULL,
    before TEXT NOT NULL,
    after TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, piece_id) REFERENCES pieces (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, actor_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_piece_changes ON piece_changes (tenant_id, piece_id, id DESC);

ALTER TABLE piece_changes ENABLE ROW LEVEL SECURITY;
ALTER TABLE piece_changes FORCE ROW LEVEL SECURITY;
-- Whoever sees the piece.
CREATE POLICY piece_changes_select ON piece_changes FOR SELECT TO erp_app
    USING (EXISTS (SELECT 1 FROM pieces p WHERE p.tenant_id = piece_changes.tenant_id AND p.id = piece_changes.piece_id));
CREATE POLICY piece_changes_insert ON piece_changes FOR INSERT TO erp_app
    WITH CHECK (actor_id = core.rls_membership_id()
        AND EXISTS (SELECT 1 FROM pieces p WHERE p.tenant_id = piece_changes.tenant_id AND p.id = piece_changes.piece_id));
CREATE POLICY piece_changes_delete ON piece_changes FOR DELETE TO erp_app
    USING (EXISTS (SELECT 1 FROM pieces p WHERE p.tenant_id = piece_changes.tenant_id AND p.id = piece_changes.piece_id));

-- Why somebody asks for a change. An agency that never changed them has no rows here, and uses those of the module. The
-- decisions keep the names that they had.
CREATE TABLE reasons (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    id TEXT NOT NULL CHECK (id ~ '^[a-z0-9-]{1,40}$'),
    name TEXT NULL CHECK (LENGTH(TRIM(name)) > 0), -- without one, it has the translated name of the module
    position INTEGER NOT NULL,
    off BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id),
    PRIMARY KEY (tenant_id, id)
);

CREATE TABLE settings (
    tenant_id UUID PRIMARY KEY REFERENCES core.tenants(id) ON DELETE CASCADE,
    own_work BOOLEAN NOT NULL, -- who sends a version may approve it
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL REFERENCES core.users(id)
);

ALTER TABLE reasons ENABLE ROW LEVEL SECURITY;
ALTER TABLE reasons FORCE ROW LEVEL SECURITY;
ALTER TABLE settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE settings FORCE ROW LEVEL SECURITY;
-- Who may change them has a permission of its own, which the module checks.
CREATE POLICY reasons_all ON reasons FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system') AND updated_by = core.rls_user_id());
CREATE POLICY settings_all ON settings FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system') AND updated_by = core.rls_user_id());
