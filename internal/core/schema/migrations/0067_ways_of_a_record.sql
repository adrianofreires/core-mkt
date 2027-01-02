-- EM-158: what the client reads when the agency does not take their automatic payment for one record.
ALTER TABLE core.pay_mails DROP CONSTRAINT pay_mails_auto_check;
ALTER TABLE core.pay_mails ADD CONSTRAINT pay_mails_auto_check CHECK (auto IN ('', 'takes', 'more', 'refused', 'late', 'off', 'other'));
