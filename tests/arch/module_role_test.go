package arch_test

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/migrator"
)

// openToModules has the tables of the Core that a module may read (EM-74), with the columns when they are not
// all. Everything else is closed: a new table only gets here on purpose, because what a module reads as the
// system goes past the screens and their permissions.
var openToModules = map[string]string{
	"tenants": "", "memberships": "", "roles": "", "parties": "", "party_roles": "", "party_relationships": "", "party_assignments": "",
	"users":          "avatar_attachment_id, created_at, deleted_at, full_name, id, preferred_locale, preferred_timezone, status",
	"tenant_domains": "hostname, tenant_id",
}

func TestModulesReadOnlyWhatTheCoreOpens(t *testing.T) {
	migDB, _, _ := openMatrixDBs(t)

	rows, err := migDB.Query(`
		SELECT n.nspname || '.' || c.relname,
			has_table_privilege('erp_module', c.oid, 'SELECT'),
			COALESCE((SELECT string_agg(a.attname, ', ' ORDER BY a.attname) FROM pg_attribute a
				WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped AND has_column_privilege('erp_module', c.oid, a.attnum, 'SELECT')), ''),
			has_any_column_privilege('erp_module', c.oid, 'INSERT, UPDATE, REFERENCES') OR has_table_privilege('erp_module', c.oid, 'DELETE, TRUNCATE, TRIGGER')
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname IN ('core', 'framework') AND c.relkind IN ('r', 'p', 'v', 'm', 'f')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	missing := maps.Clone(openToModules)
	for rows.Next() {
		var table, columns string
		var whole, writes bool
		if err := rows.Scan(&table, &whole, &columns, &writes); err != nil {
			t.Fatal(err)
		}
		if writes {
			t.Errorf("a module may write to %s", table)
		}
		name := table[len("core."):]
		want, open := openToModules[name]
		switch {
		case table[:len("core.")] != "core." || !open:
			if columns != "" {
				t.Errorf("a module reads %s (%s): add it to openToModules only if every module may know it", table, columns)
			}

			continue
		case want == "" && !whole, want != "" && columns != want:
			t.Errorf("a module reads the columns %q of %s, want %q", columns, table, want)
		}
		delete(missing, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(missing) > 0 {
		t.Errorf("there are no tables %v", slices.Sorted(maps.Keys(missing)))
	}

	// A function that acts as the owner of the Core would be a way around all of this.
	var functions int
	if err := migDB.QueryRow(`
		SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname IN ('core', 'framework') AND p.prosecdef AND has_function_privilege('erp_module', p.oid, 'EXECUTE')`).Scan(&functions); err != nil {
		t.Fatal(err)
	}
	if functions != 0 {
		t.Errorf("a module may call %d functions that are SECURITY DEFINER: REVOKE them FROM PUBLIC", functions)
	}
}

// moduleRole returns the role of a module without tables.
func moduleRole(t *testing.T, migDB *sql.DB) string {
	t.Helper()
	const schema = "mod_arch_roles"
	t.Cleanup(func() { _, _ = migDB.Exec(`DROP SCHEMA IF EXISTS ` + schema + ` CASCADE`) })
	if _, err := (migrator.Runner{}).Apply(context.Background(), migDB, []migrator.ModuleNode{{ID: "arch_roles", Schema: schema}}, nil); err != nil {
		t.Fatal(err)
	}

	return migrator.Role(schema)
}

// A policy that names only erp_app does not bind a module, and a restrictive one would then let it see more. So
// whoever asks, a module finds in the Core exactly the rows that the application finds.
func TestModulesSeeTheRowsThatTheApplicationSees(t *testing.T) {
	migDB, appDB, controlDB := openMatrixDBs(t)
	role := moduleRole(t, migDB)
	own, _ := seedMatrix(t, appDB, controlDB)

	for _, a := range matrixActors {
		t.Run(a.name, func(t *testing.T) {
			asActor(t, appDB, a, own, func(tx *sql.Tx) {
				if _, err := tx.Exec(`SET LOCAL ROLE ` + role); err != nil {
					t.Fatal(err)
				}
				for _, table := range slices.Sorted(maps.Keys(openToModules)) {
					var got int
					if err := tx.QueryRow(`SELECT count(*) FROM core.` + table).Scan(&got); err != nil {
						t.Fatalf("core.%s: %v", table, err)
					}
					if want := isolationMatrix[table].rows[a.name]; got != want {
						t.Errorf("a module sees %d rows of core.%s, and the application %d", got, table, want)
					}
				}
			})
		})
	}
}

// The application becomes a module only when it asks, and a module becomes nobody else.
func TestTheRoleOfAModuleGivesNothingElse(t *testing.T) {
	migDB, _, _ := openMatrixDBs(t)
	var inherits, may, more, strong bool
	if err := migDB.QueryRow(`
		SELECT pg_has_role('erp_app', r.oid, 'USAGE'), pg_has_role('erp_app', r.oid, 'SET'),
			EXISTS (SELECT 1 FROM pg_auth_members m WHERE m.member = r.oid AND (m.roleid <> 'erp_module'::regrole OR m.set_option)),
			r.rolcanlogin OR r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR r.rolcreatedb
		FROM pg_roles r WHERE r.rolname = $1`, moduleRole(t, migDB)).Scan(&inherits, &may, &more, &strong); err != nil {
		t.Fatal(err)
	}
	if inherits || !may || more || strong {
		t.Errorf("inherits=%v, may=%v, more=%v, strong=%v, want only may", inherits, may, more, strong)
	}
}
