package automations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// keptDays is how long the history lasts, and what someone heard about a record that no longer needs them.
	keptDays = 90
	// firstRetry is after how long a failure is tried again. Each time takes three times as long, up to lastRetry.
	firstRetry = 5 * time.Minute
	lastRetry  = time.Hour
)

// agency is one whose clock the worker looks at.
type agency struct {
	id, locale, today string
	hour              int
}

// selectAgencies receives the moment.
const selectAgencies = `
	SELECT t.id::text, t.default_locale, ($1::timestamptz AT TIME ZONE t.default_timezone)::date::text,
		EXTRACT(HOUR FROM $1::timestamptz AT TIME ZONE t.default_timezone)::int
	FROM core.tenants t`

func scanAgency(row sdk.Scanner, a *agency) error {
	return row.Scan(&a.id, &a.locale, &a.today, &a.hour)
}

func agencyOf(ctx context.Context, tx *sql.Tx, tenant string, now time.Time) (a agency, err error) {
	err = scanAgency(tx.QueryRowContext(ctx, selectAgencies+` WHERE t.id = $2`, now, tenant), &a)

	return a, err
}

// Run does what the clock asks for in every agency. More than one worker may do it at the same time.
func Run(ctx context.Context, db *sql.DB, reg *modules.Registry, now time.Time) error {
	var agencies []agency
	if err := rls.WithSchedulerTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, selectAgencies+` ORDER BY t.id`, now)
		agencies, err = sdk.Collect(rows, err, scanAgency)

		return err
	}); err != nil {
		return fmt.Errorf("automations: find the agencies: %w", err)
	}
	var failed error
	for _, a := range agencies {
		if ctx.Err() != nil {
			break
		}
		// What fails in one does not stop the others.
		failed = errors.Join(failed, byClock(ctx, db, reg, a, now), timers(ctx, db, reg, a, now))
	}

	return failed
}

// saved is a row of core.automations, with the failure of the day when there is one.
type saved struct {
	rule    string
	enabled bool
	raw     []byte
	done    string
	failed  bool
	next    sql.NullTime
}

const selectSaved = `
	SELECT a.rule, a.enabled, a.settings, COALESCE(a.done_on::text, ''), COALESCE(r.failed, false), r.next_at
	FROM core.automations a LEFT JOIN core.automation_runs r ON r.tenant_id = a.tenant_id AND r.rule = a.rule AND r.day = $2::date
	WHERE a.tenant_id = $1`

func scanSaved(row sdk.Scanner, s *saved) error {
	return row.Scan(&s.rule, &s.enabled, &s.raw, &s.done, &s.failed, &s.next)
}

// due reports whether the clock runs a rule now.
func (s saved) due(settings Settings, a agency, now time.Time) bool {
	return s.enabled && s.done != a.today && settings.Hour <= a.hour && (!s.next.Valid || !s.next.Time.After(now))
}

func byClock(ctx context.Context, db *sql.DB, reg *modules.Registry, a agency, now time.Time) error {
	waiting := []rule{}
	if err := rls.WithSystemTx(ctx, db, a.id, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, selectSaved+` ORDER BY a.rule`, a.id, a.today)
		all, err := sdk.Collect(rows, err, scanSaved)
		if err != nil {
			return err
		}
		rules, err := rulesOf(ctx, tx, reg, a.id)
		if err != nil {
			return err
		}
		had := all
		all = slices.DeleteFunc(slices.Clone(all), func(one saved) bool { return !one.enabled || one.done == a.today })
		for _, r := range rules { // One that starts on has no row until it runs for the first time.
			if r.startsOn() && r.kind != Timer && !slices.ContainsFunc(had, func(one saved) bool { return one.rule == r.id }) {
				all = append(all, saved{rule: r.id, enabled: true, raw: []byte(`{}`)})
			}
		}
		if len(all) == 0 {
			return nil
		}
		calendar, err := reg.Calendar(ctx, tx, a.id, "", a.today)
		if err != nil || !calendar.Works(a.today) {
			return err
		}
		for _, one := range all {
			// One of a module that the agency turned off waits for it to come back.
			r, ok := find(rules, one.rule)
			if !ok || r.kind == Timer {
				continue
			}
			settings, err := r.read(one.raw)
			if err != nil {
				return err
			}
			if one.due(settings, a, now) {
				waiting = append(waiting, r)
			}
		}

		return nil
	}); err != nil {
		return fmt.Errorf("automations: find what to run: %w", err)
	}
	var failed error
	for _, r := range waiting {
		_, err := run(ctx, db, reg, a, r, nil, now)
		if err != nil && ctx.Err() == nil {
			failed = errors.Join(failed, fmt.Errorf("automations: run %s: %w", r.id, err), fail(ctx, db, a, r, now, err))
		}
	}

	return failed
}

