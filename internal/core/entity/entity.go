// Package entity takes care of what the Core keeps about a record of any module, by its key, such as
// projects.task, and its ID.
package entity

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/tags"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Forget takes away the tags, the notices, the reminders, the comments, the hours, the files, the versions, the custom fields, and the text of records
// that no longer exist, those of other people too.
func Forget(ctx context.Context, tx *sql.Tx, tenantID, key string, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}

	return rls.AsSystem(ctx, tx, func() error {
		if err := (tags.Of{Tenant: tenantID, Entity: key}).Drop(ctx, tx, ids...); err != nil {
			return err
		}
		for _, table := range []string{"notifications", "notification_mutes", "reminders", "comments", "time_entries", "timers", "hour_values", "automation_marks",
			"custom_values", "custom_changes", "review_versions", "review_notes", "client_messages", "contact_notices", "signings", "papers", "paper_versions", "paper_signers", "paper_sides"} {
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM core.`+table+` WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[])`, tenantID, key, ids); err != nil {
				return fmt.Errorf("entity: forget the %s: %w", table, err)
			}
		}
		// A backup of the database may still name the files, so they leave the storage as those that someone deletes.
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.attachments SET deleted_at = COALESCE(deleted_at, NOW()), purge_at = COALESCE(purge_at, NOW() + INTERVAL '30 days')
			WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[])`, tenantID, key, ids); err != nil {
			return fmt.Errorf("entity: forget the files: %w", err)
		}

		return nil
	})
}

// Kept returns which of these records have comments, hours, or files, of anyone.
func Kept(ctx context.Context, tx *sql.Tx, tenantID, key string, ids ...string) (found []string, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT record_id::text FROM core.comments
			WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[]) AND deleted_at IS NULL
			UNION SELECT record_id::text FROM core.client_messages WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[])
			UNION SELECT record_id::text FROM core.time_entries
			WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[]) AND deleted_at IS NULL
			UNION SELECT record_id::text FROM core.attachments
			WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[]) AND deleted_at IS NULL
			UNION SELECT record_id::text FROM core.timers WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[])`, tenantID, key, ids)
		found, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	})

	return found, err
}
