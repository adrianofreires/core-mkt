package announcements

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/push"
	"github.com/adrianofreires/core-mkt/sdk"
)

// knock leaves what has just started for the browsers of the people whom it is for. Each one chooses that on their own,
// whether or not it also goes by e-mail (EM-98). tx is of the system.
func (s *Store) knock(ctx context.Context, tx *sql.Tx, tenant string, now time.Time) error {
	type started struct{ id, author string }
	rows, err := tx.QueryContext(ctx, `
		SELECT a.id::text, COALESCE(a.author_id::text, '') FROM core.announcements a
		WHERE a.tenant_id = $1 AND `+isLive+` AND a.pushed_at IS NULL AND a.starts_at <= $2 ORDER BY a.id FOR UPDATE SKIP LOCKED`, tenant, now.Add(-letterWait))
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *started) error { return row.Scan(&one.id, &one.author) })
	if err != nil {
		return err
	}
	for _, one := range found {
		people, err := audience(ctx, tx, s.Door, tenant, "", one.id)
		if err != nil {
			return err
		}
		users := map[string]bool{} // Once for who enters the portal for many clients.
		for _, p := range people[one.id] {
			if p.member == one.author || p.read.Valid || users[p.user] {
				continue
			}
			users[p.user] = true
			if err := push.Enqueue(ctx, tx, tenant, p.member, push.Announcement, push.OfAnnouncement, one.id, now); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.announcements SET pushed_at = $3 WHERE tenant_id = $1 AND id = $2`, tenant, one.id, now); err != nil {
			return err
		}
	}

	return nil
}

// Unseen returns which of these announcements are for somebody now, and they have not read.
func (s *Store) Unseen(ctx context.Context, tenant, member string, ids []string) (left []string, err error) {
	err = s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT a.id::text FROM core.announcements a WHERE a.tenant_id = $1 AND a.id = ANY($2::uuid[]) AND `+isLive+` ORDER BY a.starts_at, a.id`, tenant, ids)
		live, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
		if err != nil {
			return err
		}
		people, err := audience(ctx, tx, s.Door, tenant, member, live...)
		left = slices.DeleteFunc(live, func(id string) bool { return len(people[id]) == 0 || people[id][0].read.Valid })

		return err
	})

	return left, err
}