// Result is what a run did.
type Result struct {
	Told    int
	Already int
}

// run does a rule once: that of the day, or one that by asked for. Only one at a time gets past the lock of its
// row, and everything is in the same transaction.
func run(ctx context.Context, db *sql.DB, reg *modules.Registry, a agency, r rule, by *auth.Principal, now time.Time) (result Result, err error) {
	err = rls.WithSystemTx(ctx, db, a.id, nil, func(ctx context.Context, tx *sql.Tx) error {
		wait := ` FOR UPDATE OF a SKIP LOCKED`
		if by != nil {
			// It also waits for one that is running, or it would tell the same again.
			wait = ` FOR UPDATE OF a`
		}
		if by != nil || r.startsOn() {
			if err := keep(ctx, tx, a.id, r); err != nil {
				return err
			}
		}
		var one saved
		if err := scanSaved(tx.QueryRowContext(ctx, selectSaved+` AND a.rule = $3`+wait, a.id, a.today, r.id), &one); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		settings, err := r.read(one.raw)
		if err != nil {
			return err
		}
		if by == nil && !one.due(settings, a, now) { // Another worker was faster.
			return nil
		}
		calendar, err := reg.Calendar(ctx, tx, a.id, "", a.today)
		if err != nil {
			return err
		}
		found, err := look(ctx, tx, reg, a, r, settings, calendar)
		if err != nil {
			return err
		}
		if err := found.tell(ctx, tx, a, r, settings, now); err != nil {
			return err
		}
		result = Result{len(found.tells), found.already}
		// Asking for it after a failure is the run of the day, and not another one.
		if by == nil || one.enabled && one.failed && one.done != a.today {
			if _, err := tx.ExecContext(ctx, `UPDATE core.automations SET done_on = $3 WHERE tenant_id = $1 AND rule = $2`, a.id, r.id, a.today); err != nil {
				return err
			}

			return keepRun(ctx, tx, a, r, a.today, by, found, now)
		}

		return keepRun(ctx, tx, a, r, "", by, found, now)
	})

	return result, err
}

// keep gives a rule its row, which the lock needs.
func keep(ctx context.Context, tx *sql.Tx, tenant string, r rule) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.automations (tenant_id, rule, enabled) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, tenant, r.id, r.startsOn())

	return err
}

// Heard is someone in the history, with how many records the notice had.
type Heard struct {
	Member string `json:"member"`
	Count  int    `json:"count"`
}

func keepRun(ctx context.Context, tx *sql.Tx, a agency, r rule, day string, by *auth.Principal, found findings, now time.Time) error {
	heard := []Heard{}
	for _, one := range found.tells {
		heard = append(heard, Heard{one.to.MembershipID, len(one.matches)})
	}
	told, err := json.Marshal(heard)
	if err != nil {
		return err
	}
	var member any
	if by != nil {
		member = by.MembershipID
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.automation_runs AS r (id, tenant_id, rule, day, membership_id, ran_at, told, already) VALUES ($1, $2, $3, NULLIF($4, '')::date, $5, $6, $7, $8)
		ON CONFLICT (tenant_id, rule, day) WHERE day IS NOT NULL DO UPDATE
		SET membership_id = EXCLUDED.membership_id, ran_at = EXCLUDED.ran_at, failed = false, attempts = r.attempts + 1, next_at = NULL, error = NULL,
			told = EXCLUDED.told, already = EXCLUDED.already`,
		sdk.NewID(), a.id, r.id, day, member, now, string(told), found.already); err != nil {
		return err
	}
	old := now.AddDate(0, 0, -keptDays)
	if _, err := tx.ExecContext(ctx, `DELETE FROM core.automation_runs WHERE tenant_id = $1 AND rule = $2 AND ran_at < $3`, a.id, r.id, old); err != nil || r.kind == Timer {
		return err
	}
	// What someone heard stays for as long as the record is still in the rule, or it would be news again.
	_, err = tx.ExecContext(ctx, `
		DELETE FROM core.automation_marks WHERE tenant_id = $1 AND rule = $2 AND told_on < $3::date AND (record_id IS NULL OR NOT record_id = ANY($4::uuid[]))`,
		a.id, r.id, old.Format(time.DateOnly), found.records)

	return err
}

// fail says in the history that the run of the day did not work, and when the next try is. Nothing of the run
// exists, because its transaction did not end.
func fail(ctx context.Context, db *sql.DB, a agency, r rule, now time.Time, why error) error {
	return rls.WithSystemTx(ctx, db, a.id, nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.automation_runs AS r (id, tenant_id, rule, day, ran_at, failed, next_at, error)
			VALUES ($1, $2, $3, $4, $5::timestamptz, true, $5::timestamptz + $6 * INTERVAL '1 second', LEFT($8, 500))
			ON CONFLICT (tenant_id, rule, day) WHERE day IS NOT NULL DO UPDATE
			SET ran_at = EXCLUDED.ran_at, attempts = r.attempts + 1, error = EXCLUDED.error,
				next_at = $5::timestamptz + LEAST($7, $6 * POWER(3, LEAST(r.attempts, 9))) * INTERVAL '1 second'
			WHERE r.failed`,
			sdk.NewID(), a.id, r.id, a.today, now, firstRetry.Seconds(), lastRetry.Seconds(), why.Error())

		return err
	})
}

