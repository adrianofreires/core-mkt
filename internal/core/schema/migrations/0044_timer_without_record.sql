-- EM-97: the timer of the top bar may start before the person says what it is about. Its time only becomes hours after
-- they say it, so core.time_entries still needs a record.
ALTER TABLE core.timers
    ALTER COLUMN record_key DROP NOT NULL,
    ALTER COLUMN record_id DROP NOT NULL,
    ADD CONSTRAINT timers_record_check CHECK ((record_key IS NULL) = (record_id IS NULL));
