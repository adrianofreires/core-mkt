-- EM-159: an e-mail that reminds a client of a record that they already received.
ALTER TABLE core.pay_mails ADD COLUMN reminds BOOLEAN NOT NULL DEFAULT FALSE;
