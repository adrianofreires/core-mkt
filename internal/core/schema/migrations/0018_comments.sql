-- ADR-02 / EM-64: what the team writes about a record, and who has seen it.

CREATE TABLE core.comments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    author_id UUID NOT NULL,
    record_key TEXT NOT NULL, -- the kind of the record, such as projects.task
    record_id UUID NOT NULL,
    root_id UUID NULL CHECK (root_id <> id), -- the comment that this one answers: a conversation has one level
    body TEXT NOT NULL CHECK (LENGTH(body) <= 100000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    edited_at TIMESTAMPTZ NULL,
    -- One that somebody deleted waits a day for whoever regrets it, and then loses its text.
    deleted_at TIMESTAMPTZ NULL,
    deleted_by UUID NULL,
    CHECK ((deleted_at IS NULL) = (deleted_by IS NULL)),
    CHECK (body <> '' OR deleted_at IS NOT NULL),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, root_id) REFERENCES core.comments (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_comments_record ON core.comments (tenant_id, record_key, record_id, id);
CREATE INDEX idx_core_comments_root ON core.comments (tenant_id, root_id) WHERE root_id IS NOT NULL;
CREATE INDEX idx_core_comments_deleted ON core.comments (tenant_id, deleted_at) WHERE deleted_at IS NOT NULL;

-- Who said that they have seen a comment. It tells nobody.
CREATE TABLE core.comment_marks (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    comment_id UUID NOT NULL,
    membership_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, comment_id, membership_id),
    FOREIGN KEY (tenant_id, comment_id) REFERENCES core.comments (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, membership_id) REFERENCES core.memberships (tenant_id, id) ON DELETE CASCADE
);

-- Only the Core reads and writes them, after it asked the module whether the person sees the record: these
-- policies cannot know that. So nobody reaches a comment with a query of their own, not even an owner.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['comments', 'comment_marks']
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

ALTER TABLE core.notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE core.notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'repeat', 'status', 'due', 'done', 'morning', 'deadline', 'reminder', 'mention', 'everyone', 'reply', 'comment'));
ALTER TABLE core.notification_preferences
    ADD COLUMN on_reply BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN on_comment BOOLEAN NOT NULL DEFAULT true;
