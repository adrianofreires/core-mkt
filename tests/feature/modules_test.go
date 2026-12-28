package feature_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
	"github.com/adrianofreires/core-mkt/tests/fixture"
)

const modulesPath = "/app/modules"

// newWithModules returns an application with modules compiled in, and a page of Notes at /app/notes.
func newWithModules(t *testing.T, database tests.Database, added ...*fixture.Module) *laraveltest.Client {
	t.Helper()
	entries := make([]modules.Entry, len(added))
	for i, m := range added {
		entries[i] = modules.Entry{ID: m.Declared.ID, Version: m.Declared.Version, Module: m, Fixed: m.Fixed}
	}
	options := bootstrap.OptionsWith(entries)
	declared := options.Routes.Web
	options.Routes.Web = func(route *routing.Router, cfg *config.Config) {
		route.Middleware(middleware.RequireSignIn{}, middleware.RequireModule{Permission: "notes.read"}).
			Get("/app/notes", func(*web.Request) *web.Response { return web.Text("the notes") })
		declared(route, cfg)
	}

	return tests.NewFrom(t, options, database)
}

func activation(browser *laraveltest.Client, domain, module string, on bool) *webtest.Response {
	page := "http://" + domain + modulesPath
	if on {
		return browser.From(page).Post(page+"/"+module+"/activation", url.Values{})
	}

	return browser.From(page).Delete(page + "/" + module + "/activation")
}

