package arch_test

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/adrianofreires/core-mkt/internal/core/migrator"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/runtimebridge"
	"github.com/adrianofreires/core-mkt/sdk"
)

func requirePostgresURLs(t *testing.T) (migratorURL, appURL string) {
	t.Helper()
	migratorURL = os.Getenv("ARCH_MIGRATION_URL")
	appURL = os.Getenv("ARCH_APP_URL")
	if migratorURL == "" || appURL == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("CI=true requires ARCH_MIGRATION_URL and ARCH_APP_URL to run EM-37 regression tests")
		}
		t.Skip("set ARCH_MIGRATION_URL and ARCH_APP_URL (or run `make test-arch`) to execute PostgreSQL regression tests")
	}
	return migratorURL, appURL
}

func openDB(t *testing.T, dsn string, maxOpen int) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	if maxOpen > 0 {
		db.SetMaxOpenConns(maxOpen)
		db.SetMaxIdleConns(maxOpen)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		t.Fatalf("db.PingContext failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// openControlDB connects as erp_control, the super admin login that the application never holds (EM-40).
func openControlDB(t *testing.T) *sql.DB {
	t.Helper()
	controlURL := os.Getenv("ARCH_CONTROL_URL")
	if controlURL == "" {
		t.Fatal("ARCH_CONTROL_URL is required alongside ARCH_MIGRATION_URL and ARCH_APP_URL (run `make test-arch`)")
	}
	return openDB(t, controlURL, 2)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate repository root containing go.mod")
		}
		dir = parent
	}
}

