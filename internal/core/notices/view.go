package notices

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// PageSize is how many notices come at once.
const PageSize = 30

// Notice is one as the screen shows it to its person.
type Notice struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	At   string `json:"at"`
	Read bool   `json:"read"`
	// Texts is the start of the keys of the texts of its kind of record, such as projects.task., or empty.
	Texts string `json:"texts,omitempty"`
	// Title and Place are empty, and Path too, when the person does not see the record any more.
	Title string   `json:"title,omitempty"`
	Place string   `json:"place,omitempty"`
	Path  string   `json:"path,omitempty"`
	Who   []string `json:"who"`
	Lines []Said   `json:"lines"`
	// Changes and Records are those of Details.
	Changes int    `json:"changes,omitempty"`
	Records int    `json:"records,omitempty"`
	Text    string `json:"text,omitempty"`
	// Quote is the start of the comment that it is about.
	Quote string `json:"quote,omitempty"`
	// Days are left until Due, for a deadline.
	Days int    `json:"days"`
	Due  string `json:"due,omitempty"`
	Work []Pile `json:"work,omitempty"`
	// Hours are those of a forgotten timer.
	Hours int       `json:"hours,omitempty"`
	Rule  *RuleSaid `json:"rule,omitempty"`
	// Mutes reports that the person may silence the record.
	Mutes bool `json:"mutes"`

	key, record string
}

// Said is a change with the name of who did it.
type Said struct {
	Who string `json:"who,omitempty"`
	sdk.Change
}

// Pile is Work with the names that the person sees now.
type Pile struct {
	Texts    string  `json:"texts"`
	Late     int     `json:"late"`
	Today    int     `json:"today"`
	Tomorrow int     `json:"tomorrow"`
	On       string  `json:"on"`
	Items    []Thing `json:"items"`
}

// Thing is a record of a summary.
type Thing struct {
	Title string `json:"title"`
	Due   string `json:"due"`
	Path  string `json:"path"`
}

const mine = ` tenant_id = $1 AND membership_id = $2 AND happened_at > NOW() - INTERVAL '90 days'`

// Unread counts what the person has not read. It stops at 100, because the bell shows 99+.
func Unread(ctx context.Context, db *sql.DB, p *auth.Principal) (count int, err error) {
	err = as(ctx, db, p, true, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			SELECT count(*) FROM (SELECT 1 FROM core.notifications WHERE read_at IS NULL AND `+mine+` LIMIT 100) n`, p.TenantID, p.MembershipID).Scan(&count)
	})

	return count, err
}

// List returns the notices of the person, the latest first. after is the ID of the last one of the page before.
func List(ctx context.Context, db *sql.DB, reg *modules.Registry, person modules.Who, unread bool, after string) (found []Notice, more bool, err error) {
	p := person.Principal
	found = []Notice{}
	err = as(ctx, db, p, true, func(ctx context.Context, tx *sql.Tx) error {
		type stored struct {
			Notice
			details Details
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, kind, COALESCE(record_key, ''), COALESCE(record_id::text, ''), details, happened_at, read_at IS NOT NULL
			FROM core.notifications
			WHERE `+mine+` AND (NOT $3::boolean OR read_at IS NULL)
			  AND (NULLIF($4, '') IS NULL OR (happened_at, id) < (SELECT l.happened_at, l.id FROM core.notifications l WHERE l.id = NULLIF($4, '')::uuid))
			ORDER BY happened_at DESC, id DESC LIMIT $5`, p.TenantID, p.MembershipID, unread, after, PageSize+1)
		all, err := sdk.Collect(rows, err, func(row sdk.Scanner, n *stored) (err error) {
			var raw []byte
			var at time.Time
			if err := row.Scan(&n.ID, &n.Kind, &n.key, &n.record, &raw, &at, &n.Read); err != nil {
				return err
			}
			n.At = at.UTC().Format(time.RFC3339)
			n.details, err = decode(raw)

			return err
		})
		if err != nil {
			return err
		}
		if len(all) > PageSize {
			all, more = all[:PageSize], true
		}

		records, people := map[string][]string{}, []string{}
		for _, n := range all {
			if n.record != "" {
				records[n.key] = append(records[n.key], n.record)
			}
			for _, work := range n.details.Work {
				for _, item := range work.Items {
					records[work.Key] = append(records[work.Key], item.ID)
				}
			}
			if rule := n.details.Rule; rule != nil {
				for _, item := range rule.Items {
					records[rule.Key] = append(records[rule.Key], item.ID)
				}
			}
			people = append(people, n.details.Actors...)
			for _, line := range n.details.Lines {
				people = append(people, line.Actor)
			}
		}
		briefs := map[string]map[string]sdk.Brief{}
		for key, ids := range records {
			if briefs[key], err = reg.Briefs(ctx, tx, person, key, ids); err != nil {
				return err
			}
		}
		comments := []string{} // Only of records that the person sees.
		for _, n := range all {
			if _, sees := briefs[n.key][n.record]; sees && len(n.details.Comments) > 0 {
				comments = append(comments, n.details.last())
			}
		}
		quotes, err := quotesOf(ctx, tx, reg, person, comments)
		if err != nil {
			return err
		}
		names, err := NamesOf(ctx, tx, p.TenantID, people)
		if err != nil {
			return err
		}
		for _, n := range all {
			n.fill(reg, n.details, briefs, names)
			n.Quote = quotes[n.details.last()]
			found = append(found, n.Notice)
		}

		return nil
	})

	return found, more, err
}

