package notices

import (
	"context"
	"database/sql"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// MaxText is how many characters a reminder has.
const MaxText = 200

// NewReminder is what the person asks for. Key and Record are empty for a reminder about nothing.
type NewReminder struct {
	Key, Record string
	Text        string
	// Day is a civil date, or empty when Before says how many days before the date of the record.
	Day    string
	Before *int
	Clock  string // Such as 09:00.
	// To is a membership, or empty for the person themselves.
	To     string
	ByMail bool
}

// Pending is a reminder that has not come yet.
type Pending struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Day    string `json:"day"`
	Clock  string `json:"clock"`
	Before *int   `json:"before"`
	ByMail bool   `json:"by_mail"`
	// To and From are names, when it is not the person.
	To   string `json:"to,omitempty"`
	From string `json:"from,omitempty"`
	// The record is empty for a reminder about nothing, or when the person does not see it any more.
	Title string `json:"title,omitempty"`
	Place string `json:"place,omitempty"`
	Path  string `json:"path,omitempty"`
	Texts string `json:"texts,omitempty"`

	key, record, author, member string
}

var clockRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// Remind keeps a reminder, and returns the day and the hour when it comes.
func Remind(ctx context.Context, db *sql.DB, reg *modules.Registry, person modules.Who, asked NewReminder) (day string, invalid []modules.Invalid, err error) {
	p := person.Principal
	asked.Text = strings.TrimSpace(asked.Text)
	if asked.Text == "" {
		invalid = append(invalid, modules.Invalid{Field: "text", Key: "core.reminders.text_missing"})
	} else if utf8.RuneCountInString(asked.Text) > MaxText {
		invalid = append(invalid, modules.Invalid{Field: "text", Key: "core.reminders.text_long", Values: map[string]any{"max": MaxText}})
	}
	if !clockRe.MatchString(asked.Clock) {
		invalid = append(invalid, modules.Invalid{Field: "clock", Key: "core.reminders.clock_missing"})
	}
	if asked.Before == nil && !isDay(asked.Day) {
		invalid = append(invalid, modules.Invalid{Field: "day", Key: "core.reminders.day_missing"})
	}
	if len(invalid) > 0 {
		return "", invalid, nil
	}
	err = as(ctx, db, p, false, func(ctx context.Context, tx *sql.Tx) error {
		brief := sdk.Brief{}
		if asked.Record != "" {
			found, err := reg.Briefs(ctx, tx, person, asked.Key, []string{asked.Record})
			if err != nil {
				return err
			}
			sees := false
			if brief, sees = found[asked.Record]; !sees {
				return sdk.ErrNotFound
			}
		}
		if asked.Before != nil {
			due, err := time.Parse(time.DateOnly, brief.Due)
			if err != nil || *asked.Before < 0 || *asked.Before > 365 {
				invalid = []modules.Invalid{{Field: "day", Key: "core.reminders.day_missing"}}

				return nil
			}
			asked.Day = due.AddDate(0, 0, -*asked.Before).Format(time.DateOnly)
		}
		if asked.To == "" {
			asked.To = p.MembershipID
		}
		if asked.To != p.MembershipID {
			able, err := watchers(ctx, tx, reg, p.TenantID, asked.Key, asked.Record)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(able, func(one Watcher) bool { return one.ID == asked.To }) {
				invalid = []modules.Invalid{{Field: "to", Key: "core.reminders.to_gone"}}

				return nil
			}
		}
		var past bool
		if err := tx.QueryRowContext(ctx, `
			SELECT ($2::date + $3::time) AT TIME ZONE default_timezone <= NOW() FROM core.tenants WHERE id = $1`, p.TenantID, asked.Day, asked.Clock).Scan(&past); err != nil {
			return err
		}
		if past {
			invalid = []modules.Invalid{{Field: "day", Key: "core.reminders.past"}}

			return nil
		}
		day = asked.Day

		return insertReminder(ctx, tx, p, asked)
	})

	return day, invalid, err
}

