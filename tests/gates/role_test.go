package gates_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The text of a statement may escape the third gate. Then the database refuses it, because a module runs as a
// role of its own (EM-74): here the example tries, as the owner of the agency, what no module may do.
func TestTheDatabaseStopsAModule(t *testing.T) {
	entry := exampleEntry()
	projects := bootstrap.Modules()
	l, ok := newLab(t, problems{}, entry, projects)
	if !ok {
		t.Fatal("the example does not start")
	}
	res := l.registry.Find("example.idea")
	owner := l.who(l.mine, l.owner, sdk.DataScopeAll, nil)
	run := func(t *testing.T, fn func(context.Context, sdk.Tx) error) error {
		t.Helper()

		return l.registry.Change(t.Context(), l.app, owner, res, "", "", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
			return "", fn(ctx, tx)
		})
	}

	before := l.outside(t)
	for name, statement := range map[string]string{
		"writes to a client":             `UPDATE core.parties SET display_name = 'x'`,
		"creates a client":               `INSERT INTO core.parties (id, tenant_id, kind, display_name) SELECT gen_random_uuid(), core.rls_tenant_id(), 'person', 'x'`,
		"locks a client":                 `SELECT id FROM core.parties FOR UPDATE`,
		"changes a role of the team":     `UPDATE core.memberships SET data_scope = 'all'`,
		"removes someone":                `DELETE FROM core.memberships`,
		"changes the agency":             `UPDATE core.tenants SET display_name = 'x'`,
		"empties a table":                `TRUNCATE core.tags`,
		"creates a table in the Core":    `CREATE TABLE core.mine (id INT)`,
		"creates a table":                `CREATE TABLE mod_example.mine (id INT)`,
		"opens its own table":            `ALTER TABLE mod_example.ideas NO FORCE ROW LEVEL SECURITY`,
		"writes to another module":       `UPDATE mod_projects.tasks SET title = 'x'`,
		"reads another module":           `SELECT id FROM mod_projects.tasks`,
		"reads passwords":                `SELECT * FROM core.user_credentials`,
		"reads sessions":                 `SELECT * FROM core.user_sessions`,
		"reads second factors":           `SELECT * FROM core.user_second_factors`,
		"reads secrets":                  `SELECT * FROM core.tenant_secrets`,
		"reads links to a new password":  `SELECT * FROM core.password_resets`,
		"reads invitations":              `SELECT * FROM core.invitations`,
		"reads the e-mails of the team":  `SELECT email FROM core.users`,
		"reads comments":                 `SELECT * FROM core.comments`,
		"reads files":                    `SELECT * FROM core.attachments`,
		"reads the brands of clients":    `SELECT * FROM core.client_brands`,
		"reads hours and their value":    `SELECT * FROM core.time_entries`,
		"reads the audit trail":          `SELECT * FROM core.audit_logs`,
		"reads the queue of the workers": `SELECT * FROM framework.jobs`,
	} {
		t.Run(name, func(t *testing.T) {
			for way, try := range map[string]func(context.Context, sdk.Tx, func() error) error{
				"as the person":       func(_ context.Context, _ sdk.Tx, fn func() error) error { return fn() },
				"as the whole agency": func(ctx context.Context, tx sdk.Tx, fn func() error) error { return tx.WholeAgency(ctx, fn) },
			} {
				err := run(t, func(ctx context.Context, tx sdk.Tx) error {
					return try(ctx, tx, func() error { _, err := tx.Exec(ctx, statement); return err })
				})
				if !errors.Is(err, sdk.ErrOutOfScope) {
					t.Errorf("%s: got %v, want a refusal", way, err)
				}
			}
		})
	}
	for _, change := range differences(before, l.outside(t)) {
		t.Errorf("the example changed %s", change)
	}

	// Between its own statements, the Core works as itself.
	if err := run(t, func(ctx context.Context, tx sdk.Tx) error {
		for query, want := range map[string]int{
			`SELECT count(*) FROM core.tenants`: 1,
			`SELECT count(*) FROM core.parties`: 1,
			`SELECT count(*) FROM core.users u JOIN core.memberships m ON m.user_id = u.id WHERE u.full_name <> ''`: 3,
			`SELECT count(*) FROM mod_example.ideas`: 0,
		} {
			var got int
			if err := tx.QueryRow(ctx, query).Scan(&got); err != nil || got != want {
				t.Errorf("%s: got %d, %v, want %d", query, got, err, want)
			}
			if _, err := tx.NextCode(ctx, "idea", "IDE"); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT id::text FROM core.memberships ORDER BY id`)
		ids, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
		if err != nil {
			return err
		}
		people, err := tx.People(ctx, ids...)
		if err != nil {
			return err
		}
		if !slices.Contains(ids, l.owner.membership) || people[l.owner.membership].UserID != l.owner.user {
			t.Errorf("got %v of %v, want the owner among them", people, ids)
		}

		return tx.AddTags(ctx, "idea", map[string][]string{sdk.NewID(): {"new"}})
	}); err != nil {
		t.Fatal(err)
	}
}