func (n *Notice) fill(reg *modules.Registry, details Details, briefs map[string]map[string]sdk.Brief, names map[string]string) {
	n.Texts, n.Who, n.Lines = textsOf(reg, n.key), []string{}, []Said{}
	if brief, sees := briefs[n.key][n.record]; sees {
		n.Title, n.Place, n.Path = brief.Title, brief.Place, pathOf(reg, n.key, n.record)+commentIn(reg, n.key, details)+circleOf(n.Kind)
		n.Mutes = n.Kind != Reminder && n.Kind != ForgottenTimer && n.Kind != string(sdk.NoticeAssigned) && n.Kind != string(sdk.NoticeDeadline)
	}
	for _, actor := range details.Actors {
		if name := names[actor]; name != "" {
			n.Who = append(n.Who, name)
		}
	}
	for _, line := range details.Lines {
		n.Lines = append(n.Lines, Said{names[line.Actor], line.Change})
	}
	n.Changes, n.Records, n.Text, n.Due = max(details.Changes, len(details.Comments)), details.Records, details.Text, details.Due
	n.Days, n.Hours = daysBetween(details.On, details.Due), details.Hours
	if details.Rule != nil {
		n.Rule = details.Rule.said(reg, details.On, briefs[details.Rule.Key])
	}
	for _, work := range details.Work {
		pile := Pile{Texts: textsOf(reg, work.Key), Late: work.Late, Today: work.Today, Tomorrow: work.Tomorrow, On: details.On, Items: []Thing{}}
		for _, item := range work.Items {
			if brief, sees := briefs[work.Key][item.ID]; sees {
				pile.Items = append(pile.Items, Thing{brief.Title, item.Due, pathOf(reg, work.Key, item.ID)})
			}
		}
		if pile.Texts != "" {
			n.Work = append(n.Work, pile)
		}
	}
}

func daysBetween(from, to string) int {
	first, err := time.Parse(time.DateOnly, from)
	last, err2 := time.Parse(time.DateOnly, to)
	if err != nil || err2 != nil {
		return 0
	}

	return int(last.Sub(first).Hours() / 24)
}

func textsOf(reg *modules.Registry, key string) string {
	if res := reg.Find(key); res != nil {
		return res.Key(res.Module, "")
	}

	return ""
}

// NamesOf returns the names of memberships. It also names who left the team, whom the policies hide.
func NamesOf(ctx context.Context, tx *sql.Tx, tenant string, ids []string) (names map[string]string, err error) {
	names = map[string]string{}
	some := []string{}
	for _, id := range ids {
		if sdk.IsID(id) {
			some = append(some, id)
		}
	}
	if len(some) == 0 {
		return names, nil
	}
	err = rls.AsSystem(ctx, tx, func() error {
		type person struct{ id, name string }
		rows, err := tx.QueryContext(ctx, `
			SELECT m.id::text, u.full_name FROM core.memberships m JOIN core.users u ON u.id = m.user_id
			WHERE m.tenant_id = $1 AND m.id = ANY($2::uuid[])`, tenant, some)
		people, err := sdk.Collect(rows, err, func(row sdk.Scanner, p *person) error { return row.Scan(&p.id, &p.name) })
		for _, p := range people {
			names[p.id] = p.name
		}

		return err
	})

	return names, err
}

