package migrator

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"

	"github.com/adrianofreires/core-mkt/sdk"
)

// DefaultAdvisoryLockKey is the fixed 64-bit PostgreSQL advisory lock key used to serialize
// concurrent migration runners (ADR-02 / EM-35).
const DefaultAdvisoryLockKey int64 = 481516234201

// ModuleNode represents a module and its hard `requires` dependencies (DAG).
type ModuleNode struct {
	ID       string
	Requires []string
	// Schema is the only one that a module writes to. It is empty for the Core, whose schema comes from
	// database/init.
	Schema string
}

// SortModules returns a deterministic topological ordering of modules where every dependency in
// `Requires` runs before any dependent module, completely independent of migration file timestamps.
// Returns an error if a missing dependency or cycle is detected (ADR-02 / EM-14 / EM-35).
func SortModules(nodes []ModuleNode) ([]string, error) {
	byID := make(map[string]ModuleNode, len(nodes))
	inDegree := make(map[string]int, len(nodes))
	dependents := make(map[string][]string, len(nodes))

	for _, n := range nodes {
		if _, exists := byID[n.ID]; exists {
			return nil, fmt.Errorf("migrator: duplicate module id %q", n.ID)
		}
		byID[n.ID] = n
		inDegree[n.ID] = 0
	}

	for _, n := range nodes {
		seenReq := make(map[string]struct{}, len(n.Requires))
		for _, req := range n.Requires {
			if _, ok := byID[req]; !ok {
				return nil, fmt.Errorf("migrator: module %q requires unknown module %q", n.ID, req)
			}
			if _, dup := seenReq[req]; dup {
				continue
			}
			seenReq[req] = struct{}{}
			dependents[req] = append(dependents[req], n.ID)
			inDegree[n.ID]++
		}
	}

	var ready []string
	for id, deg := range inDegree {
		if deg == 0 {
			ready = append(ready, id)
		}
	}
	sort.Strings(ready)

	order := make([]string, 0, len(nodes))
	for len(ready) > 0 {
		curr := ready[0]
		ready = ready[1:]
		order = append(order, curr)

		next := dependents[curr]
		sort.Strings(next)
		for _, dep := range next {
			inDegree[dep]--
			if inDegree[dep] == 0 {
				ready = append(ready, dep)
				sort.Strings(ready)
			}
		}
	}

	if len(order) != len(nodes) {
		return nil, fmt.Errorf("migrator: cyclic dependency detected in module `requires` graph")
	}
	return order, nil
}

// OrderMigrations groups and orders migrations by topological module order first,
// then lexicographically by Version within the same module.
func OrderMigrations(nodes []ModuleNode, migrations []sdk.Migration) ([]sdk.Migration, error) {
	moduleOrder, err := SortModules(nodes)
	if err != nil {
		return nil, err
	}

	byModule := make(map[string][]sdk.Migration, len(moduleOrder))
	for _, m := range migrations {
		byModule[m.ModuleID] = append(byModule[m.ModuleID], m)
	}

	var ordered []sdk.Migration
	for _, modID := range moduleOrder {
		ms := byModule[modID]
		sort.Slice(ms, func(i, j int) bool {
			if ms[i].Version == ms[j].Version {
				return ms[i].Name < ms[j].Name
			}
			return ms[i].Version < ms[j].Version
		})
		ordered = append(ordered, ms...)
	}
	return ordered, nil
}

// Runner applies Core and module migrations serialized under a PostgreSQL session advisory lock
// pinned via `db.Conn(ctx)` (EM-35). Must be called against DATABASE_MIGRATION_URL (`erp_migrator`)
// on a direct PostgreSQL connection (never PgBouncer transaction pooling).
type Runner struct {
	LockKey int64
}