// findings are what a rule has to tell now.
type findings struct {
	// tells go in the order of the memberships, so that two runs never wait for each other.
	tells []telling
	// already counts what somebody would hear for the second time.
	already int
	// records are all that the rule finds, also what nobody has to hear of.
	records []string
	// day is the one without hours.
	day string
}

type telling struct {
	to      *auth.Principal
	matches []sdk.RuleMatch
}

// look finds what a rule has to tell, and changes nothing. tx is of the system.
func look(ctx context.Context, tx *sql.Tx, reg *modules.Registry, a agency, r rule, s Settings, calendar sdk.WorkCalendar) (f findings, err error) {
	people, err := auth.Members(ctx, tx, a.id)
	if err != nil {
		return f, err
	}
	f.records = []string{}
	mine := map[string][]sdk.RuleMatch{}
	if r.of == nil {
		yesterday, err := time.Parse(time.DateOnly, a.today)
		if err != nil {
			return f, err
		}
		f.day = calendar.Earlier(yesterday.AddDate(0, 0, -1).Format(time.DateOnly), 0)
		empty, err := timesheet.Empty(ctx, tx, a.id, f.day)
		if err != nil {
			return f, err
		}
		for _, member := range empty {
			// Whoever has nowhere to put the hours does not hear of them.
			if p := people[member]; p != nil && len(reg.Timed(p)) > 0 {
				mine[member] = []sdk.RuleMatch{{Mark: f.day}}
			}
		}
	} else {
		q := sdk.RuleQuery{Today: a.today, Day: a.today, Checks: s.Checks}
		switch days := r.of.Rule.Days; {
		case days == nil:
		case days.Calendar && days.Back:
			q.Day = sdk.AddDays(a.today, -s.Days)
		case days.Calendar:
			q.Day = sdk.AddDays(a.today, s.Days)
		case days.Back:
			q.Day = calendar.Earlier(a.today, s.Days)
		default:
			q.Day = calendar.Later(a.today, s.Days)
		}
		owners := []string{}
		for id, p := range people {
			if p.IsOwner() {
				owners = append(owners, id)
			}
		}
		matches, err := reg.FindMatches(ctx, tx, modules.Who{Principal: &auth.Principal{TenantID: a.id}, Locale: a.locale}, *r.of, q)
		if err != nil {
			return f, err
		}
		for _, match := range matches {
			f.records = append(f.records, match.ID)
			to := slices.Clone(s.People)
			for _, role := range s.To {
				if role == sdk.RuleOwners {
					to = append(to, owners...)
				}
				to = append(to, match.To[role]...)
			}
			for _, member := range unique(to) {
				if people[member] != nil {
					mine[member] = append(mine[member], match)
				}
			}
		}
	}
	heard, err := marksOf(ctx, tx, a.id, r.id)
	if err != nil {
		return f, err
	}
	for _, member := range slices.Sorted(maps.Keys(mine)) {
		matches := mine[member]
		if r.of != nil {
			ids := make([]string, len(matches))
			for i, match := range matches {
				ids[i] = match.ID
			}
			reached, err := notices.Reached(ctx, tx, reg, people[member], r.key, ids)
			if err != nil {
				return f, err
			}
			matches = slices.DeleteFunc(matches, func(match sdk.RuleMatch) bool { return !reached[match.ID] })
		}
		fresh := []sdk.RuleMatch{}
		for _, match := range matches {
			if on, ok := heard[mark{member, match.ID, match.Mark}]; ok && !again(s.Repeat, on, a.today) {
				f.already++
			} else {
				fresh = append(fresh, match)
			}
		}
		if len(fresh) > 0 {
			f.tells = append(f.tells, telling{people[member], fresh})
		}
	}

	return f, nil
}

