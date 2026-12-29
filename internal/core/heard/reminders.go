package heard

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/reviews"
	"github.com/adrianofreires/core-mkt/sdk"
)

// remindAt is from when on, in the morning of the agency, the reminders go.
const remindAt = 9

// due is a sending whose answer has to come tomorrow, and a contact who has not given one.
type due struct{ sending, client, key, record, contact string }

// remind asks once for the answers that are due tomorrow, except about what went to the client today.
func (s *Store) remind(ctx context.Context, tenant string, now time.Time) error {
	if err := s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		var zone string
		if err := tx.QueryRowContext(ctx, `SELECT default_timezone FROM core.tenants WHERE id = $1`, tenant).Scan(&zone); err != nil {
			return err
		}
		at, err := time.LoadLocation(zone)
		if err != nil {
			return err
		}
		local := now.In(at)
		if local.Hour() < remindAt {
			return nil
		}
		if err := lock(ctx, tx, tenant); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT s.id::text, s.party_id::text, v.record_key, v.record_id::text, r.contact_id::text
			FROM core.review_sendings s
			JOIN core.review_versions v ON v.tenant_id = s.tenant_id AND v.id = s.version_id
			JOIN core.review_recipients r ON r.tenant_id = s.tenant_id AND r.sending_id = s.id
			WHERE s.tenant_id = $1 AND s.due_on = $2::date AND s.withdrawn_at IS NULL AND s.created_at < $3
				AND NOT EXISTS (SELECT 1 FROM core.review_answers a WHERE a.tenant_id = s.tenant_id AND a.sending_id = s.id AND a.contact_id = r.contact_id)
				-- One that somebody asked for today is enough, and another one would come on the same day.
				AND NOT EXISTS (SELECT 1 FROM core.contact_notices n WHERE n.tenant_id = s.tenant_id AND n.sending_id = s.id AND n.contact_id = r.contact_id
					AND n.kind = 'reminder' AND (n.asked_by IS NULL OR n.happened_at >= $3))
			ORDER BY s.id, r.contact_id`, tenant, local.AddDate(0, 0, 1).Format(time.DateOnly), portal.Midnight(local))
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, d *due) error {
			return row.Scan(&d.sending, &d.client, &d.key, &d.record, &d.contact)
		})
		if err != nil {
			return err
		}
		for _, d := range found {
			outs, err := reviews.Outs(ctx, tx, tenant, d.client, d.key, d.record)
			if err != nil {
				return err
			}
			if out := outs[d.record]; out.Sending != d.sending || !slices.Contains(out.Waits, d.contact) {
				continue // Another version went after it, or somebody has answered for all.
			}
			if err := portal.Tell(ctx, tx, tenant, portal.Heard{
				Client: d.client, Kind: portal.Reminder, Event: portal.EventWaits, Key: d.key, Record: d.record, To: []string{d.contact}, Sending: d.sending,
			}); err != nil {
				return err
			}
		}

		return nil
	}); err != nil {
		return fmt.Errorf("heard: remind the contacts: %w", err)
	}

	return nil
}
