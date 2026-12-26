// Package hours lets the team log time on the records of any module, and says what it is worth and how much
// work there is (EM-66). The tables are in the package timesheet, which the policies show to nobody. So each
// function here first asks the module, as the person, which records they see, and only then reads or writes
// as the system.
//
// Everyone sees the hours of their own and the total of a record. The entries of others need [Team], a change
// to them [Manage], and money [Values].
package hours

import (
	"context"
	"database/sql"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The permissions.
const (
	Team   = "core.hours.team"
	Manage = "core.hours.manage"
	Values = "core.hours.values"
)

// Path is the first page of the hours.
const Path = "/app/hours"

func seesTeam(p *auth.Principal) bool { return p.HasPermission(Team) }

func manages(p *auth.Principal) bool { return seesTeam(p) && p.HasPermission(Manage) }

func seesValues(p *auth.Principal) bool { return p.HasPermission(Values) }

// Store answers the requests about hours.
type Store struct {
	DB  *sql.DB
	Reg *modules.Registry
}

// Refused says why something was not saved: the field that has to change, and the key of a text.
type Refused struct {
	Field, Key string
	Values     map[string]any
}

func (r *Refused) Error() string { return "hours: refused: " + r.Key }

func full(err *timesheet.FullDayError) *Refused {
	return &Refused{"minutes", "core.hours.full_day", map[string]any{"time": sdk.Clock(err.Has)}}
}

// desk is one transaction as a person, with the records that they asked for.
type desk struct {
	tx    *sql.Tx
	reg   *modules.Registry
	who   modules.Who
	known map[string]map[string]sdk.TimedRecord
	asked map[string]bool // Those that it looked for, by the kind and the ID.
}

func newDesk(tx *sql.Tx, reg *modules.Registry, who modules.Who) *desk {
	return &desk{tx: tx, reg: reg, who: who, known: map[string]map[string]sdk.TimedRecord{}, asked: map[string]bool{}}
}

func (s *Store) open(ctx context.Context, who modules.Who, readOnly bool, fn func(context.Context, *desk) error) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, who.Principal.ToTenantContext()), s.DB, &sql.TxOptions{ReadOnly: readOnly}, func(ctx context.Context, tx *sql.Tx) error {
		return fn(ctx, newDesk(tx, s.Reg, who))
	})
}

func (d *desk) tenant() string { return d.who.Principal.TenantID }
func (d *desk) me() string     { return d.who.Principal.MembershipID }
func (d *desk) user() string   { return d.who.Principal.UserID }

func (d *desk) system(ctx context.Context, fn func() error) error { return rls.AsSystem(ctx, d.tx, fn) }

// tell makes the open pages ask for what changed.
func (d *desk) tell(ctx context.Context, res *modules.Resource, members ...string) error {
	topics := []string{modules.CoreID}
	if res != nil {
		topics = append(topics, res.Module)
	}
	for _, member := range members {
		topics = append(topics, live.ToMember(member))
	}

	return live.Tell(ctx, d.tx, d.tenant(), topics...)
}

// timed returns a kind of record on which people spend hours and that the person may read, or nil.
func (d *desk) timed(key string) *modules.Resource {
	if res := d.reg.Find(key); res != nil && res.Timed != nil && res.Allows(d.who.Principal) {
		return res
	}

	return nil
}

// find describes the records that the person sees, by ID.
func (d *desk) find(ctx context.Context, key string, ids ...string) (map[string]sdk.TimedRecord, error) {
	res := d.timed(key)
	if res == nil {
		return nil, nil
	}
	known, ok := d.known[key]
	if !ok {
		known = map[string]sdk.TimedRecord{}
		d.known[key] = known
	}
	missing := []string{}
	for _, id := range ids {
		if _, ok := known[id]; !ok && !d.asked[key+id] {
			missing, d.asked[key+id] = append(missing, id), true
		}
	}
	if len(missing) == 0 {
		return known, nil
	}
	found, err := res.Timed.Find(ctx, d.reg.Inside(d.tx, d.who, res), missing)
	for id, record := range found {
		known[id] = record
	}

	return known, err
}

// one returns a record that the person sees, or sdk.ErrNotFound.
func (d *desk) one(ctx context.Context, key, id string) (sdk.TimedRecord, *modules.Resource, error) {
	found, err := d.find(ctx, key, id)
	if err != nil {
		return sdk.TimedRecord{}, nil, err
	}
	record, ok := found[id]
	if !ok {
		return record, nil, sdk.ErrNotFound
	}

	return record, d.timed(key), nil
}

