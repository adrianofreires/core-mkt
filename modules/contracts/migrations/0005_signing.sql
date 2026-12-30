-- Contracts and addenda that wait for signatures (EM-108). The Core keeps the PDF, and who signed it: here is only where each
-- one is, for the lists and the rules.

-- The first signature already keeps a contract, and only all of them make it count. One that somebody refused after another
-- person signed stays as it is, and whoever wants another text makes another contract.
ALTER TABLE contracts DROP CONSTRAINT contracts_state_check, DROP CONSTRAINT contracts_kept_check, DROP CONSTRAINT contracts_closed_check;
ALTER TABLE contracts
    ADD CONSTRAINT contracts_state_check CHECK (state IN ('draft', 'waiting', 'refused', 'outside')),
    ADD CONSTRAINT contracts_kept_check CHECK (kept OR state <> 'outside' AND signed_count = 0),
    ADD CONSTRAINT contracts_closed_check CHECK (closed_why = '' OR state = 'outside' AND ends_on IS NOT NULL),
    -- The version that people sign or signed, or zero, and how many of them did.
    ADD COLUMN signing INTEGER NOT NULL DEFAULT 0 CHECK (signing >= 0),
    ADD COLUMN signed_count INTEGER NOT NULL DEFAULT 0 CHECK (signed_count BETWEEN 0 AND signs_count),
    ADD COLUMN signs_count INTEGER NOT NULL DEFAULT 0,
    -- When something happened to it for the last time, and until when the team said that it waits.
    ADD COLUMN waits_since DATE NULL,
    ADD COLUMN waits_until DATE NULL,
    ADD CONSTRAINT contracts_round_check CHECK (state NOT IN ('waiting', 'refused') OR signing > 0 AND waits_since IS NOT NULL AND signed_count < signs_count);
CREATE INDEX idx_contracts_waiting ON contracts (tenant_id, waits_since) WHERE state = 'waiting';
DROP INDEX idx_contracts_ending;
CREATE INDEX idx_contracts_ending ON contracts (tenant_id, ends_on) WHERE state = 'outside' AND closed_why = '' AND stops = '';

ALTER TABLE terms DROP CONSTRAINT terms_state_check;
ALTER TABLE terms
    ADD CONSTRAINT terms_state_check CHECK (state IN ('draft', 'waiting', 'refused', 'signed')),
    ADD COLUMN signing INTEGER NOT NULL DEFAULT 0 CHECK (signing >= 0),
    ADD COLUMN signed_count INTEGER NOT NULL DEFAULT 0 CHECK (signed_count BETWEEN 0 AND signs_count),
    ADD COLUMN signs_count INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN waits_since DATE NULL,
    ADD COLUMN waits_until DATE NULL,
    -- Somebody signed it once, so nobody deletes it.
    ADD COLUMN kept BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT terms_kept_check CHECK (kept OR signed_count = 0),
    ADD CONSTRAINT terms_round_check CHECK (state NOT IN ('waiting', 'refused') OR signing > 0 AND waits_since IS NOT NULL AND signed_count < signs_count);
-- One change at a time. An addendum that somebody refused after another person signed is over, and leaves its place.
DROP INDEX idx_terms_draft;
CREATE UNIQUE INDEX idx_terms_draft ON terms (tenant_id, contract_id) WHERE state IN ('draft', 'waiting') OR state = 'refused' AND signed_count = 0;
CREATE POLICY terms_kept ON terms AS RESTRICTIVE FOR DELETE TO erp_app USING (NOT kept);

-- The version of the Core that a signature is about, or zero for one that somebody only told about. The places are now those
-- of the Core and of the Country Packs.
ALTER TABLE signatures DROP CONSTRAINT signatures_place_check;
ALTER TABLE signatures
    ADD CONSTRAINT signatures_place_check CHECK (place ~ '^[a-z]{0,20}$'),
    ADD COLUMN signing INTEGER NOT NULL DEFAULT 0 CHECK (signing >= 0);
