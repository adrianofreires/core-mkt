// Package timesheet keeps the hours of the team in the database, and says what an hour is worth (EM-66). The
// policies show its tables to nobody: whoever calls it has asked the module whether the person sees the record
// and checked what they may do, and passes a transaction of the system. The package hours does that.
package timesheet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// DayMinutes is how much one day of a person takes.
	DayMinutes = 24 * 60
	// Long is after how many minutes a timer may have been forgotten. Its time is then a question.
	Long = 8 * 60
	// UsualWeek is the week of whoever has no terms.
	UsualWeek = 40 * 60
	// MaxWeek is the longest week that someone may have.
	MaxWeek = 80 * 60
	// MaxNote is the length of a note, in characters.
	MaxNote = 200
	// MaxRate is the highest value of an hour, in minor units.
	MaxRate = 100_000_000
)

// Entry is time that someone worked on a record.
type Entry struct {
	ID       string
	Member   string
	Key      string // Of the kind of record, such as projects.task.
	Record   string
	Day      string
	Minutes  int64
	Note     string
	Billable bool
	// Rate is 0 while the hour has no value in the currency of the agency.
	Rate  int64
	From  string // Whose rate it is: see [Rate].
	Timer bool
}

// Worth is what the entry charges, in whole minor units, so that the lines always add up to the total.
func (e Entry) Worth() int64 {
	if !e.Billable {
		return 0
	}

	worth, _ := sdk.Prorate(e.Rate, e.Minutes, 60) // MaxRate for a whole day fits.

	return worth
}

// Place is where a record is, for its value.
type Place struct {
	Key, ID string
	// Whole is the record that this one is a part of, or empty.
	Whole string
	// GroupKey and Group are those of the project of a task, or empty.
	GroupKey, Group string
	// Charged is false for what nobody pays, such as the internal work of the agency.
	Charged bool
}

// Main is the record whose value counts: a part follows its whole.
func (p Place) Main() string {
	if p.Whole != "" {
		return p.Whole
	}

	return p.ID
}

// Whose rate an hour has.
const (
	FromRecord = "record"
	FromGroup  = "group"
	FromPerson = "person"
)

// Rate is what an hour is worth. Minor is 0 when nobody said it yet.
type Rate struct {
	Minor    int64  `json:"minor"`
	From     string `json:"from"`
	Billable bool   `json:"billable"`
}

// Value is what someone decided for the hours of a record.
type Value struct {
	Billable bool
	Rate     int64 // 0 for that of the next one up.
}

// Terms are the week of a person and what the agency charges for an hour of theirs.
type Terms struct {
	Week int64 `json:"week"`
	Rate int64 `json:"rate"`
}

// rate reads a value as long as it is in the currency that the agency uses now: another one would have
// another meaning.
const rate = `CASE WHEN %[1]s.currency = (SELECT t.default_currency FROM core.tenants t WHERE t.id = %[1]s.tenant_id) THEN %[1]s.rate ELSE 0 END`

var (
	rateOfEntry = fmt.Sprintf(rate, "e")
	rateOfValue = fmt.Sprintf(rate, "v")
	rateOfTerms = fmt.Sprintf(rate, "w")
)

const currency = `(SELECT default_currency FROM core.tenants WHERE id = $1)`

// hidden is true for a row with a value in another currency, which rate reads as 0. The person did not see it, so a 0
// that comes back says nothing about it: only a new value may take its place.
const hidden = `(%[1]s.rate > 0 AND %[1]s.currency <> ` + currency + `)`

var (
	hiddenEntry = fmt.Sprintf(hidden, "e")
	hiddenValue = fmt.Sprintf(hidden, "v")
	hiddenTerms = fmt.Sprintf(hidden, "w")
)

