-- An invoice may charge only money of the client, such as what the agency spent in their name: then it has no work.
ALTER TABLE invoices
    DROP CONSTRAINT invoices_amount_check,
    ADD CONSTRAINT invoices_charges CHECK (amount >= 0 AND amount + theirs > 0);
