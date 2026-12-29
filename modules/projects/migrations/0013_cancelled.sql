-- A task that nobody will finish (EM-99). It is closed as one that is done, and keeps its hours and its history.
ALTER TABLE tasks
    DROP CONSTRAINT tasks_check3,
    ADD CONSTRAINT tasks_closed_check CHECK ((status IN ('done', 'cancelled')) = (done_at IS NOT NULL));
-- No agency has a status of its own with this name.
ALTER TABLE task_statuses ADD CHECK (id <> 'cancelled');
