package gates_test

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

// lab is a database with two agencies, where the module arrives after them, as in an update.
type lab struct {
	module   sdk.Module
	manifest sdk.Manifest
	registry *modules.Registry
	// admin sees everything, and app is the login of the application.
	admin, app *sql.DB

	mine, theirs string // The agencies.
	client       string // A client of mine.
	owner        person // Sees everything of mine, and creates the records.
	colleague    person // Of the same team, without a client or a record.
	rival        person // The owner of theirs.
	visitor      person // Signs in to the portal for the client.
}

type person struct{ user, membership string }

func newLab(t *testing.T, found problems, entry modules.Entry, needed []modules.Entry) (*lab, bool) {
	t.Helper()
	db := tests.EmptyDatabase(t)
	l := &lab{module: entry.Module, manifest: entry.Module.Manifest(), admin: open(t, db.AdminURL), app: open(t, db.AppURL)}

	before := tests.NewFrom(t, bootstrap.OptionsWith(needed), db)
	before.Command("erp:migrate").AssertSuccessful()
	l.mine, l.owner = l.agency(t, tests.NewAgency(t, before))
	l.theirs, l.rival = l.agency(t, tests.NewAgency(t, before))
	l.people(t)

	outside := l.outside(t)
	after := tests.NewFrom(t, bootstrap.OptionsWith(append(slices.Clone(needed), entry)), db)
	first := after.Command("erp:migrate")
	if first.Code != 0 {
		found.add(database, "the migrations fail in a database that is in use: %s", strings.TrimSpace(first.Stderr+first.Stdout))

		return nil, false
	}
	for _, change := range differences(outside, l.outside(t)) {
		found.add(database, "the migrations change something outside of the schema %s: %s", l.manifest.Schema(), change)
	}
	l.checkSchema(t, found)

	inside := l.inside(t)
	outside = l.outside(t)
	if second := after.Command("erp:migrate"); second.Code != 0 {
		found.add(again, "the migrations fail the second time: %s", strings.TrimSpace(second.Stderr+second.Stdout))
	}
	for _, change := range append(differences(inside, l.inside(t)), differences(outside, l.outside(t))...) {
		found.add(again, "running the migrations again changes %s", change)
	}
	for range 2 {
		if err := entry.Module.OnTenantEnable(t.Context(), l.mine); err != nil {
			found.add(again, "OnTenantEnable has to work every time that an agency turns the module on: %v", err)
		}
	}

	var err error
	for range 2 {
		if l.registry, err = modules.New(append(slices.Clone(needed), entry), directory.Resources()...); err != nil {
			found.add(again, "the module does not start the second time: %v", err)

			return nil, false
		}
	}

	return l, true
}

func open(t *testing.T, url string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return db
}

func (l *lab) agency(t *testing.T, domain string) (tenant string, owner person) {
	t.Helper()
	if err := l.admin.QueryRowContext(t.Context(), `
		SELECT m.tenant_id, m.user_id, m.id FROM core.memberships m JOIN core.tenant_domains d ON d.tenant_id = m.tenant_id
		WHERE d.hostname = $1`, domain).Scan(&tenant, &owner.user, &owner.membership); err != nil {
		t.Fatal(err)
	}

	return tenant, owner
}

