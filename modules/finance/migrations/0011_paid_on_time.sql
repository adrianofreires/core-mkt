-- What a payment did not bring because the client paid on time is the discount of the invoice, and not something that the agency gave up later.
ALTER TABLE receipts ADD COLUMN on_time BOOLEAN NOT NULL DEFAULT FALSE CHECK (NOT on_time OR forgiven > 0);