// An installation without modules, with an agency in use, gets a version that has one.
func TestAnUpdateBringsAModuleToAnAgencyThatExists(t *testing.T) {
	database := tests.EmptyDatabase(t)
	before := newWithModules(t, database)
	before.Command("erp:migrate").AssertSuccessful()
	domain := tests.NewAgency(t, before)
	password := tests.NewPassword(t, before, domain)
	owner := tests.SignIn(t, before, domain, password)
	owner.Do(tests.Request(domain, modulesPath)).AssertNotFound()

	after := newWithModules(t, database, fixture.Notes())
	after.Do(tests.Request(domain, "/ready")).AssertStatus(http.StatusServiceUnavailable)
	after.Command("erp:migrate").AssertSuccessful().AssertErrorOutputContains("1 of modules")
	after.Do(tests.Request(domain, "/ready")).AssertOK()
	after.Command("erp:migrate").AssertSuccessful().AssertErrorOutputContains("already up to date")

	owner = tests.SignIn(t, after, domain, password)
	owner.Do(tests.Request(domain, "/app/notes")).AssertNotFound()
	owner.Do(tests.Request(domain, modulesPath)).AssertInertia("Modules").AssertPropCount("modules", 1).
		AssertProp("modules.0.name", "Notes").AssertProp("modules.0.enabled", false)

	activation(owner, domain, "notes", true).AssertInertia("Modules").
		AssertProp("modules.0.enabled", true).AssertProp("status", "Notes is on. Choose in Roles who can use it.")
	owner.Do(tests.Request(domain, "/app/notes")).AssertOK().AssertSee("the notes")

	// Only the owner received the permissions.
	got := map[string]int{}
	err := rls.WithSystemTx(t.Context(), openAs(t, database.AppURL), tenantIn(t, database, domain), nil, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT r.slug, count(rp.permission_key) FROM core.roles r
			LEFT JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_key LIKE 'notes.%' GROUP BY r.slug`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var slug string
			var n int
			if err := rows.Scan(&slug, &n); err != nil {
				return err
			}
			got[slug] = n
		}

		return rows.Err()
	})
	if err != nil || len(got) != 3 || got["owner"] != 2 || got["admin"] != 0 || got["member"] != 0 {
		t.Errorf("got the permissions %v, %v, want the two of the agency for the owner alone", got, err)
	}

	// The grant opened these tables to their owner for a moment.
	var forced int
	if err := openAs(t, database.MigratorURL).QueryRow(`
		SELECT count(*) FROM pg_class WHERE relforcerowsecurity
		AND oid IN ('core.roles'::regclass, 'core.role_permissions'::regclass)`).Scan(&forced); err != nil || forced != 2 {
		t.Errorf("got %d tables with FORCE ROW LEVEL SECURITY, %v, want 2", forced, err)
	}
}

func TestModulesAreOnOnlyWhereSomeoneTurnedThemOn(t *testing.T) {
	database := tests.EmptyDatabase(t)
	client := newWithModules(t, database, fixture.Reminders(), fixture.Notes())
	client.Command("erp:migrate").AssertSuccessful()
	domain, other := tests.NewAgency(t, client), tests.NewAgency(t, client)
	owner := tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))
	stranger := tests.SignIn(t, client, other, tests.NewPassword(t, client, other))

	// Each module comes after those that it requires.
	owner.Do(tests.Request(domain, modulesPath)).AssertProp("modules.0.id", "notes").AssertProp("modules.1.id", "reminders")
	activation(owner, domain, "reminders", true).AssertProp("errors.form", "Turn on first what it depends on: Notes.").
		AssertProp("modules.1.enabled", false)
	activation(owner, domain, "notes", true).AssertProp("modules.0.enabled", true)
	activation(owner, domain, "reminders", true).AssertProp("modules.1.enabled", true)
	activation(owner, domain, "notes", false).AssertProp("errors.form", "Turn off first what depends on it: Reminders.").
		AssertProp("modules.0.enabled", true)
	activation(owner, domain, "missing", true).AssertNotFound()

	stranger.Do(tests.Request(other, "/app/notes")).AssertNotFound()
	stranger.Do(tests.Request(other, modulesPath)).AssertProp("modules.0.enabled", false)

	// The application reads and writes the tables of the module, each agency its own.
	app := openAs(t, database.AppURL)
	insert := func(as, tenant string) error {
		return rls.WithSystemTx(t.Context(), app, as, nil, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO mod_notes.notes (tenant_id, body) VALUES ($1, 'x')`, tenant)

			return err
		})
	}
	count := func(as string) (n int) {
		t.Helper()
		if err := rls.WithSystemTx(t.Context(), app, as, nil, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT count(*) FROM mod_notes.notes`).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}

		return n
	}
	mine, theirs := tenantIn(t, database, domain), tenantIn(t, database, other)
	if err := insert(mine, mine); err != nil {
		t.Fatal(err)
	}
	if err := insert(mine, theirs); err == nil {
		t.Error("one agency wrote a note into another")
	}
	if count(mine) != 1 || count(theirs) != 0 {
		t.Errorf("got %d and %d notes, want 1 and 0", count(mine), count(theirs))
	}

	// Turning it off hides everything and loses nothing.
	activation(owner, domain, "reminders", false).AssertProp("modules.1.enabled", false)
	activation(owner, domain, "notes", false).AssertProp("status", "Notes is off. Its data is kept.")
	owner.Do(tests.Request(domain, "/app/notes")).AssertNotFound()
	if count(mine) != 1 {
		t.Error("the note is gone")
	}
	activation(owner, domain, "notes", true)
	owner.Do(tests.Request(domain, "/app/notes")).AssertOK()

	var actions string
	team := sdk.WithTenantContext(t.Context(), sdk.TenantContext{TenantID: mine, ActorType: sdk.ActorAgencyMember, DataScope: sdk.DataScopeAll})
	if err := rls.WithTenantTx(team, app, nil, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			SELECT string_agg(split_part(action, '.', 3) || ' ' || (diff_redacted->>'module'), ', ' ORDER BY id)
			FROM core.audit_logs WHERE entity_type = 'module'`).Scan(&actions)
	}); err != nil {
		t.Fatal(err)
	}
	if want := "enabled notes, enabled reminders, disabled reminders, disabled notes, enabled notes"; actions != want {
		t.Errorf("got the audit trail %q, want %q", actions, want)
	}
}

func TestRolesShowThePermissionsOfModulesThatAreOn(t *testing.T) {
	database := tests.EmptyDatabase(t)
	client := newWithModules(t, database, fixture.Notes())
	client.Command("erp:migrate").AssertSuccessful()
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)
	owner := tests.SignIn(t, client, domain, password)

	shown := func() bool {
		t.Helper()
		keys := owner.Do(tests.Request(domain, rolesPath+"/new")).AssertInertia("Role").Prop[[]struct {
			Key   string `json:"key"`
			Label string `json:"label"`
			Held  bool   `json:"held"`
		}]("permissions")
		for _, permission := range keys {
			if permission.Key == "notes.read" {
				return permission.Held && permission.Label == "View notes"
			}
		}

		return false
	}
	if shown() {
		t.Error("the permissions of Notes show while it is off")
	}
	activation(owner, domain, "notes", true)
	if !shown() {
		t.Error("the permissions of Notes do not show while it is on")
	}

	// A version without the module still serves the page.
	without := newWithModules(t, database)
	tests.SignIn(t, without, domain, password).Do(tests.Request(domain, rolesPath+"/new")).AssertInertia("Role")
}

