-- ADR-04 / EM-76: the search inside comments, and what modules need to search inside their own texts.

-- The words of a rich text (sdk.Rich) as core.search_text has them. Only a block or a line break separates words.
CREATE FUNCTION core.search_rich(value TEXT) RETURNS TEXT LANGUAGE sql IMMUTABLE PARALLEL SAFE AS
$$ SELECT core.search_text(REPLACE(REPLACE(REPLACE(REPLACE(REPLACE(
    REGEXP_REPLACE(REGEXP_REPLACE(value, '</?(p|br|h2|h3|li|ul|ol|blockquote)\M[^>]*>', ' ', 'gi'), '<[^>]*>', '', 'g'),
    '&lt;', '<'), '&gt;', '>'), '&#34;', '"'), '&#39;', ''''), '&amp;', '&')) $$;

-- Taking the marks out of every text in every search would be 40 times slower than reading this. An index would not
-- help: with Row-Level Security, PostgreSQL applies the policies before a search in a text.
ALTER TABLE core.comments ADD COLUMN words TEXT NOT NULL GENERATED ALWAYS AS (core.search_rich(body)) STORED;
