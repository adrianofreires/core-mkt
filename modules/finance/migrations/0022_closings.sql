-- The months that the agency closed (EM-145). What an entry counts for the result of such a month never changes until somebody
-- opens it again. Moving money, writing notes, and dividing an entry in two change nothing of it.
CREATE TABLE closings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    month DATE NOT NULL CHECK (EXTRACT(DAY FROM month) = 1),
    outside TEXT[] NOT NULL, -- the categories that count for no result, which may change as they please
    pending INTEGER NOT NULL CHECK (pending >= 0), -- how many points there still were to look at
    closed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_by UUID NOT NULL, -- a membership
    reopened_at TIMESTAMPTZ NULL,
    reopened_by UUID NULL,
    reason TEXT NULL CHECK (LENGTH(TRIM(reason)) > 0),
    CHECK (NUM_NULLS(reopened_at, reopened_by, reason) IN (0, 3)),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, closed_by) REFERENCES core.memberships (tenant_id, id),
    FOREIGN KEY (tenant_id, reopened_by) REFERENCES core.memberships (tenant_id, id)
);
CREATE UNIQUE INDEX idx_closings_closed ON closings (tenant_id, month) WHERE reopened_at IS NULL;
CREATE INDEX idx_closings_month ON closings (tenant_id, month, id);

-- The result of each currency when somebody closed the month, for its history.
CREATE TABLE closing_results (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    closing_id UUID NOT NULL,
    currency CHAR(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    amount BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, closing_id, currency),
    FOREIGN KEY (tenant_id, closing_id) REFERENCES closings (tenant_id, id) ON DELETE CASCADE
);