func TestOnlyWhoManagesTheAgencyChangesModules(t *testing.T) {
	database := tests.EmptyDatabase(t)
	client := newWithModules(t, database, fixture.Notes())
	client.Command("erp:migrate").AssertSuccessful()
	a := newTeamOn(t, client)
	admin := a.joinAndSignIn("bia", "Administrator")

	a.open(admin, modulesPath).AssertForbidden()
	activation(admin, a.domain, "notes", true).AssertForbidden()
	a.open(a.owner, modulesPath).AssertProp("modules.0.enabled", false)
}

func TestAModuleThatCannotStartStaysOff(t *testing.T) {
	notes := fixture.Notes()
	notes.OnEnable = func(context.Context, string) error { return errors.New("no") }
	database := tests.EmptyDatabase(t)
	client := newWithModules(t, database, notes)
	client.Command("erp:migrate").AssertSuccessful()
	domain := tests.NewAgency(t, client)
	owner := tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))

	activation(owner, domain, "notes", true).AssertStatus(http.StatusInternalServerError)
	owner.Do(tests.Request(domain, modulesPath)).AssertProp("modules.0.enabled", false)
}

func TestMigrateRefusesAModuleTableWithoutIsolation(t *testing.T) {
	for name, statements := range map[string]string{
		"without FORCE":     `CREATE TABLE open (tenant_id UUID NOT NULL); ALTER TABLE open ENABLE ROW LEVEL SECURITY;`,
		"without tenant_id": `CREATE TABLE open (id INT); ALTER TABLE open ENABLE ROW LEVEL SECURITY; ALTER TABLE open FORCE ROW LEVEL SECURITY;`,
	} {
		t.Run(name, func(t *testing.T) {
			notes := fixture.Notes()
			notes.SQL = append(notes.SQL, sdk.Migration{ModuleID: "notes", Version: "0002", Name: "open", UpSQL: statements})
			database := tests.EmptyDatabase(t)

			newWithModules(t, database, notes).Command("erp:migrate").AssertFailed()

			if n := countTables(t, openAs(t, database.MigratorURL), "mod_notes"); n != 1 {
				t.Errorf("got %d tables, want only the one that is isolated", n)
			}
		})
	}
}

// A database of 0.2.0-alpha has the tables of the modules, but no role for them. An update without any new
// migration of a module still has to share them, with the same grants, column by column.
func TestAnUpdateGivesAModuleItsRole(t *testing.T) {
	notes := fixture.Notes()
	notes.SQL[0].UpSQL += `
		CREATE SEQUENCE numbers;
		REVOKE UPDATE, DELETE ON notes FROM erp_app;
		GRANT UPDATE (body) ON notes TO erp_app;`
	database := tests.EmptyDatabase(t)
	client := newWithModules(t, database, notes)
	client.Command("erp:migrate").AssertSuccessful()
	domain := tests.NewAgency(t, client)
	admin := openAs(t, database.AdminURL)
	const state = `
		SELECT (SELECT string_agg(grantee || ' ' || privilege_type || ' ' || column_name, ', ' ORDER BY grantee, privilege_type, column_name)
				FROM information_schema.column_privileges WHERE table_schema = 'mod_notes' AND grantee = 'erp_mod_notes')
			|| (SELECT string_agg(polname || ' ' || polroles::regrole[]::text, ', ' ORDER BY polname) FROM pg_policy WHERE polrelid = 'mod_notes.notes'::regclass)
			|| has_table_privilege('erp_mod_notes', 'mod_notes.notes', 'DELETE') || has_sequence_privilege('erp_mod_notes', 'mod_notes.numbers', 'USAGE')`
	read := func() (found string) {
		t.Helper()
		if err := admin.QueryRowContext(t.Context(), state).Scan(&found); err != nil {
			t.Fatal(err)
		}

		return found
	}
	want := read()
	if !strings.Contains(want, "erp_mod_notes UPDATE body") || strings.Contains(want, "erp_mod_notes UPDATE tenant_id") || !strings.HasSuffix(want, "falsetrue") {
		t.Fatalf("the module does not have the grants of the application: %s", want)
	}

	if _, err := admin.ExecContext(t.Context(), `
		REVOKE ALL ON ALL TABLES IN SCHEMA mod_notes FROM erp_mod_notes;
		REVOKE ALL (body) ON mod_notes.notes FROM erp_mod_notes;
		GRANT DELETE ON mod_notes.notes TO erp_mod_notes;
		REVOKE ALL ON SCHEMA mod_notes FROM erp_mod_notes;
		ALTER POLICY notes_tenant ON mod_notes.notes TO erp_app;
		ALTER POLICY core_tenant_isolation ON mod_notes.notes TO erp_app, erp_migrator;`); err != nil {
		t.Fatal(err)
	}
	after := newWithModules(t, database, notes)
	after.Do(tests.Request(domain, "/ready")).AssertStatus(http.StatusServiceUnavailable)
	after.Command("erp:migrate").AssertSuccessful()
	after.Do(tests.Request(domain, "/ready")).AssertOK()
	if got := strings.ReplaceAll(read(), "erp_app,erp_migrator,erp_module", "erp_app,erp_module,erp_migrator"); got != strings.ReplaceAll(want, "erp_app,erp_migrator,erp_module", "erp_app,erp_module,erp_migrator") {
		t.Errorf("after the update:\n%s\nwant:\n%s", got, want)
	}
}

