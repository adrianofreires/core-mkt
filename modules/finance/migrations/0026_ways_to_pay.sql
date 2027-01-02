-- EM-158: how the client may pay each invoice by a service, as sdk.PayWays writes it. Empty is what the settings say.
ALTER TABLE invoices ADD COLUMN pay_ways TEXT NOT NULL DEFAULT '' CHECK (LENGTH(pay_ways) <= 500);