-- How much a transaction moved each category of a closed month. It is always zero when one ends, so it says nothing to anybody.
CREATE TABLE closing_moves (
    tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE,
    closing_id UUID NOT NULL,
    category_id TEXT NOT NULL,
    currency CHAR(3) NOT NULL,
    amount BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, closing_id, category_id, currency),
    FOREIGN KEY (tenant_id, closing_id) REFERENCES closings (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE entries
    ADD COLUMN meant_on DATE NULL CHECK (EXTRACT(DAY FROM meant_on) = 1), -- the month of the work, when it was closed and the entry counts in another one
    DROP CONSTRAINT entries_piece_check,
    DROP CONSTRAINT entries_invoice_check,
    ADD CONSTRAINT entries_piece_check CHECK (piece IN ('work', 'theirs', 'late', 'tax', 'fee', 'back', 'back_theirs', 'off', 'tax_more', 'tax_less')),
    ADD CONSTRAINT entries_invoice_check CHECK ((invoice_id IS NULL) = (piece IS NULL) AND (invoice_id IS NOT NULL OR NUM_NONNULLS(receipt_id, refund_id) = 0)
        AND (invoice_id IS NULL OR client_id IS NOT NULL AND kind <> 'move' AND (kind = 'out') = (piece IN ('tax', 'fee', 'back', 'back_theirs', 'off', 'tax_more'))
            AND (refund_id IS NOT NULL) = (piece IN ('back', 'back_theirs')) AND NUM_NONNULLS(receipt_id, refund_id) = CASE WHEN paid_on IS NULL THEN 0 ELSE 1 END));

ALTER TABLE closings ENABLE ROW LEVEL SECURITY;
ALTER TABLE closings FORCE ROW LEVEL SECURITY;
ALTER TABLE closing_results ENABLE ROW LEVEL SECURITY;
ALTER TABLE closing_results FORCE ROW LEVEL SECURITY;
ALTER TABLE closing_moves ENABLE ROW LEVEL SECURITY;
ALTER TABLE closing_moves FORCE ROW LEVEL SECURITY;

-- Whoever writes an entry has to know that a month is closed. Only who sees the whole agency closes one, and the module asks for
-- the permission. Nobody deletes a closing.
CREATE POLICY closings_select ON closings FOR SELECT TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'));
CREATE POLICY closings_insert ON closings FOR INSERT TO erp_app
    WITH CHECK (core.rls_is_full_agency() AND closed_by = core.rls_membership_id() AND reopened_at IS NULL);
CREATE POLICY closings_update ON closings FOR UPDATE TO erp_app
    USING (core.rls_is_full_agency() AND reopened_at IS NULL)
    WITH CHECK (core.rls_is_full_agency() AND reopened_by = core.rls_membership_id());
CREATE POLICY closing_results_select ON closing_results FOR SELECT TO erp_app
    USING (core.rls_is_full_agency());
CREATE POLICY closing_results_insert ON closing_results FOR INSERT TO erp_app
    WITH CHECK (core.rls_is_full_agency());
CREATE POLICY closing_moves_all ON closing_moves FOR ALL TO erp_app
    USING (core.rls_actor() IN ('agency_member', 'system'))
    WITH CHECK (core.rls_actor() IN ('agency_member', 'system'));

-- Adds up what a transaction moves in the closed months. It looks only at the row that changed, because a person does not see
-- every entry. Whoever closes a month holds the same lock alone, so no entry that it did not count enters behind its back.
CREATE FUNCTION count_closed() RETURNS TRIGGER LANGUAGE plpgsql SET search_path = pg_catalog, mod_finance AS $$
DECLARE
    tenant UUID;
BEGIN
    IF TG_OP = 'UPDATE' AND (OLD.belongs_on, OLD.kind, OLD.amount, OLD.currency) = (NEW.belongs_on, NEW.kind, NEW.amount, NEW.currency)
        AND OLD.category_id IS NOT DISTINCT FROM NEW.category_id THEN
        RETURN NULL;
    END IF;
    tenant := CASE WHEN TG_OP = 'DELETE' THEN OLD.tenant_id ELSE NEW.tenant_id END;
    PERFORM pg_advisory_xact_lock_shared(hashtextextended('mod_finance.closings:' || tenant::text, 0));
    IF TG_OP <> 'INSERT' AND OLD.kind <> 'move' THEN
        INSERT INTO closing_moves (tenant_id, closing_id, category_id, currency, amount)
        SELECT c.tenant_id, c.id, OLD.category_id, OLD.currency, CASE WHEN OLD.kind = 'in' THEN -OLD.amount ELSE OLD.amount END
        FROM closings c WHERE c.tenant_id = tenant AND c.month = OLD.belongs_on AND c.reopened_at IS NULL AND NOT OLD.category_id = ANY (c.outside)
        ON CONFLICT (tenant_id, closing_id, category_id, currency) DO UPDATE SET amount = closing_moves.amount + EXCLUDED.amount;
    END IF;
    IF TG_OP <> 'DELETE' AND NEW.kind <> 'move' THEN
        INSERT INTO closing_moves (tenant_id, closing_id, category_id, currency, amount)
        SELECT c.tenant_id, c.id, NEW.category_id, NEW.currency, CASE WHEN NEW.kind = 'in' THEN NEW.amount ELSE -NEW.amount END
        FROM closings c WHERE c.tenant_id = tenant AND c.month = NEW.belongs_on AND c.reopened_at IS NULL AND NOT NEW.category_id = ANY (c.outside)
        ON CONFLICT (tenant_id, closing_id, category_id, currency) DO UPDATE SET amount = closing_moves.amount + EXCLUDED.amount;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER entries_count_closed AFTER INSERT OR UPDATE OR DELETE ON entries FOR EACH ROW EXECUTE FUNCTION count_closed();

-- The module says it in words before this. Here it is for what the module forgot.
CREATE FUNCTION keep_closed() RETURNS TRIGGER LANGUAGE plpgsql SET search_path = pg_catalog, mod_finance AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM closing_moves m WHERE m.tenant_id = NEW.tenant_id AND m.closing_id = NEW.closing_id AND m.category_id = NEW.category_id AND m.currency = NEW.currency AND m.amount <> 0) THEN
        RAISE EXCEPTION 'the month is closed' USING ERRCODE = 'check_violation', CONSTRAINT = 'finance_month_closed';
    END IF;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER closing_moves_keep AFTER INSERT OR UPDATE ON closing_moves DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION keep_closed();
