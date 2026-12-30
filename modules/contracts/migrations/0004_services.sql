-- The way of each service of a contract (EM-106): its pieces, the project that delivers it, and an adjustment that the agency
-- let pass.

-- id is the same while the service goes from the contract to its changes, so that a project knows what it works on.
-- pieces has the channels, each with its name of that day and how many pieces it gets.
ALTER TABLE contract_lines ADD COLUMN id UUID NULL,
    ADD COLUMN pieces JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(pieces) = 'array');
ALTER TABLE term_lines ADD COLUMN id UUID NULL,
    ADD COLUMN pieces JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(pieces) = 'array');

-- Row-Level Security would hide every row from the migration.
ALTER TABLE contract_lines NO FORCE ROW LEVEL SECURITY;
ALTER TABLE term_lines NO FORCE ROW LEVEL SECURITY;
ALTER TABLE contract_pieces NO FORCE ROW LEVEL SECURITY;

-- The same name, in the same place among those with that name, is the same service in every version of a contract.
UPDATE contract_lines l SET id = md5(l.contract_id::text || ':' || n.nth || ':' || l.name)::uuid
FROM (SELECT tenant_id, contract_id, position, row_number() OVER (PARTITION BY tenant_id, contract_id, name ORDER BY position) AS nth FROM contract_lines) n
WHERE n.tenant_id = l.tenant_id AND n.contract_id = l.contract_id AND n.position = l.position;
UPDATE term_lines l SET id = md5(l.contract_id::text || ':' || n.nth || ':' || l.name)::uuid
FROM (SELECT tenant_id, term_id, position, row_number() OVER (PARTITION BY tenant_id, term_id, name ORDER BY position) AS nth FROM term_lines) n
WHERE n.tenant_id = l.tenant_id AND n.term_id = l.term_id AND n.position = l.position;

-- The pieces were of the whole contract. They go to its first service of the agency that repeats, and somebody may move them.
UPDATE contract_lines l SET pieces = p.pieces
FROM (SELECT tenant_id, contract_id, jsonb_agg(jsonb_build_object('channel', channel, 'name', name, 'count', count) ORDER BY position) AS pieces
      FROM contract_pieces GROUP BY tenant_id, contract_id) p
WHERE p.tenant_id = l.tenant_id AND p.contract_id = l.contract_id
  AND l.position = (SELECT f.position FROM contract_lines f WHERE f.tenant_id = l.tenant_id AND f.contract_id = l.contract_id
                    ORDER BY f.money <> 'agency', f.bill <> 'month', f.position LIMIT 1);
UPDATE term_lines l SET pieces = p.pieces
FROM (SELECT tenant_id, contract_id, jsonb_agg(jsonb_build_object('channel', channel, 'name', name, 'count', count) ORDER BY position) AS pieces
      FROM contract_pieces GROUP BY tenant_id, contract_id) p
WHERE p.tenant_id = l.tenant_id AND p.contract_id = l.contract_id
  AND l.position = (SELECT f.position FROM term_lines f WHERE f.tenant_id = l.tenant_id AND f.term_id = l.term_id
                    ORDER BY f.money <> 'agency', f.bill <> 'month', f.position LIMIT 1);

ALTER TABLE contract_lines FORCE ROW LEVEL SECURITY;
ALTER TABLE term_lines FORCE ROW LEVEL SECURITY;
DROP TABLE contract_pieces;
ALTER TABLE contract_lines ALTER COLUMN id SET NOT NULL, ADD UNIQUE (tenant_id, contract_id, id);
ALTER TABLE term_lines ALTER COLUMN id SET NOT NULL, ADD UNIQUE (tenant_id, term_id, id);

-- An adjustment that the contract allows and that the agency did not make. The next one counts from day.
CREATE TABLE skips (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    day DATE NOT NULL,
    why TEXT NOT NULL CHECK (why IN ('client', 'keep', 'index', 'other')),
    note TEXT NOT NULL DEFAULT '' CHECK (why <> 'other' OR note <> ''),
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, contract_id, day),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);

-- The project that delivers a service of a contract. It is of another module, so its ID has no key: one that is gone counts
-- as none.
CREATE TABLE works (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    contract_id UUID NOT NULL,
    line_id UUID NOT NULL,
    project_id UUID NOT NULL,
    author_id UUID NOT NULL, -- a membership
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, contract_id, line_id),
    FOREIGN KEY (tenant_id, contract_id) REFERENCES contracts (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, author_id) REFERENCES core.memberships (tenant_id, id)
);
CREATE INDEX idx_works_project ON works (tenant_id, project_id);

DO $$
DECLARE
    tbl TEXT;
BEGIN
    -- Whoever sees the contract.
    FOREACH tbl IN ARRAY ARRAY['skips', 'works']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('CREATE POLICY %I ON %I FOR SELECT TO erp_app
            USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = %I.tenant_id AND c.id = %I.contract_id))', tbl || '_select', tbl, tbl, tbl);
        EXECUTE format('CREATE POLICY %I ON %I FOR INSERT TO erp_app
            WITH CHECK (author_id = core.rls_membership_id() AND EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = %I.tenant_id AND c.id = %I.contract_id))', tbl || '_insert', tbl, tbl, tbl);
        EXECUTE format('CREATE POLICY %I ON %I FOR DELETE TO erp_app
            USING (EXISTS (SELECT 1 FROM contracts c WHERE c.tenant_id = %I.tenant_id AND c.id = %I.contract_id))', tbl || '_delete', tbl, tbl, tbl);
    END LOOP;
END
$$;

-- When a draft changed for the last time, for the rule about those that nobody finishes.
CREATE INDEX idx_contracts_idle ON contracts (tenant_id, updated_at) WHERE state = 'draft';