// Values returns what was decided for some records, by ID. Those without a decision are not there.
func Values(ctx context.Context, tx *sql.Tx, tenant, key string, ids ...string) (map[string]Value, error) {
	found := map[string]Value{}
	if ids = known(ids); len(ids) == 0 {
		return found, nil
	}
	type row struct {
		id string
		Value
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT v.record_id::text, v.billable, `+rateOfValue+` FROM core.hour_values v
		WHERE v.tenant_id = $1 AND v.record_key = $2 AND v.record_id = ANY($3::uuid[])`, tenant, key, ids)
	all, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error { return s.Scan(&r.id, &r.Billable, &r.Rate) })
	for _, one := range all {
		found[one.id] = one.Value
	}

	return found, wrap("read the values", err)
}

// SetValue decides it, and forgets a decision that says nothing.
func SetValue(ctx context.Context, tx *sql.Tx, tenant, user, key, id string, v Value) error {
	if v == (Value{Billable: true}) {
		_, err := tx.ExecContext(ctx, `
			DELETE FROM core.hour_values v WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND NOT `+hiddenValue, tenant, key, id)
		if err != nil {
			return wrap("forget a value", err)
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE core.hour_values SET billable = TRUE, updated_at = NOW(), updated_by = $4
			WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3`, tenant, key, id, user)

		return wrap("save a value", err)
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.hour_values AS v (tenant_id, record_key, record_id, billable, rate, currency, updated_by) VALUES ($1, $2, $3, $4, $5, `+currency+`, $6)
		ON CONFLICT (tenant_id, record_key, record_id) DO UPDATE
		SET billable = EXCLUDED.billable, updated_at = NOW(), updated_by = EXCLUDED.updated_by,
			rate = CASE WHEN EXCLUDED.rate = 0 AND `+hiddenValue+` THEN v.rate ELSE EXCLUDED.rate END,
			currency = CASE WHEN EXCLUDED.rate = 0 AND `+hiddenValue+` THEN v.currency ELSE EXCLUDED.currency END`,
		tenant, key, id, v.Billable, v.Rate, user)

	return wrap("save a value", err)
}

// CopyValue makes a record charge as another one does.
func CopyValue(ctx context.Context, tx *sql.Tx, tenant, user, key, from, to string) error {
	return rls.AsSystem(ctx, tx, func() error {
		values, err := Values(ctx, tx, tenant, key, from)
		if err != nil {
			return err
		}
		value, ok := values[from]
		if !ok {
			value.Billable = true
		}

		return SetValue(ctx, tx, tenant, user, key, to, value)
	})
}

// TermsOf returns those of each person, with the usual ones for whoever has none.
func TermsOf(ctx context.Context, tx *sql.Tx, tenant string, members ...string) (map[string]Terms, error) {
	found := map[string]Terms{}
	for _, member := range members {
		found[member] = Terms{Week: UsualWeek}
	}
	type row struct {
		id string
		Terms
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT w.membership_id::text, w.weekly_minutes, `+rateOfTerms+` FROM core.work_terms w
		WHERE w.tenant_id = $1 AND w.membership_id = ANY($2::uuid[])`, tenant, known(members))
	all, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error { return s.Scan(&r.id, &r.Week, &r.Rate) })
	for _, one := range all {
		found[one.id] = one.Terms
	}

	return found, wrap("read the terms", err)
}

