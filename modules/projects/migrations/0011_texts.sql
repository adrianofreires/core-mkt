-- The words of descriptions and of checklists, for the search inside texts (EM-76).

ALTER TABLE projects ADD COLUMN words TEXT NOT NULL GENERATED ALWAYS AS (core.search_rich(description)) STORED;
ALTER TABLE tasks ADD COLUMN words TEXT NOT NULL GENERATED ALWAYS AS (core.search_rich(description)) STORED;
ALTER TABLE checklist_items ADD COLUMN words TEXT NOT NULL GENERATED ALWAYS AS (core.search_text(text || ' ' || about)) STORED;
