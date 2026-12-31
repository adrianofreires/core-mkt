-- Contracts in the Client Portal (EM-113). A contract is shown to one client, and not to whoever it is of later: one that
-- goes to another client is internal again.
ALTER TABLE contracts
    ADD COLUMN shown_to UUID NULL,
    ADD COLUMN shown_on DATE NULL,
    -- The last day about which the client already heard, so that nobody hears twice of the same one.
    ADD COLUMN end_told_for DATE NULL,
    ADD CONSTRAINT contracts_shown_check CHECK ((shown_to IS NULL) = (shown_on IS NULL));
CREATE INDEX idx_contracts_shown ON contracts (tenant_id, shown_to) WHERE shown_to IS NOT NULL;

-- A contact reads what the agency showed to their own client, and never a draft. What is inside a contract asks whether the
-- contract is there, for the same contact.
CREATE POLICY contracts_portal ON contracts FOR SELECT TO erp_app
    USING (core.rls_actor() = 'client_user' AND shown_to = core.rls_party_id() AND client_id = shown_to AND state <> 'draft');

DO $$
DECLARE
    one RECORD;
BEGIN
    FOR one IN SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r' LOOP
        IF one.relname IN ('contracts', 'contract_lines', 'installments', 'terms', 'term_lines', 'term_installments', 'signatures') THEN
            -- They read, and change nothing: who signs does it through the Core.
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (core.rls_actor() <> ''client_user'')', one.relname || '_team_inserts', one.relname);
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR UPDATE TO erp_app USING (core.rls_actor() <> ''client_user'')', one.relname || '_team_updates', one.relname);
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR DELETE TO erp_app USING (core.rls_actor() <> ''client_user'')', one.relname || '_team_deletes', one.relname);
        ELSE
            -- Tasks, notes, checklists, projects, the history, and what the agency decided by itself.
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR ALL TO erp_app USING (core.rls_actor() <> ''client_user'')', one.relname || '_team_only', one.relname);
        END IF;
    END LOOP;
END $$;

-- An addendum that is a draft, or that somebody refused, is only of the team, with its services and its amounts.
CREATE POLICY terms_portal ON terms AS RESTRICTIVE FOR SELECT TO erp_app
    USING (core.rls_actor() <> 'client_user' OR state IN ('signed', 'waiting'));
CREATE POLICY term_lines_portal ON term_lines AS RESTRICTIVE FOR SELECT TO erp_app
    USING (core.rls_actor() <> 'client_user' OR EXISTS (SELECT 1 FROM terms t WHERE t.tenant_id = term_lines.tenant_id AND t.id = term_lines.term_id));
CREATE POLICY term_installments_portal ON term_installments AS RESTRICTIVE FOR SELECT TO erp_app
    USING (core.rls_actor() <> 'client_user' OR EXISTS (SELECT 1 FROM terms t WHERE t.tenant_id = term_installments.tenant_id AND t.id = term_installments.term_id));