// SetTerms saves those of a person.
func SetTerms(ctx context.Context, tx *sql.Tx, tenant, user, member string, t Terms) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.work_terms AS w (tenant_id, membership_id, weekly_minutes, rate, currency, updated_by) VALUES ($1, $2, $3, $4, `+currency+`, $5)
		ON CONFLICT (tenant_id, membership_id) DO UPDATE
		SET weekly_minutes = EXCLUDED.weekly_minutes, updated_at = NOW(), updated_by = EXCLUDED.updated_by,
			rate = CASE WHEN EXCLUDED.rate = 0 AND `+hiddenTerms+` THEN w.rate ELSE EXCLUDED.rate END,
			currency = CASE WHEN EXCLUDED.rate = 0 AND `+hiddenTerms+` THEN w.currency ELSE EXCLUDED.currency END`,
		tenant, member, t.Week, t.Rate, user)

	return wrap("save the terms", err)
}

// Book has the values of some records and people, to ask for the rate of any of them.
type Book struct {
	values map[string]map[string]Value
	terms  map[string]Terms
}

// Open reads what decides the rates in these places for these people.
func Open(ctx context.Context, tx *sql.Tx, tenant string, places []Place, members ...string) (b Book, err error) {
	ids := map[string][]string{}
	for _, p := range places {
		ids[p.Key] = append(ids[p.Key], p.Main())
		if p.Group != "" {
			ids[p.GroupKey] = append(ids[p.GroupKey], p.Group)
		}
	}
	b.values = map[string]map[string]Value{}
	for key, some := range ids {
		if key == "" {
			continue // A group on its own.
		}
		if b.values[key], err = Values(ctx, tx, tenant, key, some...); err != nil {
			return b, err
		}
	}
	b.terms, err = TermsOf(ctx, tx, tenant, members...)

	return b, err
}

// Own returns what someone decided for the record itself, or for its whole.
func (b Book) Own(p Place) Value {
	value, ok := b.values[p.Key][p.Main()]
	if !ok {
		value.Billable = true
	}

	return value
}

// Group returns what someone decided for the group of a place.
func (b Book) Group(p Place) Value {
	value, ok := b.values[p.GroupKey][p.Group]
	if !ok {
		value.Billable = true
	}

	return value
}

// Above is the rate of a record that has none of its own.
func (b Book) Above(p Place, member string) Rate {
	if group := b.values[p.GroupKey][p.Group]; group.Rate > 0 {
		return Rate{group.Rate, FromGroup, true}
	}

	return Rate{b.terms[member].Rate, FromPerson, true}
}

// Of is what an hour of a person is worth in a place.
func (b Book) Of(p Place, member string) Rate {
	own := b.Own(p)
	found := b.Above(p, member)
	if own.Rate > 0 {
		found = Rate{own.Rate, FromRecord, true}
	}
	found.Billable = p.Charged && own.Billable

	return found
}

const columns = `e.id::text, e.membership_id::text, e.record_key, e.record_id::text, e.day::text, e.minutes, e.note, e.billable, `

func scan(row sdk.Scanner, e *Entry) error {
	return row.Scan(&e.ID, &e.Member, &e.Key, &e.Record, &e.Day, &e.Minutes, &e.Note, &e.Billable, &e.Rate, &e.From, &e.Timer)
}

// Find returns the entries that pass the conditions, the newest day first. Its first value is the tenant.
func Find(ctx context.Context, tx *sql.Tx, where *sdk.Where) ([]Entry, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT `+columns+rateOfEntry+`, e.rate_from, e.from_timer FROM core.time_entries e
		WHERE e.tenant_id = $1 AND e.deleted_at IS NULL`+where.String()+` ORDER BY e.day DESC, e.id DESC`, where.Args...)
	all, err := sdk.Collect(rows, err, scan)

	return all, wrap("read the entries", err)
}

// Lock returns one entry for a change, or sdk.ErrNotFound.
func Lock(ctx context.Context, tx *sql.Tx, tenant, id string) (e Entry, err error) {
	err = scan(tx.QueryRowContext(ctx, `
		SELECT `+columns+rateOfEntry+`, e.rate_from, e.from_timer FROM core.time_entries e
		WHERE e.tenant_id = $1 AND e.id = $2 AND e.deleted_at IS NULL FOR UPDATE`, tenant, id), &e)
	if errors.Is(err, sql.ErrNoRows) {
		return e, sdk.ErrNotFound
	}

	return e, wrap("lock an entry", err)
}

// FullDayError says that a day would have more than 24 hours.
type FullDayError struct{ Has int64 }

func (*FullDayError) Error() string { return "timesheet: the day has no room" }

