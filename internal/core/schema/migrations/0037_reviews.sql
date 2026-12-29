-- ADR-01 / EM-88: the versions of a record that the team reviews, such as a piece of a campaign, and what was decided
-- about each one. A version that was sent never changes, and nobody changes or deletes a decision: the database refuses it.

CREATE TABLE core.review_versions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL, -- the kind of the record, such as approvals.piece
    record_id UUID NOT NULL,
    number INT NOT NULL CHECK (number > 0),
    caption TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(caption) <= 20000),
    note TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(note) <= 2000), -- what changed since the one before
    author_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    sent_at TIMESTAMPTZ NULL, -- empty for a draft, the only one that may change
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, record_key, record_id, number),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);

CREATE TABLE core.review_items (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    version_id UUID NOT NULL,
    position INT NOT NULL CHECK (position >= 0),
    -- One of core.attachments, which has its content, or a video of another site, of which there is only the address.
    attachment_id UUID NULL,
    url TEXT NULL CHECK (url LIKE 'https://%' AND LENGTH(url) <= 500),
    name TEXT NOT NULL CHECK (CHAR_LENGTH(name) BETWEEN 1 AND 255),
    CHECK ((attachment_id IS NULL) <> (url IS NULL)),
    PRIMARY KEY (tenant_id, version_id, position),
    FOREIGN KEY (tenant_id, version_id) REFERENCES core.review_versions (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_core_review_items_attachment ON core.review_items (tenant_id, attachment_id) WHERE attachment_id IS NOT NULL;

CREATE TABLE core.review_decisions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    version_id UUID NOT NULL,
    member_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approve', 'change', 'reopen')),
    -- The approval was complete with this one.
    final BOOLEAN NOT NULL DEFAULT FALSE CHECK (NOT final OR decision = 'approve'),
    -- The names of the reasons as they were then: the agency may take one out of its list.
    reasons TEXT[] NOT NULL DEFAULT '{}' CHECK (decision = 'change' OR reasons = '{}'),
    message TEXT NOT NULL DEFAULT '' CHECK (CHAR_LENGTH(message) <= 2000),
    -- What was decided about: the SHA-256 of the files, in order, and of the caption.
    fingerprint TEXT NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    contents JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CLOCK_TIMESTAMP(),
    -- Without ON DELETE: a version with a decision does not go away.
    FOREIGN KEY (tenant_id, version_id) REFERENCES core.review_versions (tenant_id, id),
    FOREIGN KEY (tenant_id, member_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_core_review_decisions_version ON core.review_decisions (tenant_id, version_id, id);

-- As core.attachments: only the module knows who sees a record, so the Core asks it first and then works as the system.
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['review_versions', 'review_items', 'review_decisions']
    LOOP
        EXECUTE format('ALTER TABLE core.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE core.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_insert', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview())', tbl || '_block_preview_update', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT core.rls_is_preview())', tbl || '_block_preview_delete', tbl);
        EXECUTE format('CREATE POLICY %I ON core.%I FOR SELECT TO erp_app
            USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = ''system'')', tbl || '_read', tbl);
    END LOOP;
END
$$;
CREATE POLICY review_versions_write ON core.review_versions
    FOR INSERT TO erp_app WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
CREATE POLICY review_versions_draft ON core.review_versions
    FOR UPDATE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND sent_at IS NULL)
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
-- Only together with its record, and the decisions hold the version of one that has them.
CREATE POLICY review_versions_forget ON core.review_versions
    FOR DELETE TO erp_app USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');

-- What a version has changes only while it is a draft.
CREATE POLICY review_items_write ON core.review_items
    FOR INSERT TO erp_app WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND EXISTS (
        SELECT 1 FROM core.review_versions v WHERE v.tenant_id = review_items.tenant_id AND v.id = review_items.version_id AND v.sent_at IS NULL));
CREATE POLICY review_items_draft ON core.review_items
    FOR DELETE TO erp_app USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system' AND EXISTS (
        SELECT 1 FROM core.review_versions v WHERE v.tenant_id = review_items.tenant_id AND v.id = review_items.version_id AND v.sent_at IS NULL));
REVOKE UPDATE ON core.review_items FROM erp_app;

CREATE POLICY review_decisions_append ON core.review_decisions
    FOR INSERT TO erp_app WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
REVOKE UPDATE, DELETE ON core.review_decisions FROM erp_app;

-- What is inside a file, for the record of a decision. The worker writes it while it reads the file, and a file from
-- before this has none.
ALTER TABLE core.attachments ADD COLUMN sha256 TEXT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$');

-- A comment on a version: which one, its number in the record, and where it points. What is resolved stays.
ALTER TABLE core.comments
    ADD COLUMN number INT NULL CHECK (number > 0),
    ADD COLUMN version INT NULL CHECK (version > 0),
    ADD COLUMN place JSONB NULL CHECK (LENGTH(place::text) <= 60000),
    ADD COLUMN resolved_at TIMESTAMPTZ NULL,
    ADD COLUMN resolved_by UUID NULL,
    ADD CONSTRAINT comments_position_check CHECK ((number IS NULL) = (version IS NULL) AND (place IS NULL OR number IS NOT NULL) AND (number IS NULL OR root_id IS NULL)),
    ADD CONSTRAINT comments_resolved_check CHECK (resolved_at IS NULL OR number IS NOT NULL),
    ADD CONSTRAINT comments_resolved_by_fkey FOREIGN KEY (tenant_id, resolved_by) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (resolved_by);
CREATE UNIQUE INDEX uq_core_comments_number ON core.comments (tenant_id, record_key, record_id, number) WHERE number IS NOT NULL;