// TestRLSConcurrentIsolation validates EM-34 & EM-37:
// - 50 concurrent goroutines under -race sharing a tight pool (MaxOpenConns=4)
// - Transaction-scoped `SELECT set_config('app.current_tenant_id', $1, true)`
// - 0 cross-tenant reads, 100% cross-tenant INSERTs rejected by RLS WITH CHECK
// - Fail-closed (0 rows) when querying outside WithTenantTx on reused pooled connections
func TestRLSConcurrentIsolation(t *testing.T) {
	migratorURL, appURL := requirePostgresURLs(t)
	migDB := openDB(t, migratorURL, 2)
	appDB := openDB(t, appURL, 4)

	ctx := context.Background()

	const setupSQL = `
		DROP TABLE IF EXISTS core.arch_rls_probe;
		CREATE TABLE core.arch_rls_probe (
			id BIGSERIAL PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			payload TEXT NOT NULL
		);
		ALTER TABLE core.arch_rls_probe ENABLE ROW LEVEL SECURITY;
		ALTER TABLE core.arch_rls_probe FORCE ROW LEVEL SECURITY;
		CREATE POLICY arch_rls_tenant_isolation ON core.arch_rls_probe
			AS PERMISSIVE FOR ALL
			USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), ''))
			WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), ''));
	`
	if _, err := migDB.ExecContext(ctx, setupSQL); err != nil {
		t.Fatalf("setup arch_rls_probe failed: %v", err)
	}
	t.Cleanup(func() {
		_, _ = migDB.ExecContext(context.Background(), `DROP TABLE IF EXISTS core.arch_rls_probe`)
	})

	const (
		tenantA    = "tenant-a-0001"
		tenantB    = "tenant-b-0002"
		goroutines = 50
		iterations = 4
	)

	var (
		wg   sync.WaitGroup
		errs = make(chan error, goroutines*iterations*3)
	)

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		ownTenant, otherTenant := tenantA, tenantB
		if g%2 == 1 {
			ownTenant, otherTenant = tenantB, tenantA
		}

		go func(worker int, own, other string) {
			defer wg.Done()
			tctx := sdk.WithTenantContext(ctx, sdk.TenantContext{
				TenantID:  own,
				ActorType: sdk.ActorAgencyMember,
				DataScope: sdk.DataScopeAll,
			})

			for it := 0; it < iterations; it++ {
				// 1. Legitimate insert for own tenant must succeed.
				err := rls.WithTenantTx(tctx, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
					_, execErr := tx.ExecContext(
						txCtx,
						`INSERT INTO core.arch_rls_probe (tenant_id, payload) VALUES ($1, $2)`,
						own, fmt.Sprintf("w%d-i%d", worker, it),
					)
					return execErr
				})
				if err != nil {
					errs <- fmt.Errorf("worker %d own insert failed: %w", worker, err)
					return
				}

				// 2. Cross-tenant insert must be rejected by RLS WITH CHECK.
				crossErr := rls.WithTenantTx(tctx, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
					_, execErr := tx.ExecContext(
						txCtx,
						`INSERT INTO core.arch_rls_probe (tenant_id, payload) VALUES ($1, 'cross-leak-attempt')`,
						other,
					)
					return execErr
				})
				if crossErr == nil {
					errs <- fmt.Errorf("worker %d (%s) cross-tenant INSERT into %s succeeded; expected RLS WITH CHECK error", worker, own, other)
					return
				}

				// 3. SELECT inside tenant tx must never see rows from the other tenant.
				err = rls.WithTenantTx(tctx, appDB, nil, func(txCtx context.Context, tx *sql.Tx) error {
					rows, qErr := tx.QueryContext(txCtx, `SELECT DISTINCT tenant_id FROM core.arch_rls_probe`)
					if qErr != nil {
						return qErr
					}
					defer rows.Close()

					seenOwn := false
					for rows.Next() {
						var tid string
						if scanErr := rows.Scan(&tid); scanErr != nil {
							return scanErr
						}
						if tid != own {
							return fmt.Errorf("CROSS-TENANT LEAK: worker %d (%s) observed tenant_id %q", worker, own, tid)
						}
						seenOwn = true
					}
					if !seenOwn {
						return fmt.Errorf("worker %d (%s) saw 0 rows after inserting own row", worker, own)
					}
					return rows.Err()
				})
				if err != nil {
					errs <- err
					return
				}
			}
		}(g, ownTenant, otherTenant)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	// 4. Fail-closed verification: querying outside WithTenantTx on the reused pool must return 0 rows.
	for i := 0; i < 8; i++ {
		var count int
		if err := appDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM core.arch_rls_probe`).Scan(&count); err != nil {
			t.Fatalf("unscoped fail-closed query failed: %v", err)
		}
		if count != 0 {
			t.Fatalf("FAIL-CLOSED VIOLATION: unscoped query on pooled connection returned %d rows, want 0", count)
		}
	}
}

// TestTopologicalMigrationsAndAdvisoryLock validates EM-35 & EM-37:
// - Module `requires` DAG strictly overrides inverted migration timestamps
// - Cyclic dependencies in `requires` are rejected
// - 2 concurrent runners serialize cleanly via `db.Conn(ctx)` + `pg_advisory_lock` (N vs 0 applied)
// - Repeated runs are idempotent (0 applied)
func TestTopologicalMigrationsAndAdvisoryLock(t *testing.T) {
	// 1. Cycle rejection check (pure DAG validation)
	if _, err := migrator.SortModules([]migrator.ModuleNode{
		{ID: "cycle_a", Requires: []string{"cycle_b"}},
		{ID: "cycle_b", Requires: []string{"cycle_a"}},
	}); err == nil {
		t.Fatal("expected cycle rejection error, got nil")
	}

	migratorURL, _ := requirePostgresURLs(t)
	migDB := openDB(t, migratorURL, 4)
	ctx := context.Background()

	cleanup := func() {
		_, _ = migDB.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS mod_arch_b CASCADE`)
		_, _ = migDB.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS mod_arch_a CASCADE`)
		_, _ = migDB.ExecContext(context.Background(), `DELETE FROM core.schema_migrations WHERE module_id IN ('arch_a', 'arch_b')`)
	}
	cleanup()
	t.Cleanup(cleanup)

	nodes := []migrator.ModuleNode{
		{ID: "arch_b", Requires: []string{"arch_a"}},
		{ID: "arch_a"},
	}

	// Note: arch_b has an EARLIER timestamp than arch_a, yet references mod_arch_a.parents via FK.
	// PostgreSQL will reject this unless topological ordering beats timestamps.
	migrations := []sdk.Migration{
		{
			ModuleID: "arch_b",
			Version:  "20260101_0001",
			Name:     "create_children",
			UpSQL: `
				CREATE SCHEMA IF NOT EXISTS mod_arch_b;
				CREATE TABLE mod_arch_b.children (
					id INT PRIMARY KEY,
					parent_id INT NOT NULL REFERENCES mod_arch_a.parents(id)
				);
			`,
		},
		{
			ModuleID: "arch_a",
			Version:  "20261231_0001",
			Name:     "create_parents",
			UpSQL: `
				CREATE SCHEMA IF NOT EXISTS mod_arch_a;
				CREATE TABLE mod_arch_a.parents (
					id INT PRIMARY KEY
				);
			`,
		},
	}

	runner := migrator.Runner{LockKey: 481516234299}

	// 2. Race two concurrent migration runners under pg_advisory_lock
	start := make(chan struct{})
	type result struct {
		applied int
		err     error
	}
	results := make(chan result, 2)

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			n, err := runner.Apply(ctx, migDB, nodes, migrations)
			results <- result{applied: n, err: err}
		}()
	}

	close(start)
	wg.Wait()
	close(results)

	var counts []int
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent runner failed: %v", res.err)
		}
		counts = append(counts, res.applied)
	}

	if !((counts[0] == 2 && counts[1] == 0) || (counts[0] == 0 && counts[1] == 2)) {
		t.Fatalf("expected concurrent runners to serialize as (2, 0), got (%d, %d)", counts[0], counts[1])
	}

	// 3. Idempotency check
	again, err := runner.Apply(ctx, migDB, nodes, migrations)
	if err != nil {
		t.Fatalf("idempotent re-run failed: %v", err)
	}
	if again != 0 {
		t.Fatalf("idempotent re-run applied %d migrations, want 0", again)
	}
}

// TestRuntimeLeastPrivilege validates EM-35 & EM-37:
// - 0 tables exist in schema `public`
// - `erp_app` has NOSUPERUSER, NOBYPASSRLS, NOCREATEDB, NOCREATEROLE
// - `search_path` is pinned to `framework`
// - `erp_app` inherits DML automatically via ALTER DEFAULT PRIVILEGES without manual GRANT
// - `erp_app` is blocked from DDL in `framework` and `public`, and `erp_migrator` is blocked from `public`
func TestRuntimeLeastPrivilege(t *testing.T) {
	migratorURL, appURL := requirePostgresURLs(t)
	migDB := openDB(t, migratorURL, 2)
	appDB := openDB(t, appURL, 2)
	ctx := context.Background()

	// 1. Zero tables in public schema
	var publicCount int
	if err := migDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_tables WHERE schemaname = 'public'`).Scan(&publicCount); err != nil {
		t.Fatalf("query pg_tables(public) failed: %v", err)
	}
	if publicCount != 0 {
		t.Fatalf("expected 0 tables in public schema, found %d", publicCount)
	}

	// 2. Verify erp_app role attributes
	var isSuper, bypassRLS, createDB, createRole bool
	err := appDB.QueryRowContext(
		ctx,
		`SELECT rolsuper, rolbypassrls, rolcreatedb, rolcreaterole FROM pg_roles WHERE rolname = 'erp_app'`,
	).Scan(&isSuper, &bypassRLS, &createDB, &createRole)
	if err != nil {
		t.Fatalf("query pg_roles(erp_app) failed: %v", err)
	}
	if isSuper || bypassRLS || createDB || createRole {
		t.Fatalf("erp_app violates least privilege: super=%v bypassrls=%v createdb=%v createrole=%v", isSuper, bypassRLS, createDB, createRole)
	}

	// 3. Verify search_path is pinned to framework on both roles
	for name, db := range map[string]*sql.DB{"erp_migrator": migDB, "erp_app": appDB} {
		var sp string
		if err := db.QueryRowContext(ctx, `SHOW search_path`).Scan(&sp); err != nil {
			t.Fatalf("%s SHOW search_path failed: %v", name, err)
		}
		if strings.TrimSpace(sp) != "framework" {
			t.Fatalf("%s search_path = %q, want %q", name, sp, "framework")
		}
	}

	// 4. Verify ALTER DEFAULT PRIVILEGES grants DML automatically to erp_app in framework
	if _, err := migDB.ExecContext(ctx, `
		DROP TABLE IF EXISTS framework.arch_priv_probe;
		CREATE TABLE framework.arch_priv_probe (
			id SERIAL PRIMARY KEY,
			label TEXT NOT NULL
		);
	`); err != nil {
		t.Fatalf("migrator failed creating framework.arch_priv_probe: %v", err)
	}
	t.Cleanup(func() {
		_, _ = migDB.ExecContext(context.Background(), `DROP TABLE IF EXISTS framework.arch_priv_probe`)
	})

	var id int
	if err := appDB.QueryRowContext(ctx, `INSERT INTO framework.arch_priv_probe (label) VALUES ('ok') RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("erp_app INSERT failed (ALTER DEFAULT PRIVILEGES broken): %v", err)
	}
	if _, err := appDB.ExecContext(ctx, `UPDATE framework.arch_priv_probe SET label = 'updated' WHERE id = $1`, id); err != nil {
		t.Fatalf("erp_app UPDATE failed: %v", err)
	}
	if _, err := appDB.ExecContext(ctx, `DELETE FROM framework.arch_priv_probe WHERE id = $1`, id); err != nil {
		t.Fatalf("erp_app DELETE failed: %v", err)
	}

	// 5. Verify erp_app is blocked from DDL in framework and public
	if _, err := appDB.ExecContext(ctx, `CREATE TABLE framework.arch_forbidden_app (id INT)`); err == nil {
		t.Fatal("erp_app was able to CREATE TABLE in framework; expected permission denied")
	}
	if _, err := appDB.ExecContext(ctx, `CREATE TABLE public.arch_forbidden_app (id INT)`); err == nil {
		t.Fatal("erp_app was able to CREATE TABLE in public; expected permission denied")
	}
	if _, err := appDB.ExecContext(ctx, `DROP TABLE framework.arch_priv_probe`); err == nil {
		t.Fatal("erp_app was able to DROP TABLE in framework; expected permission denied")
	}

	// 6. Verify even erp_migrator is blocked from creating tables in public
	if _, err := migDB.ExecContext(ctx, `CREATE TABLE public.arch_forbidden_mig (id INT)`); err == nil {
		t.Fatal("erp_migrator was able to CREATE TABLE in public; expected REVOKE CREATE ON SCHEMA public")
	}
}

// TestWidgetLevel2ABuildAndCSP validates EM-36 & EM-37:
// - Same-origin ESM shims `/runtime/react.js`, `/runtime/jsx-runtime.js`, `/runtime/ui-kit.js`
// - Strict CSP compatibility: zero inline `<script type="importmap">` in `resources/` or `web/`
// - `vite.config.ts` externalizes `/vendor/*` dynamic imports
// - Host runtime bridge (`window.__ERP_HOST__`) and Design System tokens are present
func TestWidgetLevel2ABuildAndCSP(t *testing.T) {
	// 1. Validate same-origin runtime ESM shims
	h := runtimebridge.Handler()
	for _, p := range []string{"/runtime/react.js", "/runtime/jsx-runtime.js", "/runtime/ui-kit.js"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}
		if !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/javascript") {
			t.Fatalf("GET %s unexpected Content-Type %q", p, rec.Header().Get("Content-Type"))
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("GET %s missing X-Content-Type-Options: nosniff", p)
		}
		if !strings.Contains(rec.Body.String(), "window.__ERP_HOST__") {
			t.Fatalf("GET %s missing window.__ERP_HOST__ reference", p)
		}
	}

	root := repoRoot(t)

	// 2. Verify vite.config.ts externalizes /vendor/ imports (EM-36)
	viteCfg, err := os.ReadFile(filepath.Join(root, "vite.config.ts"))
	if err != nil {
		t.Fatalf("read vite.config.ts: %v", err)
	}
	if !strings.Contains(string(viteCfg), `/^\/vendor\//`) {
		t.Fatal("vite.config.ts must externalize /vendor/ in build.rollupOptions.external (EM-36)")
	}

	// 3. Verify runtime-host.ts registers window.__ERP_HOST__
	hostTS, err := os.ReadFile(filepath.Join(root, "web", "ui-kit", "runtime-host.ts"))
	if err != nil {
		t.Fatalf("read web/ui-kit/runtime-host.ts: %v", err)
	}
	if !strings.Contains(string(hostTS), "window.__ERP_HOST__") {
		t.Fatal("web/ui-kit/runtime-host.ts must initialize window.__ERP_HOST__")
	}

	// 4. Verify core semantic tokens exist in web/ui-kit/tokens.css
	tokensCSS, err := os.ReadFile(filepath.Join(root, "web", "ui-kit", "tokens.css"))
	if err != nil {
		t.Fatalf("read web/ui-kit/tokens.css: %v", err)
	}
	for _, token := range []string{"--surface-canvas", "--surface-base", "--accent-solid", "--status-portal", "--tag-neutral-bg"} {
		if !strings.Contains(string(tokensCSS), token) {
			t.Fatalf("web/ui-kit/tokens.css missing required semantic token %s", token)
		}
	}

	// 5. Ensure zero inline <script type="importmap"> anywhere in resources/ or web/ (strict CSP script-src 'self')
	for _, sub := range []string{"resources", "web"} {
		scanDir := filepath.Join(root, sub)
		if _, err := os.Stat(scanDir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(scanDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			lower := strings.ToLower(string(data))
			if strings.Contains(lower, `type="importmap"`) || strings.Contains(lower, `type='importmap'`) {
				t.Errorf("CSP violation (EM-36): inline importmap found in %s", path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s failed: %v", scanDir, err)
		}
	}
}