// Others are the minutes that the person of an entry has on its day, without it.
func Others(ctx context.Context, tx *sql.Tx, tenant string, e Entry) (has int64, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(minutes), 0) FROM core.time_entries
		WHERE tenant_id = $1 AND membership_id = $2 AND day = $3 AND deleted_at IS NULL AND id::text <> $4`, tenant, e.Member, e.Day, e.ID).Scan(&has)

	return has, wrap("add up a day", err)
}

// Save writes an entry, a new one when it has no ID, and refuses a day that would pass 24 hours.
func Save(ctx context.Context, tx *sql.Tx, tenant, user string, e *Entry) error {
	if err := lock(ctx, tx, e.Member); err != nil {
		return err
	}
	has, err := Others(ctx, tx, tenant, *e)
	if err != nil {
		return err
	}
	if has+e.Minutes > DayMinutes {
		return &FullDayError{has}
	}
	if e.ID == "" {
		e.ID = sdk.NewID()
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.time_entries (id, tenant_id, membership_id, record_key, record_id, day, minutes, note, billable, rate, currency, rate_from,
				from_timer, created_by, updated_by)
			VALUES ($2, $1, $3, $4, $5, $6, $7, $8, $9, $10, `+currency+`, $11, $12, $13, $13)`,
			tenant, e.ID, e.Member, e.Key, e.Record, e.Day, e.Minutes, e.Note, e.Billable, e.Rate, e.From, e.Timer, user)

		return wrap("add an entry", err)
	}
	// On another record it has the value of that one, even when there is none.
	const keeps = `$9 = 0 AND e.record_key = $3 AND e.record_id = $4 AND `
	_, err = tx.ExecContext(ctx, `
		UPDATE core.time_entries e SET record_key = $3, record_id = $4, day = $5, minutes = $6, note = $7, billable = $8,
			rate = CASE WHEN `+keeps+hiddenEntry+` THEN e.rate ELSE $9 END, currency = CASE WHEN `+keeps+hiddenEntry+` THEN e.currency ELSE `+currency+` END,
			rate_from = $10, updated_at = NOW(), updated_by = $11
		WHERE tenant_id = $1 AND id = $2`, tenant, e.ID, e.Key, e.Record, e.Day, e.Minutes, e.Note, e.Billable, e.Rate, e.From, user)

	return wrap("change an entry", err)
}

// Drop hides an entry until [Tidy], and Restore brings back one that the same person has just deleted.
func Drop(ctx context.Context, tx *sql.Tx, tenant, user, id string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE core.time_entries SET deleted_at = NOW(), deleted_by = $3 WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL`, tenant, id, user)

	return wrap("delete an entry", err)
}

// Restore returns the entry as it was, or sdk.ErrNotFound.
func Restore(ctx context.Context, tx *sql.Tx, tenant, user, id string) (e Entry, err error) {
	err = scan(tx.QueryRowContext(ctx, `
		SELECT `+columns+rateOfEntry+`, e.rate_from, e.from_timer FROM core.time_entries e
		WHERE e.tenant_id = $1 AND e.id = $2 AND e.deleted_by = $3 AND e.deleted_at > NOW() - INTERVAL '1 hour' FOR UPDATE`, tenant, id, user), &e)
	if errors.Is(err, sql.ErrNoRows) {
		return e, sdk.ErrNotFound
	}
	if err != nil {
		return e, wrap("find a deleted entry", err)
	}
	if err := Save(ctx, tx, tenant, user, &e); err != nil { // Its day may be full by now.
		return e, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE core.time_entries SET deleted_at = NULL, deleted_by = NULL WHERE tenant_id = $1 AND id = $2`, tenant, id)

	return e, wrap("restore an entry", err)
}

// Tidy takes away what was deleted before a moment.
func Tidy(ctx context.Context, tx *sql.Tx, tenant string, before time.Time) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM core.time_entries WHERE tenant_id = $1 AND deleted_at < $2`, tenant, before)

	return wrap("tidy", err)
}

// Sums returns the minutes of anyone in each of these records, or in every one of the kind without ids.
func Sums(ctx context.Context, tx *sql.Tx, tenant, key string, ids ...string) (map[string]int64, error) {
	type row struct {
		id      string
		minutes int64
	}
	var some []string
	if ids != nil {
		some = known(ids)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT record_id::text, SUM(minutes) FROM core.time_entries
		WHERE tenant_id = $1 AND record_key = $2 AND ($3::uuid[] IS NULL OR record_id = ANY($3::uuid[])) AND deleted_at IS NULL GROUP BY record_id`, tenant, key, some)
	all, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error { return s.Scan(&r.id, &r.minutes) })
	found := map[string]int64{}
	for _, one := range all {
		found[one.id] = one.minutes
	}

	return found, wrap("add up", err)
}

