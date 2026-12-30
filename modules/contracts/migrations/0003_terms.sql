-- What happens to a contract after somebody signs it (EM-105): who signed it, the changes to it, and its end. Amounts are in
-- minor units, and percentages in hundredths, as in the first migration.

-- "outside" is a contract that was signed somewhere else, and that somebody of the agency said so.
ALTER TABLE contracts DROP CONSTRAINT contracts_state_check;
ALTER TABLE contracts ADD CONSTRAINT contracts_state_check CHECK (state IN ('draft', 'outside'));

ALTER TABLE contracts
    -- It left the draft at least once, so it has signatures, and nobody deletes it.
    ADD COLUMN kept BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT contracts_kept_check CHECK (kept OR state = 'draft'),
    -- What the signed text says about the price: an index with its name, or a fixed percentage.
    ADD COLUMN adjust TEXT NOT NULL DEFAULT '' CHECK (adjust IN ('', 'index', 'fixed')),
    ADD COLUMN adjust_name TEXT NOT NULL DEFAULT '',
    ADD COLUMN adjust_rate INTEGER NOT NULL DEFAULT 0 CHECK (adjust_rate BETWEEN 0 AND 10000),
    ADD COLUMN adjust_months INTEGER NOT NULL DEFAULT 12 CHECK (adjust_months IN (6, 12, 24)),
    -- When the next one may be. Whatever changes the contract calculates it again.
    ADD COLUMN adjust_on DATE NULL,
    ADD COLUMN notice_days INTEGER NOT NULL DEFAULT 0 CHECK (notice_days BETWEEN 0 AND 365),
    -- Who does not want it to go on after the last day, although its text says that it does.
    ADD COLUMN stops TEXT NOT NULL DEFAULT '' CHECK (stops IN ('', 'client', 'agency')),
    ADD COLUMN stops_note TEXT NOT NULL DEFAULT '',
    -- A contract that ended has a reason. ends_on is then the last day of service, and ended_before what it was.
    ADD COLUMN closed_why TEXT NOT NULL DEFAULT '' CHECK (closed_why IN ('', 'term', 'client', 'agency', 'both', 'unpaid')),
    ADD COLUMN closed_note TEXT NOT NULL DEFAULT '',
    ADD COLUMN asked_on DATE NULL,
    ADD COLUMN penalty BIGINT NOT NULL DEFAULT 0 CHECK (penalty >= 0),
    ADD COLUMN ended_before DATE NULL,
    ADD CONSTRAINT contracts_closed_check CHECK (closed_why = '' OR state <> 'draft' AND ends_on IS NOT NULL);
CREATE INDEX idx_contracts_ending ON contracts (tenant_id, ends_on) WHERE state <> 'draft' AND closed_why = '' AND stops = '';

-- The changes to a contract in force, in the order of signed_at. Each one has everything that is
-- worth from its first day on, so that the past never needs to be calculated from what the contract says now.
CREATE TABLE terms (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('adjust', 'renew', 'addendum')),
    -- An addendum changes nothing while it is a draft. The others are of the signed text, and need no signature.
    state TEXT NOT NULL DEFAULT 'signed' CHECK (state IN ('draft', 'signed')),
    number INTEGER NOT NULL DEFAULT 0,
    starts_on DATE NOT NULL,
    ends_on DATE NULL,
    ended_before DATE NULL, -- the last day of the contract before this change
    due_day INTEGER NOT NULL CHECK (due_day BETWEEN 1 AND 31),
    split INTEGER NOT NULL DEFAULT 1 CHECK (split BETWEEN 1 AND 60), -- of what an addendum charges once
    split_from DATE NULL,
    percent INTEGER NOT NULL DEFAULT 0 CHECK (percent BETWEEN -10000 AND 100000),
    source TEXT NOT NULL DEFAULT '', -- where the percentage came from
    reason TEXT NOT NULL DEFAULT '',
    -- The change that was the last one when somebody wrote this draft. After another one, they look at it again.
    follows UUID NULL,
    revision INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    signed_at TIMESTAMPTZ NULL, -- when it came into the contract, which is its place among the others
    created_by UUID NULL REFERENCES core.users(id), -- nobody, for a renewal that the system made
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, contract_id, id),
    CHECK ((kind = 'addendum') = (number > 0)),
    CHECK (kind = 'addendum' OR state = 'signed'),
    CHECK ((state = 'signed') = (signed_at IS NOT NULL)),
    CHECK (ends_on >= starts_on),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_terms_contract ON terms (tenant_id, contract_id, id);
CREATE UNIQUE INDEX idx_terms_draft ON terms (tenant_id, contract_id) WHERE state = 'draft';
CREATE UNIQUE INDEX idx_terms_number ON terms (tenant_id, contract_id, number) WHERE number > 0;

