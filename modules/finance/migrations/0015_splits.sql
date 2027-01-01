-- An expense that the agency pays in parts, outside of a card. Each part is an entry, and all of them are of the same month of work.
ALTER TABLE entries
    ADD COLUMN split_id UUID NULL,
    ADD COLUMN split_no INTEGER NULL,
    ADD COLUMN split_count INTEGER NULL,
    ADD CONSTRAINT entries_split_check CHECK (num_nulls(split_id, split_no, split_count) = 3
        OR num_nulls(split_id, split_no, split_count) = 0 AND kind = 'out' AND parts IS NULL AND split_no BETWEEN 1 AND split_count AND split_count > 1);
CREATE UNIQUE INDEX idx_entries_split ON entries (tenant_id, split_id, split_no) WHERE split_id IS NOT NULL;
