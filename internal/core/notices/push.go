package notices

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/push"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// answeredBy is how the texts start about what a contact decided or wrote about a piece: see internal/core/reviews. It
// comes as a change of status, but it is a client who answered, so nobody turns it off.
const answeredBy = "core.reviews.told_client_"

func answered(change *sdk.Change) bool {
	return change != nil && strings.HasPrefix(change.Label, answeredBy)
}

// pushKind is the one of the browser for a notice, or empty for those that stay in the bell (EM-98).
func pushKind(notice one) string {
	switch kind := notice.Kind; {
	case kind == string(sdk.NoticeAssigned):
		return push.Assigned
	case kind == Mention, kind == Everyone:
		return push.Mention
	case kind == Reply:
		return push.Reply
	case kind == Morning:
		return push.Morning
	case kind == Reminder:
		return push.Reminder
	case slices.Contains(fromClients, kind):
		return push.FromClient
	case len(notice.Details.Lines) > 0 && answered(&notice.Details.Lines[len(notice.Details.Lines)-1].Change):
		return push.FromClient
	}

	return ""
}

func enqueue(ctx context.Context, tx *sql.Tx, p *auth.Principal, notice one, id string, at time.Time) error {
	if notice.Kind != Reminder { // Somebody chose its hour.
		at = at.Add(push.Wait)
	}

	return push.Enqueue(ctx, tx, p.TenantID, p.MembershipID, pushKind(notice), push.OfNotice, id, at)
}

// Unseen returns which of these notices somebody of the team has not read, and is still about what they see.
func Unseen(ctx context.Context, db *sql.DB, reg *modules.Registry, tenant, member string, ids []string) (left []string, err error) {
	err = rls.WithSystemTx(ctx, db, tenant, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		people, err := auth.Members(ctx, tx, tenant, member)
		p := people[member]
		if err != nil || p == nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, COALESCE(record_key, ''), COALESCE(record_id::text, '') FROM core.notifications
			WHERE tenant_id = $1 AND membership_id = $2 AND id = ANY($3::uuid[]) AND read_at IS NULL ORDER BY happened_at, id`, tenant, member, ids)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, n *letterNotice) error { return row.Scan(&n.row, &n.Key, &n.ID) })
		if err != nil {
			return err
		}
		about := map[string][]string{}
		for _, n := range found {
			if n.ID != "" {
				about[n.Key] = append(about[n.Key], n.ID)
			}
		}
		seen := map[string]map[string]sdk.Brief{}
		for key, some := range about {
			if seen[key], err = briefsAs(ctx, tx, reg, p, key, some); err != nil {
				return err
			}
		}
		for _, n := range found {
			if _, sees := seen[n.Key][n.ID]; sees || n.ID == "" {
				left = append(left, n.row)
			}
		}

		return nil
	})

	return left, err
}
