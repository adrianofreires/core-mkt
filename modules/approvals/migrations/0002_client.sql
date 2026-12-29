-- What the client answers about a piece that the team sent to them (EM-91). The Core keeps the sendings and the answers.

ALTER TABLE pieces DROP CONSTRAINT pieces_state_check,
    ADD CONSTRAINT pieces_state_check CHECK (state IN ('draft', 'review', 'changes', 'approved', 'client', 'client_changes', 'client_approved')),
    -- The client that received a version of it, and not whoever the piece is of later. Empty while everything is internal.
    ADD COLUMN shown_to UUID NULL CHECK (shown_to IS NULL OR shown_to = client_id),
    -- How many contacts have to approve, and how many did.
    ADD COLUMN asked INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN answered INTEGER NOT NULL DEFAULT 0;
CREATE INDEX idx_pieces_shown ON pieces (tenant_id, shown_to) WHERE shown_to IS NOT NULL;

-- Whoever signs in to the portal, and whoever comes by a link, reads the pieces that their client received, and nothing
-- else of the module.
CREATE POLICY pieces_portal ON pieces FOR SELECT TO erp_app
    USING (core.rls_actor() IN ('client_user', 'guest_token') AND shown_to = core.rls_party_id() AND client_id = shown_to);
DO $$
DECLARE
    one RECORD;
BEGIN
    FOR one IN SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r' LOOP
        IF one.relname = 'pieces' THEN
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (core.rls_actor() NOT IN (''client_user'', ''guest_token''))', one.relname || '_team_inserts', one.relname);
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR UPDATE TO erp_app USING (core.rls_actor() NOT IN (''client_user'', ''guest_token''))', one.relname || '_team_updates', one.relname);
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR DELETE TO erp_app USING (core.rls_actor() NOT IN (''client_user'', ''guest_token''))', one.relname || '_team_deletes', one.relname);
        ELSE
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR ALL TO erp_app USING (core.rls_actor() NOT IN (''client_user'', ''guest_token''))', one.relname || '_team_only', one.relname);
        END IF;
    END LOOP;
END $$;