// Reprice saves what these entries say of their value now.
func Reprice(ctx context.Context, tx *sql.Tx, tenant, user string, entries []Entry) error {
	ids, billable, rates, from := []string{}, []bool{}, []int64{}, []string{}
	for _, e := range entries {
		ids, billable, rates, from = append(ids, e.ID), append(billable, e.Billable), append(rates, e.Rate), append(from, e.From)
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE core.time_entries e SET billable = n.billable, updated_at = NOW(), updated_by = $2,
			rate = CASE WHEN n.rate = 0 AND `+hiddenEntry+` THEN e.rate ELSE n.rate END,
			currency = CASE WHEN n.rate = 0 AND `+hiddenEntry+` THEN e.currency ELSE `+currency+` END,
			rate_from = CASE WHEN n.rate = 0 AND `+hiddenEntry+` THEN e.rate_from ELSE n.rate_from END
		FROM UNNEST($3::uuid[], $4::boolean[], $5::bigint[], $6::text[]) n (id, billable, rate, rate_from)
		WHERE e.tenant_id = $1 AND e.id = n.id`, tenant, user, ids, billable, rates, from)

	return wrap("change the value of the entries", err)
}

// RepricePerson gives the hours that a person logged at their own rate the one that they have now.
func RepricePerson(ctx context.Context, tx *sql.Tx, tenant, user, member string, rate int64) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE core.time_entries e SET rate = $3, currency = `+currency+`, updated_at = NOW(), updated_by = $4
		WHERE tenant_id = $1 AND membership_id = $2 AND rate_from = 'person' AND NOT ($3 = 0 AND `+hiddenEntry+`)`, tenant, member, rate, user)

	return wrap("change the value of the hours of a person", err)
}

// Timer is what a person works on now.
type Timer struct {
	Key, Record string // Empty while the person has not said what it is about.
	Note        string // What they did, for the entry. The database does not keep it.
	// Since is an instant of RFC 3339, and Day its civil date in the agency. Minutes are the whole ones since
	// then.
	Since, Day string
	Minutes    int64
}

// TimerOf returns the timer of a person, or nil. The next change of it waits for this transaction.
func TimerOf(ctx context.Context, tx *sql.Tx, tenant, member string, change bool) (*Timer, error) {
	query := `
		SELECT COALESCE(c.record_key, ''), COALESCE(c.record_id::text, ''), to_char(c.started_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			(c.started_at AT TIME ZONE t.default_timezone)::date::text, FLOOR(EXTRACT(EPOCH FROM clock_timestamp() - c.started_at) / 60)::bigint
		FROM core.timers c JOIN core.tenants t ON t.id = c.tenant_id WHERE c.tenant_id = $1 AND c.membership_id = $2`
	if change {
		if err := lock(ctx, tx, member); err != nil {
			return nil, err
		}
	}
	var t Timer
	err := tx.QueryRowContext(ctx, query, tenant, member).Scan(&t.Key, &t.Record, &t.Since, &t.Day, &t.Minutes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	return &t, wrap("read the timer", err)
}

// Start starts the timer of a person who has none. Without a record, they say later what it is about.
func Start(ctx context.Context, tx *sql.Tx, tenant, member, key, record string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.timers (tenant_id, membership_id, record_key, record_id) VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, '')::uuid)`, tenant, member, key, record)

	return wrap("start the timer", err)
}

// Assign says what the timer of a person is about, when nobody said it before.
func Assign(ctx context.Context, tx *sql.Tx, tenant, member, key, record string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE core.timers SET record_key = $3, record_id = $4 WHERE tenant_id = $1 AND membership_id = $2 AND record_key IS NULL`, tenant, member, key, record)

	return wrap("say what the timer is about", err)
}

