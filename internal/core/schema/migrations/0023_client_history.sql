-- ADR-02 / EM-71: the history of a client reads the audit trail by whom the entry is about, and that of a
-- contact by the client whose page the person used.
CREATE INDEX idx_core_audit_logs_party ON core.audit_logs (tenant_id, entity_id, id DESC) WHERE entity_type = 'party';
CREATE INDEX idx_core_audit_logs_party_client ON core.audit_logs (tenant_id, (diff_redacted->>'client_id'), id DESC)
    WHERE entity_type = 'party' AND diff_redacted ? 'client_id';
