// Package entity takes care of what the Core keeps about a record of any module, by its key, such as
// projects.task, and its ID.
package entity

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/tags"
)

// Forget takes away the tags, the notices, and the reminders of records that no longer exist, those of other
// people too.
func Forget(ctx context.Context, tx *sql.Tx, tenantID, key string, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}

	return rls.AsSystem(ctx, tx, func() error {
		if err := (tags.Of{Tenant: tenantID, Entity: key}).Drop(ctx, tx, ids...); err != nil {
			return err
		}
		for _, table := range []string{"notifications", "notification_mutes", "reminders"} {
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM core.`+table+` WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[])`, tenantID, key, ids); err != nil {
				return fmt.Errorf("entity: forget the %s: %w", table, err)
			}
		}

		return nil
	})
}