// Resume brings back the timer without a record that a person has just thrown away, unless another one runs.
func Resume(ctx context.Context, tx *sql.Tx, tenant, member string, since time.Time) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.timers (tenant_id, membership_id, started_at) VALUES ($1, $2, $3) ON CONFLICT (tenant_id, membership_id) DO NOTHING`, tenant, member, since)

	return wrap("resume the timer", err)
}

// Clear takes the timer of a person away without saving its time.
func Clear(ctx context.Context, tx *sql.Tx, tenant, member string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM core.timers WHERE tenant_id = $1 AND membership_id = $2`, tenant, member)

	return wrap("clear the timer", err)
}

// Finish saves the time of a timer and takes it away. Less than a minute leaves nothing, and a nil entry.
func Finish(ctx context.Context, tx *sql.Tx, tenant, user, member string, t *Timer, minutes int64, place Place) (*Entry, error) {
	if minutes < 1 {
		return nil, Clear(ctx, tx, tenant, member)
	}
	book, err := Open(ctx, tx, tenant, []Place{place}, member)
	if err != nil {
		return nil, err
	}
	rate := book.Of(place, member)
	e := &Entry{
		Member: member, Key: t.Key, Record: t.Record, Day: t.Day, Minutes: minutes, Note: t.Note, Billable: rate.Billable, Rate: rate.Minor, From: rate.From, Timer: true,
	}
	if err := Save(ctx, tx, tenant, user, e); err != nil {
		return nil, err
	}

	return e, Clear(ctx, tx, tenant, member)
}

// Empty returns who should have worked on a civil date and has no hours in it: active people of the team with a week
// of work, who were there on that day. Someone whose timer runs since then is not there.
func Empty(ctx context.Context, tx *sql.Tx, tenant, day string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT m.id::text FROM core.memberships m
		JOIN core.tenants t ON t.id = m.tenant_id
		LEFT JOIN core.work_terms w ON w.tenant_id = m.tenant_id AND w.membership_id = m.id
		WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL AND COALESCE(w.weekly_minutes, $3) > 0
		  AND (m.created_at AT TIME ZONE t.default_timezone)::date <= $2::date
		  AND NOT EXISTS (SELECT 1 FROM core.time_entries e
			WHERE e.tenant_id = m.tenant_id AND e.membership_id = m.id AND e.day = $2::date AND e.deleted_at IS NULL)
		  AND NOT EXISTS (SELECT 1 FROM core.timers r
			WHERE r.tenant_id = m.tenant_id AND r.membership_id = m.id AND (r.started_at AT TIME ZONE t.default_timezone)::date <= $2::date)
		ORDER BY m.id`, tenant, day, UsualWeek)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

	return found, wrap("find an empty day", err)
}

// Forgotten finds the timers of an agency that ran for so many minutes and whose person has not heard of it yet, and
// calls tell for each one in the transaction that also marks it. One without a record has no key.
func Forgotten(ctx context.Context, db *sql.DB, tenant string, minutes int, now time.Time, tell func(ctx context.Context, tx *sql.Tx, member, key, record string) error) error {
	for ctx.Err() == nil {
		if err := rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
			var member, key, record string
			if err := tx.QueryRowContext(ctx, `
				UPDATE core.timers SET told_at = $2 WHERE tenant_id = $1 AND membership_id = (
					SELECT membership_id FROM core.timers WHERE tenant_id = $1 AND told_at IS NULL AND started_at <= $2::timestamptz - $3 * INTERVAL '1 minute'
					ORDER BY started_at LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING membership_id::text, COALESCE(record_key, ''), COALESCE(record_id::text, '')`, tenant, now, minutes).Scan(&member, &key, &record); err != nil {
				return err
			}

			return tell(ctx, tx, member, key, record)
		}); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
	}

	return ctx.Err()
}

// lock makes the changes to the hours of one person wait for each other.
func lock(ctx context.Context, tx *sql.Tx, member string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(HASHTEXTEXTENDED('core.hours ' || $1, 0))`, member)

	return wrap("wait", err)
}

func known(ids []string) []string {
	return slices.DeleteFunc(append([]string{}, ids...), func(id string) bool { return id == "" })
}

func wrap(what string, err error) error {
	if err == nil {
		return nil
	}

	return fmt.Errorf("timesheet: %s: %w", what, err)
}
