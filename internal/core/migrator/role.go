package migrator

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Role is the PostgreSQL role that the statements of a module run as (EM-74): that of its schema, such as
// erp_mod_projects. It writes only in this schema, and reads from the Core what erp_module may read. Roles
// belong to the whole server, and those of two databases of Core MKT are the same.
func Role(schema string) string { return "erp_" + schema }

// ensureRole creates the role of a module. Only the application may become it, and never has its privileges
// without asking for them. Someone who prepares another database of the server at the same time may create
// it first.
func ensureRole(ctx context.Context, conn *sql.Conn, schema string) error {
	_, err := conn.ExecContext(ctx, fmt.Sprintf(`
		DO $$
		BEGIN
			IF to_regrole('%[1]s') IS NULL THEN
				BEGIN
					CREATE ROLE %[1]s NOLOGIN;
				EXCEPTION WHEN duplicate_object OR unique_violation THEN
					NULL;
				END;
			END IF;
			IF NOT EXISTS (SELECT 1 FROM pg_auth_members WHERE roleid = 'erp_module'::regrole AND member = '%[1]s'::regrole) THEN
				GRANT erp_module TO %[1]s WITH INHERIT TRUE, SET FALSE;
			END IF;
			IF NOT EXISTS (SELECT 1 FROM pg_auth_members WHERE roleid = '%[1]s'::regrole AND member = 'erp_app'::regrole) THEN
				GRANT %[1]s TO erp_app WITH INHERIT FALSE, SET TRUE;
			END IF;
		END $$`, pgx.Identifier{Role(schema)}.Sanitize()))
	if err != nil {
		return fmt.Errorf("migrator: create the role %s: %w", Role(schema), err)
	}

	return nil
}

// share gives the role of a module what erp_app may do in its schema, table by table and column by column,
// and puts it under the same policies. The migrations of a module name only erp_app, so they do not have to
// know this role. When both are already the same, it changes nothing.
func share(ctx context.Context, tx *sql.Tx, schema string) error {
	name, role := pgx.Identifier{schema}.Sanitize(), pgx.Identifier{Role(schema)}.Sanitize()
	// What one of the two may do and the other may not, as the ends of GRANT and REVOKE.
	const difference = `
		WITH held AS (
			SELECT c.oid, c.relkind, NULL::name AS attname, a.privilege_type, a.grantee
			FROM pg_class c, aclexplode(c.relacl) a WHERE c.relnamespace = '%[1]s'::regnamespace
			UNION ALL
			SELECT c.oid, c.relkind, t.attname, a.privilege_type, a.grantee
			FROM pg_class c JOIN pg_attribute t ON t.attrelid = c.oid AND NOT t.attisdropped, aclexplode(t.attacl) a
			WHERE c.relnamespace = '%[1]s'::regnamespace
		), only_one AS (
			SELECT oid, relkind, attname, privilege_type FROM held WHERE grantee = '%[2]s'::regrole
			EXCEPT SELECT oid, relkind, attname, privilege_type FROM held WHERE grantee = '%[3]s'::regrole
		)
		SELECT privilege_type || COALESCE('(' || quote_ident(attname) || ')', '') || ' ON ' || CASE relkind WHEN 'S' THEN 'SEQUENCE ' ELSE '' END || oid::regclass AS what
		FROM only_one`
	tooMuch := fmt.Sprintf(difference, name, role, "erp_app")
	missing := fmt.Sprintf(difference, name, "erp_app", role)

	// REVOKE goes first, because on a table it also takes the grants of the columns.
	_, err := tx.ExecContext(ctx, fmt.Sprintf(`
		DO $$
		DECLARE
			one RECORD;
		BEGIN
			FOR one IN %[3]s LOOP
				EXECUTE 'REVOKE ' || one.what || ' FROM %[2]s';
			END LOOP;
			FOR one IN %[4]s LOOP
				EXECUTE 'GRANT ' || one.what || ' TO %[2]s';
			END LOOP;
			FOR one IN
				SELECT p.polname, p.polrelid::regclass AS target,
					(SELECT string_agg(r::regrole::text, ', ') FROM UNNEST(p.polroles) r) AS roles
				FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid
				WHERE c.relnamespace = '%[1]s'::regnamespace AND 'erp_app'::regrole = ANY(p.polroles) AND 'erp_module'::regrole <> ALL(p.polroles)
			LOOP
				EXECUTE format('ALTER POLICY %%I ON %%s TO %%s, erp_module', one.polname, one.target, one.roles);
			END LOOP;
			IF NOT EXISTS (SELECT 1 FROM pg_namespace n, aclexplode(n.nspacl) a WHERE n.oid = '%[1]s'::regnamespace AND a.grantee = '%[2]s'::regrole) THEN
				GRANT USAGE ON SCHEMA %[1]s TO %[2]s;
			END IF;
		END $$`, name, role, tooMuch, missing))
	if err != nil {
		return fmt.Errorf("migrator: share %s with %s: %w", schema, Role(schema), err)
	}

	return nil
}

func shareNow(ctx context.Context, conn *sql.Conn, schema string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migrator: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := share(ctx, tx, schema); err != nil {
		return err
	}

	return tx.Commit()
}

// Unshared counts the schemas whose role does not have them yet. It only reads, so the application can call it.
func Unshared(ctx context.Context, db *sql.DB, schemas []string) (count int, err error) {
	roles := make([]string, len(schemas))
	for i, schema := range schemas {
		roles[i] = Role(schema)
	}
	err = db.QueryRowContext(ctx, `
		SELECT count(*) FROM UNNEST($1::text[], $2::text[]) wanted (schema, role)
		WHERE NOT EXISTS (SELECT 1 FROM pg_namespace n, aclexplode(n.nspacl) a JOIN pg_roles r ON r.oid = a.grantee
			WHERE n.nspname = wanted.schema AND r.rolname = wanted.role)`, schemas, roles).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("migrator: read the roles of the modules: %w", err)
	}

	return count, nil
}
