-- M4A "Agency base" (ADR-02 / ADR-03 / EM-84)
--
-- A Country Pack brings kinds of custom fields, such as brazil.cnpj. The Core only knows how their names look: the module
-- checks the values, and while the agency has it off they are plain texts.
ALTER TABLE core.custom_fields DROP CONSTRAINT custom_fields_kind_check;
ALTER TABLE core.custom_fields ADD CONSTRAINT custom_fields_kind_check CHECK (
    kind IN ('text', 'long', 'rich', 'email', 'phone', 'link', 'number', 'money', 'percent', 'duration', 'rating',
        'date', 'time', 'moment', 'period', 'check', 'choice', 'choices', 'color', 'country', 'person', 'people', 'record')
    OR kind ~ '^[a-z][a-z0-9_]{1,47}\.[a-z][a-z0-9_]{1,47}$');