func insertReminder(ctx context.Context, tx *sql.Tx, p *auth.Principal, r NewReminder) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.reminders (id, tenant_id, author_id, membership_id, record_key, record_id, text, day, clock, before_days, by_email)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, '')::uuid, $7, $8, $9, $10, $11)`,
		sdk.NewID(), p.TenantID, p.MembershipID, r.To, r.Key, r.Record, r.Text, r.Day, r.Clock, r.Before, r.ByMail)

	return err
}

func isDay(day string) bool {
	_, err := time.Parse(time.DateOnly, day)

	return err == nil
}

// Watcher is someone who sees a record.
type Watcher struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Watchers lists who sees a record, for a reminder to someone else. The person sees it, or it does not exist.
// Without a record it lists nobody: a reminder about nothing is always for who writes it.
func Watchers(ctx context.Context, db *sql.DB, reg *modules.Registry, person modules.Who, key, id string) (able []Watcher, err error) {
	err = as(ctx, db, person.Principal, true, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := Seen(ctx, tx, reg, person, key, id); err != nil {
			return err
		}
		able, err = watchers(ctx, tx, reg, person.Principal.TenantID, key, id)

		return err
	})

	return able, err
}

// Seen names a record that the person sees, or answers sdk.ErrNotFound. The transaction has their policies.
func Seen(ctx context.Context, tx *sql.Tx, reg *modules.Registry, person modules.Who, key, id string) (sdk.Brief, error) {
	found, err := reg.Briefs(ctx, tx, person, key, []string{id})
	brief, sees := found[id]
	if err == nil && !sees {
		err = sdk.ErrNotFound
	}

	return brief, err
}

// Sees reports whether someone of the team sees a record. tx is of the system.
func Sees(ctx context.Context, tx *sql.Tx, reg *modules.Registry, p *auth.Principal, key, id string) (bool, error) {
	found, err := briefsAs(ctx, tx, reg, p, key, []string{id})
	_, sees := found[id]

	return sees, err
}

func watchers(ctx context.Context, tx *sql.Tx, reg *modules.Registry, tenant, key, id string) (able []Watcher, err error) {
	able = []Watcher{}
	if id == "" {
		return able, nil
	}
	err = rls.AsSystem(ctx, tx, func() error {
		team, err := auth.Members(ctx, tx, tenant)
		if err != nil {
			return err
		}
		for _, one := range team {
			sees, err := Sees(ctx, tx, reg, one, key, id)
			if err != nil {
				return err
			}
			if sees {
				able = append(able, Watcher{one.MembershipID, one.FullName})
			}
		}

		return nil
	})
	slices.SortFunc(able, func(a, b Watcher) int {
		return strings.Compare(strings.ToLower(a.Name)+a.ID, strings.ToLower(b.Name)+b.ID)
	})

	return able, err
}

// Reminders lists what has not come yet and that the person wrote or receives: of one record, or of all.
func Reminders(ctx context.Context, db *sql.DB, reg *modules.Registry, person modules.Who, key, id string) (list []Pending, err error) {
	p := person.Principal
	list = []Pending{}
	err = as(ctx, db, p, true, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, text, day::text, to_char(clock, 'HH24:MI'), before_days, by_email, COALESCE(record_key, ''), COALESCE(record_id::text, ''),
				author_id::text, membership_id::text
			FROM core.reminders
			WHERE tenant_id = $1 AND sent_at IS NULL AND ($2 = '' OR record_key = $2 AND record_id = NULLIF($3, '')::uuid)
			ORDER BY day, clock, id LIMIT 500`, p.TenantID, key, id)
		if list, err = sdk.Collect(rows, err, func(row sdk.Scanner, r *Pending) error {
			return row.Scan(&r.ID, &r.Text, &r.Day, &r.Clock, &r.Before, &r.ByMail, &r.key, &r.record, &r.author, &r.member)
		}); err != nil {
			return err
		}
		records, people := map[string][]string{}, []string{}
		for _, one := range list {
			people = append(people, one.author, one.member)
			if one.record != "" {
				records[one.key] = append(records[one.key], one.record)
			}
		}
		names, err := NamesOf(ctx, tx, p.TenantID, people)
		if err != nil {
			return err
		}
		briefs := map[string]map[string]sdk.Brief{}
		for key, ids := range records {
			if briefs[key], err = reg.Briefs(ctx, tx, person, key, ids); err != nil {
				return err
			}
		}
		for i := range list {
			one := &list[i]
			if one.member != p.MembershipID {
				one.To = names[one.member]
			} else if one.author != p.MembershipID {
				one.From = names[one.author]
			}
			one.Texts = textsOf(reg, one.key)
			if brief, sees := briefs[one.key][one.record]; sees {
				one.Title, one.Place, one.Path = brief.Title, brief.Place, pathOf(reg, one.key, one.record)
			}
		}

		return nil
	})

	return list, err
}

// ForgetReminder deletes one that the person wrote or receives.
func ForgetReminder(ctx context.Context, db *sql.DB, p *auth.Principal, id string) error {
	return as(ctx, db, p, false, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM core.reminders WHERE tenant_id = $1 AND id = $2 AND sent_at IS NULL`, p.TenantID, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err == nil && n == 0 {
			return sdk.ErrNotFound
		}

		return err
	})
}

// The choices to put a reminder off.
const (
	InAnHour = "hour"
	Tomorrow = "tomorrow"
	Monday   = "monday"
)

// Later brings a reminder that has come back again, for whoever received it, and marks its notice as read.
func Later(ctx context.Context, db *sql.DB, p *auth.Principal, id, until string) (day, clock string, err error) {
	err = as(ctx, db, p, false, func(ctx context.Context, tx *sql.Tx) error {
		notice, err := mark(ctx, tx, p, id, true)
		if err != nil {
			return err
		}
		if notice.Kind != Reminder || !slices.Contains([]string{InAnHour, Tomorrow, Monday}, until) {
			return sdk.ErrNotFound
		}
		if err := tx.QueryRowContext(ctx, `
			SELECT to_char(w.at, 'YYYY-MM-DD'), to_char(w.at, 'HH24:MI') FROM core.tenants t
			CROSS JOIN LATERAL (SELECT NOW() AT TIME ZONE t.default_timezone AS at) n
			CROSS JOIN LATERAL (SELECT CASE $2
				WHEN 'hour' THEN n.at + INTERVAL '1 hour'
				WHEN 'tomorrow' THEN n.at::date + 1 + TIME '09:00'
				ELSE DATE_TRUNC('week', n.at) + INTERVAL '7 days 9 hours' END AS at) w
			WHERE t.id = $1`, p.TenantID, until).Scan(&day, &clock); err != nil {
			return err
		}

		return insertReminder(ctx, tx, p, NewReminder{Key: notice.Key, Record: notice.ID, Text: notice.Details.Text, Day: day, Clock: clock, To: p.MembershipID})
	})

	return day, clock, err
}
