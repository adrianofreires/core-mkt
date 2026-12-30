-- EM-106: the template with the tasks that a service brings to its project. It is of a module, so the ID has no key, and one
-- that is gone brings nothing.
ALTER TABLE core.services ADD COLUMN template UUID NULL,
    ADD CONSTRAINT services_template CHECK (template IS NULL OR money = 'agency');