// Apply executes pending migrations in topological order and returns the count of newly applied migrations.
func (r Runner) Apply(ctx context.Context, db *sql.DB, nodes []ModuleNode, migrations []sdk.Migration) (int, error) {
	ordered, err := OrderMigrations(nodes, migrations)
	if err != nil {
		return 0, err
	}

	lockKey := r.LockKey
	if lockKey == 0 {
		lockKey = DefaultAdvisoryLockKey
	}

	// Pin a dedicated TCP session for pg_advisory_lock / pg_advisory_unlock (EM-35).
	conn, err := db.Conn(ctx)
	if err != nil {
		return 0, fmt.Errorf("migrator: acquire dedicated conn: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, lockKey); err != nil {
		return 0, fmt.Errorf("migrator: pg_advisory_lock: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, lockKey)
	}()

	const createTableSQL = `
		CREATE TABLE IF NOT EXISTS core.schema_migrations (
			module_id TEXT NOT NULL,
			version TEXT NOT NULL,
			name TEXT NOT NULL,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (module_id, version)
		)`
	if _, err := conn.ExecContext(ctx, createTableSQL); err != nil {
		return 0, fmt.Errorf("migrator: ensure core.schema_migrations: %w", err)
	}

	schemas := make(map[string]string, len(nodes))
	for _, node := range nodes {
		if node.Schema != "" {
			schemas[node.ID] = node.Schema
			if err := ensureSchema(ctx, conn, node.Schema); err != nil {
				return 0, err
			}
		}
	}

	applied := 0
	for _, m := range ordered {
		var exists bool
		err := conn.QueryRowContext(
			ctx,
			`SELECT EXISTS (SELECT 1 FROM core.schema_migrations WHERE module_id = $1 AND version = $2)`,
			m.ModuleID, m.Version,
		).Scan(&exists)
		if err != nil {
			return applied, fmt.Errorf("migrator: check %s/%s: %w", m.ModuleID, m.Version, err)
		}
		if exists {
			continue
		}

		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return applied, fmt.Errorf("migrator: begin tx %s/%s: %w", m.ModuleID, m.Version, err)
		}
		if err := run(ctx, tx, schemas[m.ModuleID], m.UpSQL); err != nil {
			_ = tx.Rollback()
			return applied, fmt.Errorf("migrator: exec %s/%s (%s): %w", m.ModuleID, m.Version, m.Name, err)
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO core.schema_migrations (module_id, version, name) VALUES ($1, $2, $3)`,
			m.ModuleID, m.Version, m.Name,
		); err != nil {
			_ = tx.Rollback()
			return applied, fmt.Errorf("migrator: record %s/%s: %w", m.ModuleID, m.Version, err)
		}
		if err := tx.Commit(); err != nil {
			return applied, fmt.Errorf("migrator: commit %s/%s: %w", m.ModuleID, m.Version, err)
		}
		applied++
	}

	return applied, nil
}

// ensureSchema creates the schema of a module and lets the application use what will be in it. The
// defaults of database/init reach only the schemas of the framework and the Core.
func ensureSchema(ctx context.Context, conn *sql.Conn, schema string) error {
	name := pgx.Identifier{schema}.Sanitize()
	_, err := conn.ExecContext(ctx, `
		CREATE SCHEMA IF NOT EXISTS `+name+`;
		GRANT USAGE ON SCHEMA `+name+` TO erp_app;
		ALTER DEFAULT PRIVILEGES IN SCHEMA `+name+` GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO erp_app;
		ALTER DEFAULT PRIVILEGES IN SCHEMA `+name+` GRANT USAGE, SELECT ON SEQUENCES TO erp_app;`)
	if err != nil {
		return fmt.Errorf("migrator: prepare the schema %s: %w", schema, err)
	}

	return nil
}

// run executes one migration. That of a module starts in the module's schema, and must leave no table
// there that one agency could read from another.
func run(ctx context.Context, tx *sql.Tx, schema, statements string) error {
	if schema == "" {
		_, err := tx.ExecContext(ctx, statements)

		return err
	}

	if _, err := tx.ExecContext(ctx, `SELECT set_config('search_path', $1, true)`, schema); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, statements); err != nil {
		return err
	}
	var open string
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(string_agg(relname, ', ' ORDER BY relname), '') FROM pg_class
		WHERE relnamespace = $1::regnamespace AND relkind IN ('r', 'p') AND NOT (relrowsecurity AND relforcerowsecurity)`,
		schema).Scan(&open)
	if err == nil && open != "" {
		err = fmt.Errorf("every table of a module needs ENABLE and FORCE ROW LEVEL SECURITY, missing in %s: %s", schema, open)
	}

	return err
}

// Pending counts the migrations that the database has not run. It only reads, so the application role
// can call it.
func Pending(ctx context.Context, db *sql.DB, migrations []sdk.Migration) (int, error) {
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('core.schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("migrator: find core.schema_migrations: %w", err)
	}
	if !exists {
		return len(migrations), nil
	}

	modules, versions := make([]string, len(migrations)), make([]string, len(migrations))
	for i, m := range migrations {
		modules[i], versions[i] = m.ModuleID, m.Version
	}
	var pending int
	err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM UNNEST($1::text[], $2::text[]) wanted (module_id, version)
		WHERE NOT EXISTS (SELECT 1 FROM core.schema_migrations m
			WHERE m.module_id = wanted.module_id AND m.version = wanted.version)`, modules, versions).Scan(&pending)
	if err != nil {
		return 0, fmt.Errorf("migrator: read core.schema_migrations: %w", err)
	}

	return pending, nil
}
