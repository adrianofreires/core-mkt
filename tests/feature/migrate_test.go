package feature_test

import (
	"bytes"
	"database/sql"
	"os"
	"strings"
	"testing"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/internal/core/migrator"
	"github.com/adrianofreires/core-mkt/internal/core/schema"
	"github.com/adrianofreires/core-mkt/tests"
)

func openAs(t *testing.T, databaseURL string) *sql.DB {
	t.Helper()
	conn, err := sql.Open("pgx", databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	// A test opens many of these, and a connection that waits here is one that the application does not have.
	conn.SetMaxIdleConns(0)
	t.Cleanup(func() { _ = conn.Close() })

	return conn
}

func countTables(t *testing.T, conn *sql.DB, schemaName string) (n int) {
	t.Helper()
	if err := conn.QueryRow(`SELECT count(*) FROM pg_tables WHERE schemaname = $1`, schemaName).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func TestMigrateBuildsAnEmptyDatabaseOnce(t *testing.T) {
	database := tests.EmptyDatabase(t)
	client := tests.NewOn(t, database)
	migrator := openAs(t, database.MigratorURL)

	client.Command("erp:migrate").AssertSuccessful().AssertErrorOutputContains("Migrations applied")

	framework, core := countTables(t, migrator, "framework"), countTables(t, migrator, "core")
	if framework == 0 || core == 0 {
		t.Fatalf("got %d framework and %d Core tables, want both above zero", framework, core)
	}
	if public := countTables(t, migrator, "public"); public != 0 {
		t.Errorf("got %d tables in public, want none", public)
	}
	want, err := schema.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	var applied int
	if err := migrator.QueryRow(`SELECT count(*) FROM core.schema_migrations WHERE module_id = 'core'`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != len(want) {
		t.Errorf("got %d Core migrations recorded, want %d", applied, len(want))
	}

	client.Command("erp:migrate").AssertSuccessful().AssertErrorOutputContains("already up to date")
	if f, c := countTables(t, migrator, "framework"), countTables(t, migrator, "core"); f != framework || c != core {
		t.Errorf("the second run changed the tables: %d/%d, want %d/%d", f, c, framework, core)
	}
}

func TestMigrateDropsTheStarterUsersTable(t *testing.T) {
	database := tests.EmptyDatabase(t)
	migrator := openAs(t, database.MigratorURL)
	if _, err := migrator.Exec(`CREATE TABLE framework.users (id BIGSERIAL PRIMARY KEY, password TEXT)`); err != nil {
		t.Fatal(err)
	}

	tests.NewOn(t, database).Command("erp:migrate").AssertSuccessful()

	var exists bool
	if err := migrator.QueryRow(`SELECT to_regclass('framework.users') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Error("framework.users still exists, want only core.users")
	}
}

// What ./core-mkt rehearse says about an update from the last release: whoever sees another answer does not update.
func TestTheRehearsalOfAnUpdate(t *testing.T) {
	const released = 45 // The Core migrations of 0.4.0-alpha.
	database := tests.EmptyDatabase(t)
	all, err := schema.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (migrator.Runner{}).Apply(t.Context(), openAs(t, database.MigratorURL), []migrator.ModuleNode{schema.ModuleNode()}, all[:released]); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("../../deploy/rehearse.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Only psql reads these three lines.
	_, script, _ = bytes.Cut(script, []byte("\\else\n"))
	script, _, _ = bytes.Cut(script, []byte("\\endif"))
	admin := openAs(t, database.AdminURL)
	for _, statement := range []string{
		`INSERT INTO core.tenants (id, slug, display_name, mails_off) VALUES (gen_random_uuid(), 'one', 'One', '{morning}'), (gen_random_uuid(), 'two', 'Two', '{}')`,
		`INSERT INTO core.users (id, full_name, email) VALUES (gen_random_uuid(), 'Ana', 'ana@example.com')`,
		string(script),
	} {
		if _, err := admin.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	lost := func() (rows, lost int) {
		if err := admin.QueryRow(`SELECT sum(rows), sum(lost) FROM rehearsal.compare()`).Scan(&rows, &lost); err != nil {
			t.Fatal(err)
		}

		return rows, lost
	}

	tests.NewOn(t, database).Command("erp:migrate").AssertSuccessful()
	if rows, lost := lost(); rows < 3 || lost != 0 {
		t.Errorf("the update changed %d of %d rows", lost, rows)
	}
	if _, err := admin.Exec(`UPDATE core.tenants SET mails_off = '{client_ending}' WHERE slug = 'one'`); err != nil {
		t.Fatal(err)
	}
	if _, lost := lost(); lost != 1 {
		t.Errorf("it found %d changed rows, and not the one that lost a choice", lost)
	}
}

func TestMigrateRefusesTheRuntimeRole(t *testing.T) {
	database := tests.EmptyDatabase(t)
	migrator := openAs(t, database.MigratorURL)
	database.MigratorURL = database.AppURL

	tests.NewOn(t, database).Command("erp:migrate").AssertFailed()

	if n := countTables(t, migrator, "framework"); n != 0 {
		t.Errorf("got %d framework tables, want none", n)
	}
}

func TestMigrateNeedsItsOwnURL(t *testing.T) {
	database := tests.EmptyDatabase(t)
	database.MigratorURL = ""

	tests.NewOn(t, database).Command("erp:migrate").AssertFailed()
}

func TestMigrateAsksBeforeRunningInProduction(t *testing.T) {
	database := tests.EmptyDatabase(t)
	production := laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_DEBUG": "false"})
	client := tests.NewOn(t, database, production)

	client.Command("erp:migrate").AssertFailed()
	client.Command("erp:migrate --force").AssertSuccessful()
}

func TestTheApplicationCannotSelectTheMigratorLogin(t *testing.T) {
	client := tests.New(t)

	if connections := config.From(client.Context()).Database.Connections; len(connections) != 0 {
		t.Errorf("got %d named connections, want none: the schema owner must stay out of reach", len(connections))
	}
}

func TestTheApplicationRunsAsTheRestrictedRole(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	role, err := db.From(ctx).SelectOne[string](ctx, `SELECT current_user::text`)
	if err != nil {
		t.Fatal(err)
	}
	if role != "erp_app" {
		t.Errorf("got role %q, want erp_app", role)
	}

	_, err = db.Exec(ctx, `CREATE TABLE framework.should_fail (id INT)`)
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("CREATE TABLE as erp_app returned %v, want permission denied", err)
	}
}
