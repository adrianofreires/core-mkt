-- EM-150: a client paid by card, and the money arrives weeks later. Until then the invoice is not paid, and nobody owes it either.
ALTER TABLE invoices ADD COLUMN coming_on DATE NULL; -- when the money should arrive
ALTER TABLE invoices ADD COLUMN disputed BOOLEAN NOT NULL DEFAULT FALSE; -- the client told their bank that they do not recognize the purchase
