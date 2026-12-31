-- What ./core-mkt rehearse compares. It runs in the copy of the backup, first before the migrations, when it keeps a sum
-- of each row, and then after them with -v after=1, when it looks for those same rows, by the same columns. It prints
-- the names of tables and numbers, never what is in them.
\if :{?after}
SELECT format('%s: %s of %s rows changed or disappeared', name, lost, rows) AS "found"
FROM rehearsal.compare() WHERE lost > 0 ORDER BY name;
SELECT format('%s rows of %s tables compared, %s changed or disappeared', sum(rows), count(*), sum(lost)) FROM rehearsal.compare();
\else
CREATE SCHEMA rehearsal;

CREATE TABLE rehearsal.tables AS
SELECT format('%I.%I', n.nspname, c.relname) AS name, string_agg(quote_ident(a.attname), ', ' ORDER BY a.attnum) AS columns
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
WHERE c.relkind = 'r' AND (n.nspname IN ('core', 'framework') OR n.nspname ~ '^(mod|pack)_')
GROUP BY 1;

-- What an update changes on purpose in the rows that are there, so that it does not hide anything else in them:
-- 0.5.0-alpha turns its new e-mail about the end of a contract off in every agency.
CREATE FUNCTION rehearsal.expected(name text, kept jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
	SELECT CASE WHEN name = 'core.tenants' AND kept ? 'mails_off'
		THEN jsonb_set(kept, '{mails_off}', (kept -> 'mails_off') - 'client_ending') ELSE kept END
$$;

CREATE FUNCTION rehearsal.sums(name text, columns text) RETURNS SETOF text LANGUAGE plpgsql AS $$
BEGIN
	RETURN QUERY EXECUTE format('SELECT md5(rehearsal.expected(%L, to_jsonb(r))::text) FROM (SELECT %s FROM %s) r', name, columns, name);
EXCEPTION WHEN undefined_table OR undefined_column THEN
	RETURN; -- What the update took away counts as lost.
END $$;

CREATE TABLE rehearsal.rows AS SELECT t.name, s.sum FROM rehearsal.tables t, rehearsal.sums(t.name, t.columns) s (sum);

CREATE FUNCTION rehearsal.compare() RETURNS TABLE (name text, rows bigint, lost bigint) LANGUAGE sql AS $$
	SELECT t.name, (SELECT count(*) FROM rehearsal.rows r WHERE r.name = t.name),
		(SELECT count(*) FROM (SELECT r.sum FROM rehearsal.rows r WHERE r.name = t.name
			EXCEPT ALL SELECT * FROM rehearsal.sums(t.name, t.columns)) gone)
	FROM rehearsal.tables t
$$;
\endif
