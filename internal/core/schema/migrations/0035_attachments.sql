-- ADR-02 / EM-86: the files and the links that the team keeps with a record. A file itself is in the storage (S3), and
-- here is what the Core knows about it. Modules read none of it (EM-74).

CREATE TABLE core.attachments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    record_key TEXT NOT NULL, -- the kind of the record, such as projects.task
    record_id UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('file', 'link')),
    name TEXT NOT NULL CHECK (CHAR_LENGTH(name) BETWEEN 1 AND 255),
    url TEXT NULL CHECK (url LIKE 'https://%' AND LENGTH(url) <= 2000),
    size_bytes BIGINT NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    -- What the server found inside the file, and not what the browser said. Only some types open on the page.
    mime_type TEXT NOT NULL DEFAULT 'application/octet-stream',
    -- Nobody opens a file before it is ready: it was sent, and then the antivirus reads it.
    state TEXT NOT NULL CHECK (state IN ('sending', 'checking', 'ready', 'refused')),
    refused_for TEXT NULL CHECK (refused_for IN ('virus', 'unsure', 'type', 'image', 'missing')),
    thumbnail_type TEXT NULL CHECK (thumbnail_type IN ('image/jpeg', 'image/png')),
    -- The portal opens in a later delivery, and until then the database refuses anything else.
    visibility TEXT NOT NULL DEFAULT 'internal_only' CHECK (visibility = 'internal_only'),
    author_id UUID NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- When a worker takes the next step: check it, or copy it to the second storage. One that works has it in the future.
    next_at TIMESTAMPTZ NULL,
    tries SMALLINT NOT NULL DEFAULT 0,
    copied_at TIMESTAMPTZ NULL,
    deleted_at TIMESTAMPTZ NULL,
    deleted_by UUID NULL,
    -- When it leaves the storage, and then this row goes too.
    purge_at TIMESTAMPTZ NULL,
    CHECK ((kind = 'link') = (url IS NOT NULL)),
    CHECK (kind = 'file' OR state = 'ready'),
    CHECK ((state = 'refused') = (refused_for IS NOT NULL)),
    CHECK (deleted_at IS NULL OR purge_at IS NOT NULL),
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (author_id),
    FOREIGN KEY (tenant_id, deleted_by) REFERENCES core.memberships (tenant_id, id) ON DELETE SET NULL (deleted_by)
);
CREATE INDEX idx_core_attachments_record ON core.attachments (tenant_id, record_key, record_id, id DESC);
CREATE INDEX idx_core_attachments_next ON core.attachments (tenant_id, next_at) WHERE next_at IS NOT NULL;
CREATE INDEX idx_core_attachments_purge ON core.attachments (tenant_id, purge_at) WHERE purge_at IS NOT NULL;

ALTER TABLE core.attachments ENABLE ROW LEVEL SECURITY;
ALTER TABLE core.attachments FORCE ROW LEVEL SECURITY;
CREATE POLICY attachments_block_preview_insert ON core.attachments AS RESTRICTIVE
    FOR INSERT TO erp_app WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY attachments_block_preview_update ON core.attachments AS RESTRICTIVE
    FOR UPDATE TO erp_app USING (true) WITH CHECK (NOT core.rls_is_preview());
CREATE POLICY attachments_block_preview_delete ON core.attachments AS RESTRICTIVE
    FOR DELETE TO erp_app USING (NOT core.rls_is_preview());
-- As core.comments: only the module knows who sees a record, so the Core asks it first and then works as the system.
CREATE POLICY attachments_system ON core.attachments
    FOR ALL TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system')
    WITH CHECK (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
-- The worker asks which agencies have something to do, as with core.outbox_events.
CREATE POLICY attachments_scheduler ON core.attachments
    FOR SELECT TO erp_app USING (core.rls_actor() = 'scheduler' AND core.rls_tenant_id() IS NULL AND (next_at IS NOT NULL OR purge_at IS NOT NULL));

ALTER TABLE core.tenants
    ADD COLUMN file_limit_mb INT NOT NULL DEFAULT 500 CHECK (file_limit_mb IN (100, 500, 1024)),
    ADD COLUMN file_kinds_off TEXT[] NOT NULL DEFAULT '{}'
        CHECK (file_kinds_off <@ '{image,document,media,design,archive}'::TEXT[]);
GRANT UPDATE (file_limit_mb, file_kinds_off) ON core.tenants TO erp_app;
