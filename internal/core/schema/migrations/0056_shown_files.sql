-- The page of the portal with every file of a client (EM-116).
CREATE INDEX idx_core_attachments_shown ON core.attachments (tenant_id, shown_to, record_key, record_id) WHERE shown_to IS NOT NULL AND deleted_at IS NULL;
