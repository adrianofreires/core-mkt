-- ADR-01 / EM-51: whoever leaves the team also leaves the client accounts assigned to them, so that a
-- later invitation does not bring them back. The Core does it together with ending the sessions, which
-- only the system actor may touch.
CREATE POLICY party_assignments_system_delete ON core.party_assignments
    FOR DELETE TO erp_app
    USING (tenant_id = core.rls_tenant_id() AND core.rls_actor() = 'system');