// people adds a client, someone of the team who has nothing to do with it, and someone of the client.
func (l *lab) people(t *testing.T) {
	t.Helper()
	l.client = sdk.NewID()
	l.exec(t, `INSERT INTO core.parties (id, tenant_id, kind, display_name, created_by) VALUES ($1, $2, 'organization', 'Client', $3)`, l.client, l.mine, l.owner.user)
	l.exec(t, `INSERT INTO core.party_roles (tenant_id, party_id, role_type) VALUES ($1, $2, 'client')`, l.mine, l.client)
	for kind, one := range map[string]*person{"agency": &l.colleague, "portal": &l.visitor} {
		*one = person{sdk.NewID(), sdk.NewID()}
		role := sdk.NewID()
		l.exec(t, `INSERT INTO core.users (id, email, full_name) VALUES ($1, $2, $3)`, one.user, kind+"@gates.test", kind)
		l.exec(t, `INSERT INTO core.roles (id, tenant_id, slug, custom_name, actor_scope) VALUES ($1, $2, $3, $3, $4)`, role, l.mine, "gates_"+kind, kind)
		actor, party := sdk.ActorAgencyMember, any(nil)
		if kind == "portal" {
			actor, party = sdk.ActorClientUser, l.client
		}
		l.exec(t, `INSERT INTO core.memberships (id, tenant_id, user_id, actor_type, actor_scope, party_id, role_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			one.membership, l.mine, one.user, string(actor), kind, party, role)
	}
}

func (l *lab) exec(t *testing.T, statement string, args ...any) {
	t.Helper()
	if _, err := l.admin.ExecContext(t.Context(), statement, args...); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

// who is someone with every permission of the module and of clients, so that only the policies stand between them and a record.
func (l *lab) who(tenant string, one person, scope sdk.DataScope, change func(*auth.Principal)) modules.Who {
	p := &auth.Principal{
		TenantID: tenant, UserID: one.user, MembershipID: one.membership, FullName: "Someone", Locale: "en", Timezone: "UTC",
		ActorType: sdk.ActorAgencyMember, ActorScope: "agency", DataScope: auth.DataScope(scope), Permissions: map[string]struct{}{},
	}
	for _, permission := range slices.Concat([]string{"core.parties.read", "core.parties.write"}, l.manifest.Permissions.Agency, l.manifest.Permissions.Portal) {
		p.Permissions[permission] = struct{}{}
	}
	if change != nil {
		change(p)
	}

	return modules.Who{Principal: p, Locale: "en", IP: "192.0.2.1"}
}

// objects describes the schemas that %s chooses, by what each object is.
const objects = `
	WITH chosen AS (SELECT oid, nspname FROM pg_namespace WHERE nspname !~ '^pg_' AND nspname <> 'information_schema' AND %s)
	SELECT 'the schema ' || n.nspname, COALESCE(s.nspacl::text, '') FROM chosen n JOIN pg_namespace s ON s.oid = n.oid
	UNION ALL SELECT 'the relation ' || n.nspname || '.' || c.relname,
		CONCAT_WS('|', c.relkind, c.relrowsecurity, c.relforcerowsecurity, c.relacl::text, c.relowner, c.reloptions::text,
			CASE WHEN c.relkind IN ('v', 'm') THEN pg_get_viewdef(c.oid) WHEN c.relkind = 'i' THEN pg_get_indexdef(c.oid) END,
			(SELECT string_agg(CONCAT_WS(' ', a.attname, a.atttypid::regtype, a.attnotnull, a.attacl::text, pg_get_expr(d.adbin, d.adrelid)), ', ' ORDER BY a.attnum)
			 FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
			 WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped),
			(SELECT string_agg(conname || ' ' || pg_get_constraintdef(oid), ', ' ORDER BY conname) FROM pg_constraint WHERE conrelid = c.oid),
			(SELECT string_agg(pg_get_triggerdef(oid), ', ' ORDER BY tgname) FROM pg_trigger WHERE tgrelid = c.oid AND NOT tgisinternal),
			(SELECT string_agg(CONCAT_WS(' ', polname, polcmd, polpermissive, polroles::regrole[]::text, pg_get_expr(polqual, polrelid), pg_get_expr(polwithcheck, polrelid)), ', ' ORDER BY polname)
			 FROM pg_policy WHERE polrelid = c.oid))
		FROM chosen n JOIN pg_class c ON c.relnamespace = n.oid WHERE c.relkind <> 'c'
	UNION ALL SELECT 'the function ' || p.oid::regprocedure, CONCAT_WS('|', md5(p.prosrc), p.prosecdef, p.proacl::text, p.proconfig::text)
		FROM chosen n JOIN pg_proc p ON p.pronamespace = n.oid
	UNION ALL SELECT 'the type ' || n.nspname || '.' || y.typname, y.typtype::text
		FROM chosen n JOIN pg_type y ON y.typnamespace = n.oid WHERE y.typtype IN ('e', 'd')`

// outside describes everything that is not of the module, with the contents of each table.
func (l *lab) outside(t *testing.T) map[string]string {
	t.Helper()
	found := l.describe(t, fmt.Sprintf(objects, "nspname <> '"+l.manifest.Schema()+"'"))
	// What the Core itself writes when a module arrives. Its rows for other modules count.
	rows := map[string]string{
		"core.schema_migrations":         `module_id <> $1`,
		"core.permissions":               `module_id <> $1`,
		"core.portal_policy_definitions": `module_id <> $1`,
		"core.role_permissions":          `permission_key NOT LIKE $1 || '.%'`,
	}
	for _, table := range l.tables(t, `n.nspname !~ '^pg_' AND n.nspname NOT IN ('information_schema', $1)`) {
		condition, args := "true", []any{}
		if mine, ok := rows[table]; ok {
			condition, args = mine, []any{l.manifest.ID}
		}
		found["the rows of "+table] = l.contents(t, table, condition, args...)
	}

	return found
}

// inside describes the module, with the contents of each table.
func (l *lab) inside(t *testing.T) map[string]string {
	t.Helper()
	found := l.describe(t, fmt.Sprintf(objects, "nspname = '"+l.manifest.Schema()+"'"))
	maps.Copy(found, l.rows(t, "true"))

	return found
}

// rows has the contents of the tables of the module.
func (l *lab) rows(t *testing.T, condition string, args ...any) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, table := range l.tables(t, `n.nspname = $1`) {
		found["the rows of "+table] = l.contents(t, table, condition, args...)
	}

	return found
}

func (l *lab) contents(t *testing.T, table, condition string, args ...any) (sum string) {
	t.Helper()
	if err := l.admin.QueryRowContext(t.Context(), `
		SELECT count(*) || ' ' || COALESCE(md5(string_agg(x::text, E'\n' ORDER BY x::text)), '') FROM `+table+` x WHERE `+condition, args...).Scan(&sum); err != nil {
		t.Fatalf("%s: %v", table, err)
	}

	return sum
}

func (l *lab) tables(t *testing.T, condition string) []string {
	t.Helper()

	return slices.Sorted(maps.Keys(l.describe(t, `
		SELECT format('%I.%I', n.nspname, c.relname), '' FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p') AND `+condition, l.manifest.Schema())))
}

func (l *lab) describe(t *testing.T, query string, args ...any) map[string]string {
	t.Helper()
	rows, err := l.admin.QueryContext(t.Context(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := map[string]string{}
	for rows.Next() {
		var name, state string
		if err := rows.Scan(&name, &state); err != nil {
			t.Fatal(err)
		}
		found[name] = state
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	return found
}

// differences names what appeared, disappeared, or changed.
func differences(before, after map[string]string) (names []string) {
	all := maps.Clone(before)
	maps.Copy(all, after)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		was, had := before[name]
		if is, has := after[name]; had != has || was != is {
			names = append(names, name)
		}
	}

	return names
}

// checkSchema looks at what the migrations left in the schema of the module. That every table has forced
// Row-Level Security and a tenant_id, `erp:migrate` itself demands.
func (l *lab) checkSchema(t *testing.T, found problems) {
	t.Helper()
	for query, problem := range map[string]string{
		`SELECT c.relname, '' FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relkind IN ('m', 'f')`: "%s is a materialized view or a foreign table, which have no Row-Level Security",
		`SELECT c.relname, '' FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relkind = 'v' AND NOT COALESCE(c.reloptions::text ~ 'security_invoker=(true|on|1)', false)`: "the view %s needs WITH (security_invoker = true), or it reads the tables as their owner",
		`SELECT p.proname, '' FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		 WHERE n.nspname = $1 AND p.prosecdef`: "the function %s is SECURITY DEFINER, which reads the tables as their owner",
		`SELECT c.relname || ': ' || p.polname, '' FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND p.polname !~ '^core_(tenant_isolation|block_preview_(insert|update|delete))$' AND NOT (p.polroles @> ARRAY['erp_app'::regrole, 'erp_module'::regrole]::oid[] AND CARDINALITY(p.polroles) = 2)`: "the policy %s must be TO erp_app, and nobody else",
		`SELECT c.relname || '.' || a.attname, '' FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relkind IN ('r', 'p') AND a.attnum > 0 AND a.atttypid IN ('float4'::regtype, 'float8'::regtype, 'money'::regtype)`: "the column %s is not exact: keep money as BIGINT in minor units, with its currency",
		`SELECT c.relname, '' FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relkind IN ('r', 'p') AND NOT EXISTS (
			SELECT 1 FROM pg_constraint k JOIN pg_attribute a ON a.attrelid = k.conrelid AND ARRAY[a.attnum] = k.conkey
			WHERE k.conrelid = c.oid AND k.contype = 'f' AND k.confrelid = 'core.tenants'::regclass AND k.confdeltype = 'c' AND a.attname = 'tenant_id')`: "tenant_id of %s needs REFERENCES core.tenants(id) ON DELETE CASCADE, or its rows stay when an agency leaves",
	} {
		for _, name := range slices.Sorted(maps.Keys(l.describe(t, query, l.manifest.Schema()))) {
			found.add(database, problem, name)
		}
	}
}

// relations are the tables and the views of the module.
func (l *lab) relations(t *testing.T) []string {
	t.Helper()

	return slices.Sorted(maps.Keys(l.describe(t, `
		SELECT format('%I.%I', n.nspname, c.relname), '' FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p', 'v') AND n.nspname = $1`, l.manifest.Schema())))
}

// seen counts the rows of a relation that have an ID in any column, as someone sees them.
func (l *lab) seen(t *testing.T, who sdk.TenantContext, relation, id string) (count int) {
	t.Helper()
	err := rls.WithTenantTx(sdk.WithTenantContext(t.Context(), who), l.app, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT count(*) FROM `+relation+` x WHERE STRPOS(x::text, $1) > 0`, id).Scan(&count)
	})
	if err != nil {
		t.Logf("%s: %v", relation, err) // Such as a table that the application does not read.
	}

	return count
}