// anyway describes a record on which someone already spent hours, also if they do not see it any more. The
// caller must not reveal it.
func (d *desk) anyway(ctx context.Context, key, id string) (record sdk.TimedRecord, res *modules.Resource, err error) {
	if res = d.reg.Find(key); res == nil || res.Timed == nil {
		return record, nil, sdk.ErrNotFound
	}
	err = d.system(ctx, func() error {
		found, err := res.Timed.Find(ctx, d.reg.Inside(d.tx, d.who, res), []string{id})
		if err != nil {
			return err
		}
		var ok bool
		if record, ok = found[id]; !ok {
			return sdk.ErrNotFound
		}

		return nil
	})

	return record, res, err
}

// today is the civil date in the agency.
func (d *desk) today(ctx context.Context) (day string, err error) {
	err = d.tx.QueryRowContext(ctx, `SELECT (NOW() AT TIME ZONE default_timezone)::date::text FROM core.tenants WHERE id = $1`, d.tenant()).Scan(&day)

	return day, err
}

// member returns someone of the team as they are now, or sdk.ErrNotFound.
func (d *desk) member(ctx context.Context, id string) (p *auth.Principal, err error) {
	if !sdk.IsID(id) {
		return nil, sdk.ErrNotFound
	}
	err = d.system(ctx, func() error {
		found, err := auth.Members(ctx, d.tx, d.tenant(), id)
		if p = found[id]; err == nil && p == nil {
			err = sdk.ErrNotFound
		}

		return err
	})

	return p, err
}

// as returns a desk of someone else, for what fn asks with their policies.
func (d *desk) as(ctx context.Context, p *auth.Principal, fn func(*desk) error) error {
	return d.system(ctx, func() error {
		return rls.AsPerson(ctx, d.tx, p.ToTenantContext(), func() error {
			return fn(newDesk(d.tx, d.reg, modules.Who{Principal: p, Locale: d.who.Locale, IP: d.who.IP}))
		})
	})
}

func pathOf(res *modules.Resource, id string) string {
	if res == nil {
		return ""
	}

	return "/app/" + res.Path + "/" + id
}

// entry is one with its record, as far as the person sees it.
type entry struct {
	timesheet.Entry
	record sdk.TimedRecord
	seen   bool
}

// entries returns those of the conditions that the person sees: their own, and with [Team] those of records
// that they see.
func (d *desk) entries(ctx context.Context, where *sdk.Where) ([]entry, error) {
	if !seesTeam(d.who.Principal) {
		where.And(`e.membership_id = ?::uuid`, d.me())
	}
	var all []timesheet.Entry
	if err := d.system(ctx, func() (err error) {
		all, err = timesheet.Find(ctx, d.tx, where)

		return err
	}); err != nil {
		return nil, err
	}
	ids := map[string][]string{}
	for _, e := range all {
		ids[e.Key] = append(ids[e.Key], e.Record)
	}
	for key, some := range ids {
		if _, err := d.find(ctx, key, some...); err != nil {
			return nil, err
		}
	}
	found := []entry{}
	for _, e := range all {
		record, seen := d.known[e.Key][e.Record]
		if seen || e.Member == d.me() {
			found = append(found, entry{e, record, seen})
		}
	}

	return found, nil
}

// fixes reports that the person may change an entry that they see.
func (d *desk) fixes(e entry) bool {
	return e.Member == d.me() || e.seen && manages(d.who.Principal)
}

// addDays works on civil dates, which PostgreSQL or a check wrote.
func addDays(day string, n int) string {
	at, _ := time.Parse(time.DateOnly, day)

	return at.AddDate(0, 0, n).Format(time.DateOnly)
}

// weekday is 0 on Monday.
func weekday(day string) int {
	at, _ := time.Parse(time.DateOnly, day)

	return (int(at.Weekday()) + 6) % 7
}

func monday(day string) string { return addDays(day, -weekday(day)) }

func isDay(day string) bool {
	at, err := time.Parse(time.DateOnly, day)

	return err == nil && at.Year() >= 2000
}

// names returns who worked, by membership.
func (d *desk) names(ctx context.Context, entries []entry) (map[string]string, error) {
	people := []string{}
	for _, e := range entries {
		people = append(people, e.Member)
	}

	return notices.NamesOf(ctx, d.tx, d.tenant(), people)
}
