package notices

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// HoursKey is where the rules of the Core about hours are, as if they were a kind of record.
	HoursKey = "core.hours"
	// EmptyDay is the rule about a day of work without hours, and Forgotten the one about a timer.
	EmptyDay  = "empty"
	Forgotten = "timer"

	hoursPath = "/app/hours"
)

// RuleNote is what a rule of the agency found for one person.
type RuleNote struct {
	Key  string `json:"key"`  // Of the kind of record.
	Name string `json:"name"` // Of the rule.
	Days int    `json:"days,omitempty"`
	// Count is how many records there are, and Items the first ones.
	Count int        `json:"count,omitempty"`
	Items []RuleItem `json:"items,omitempty"`
}

// RuleItem is a record, with why it is there.
type RuleItem struct {
	ID     string   `json:"id"`
	Due    string   `json:"due,omitempty"`
	Checks []string `json:"checks,omitempty"`
}

// RuleSaid is a [RuleNote] with the names that the person sees now.
type RuleSaid struct {
	// Texts is the start of the keys of its texts, such as projects.task.rule_due, or empty when the module is gone.
	Texts string      `json:"texts"`
	Name  string      `json:"name"`
	Days  int         `json:"days"`
	Count int         `json:"count"`
	On    string      `json:"on"`
	Items []RuleThing `json:"items"`
}

// RuleThing is a record of a rule.
type RuleThing struct {
	Thing
	Checks []string `json:"checks"`
}

func (r *RuleNote) said(reg *modules.Registry, on string, briefs map[string]sdk.Brief) *RuleSaid {
	said := &RuleSaid{Name: r.Name, Days: r.Days, Count: r.Count, On: on, Items: []RuleThing{}}
	if texts := textsOf(reg, r.Key); texts != "" {
		said.Texts = texts + "rule_" + r.Name
	} else if r.Key == HoursKey {
		said.Texts = HoursKey + ".rule_" + r.Name
	}
	for _, item := range r.Items {
		if brief, sees := briefs[item.ID]; sees {
			said.Items = append(said.Items, RuleThing{Thing{brief.Title, item.Due, pathOf(reg, r.Key, item.ID)}, append([]string{}, item.Checks...)})
		}
	}

	return said
}

// TellRule gives someone what a rule found on a civil date. again takes away what the same rule told them before and
// they have not read, because this one says it too. tx is of the system.
func TellRule(ctx context.Context, tx *sql.Tx, p *auth.Principal, note RuleNote, on string, again bool, now time.Time) error {
	if err := lock(ctx, tx, p.MembershipID); err != nil {
		return err
	}
	if again {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM core.notifications
			WHERE tenant_id = $1 AND membership_id = $2 AND kind = $3 AND read_at IS NULL AND details->'rule'->>'key' = $4 AND details->'rule'->>'name' = $5`,
			p.TenantID, p.MembershipID, Automation, note.Key, note.Name); err != nil {
			return err
		}
	}
	notice := one{Kind: Automation, Details: Details{On: on, Rule: &note}}
	if len(note.Items) > 0 {
		notice.Key = note.Key
	}
	if len(note.Items) == 1 {
		notice.ID = note.Items[0].ID
	}
	note.Items = note.Items[:min(len(note.Items), shownLines)]

	return tell(ctx, tx, p, notice, now)
}

// TellTimer tells someone that their timer runs for so many hours. tx is of the system.
func TellTimer(ctx context.Context, tx *sql.Tx, p *auth.Principal, key, record string, hours int, now time.Time) error {
	return tell(ctx, tx, p, one{Kind: ForgottenTimer, Key: key, ID: record, Details: Details{Hours: hours}}, now)
}

func tell(ctx context.Context, tx *sql.Tx, p *auth.Principal, notice one, now time.Time) error {
	if err := write(ctx, tx, p, notice, now); err != nil {
		return err
	}

	return live.Tell(ctx, tx, p.TenantID, live.ToMember(p.MembershipID))
}

// Reached returns which of these records the person sees and has not silenced. tx is of the system.
func Reached(ctx context.Context, tx *sql.Tx, reg *modules.Registry, p *auth.Principal, key string, ids []string) (map[string]bool, error) {
	found, err := briefsAs(ctx, tx, reg, p, key, ids)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT record_id::text FROM core.notification_mutes
		WHERE tenant_id = $1 AND membership_id = $2 AND record_key = $3 AND record_id = ANY($4::uuid[])`, p.TenantID, p.MembershipID, key, ids)
	muted, err := sdk.Collect(rows, err, scanText)
	reached := map[string]bool{}
	for id := range found {
		reached[id] = !slices.Contains(muted, id)
	}

	return reached, err
}
