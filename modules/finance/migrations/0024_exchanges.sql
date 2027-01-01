-- EM-151: a service exchanged the money of a client for another currency. The entries of that go away with the payment, or with the
-- refund, that brought them.
ALTER TABLE entries ADD COLUMN exchange_id UUID NULL; -- of receipts or of refunds
CREATE INDEX idx_entries_exchange ON entries (tenant_id, exchange_id) WHERE exchange_id IS NOT NULL;