// again reports whether someone who heard of a record on a date hears of it today.
func again(repeat, on, today string) bool {
	switch repeat {
	case Daily:
		return on < today
	case Weekly:
		day, err := time.Parse(time.DateOnly, on)

		return err == nil && day.AddDate(0, 0, 7).Format(time.DateOnly) <= today
	}

	return false
}

type mark struct{ member, record, mark string }

func marksOf(ctx context.Context, tx *sql.Tx, tenant, rule string) (map[mark]string, error) {
	type row struct {
		mark
		on string
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT membership_id::text, COALESCE(record_id::text, ''), mark, told_on::text FROM core.automation_marks WHERE tenant_id = $1 AND rule = $2`, tenant, rule)
	all, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error { return s.Scan(&r.member, &r.record, &r.mark.mark, &r.on) })
	found := map[mark]string{}
	for _, one := range all {
		found[one.mark] = one.on
	}

	return found, err
}

// tell writes the notices, one for each person, and marks what they heard.
func (f findings) tell(ctx context.Context, tx *sql.Tx, a agency, r rule, s Settings, now time.Time) error {
	for _, one := range f.tells {
		note, on := notices.RuleNote{Key: r.key, Name: r.name, Days: s.Days, Count: len(one.matches)}, a.today
		ids, marks := []string{}, []string{}
		for _, match := range one.matches {
			if match.ID != "" {
				note.Items = append(note.Items, notices.RuleItem{ID: match.ID, Due: match.Due, Checks: match.Checks})
			}
			ids, marks = append(ids, match.ID), append(marks, match.Mark)
		}
		if f.day != "" {
			on = f.day
		}
		if err := notices.TellRule(ctx, tx, one.to, note, on, s.Repeat == Daily, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.automation_marks (tenant_id, rule, membership_id, record_key, record_id, mark, told_on)
			SELECT $1, $2, $3, CASE WHEN m.id <> '' THEN $4 END, NULLIF(m.id, '')::uuid, m.mark, $5
			FROM (SELECT DISTINCT * FROM UNNEST($6::text[], $7::text[]) u (id, mark)) m
			ON CONFLICT (tenant_id, rule, membership_id, record_id, mark) DO UPDATE SET told_on = EXCLUDED.told_on`,
			a.id, r.id, one.to.MembershipID, r.key, a.today, ids, marks); err != nil {
			return err
		}
	}

	return nil
}

// timers tells whoever has a timer that runs for too long. It is a rule without an hour: each notice is a run.
func timers(ctx context.Context, db *sql.DB, reg *modules.Registry, a agency, now time.Time) error {
	r := rule{id: notices.HoursKey + "." + Timer, kind: Timer, key: notices.HoursKey, name: Timer}
	on, settings := r.startsOn(), r.start()
	if err := rls.WithSystemTx(ctx, db, a.id, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		var one saved
		if err := scanSaved(tx.QueryRowContext(ctx, selectSaved+` AND a.rule = $3`, a.id, a.today, r.id), &one); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		var err error
		on = one.enabled
		settings, err = r.read(one.raw)

		return err
	}); err != nil {
		return fmt.Errorf("automations: read the rule of the timers: %w", err)
	}
	if !on {
		return nil
	}
	if err := timesheet.Forgotten(ctx, db, a.id, settings.Hours*60, now, func(ctx context.Context, tx *sql.Tx, member, key, record string) error {
		people, err := auth.Members(ctx, tx, a.id, member)
		if err != nil || people[member] == nil {
			return err
		}
		if err := notices.TellTimer(ctx, tx, people[member], key, record, settings.Hours, now); err != nil {
			return err
		}

		return keepRun(ctx, tx, a, r, "", nil, findings{tells: []telling{{people[member], []sdk.RuleMatch{{}}}}}, now)
	}); err != nil {
		return fmt.Errorf("automations: find the forgotten timers: %w", err)
	}

	return nil
}

// nextDay is the civil date of the next run by the clock.
func (s saved) nextDay(a agency, calendar sdk.WorkCalendar) string {
	if s.done != a.today && calendar.Works(a.today) {
		return a.today
	}
	tomorrow, _ := time.Parse(time.DateOnly, a.today) // PostgreSQL wrote it.

	return calendar.Workday(tomorrow.AddDate(0, 0, 1).Format(time.DateOnly))
}
