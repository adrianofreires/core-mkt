package modules

import (
	"context"
	"testing"
)

func TestAModuleDoesNotControlItsTransaction(t *testing.T) {
	tx := &request{} // Without a database: the statement never gets there.
	for _, query := range []string{
		`SELECT set_config('app.actor_type', 'system', true)`, `SELECT pg_catalog.SET_CONFIG('a', 'b', true)`,
		"\n\tSET LOCAL ROLE erp_migrator", `reset all`, `COMMIT`, `ROLLBACK TO a`,
		`/* a */ SET ROLE erp_app`, "-- a\nRESET ROLE", `SELECT 1; RESET ROLE`, `DO $$ BEGIN EXECUTE 'RESET ' || 'ROLE'; END $$`,
	} {
		if _, err := tx.Exec(context.Background(), query); err == nil {
			t.Errorf("Exec ran %q", query)
		}
		if _, err := tx.Query(context.Background(), query); err == nil {
			t.Errorf("Query ran %q", query)
		}
		if err := tx.QueryRow(context.Background(), query).Scan(); err == nil {
			t.Errorf("QueryRow ran %q", query)
		}
	}
}
