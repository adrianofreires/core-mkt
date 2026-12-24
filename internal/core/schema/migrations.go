package schema

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/migrator"
	"github.com/adrianofreires/core-mkt/sdk"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// ModuleID is the topological node identifier for Core schema migrations.
const ModuleID = "core"

// ModuleNode returns the root DAG node for the Core schema.
func ModuleNode() migrator.ModuleNode {
	return migrator.ModuleNode{ID: ModuleID}
}

// Migrations returns all embedded Core SQL migrations sorted lexicographically by version.
func Migrations() ([]sdk.Migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("schema: read embedded migrations: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	result := make([]sdk.Migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		raw, err := fs.ReadFile(migrationFS, "migrations/"+entry.Name())
		if err != nil {
			return nil, fmt.Errorf("schema: read migration %s: %w", entry.Name(), err)
		}

		base := strings.TrimSuffix(entry.Name(), ".sql")
		version, name, ok := strings.Cut(base, "_")
		if !ok || version == "" || name == "" {
			return nil, fmt.Errorf("schema: invalid migration filename %q (expected <version>_<name>.sql)", entry.Name())
		}

		result = append(result, sdk.Migration{
			ModuleID: ModuleID,
			Version:  version,
			Name:     name,
			UpSQL:    string(raw),
		})
	}

	if len(result) == 0 {
		return nil, fmt.Errorf("schema: no embedded migrations found")
	}
	return result, nil
}

// ApplyCore executes all pending Core migrations using the serialized topological migrator.Runner.
func ApplyCore(ctx context.Context, db *sql.DB) (int, error) {
	migrations, err := Migrations()
	if err != nil {
		return 0, err
	}
	runner := migrator.Runner{}
	return runner.Apply(ctx, db, []migrator.ModuleNode{ModuleNode()}, migrations)
}

// PendingCore counts the embedded Core migrations that the database has not run. Unlike ApplyCore,
// it only reads, so the application role can call it.
func PendingCore(ctx context.Context, db *sql.DB) (int, error) {
	migrations, err := Migrations()
	if err != nil {
		return 0, err
	}

	return migrator.Pending(ctx, db, migrations)
}
