-- The service that a task delivers, for one that came from what the agency sold (EM-106). It is of another module, so the ID
-- has no key, and the name is the one of that day.
ALTER TABLE tasks ADD COLUMN service_id UUID NULL,
    ADD COLUMN service_name TEXT NULL CHECK (LENGTH(service_name) <= 160),
    ADD CONSTRAINT tasks_service_check CHECK ((service_id IS NULL) = (service_name IS NULL));
CREATE INDEX idx_tasks_service ON tasks (tenant_id, service_id) WHERE service_id IS NOT NULL;
