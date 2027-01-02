-- EM-155: the automatic payment of Pix, where the bank of the client has to know of each charge some days before it is due.

-- How many days before it is due a charge goes to the service, at the earliest and at the latest. Zero in both is on the day.
ALTER TABLE core.gateway_agreements ADD COLUMN first_day INT NOT NULL DEFAULT 0;
ALTER TABLE core.gateway_agreements ADD COLUMN last_day INT NOT NULL DEFAULT 0;
ALTER TABLE core.gateway_agreements ADD CONSTRAINT gateway_agreements_days_check CHECK (last_day >= 0 AND first_day >= last_day);

-- The service did not let this account ask a client for the next charges, and nobody is asked until then.
ALTER TABLE core.gateways ADD COLUMN keeps_off_until TIMESTAMPTZ NULL;
