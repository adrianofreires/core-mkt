-- The months of the index from which the percentage of a change came, when somebody searched them (EM-110). The next search goes
-- on from the last one, so that each month counts once. Without them, somebody typed the number.
ALTER TABLE terms ADD COLUMN index_months JSONB NOT NULL DEFAULT '[]' CHECK (JSONB_TYPEOF(index_months) = 'array' AND JSONB_ARRAY_LENGTH(index_months) <= 24);