-- What repeats from the first day of a change on, and what an addendum charges once.
CREATE TABLE term_lines (LIKE contract_lines INCLUDING DEFAULTS INCLUDING CONSTRAINTS);
ALTER TABLE term_lines ADD COLUMN term_id UUID NOT NULL;
ALTER TABLE term_lines ADD PRIMARY KEY (tenant_id, term_id, position),
    ADD FOREIGN KEY (tenant_id) REFERENCES core.tenants (id) ON DELETE CASCADE,
    ADD FOREIGN KEY (tenant_id, contract_id, term_id) REFERENCES terms (tenant_id, contract_id, id) ON DELETE CASCADE;
CREATE INDEX idx_term_lines_service ON term_lines (tenant_id, service_id) WHERE service_id IS NOT NULL;

CREATE TABLE term_installments (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    term_id UUID NOT NULL,
    position INTEGER NOT NULL,
    due_on DATE NOT NULL,
    amount BIGINT NOT NULL CHECK (amount >= 0),
    PRIMARY KEY (tenant_id, term_id, position),
    FOREIGN KEY (tenant_id, contract_id, term_id) REFERENCES terms (tenant_id, contract_id, id) ON DELETE CASCADE
);

-- What somebody of the agency said about a signature somewhere else. Nobody changes or deletes a row: a mistake gets another
-- row, which voids it. So whatever was signed once is never deleted.
CREATE TABLE signatures (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    term_id UUID NULL, -- the addendum, or the contract itself
    voids UUID NULL,
    signed_on DATE NULL,
    place TEXT NOT NULL DEFAULT '' CHECK (place IN ('', 'paper', 'service', 'govbr')),
    names TEXT[] NOT NULL DEFAULT '{}',
    why TEXT NOT NULL DEFAULT '',
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, voids),
    CHECK ((voids IS NULL) = (signed_on IS NOT NULL AND place <> '')),
    CHECK (voids IS NULL OR why <> ''),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, contract_id, term_id) REFERENCES terms (tenant_id, contract_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, voids) REFERENCES signatures (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_signatures_contract ON signatures (tenant_id, contract_id, id);

DO $$
DECLARE
    tbl TEXT;
BEGIN
    -- Whoever sees the contract.
    FOREACH tbl IN ARRAY ARRAY['terms', 'term_lines', 'term_installments', 'signatures']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON %I FOR SELECT TO erp_app
            USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = %I.tenant_id AND c.id = %I.contract_id))', tbl || '_select', tbl, tbl, tbl);
        EXECUTE format('CREATE POLICY %I ON %I FOR INSERT TO erp_app
            WITH CHECK (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = %I.tenant_id AND c.id = %I.contract_id))', tbl || '_insert', tbl, tbl, tbl);
    END LOOP;
    -- Not the signatures.
    FOREACH tbl IN ARRAY ARRAY['term_lines', 'term_installments']
    LOOP
        EXECUTE format('CREATE POLICY %I ON %I FOR DELETE TO erp_app
            USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = %I.tenant_id AND c.id = %I.contract_id))', tbl || '_delete', tbl, tbl, tbl);
    END LOOP;
END
$$;
CREATE POLICY signatures_own ON signatures AS RESTRICTIVE FOR INSERT TO erp_app WITH CHECK (author_id = core.rls_membership_id());
CREATE POLICY terms_update ON terms FOR UPDATE TO erp_app
    USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = terms.tenant_id AND c.id = terms.contract_id))
    WITH CHECK (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = terms.tenant_id AND c.id = terms.contract_id));
CREATE POLICY terms_delete ON terms FOR DELETE TO erp_app
    USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = terms.tenant_id AND c.id = terms.contract_id)
        AND NOT EXISTS (SELECT 1 FROM signatures s WHERE s.tenant_id = terms.tenant_id AND s.term_id = terms.id));

-- One that left the draft is closed, and never deleted.
DROP POLICY contracts_delete ON contracts;
CREATE POLICY contracts_delete ON contracts FOR DELETE TO erp_app
    USING (core.rls_in_scope(client_id, created_by, ARRAY[owner_id]) AND NOT kept);

-- The system renews what the signed text says that renews, and writes in the history that nobody did it.
DROP POLICY contracts_update ON contracts;
CREATE POLICY contracts_update ON contracts FOR UPDATE TO erp_app
    USING (core.rls_actor() = 'system' OR core.rls_in_scope(client_id, created_by, ARRAY[owner_id]))
    WITH CHECK (core.rls_actor() = 'system' OR core.rls_in_scope(client_id, created_by, ARRAY[owner_id]));
ALTER TABLE activity ALTER COLUMN actor_id DROP NOT NULL;
DROP POLICY activity_own ON activity;
CREATE POLICY activity_own ON activity AS RESTRICTIVE FOR INSERT TO erp_app
    WITH CHECK (actor_id = core.rls_membership_id() OR actor_id IS NULL AND core.rls_actor() = 'system');