// The module forgets the agency in its policy, reads the table through a view, which acts as the owner
// of the table, and even drops the policy that the Core added.
func TestAWrongPolicyOfAModuleDoesNotMixAgencies(t *testing.T) {
	notes := fixture.Notes()
	notes.SQL = append(notes.SQL, sdk.Migration{ModuleID: "notes", Version: "0002", Name: "wrong", UpSQL: `
		DROP POLICY core_tenant_isolation ON notes;
		CREATE POLICY everyone ON notes FOR ALL USING (true) WITH CHECK (true);
		CREATE VIEW every_note AS SELECT * FROM notes;
		SET search_path = framework;`})
	database := tests.EmptyDatabase(t)
	client := newWithModules(t, database, notes)
	client.Command("erp:migrate").AssertSuccessful()
	mine, theirs := tenantIn(t, database, tests.NewAgency(t, client)), tenantIn(t, database, tests.NewAgency(t, client))

	app := openAs(t, database.AppURL)
	insert := func(tenant string) error {
		return rls.WithSystemTx(t.Context(), app, mine, nil, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO mod_notes.notes (tenant_id, body) VALUES ($1, 'x')`, tenant)

			return err
		})
	}
	if err := insert(mine); err != nil {
		t.Fatal(err)
	}
	if insert(theirs) == nil {
		t.Error("one agency wrote into another")
	}
	for _, relation := range []string{"notes", "every_note"} {
		for tenant, want := range map[string]int{mine: 1, theirs: 0} {
			var seen int
			if err := rls.WithSystemTx(t.Context(), app, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
				return tx.QueryRowContext(ctx, `SELECT count(*) FROM mod_notes.`+relation).Scan(&seen)
			}); err != nil || seen != want {
				t.Errorf("%s: got %d notes, %v, want %d", relation, seen, err, want)
			}
		}
	}
}

// A module that is a part of the system is on in agencies old and new, whoever turned it off before.
func TestAFixedModuleIsAlwaysOn(t *testing.T) {
	database := tests.EmptyDatabase(t)
	before := newWithModules(t, database, fixture.Notes())
	before.Command("erp:migrate").AssertSuccessful()
	domain := tests.NewAgency(t, before)
	password := tests.NewPassword(t, before, domain)
	owner := tests.SignIn(t, before, domain, password)
	activation(owner, domain, "notes", true)
	activation(owner, domain, "notes", false)

	fixed := fixture.Notes()
	fixed.Fixed = true
	after := newWithModules(t, database, fixed, fixture.Reminders())
	after.Do(tests.Request(domain, "/ready")).AssertStatus(http.StatusServiceUnavailable)
	after.Command("erp:migrate").AssertSuccessful()
	after.Do(tests.Request(domain, "/ready")).AssertOK()
	for _, one := range []string{domain, tests.NewAgency(t, after)} {
		if one != domain {
			password = tests.NewPassword(t, after, one)
		}
		owner := tests.SignIn(t, after, one, password)
		owner.Do(tests.Request(one, "/app/notes")).AssertOK()
		owner.Do(tests.Request(one, modulesPath)).AssertPropCount("modules", 1).AssertProp("modules.0.id", "reminders")
		activation(owner, one, "notes", false).AssertNotFound()
		activation(owner, one, "reminders", true).AssertProp("modules.0.enabled", true)
	}

	// A later version lets each agency choose again.
	again := newWithModules(t, database, fixture.Notes(), fixture.Reminders())
	again.Command("erp:migrate").AssertSuccessful()
	owner = tests.SignIn(t, again, domain, tests.NewPassword(t, again, domain))
	owner.Do(tests.Request(domain, "/app/notes")).AssertNotFound()
}
