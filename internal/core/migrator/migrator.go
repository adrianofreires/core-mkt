package migrator

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/adrianofreires/core-mkt/sdk"
)

// DefaultAdvisoryLockKey is the fixed 64-bit PostgreSQL advisory lock key used to serialize
// concurrent migration runners (ADR-02 / EM-35).
const DefaultAdvisoryLockKey int64 = 481516234201

// ModuleNode represents a module and its hard `requires` dependencies (DAG).
type ModuleNode struct {
	ID       string
	Requires []string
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
		if _, err := tx.ExecContext(ctx, m.UpSQL); err != nil {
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