// Open marks a notice as read and returns the address of its record, or "" when the person does not see it.
func Open(ctx context.Context, db *sql.DB, reg *modules.Registry, person modules.Who, id string) (path string, err error) {
	err = as(ctx, db, person.Principal, false, func(ctx context.Context, tx *sql.Tx) error {
		notice, err := mark(ctx, tx, person.Principal, id, true)
		if rule := notice.Details.Rule; rule != nil && rule.Name == EmptyDay {
			path = hoursPath
		}
		if err != nil || notice.ID == "" {
			return err
		}
		found, err := reg.Briefs(ctx, tx, person, notice.Key, []string{notice.ID})
		if _, sees := found[notice.ID]; sees {
			path = pathOf(reg, notice.Key, notice.ID) + commentIn(reg, notice.Key, notice.Details)
		}

		return err
	})

	return path, err
}

// Mark says whether the person has read a notice.
func Mark(ctx context.Context, db *sql.DB, p *auth.Principal, id string, read bool) error {
	return as(ctx, db, p, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := mark(ctx, tx, p, id, read)

		return err
	})
}

func mark(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, read bool) (notice one, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `
		UPDATE core.notifications SET read_at = CASE WHEN $4::boolean THEN COALESCE(read_at, NOW()) END
		WHERE id = $3 AND `+mine+` RETURNING kind, COALESCE(record_key, ''), COALESCE(record_id::text, ''), details`, p.TenantID, p.MembershipID, id, read).
		Scan(&notice.Kind, &notice.Key, &notice.ID, &raw)
	if err == sql.ErrNoRows {
		return notice, sdk.ErrNotFound
	}
	if err != nil {
		return notice, err
	}
	if err := json.Unmarshal(raw, &notice.Details); err != nil {
		return notice, err
	}

	// The other tabs of the person.
	return notice, live.Tell(ctx, tx, p.TenantID, live.ToMember(p.MembershipID))
}

// MarkAll marks as read what the person had when the page came. What arrived since stays.
func MarkAll(ctx context.Context, db *sql.DB, p *auth.Principal, until time.Time) error {
	return as(ctx, db, p, false, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.notifications SET read_at = NOW() WHERE read_at IS NULL AND happened_at <= $3 AND `+mine, p.TenantID, p.MembershipID, until); err != nil {
			return err
		}

		return live.Tell(ctx, tx, p.TenantID, live.ToMember(p.MembershipID))
	})
}

// Mute silences a record for the person, or not any more. They see it, or it does not exist.
func Mute(ctx context.Context, db *sql.DB, reg *modules.Registry, person modules.Who, key, id string, muted bool) error {
	p := person.Principal

	return as(ctx, db, p, false, func(ctx context.Context, tx *sql.Tx) error {
		found, err := reg.Briefs(ctx, tx, person, key, []string{id})
		if err != nil {
			return err
		}
		if _, sees := found[id]; !sees {
			return sdk.ErrNotFound
		}
		query := `DELETE FROM core.notification_mutes WHERE tenant_id = $1 AND membership_id = $2 AND record_key = $3 AND record_id = $4`
		if muted {
			query = `INSERT INTO core.notification_mutes (tenant_id, membership_id, record_key, record_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`
		}
		_, err = tx.ExecContext(ctx, query, p.TenantID, p.MembershipID, key, id)

		return err
	})
}

// MuteOf silences the record of a notice.
func MuteOf(ctx context.Context, db *sql.DB, reg *modules.Registry, person modules.Who, id string) error {
	var notice one
	if err := as(ctx, db, person.Principal, false, func(ctx context.Context, tx *sql.Tx) (err error) {
		notice, err = mark(ctx, tx, person.Principal, id, true)

		return err
	}); err != nil {
		return err
	}
	if notice.ID == "" {
		return sdk.ErrNotFound
	}

	return Mute(ctx, db, reg, person, notice.Key, notice.ID, true)
}

// About is what the page of a record has besides the record.
type About struct {
	Key       string    `json:"key"`
	Reminders []Pending `json:"reminders"`
	// Due is the civil date that a reminder may follow, or empty.
	Due   string `json:"due"`
	Muted bool   `json:"muted"`
}

// Of returns what the person keeps about a record that they see.
func Of(ctx context.Context, db *sql.DB, reg *modules.Registry, person modules.Who, key, id string) (about About, err error) {
	about.Key = key
	if about.Reminders, err = Reminders(ctx, db, reg, person, key, id); err != nil {
		return about, err
	}
	p := person.Principal
	err = as(ctx, db, p, true, func(ctx context.Context, tx *sql.Tx) error {
		found, err := reg.Briefs(ctx, tx, person, key, []string{id})
		if err != nil {
			return err
		}
		about.Due = found[id].Due

		return tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM core.notification_mutes WHERE tenant_id = $1 AND membership_id = $2 AND record_key = $3 AND record_id = $4)`,
			p.TenantID, p.MembershipID, key, id).Scan(&about.Muted)
	})

	return about, err
}
