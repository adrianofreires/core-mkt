package automations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/workdays"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Store is what the screens of the settings ask for. The caller checks CanManageAgency.
type Store struct {
	db  *sql.DB
	reg *modules.Registry
}

// NewStore returns a store that logs in as erp_app.
func NewStore(db *sql.DB, reg *modules.Registry) *Store { return &Store{db, reg} }

// Automation is a rule as the screen shows it.
type Automation struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Texts is the start of the keys of its texts, such as projects.task.rule_due, and Roots of those of its roles,
	// such as projects.task.rule_to_.
	Texts string `json:"texts"`
	Roots string `json:"roots"`
	// Group is the key of the title above it, and Count that of how many records there are, or empty.
	Group string `json:"group"`
	Count string `json:"count"`

	Enabled  bool     `json:"enabled"`
	Settings Settings `json:"settings"`
	Days     []int    `json:"days"`
	Repeats  bool     `json:"repeats"`
	Checks   []string `json:"checks"`
	Roles    []Role   `json:"roles"`
	// Others are the names of Settings.People.
	Others []string `json:"others"`

	Last *Past `json:"last"`
	Next *Next `json:"next"`
}

// Role is a [sdk.RuleRole].
type Role struct {
	Name    string `json:"name"`
	Hint    string `json:"hint"`
	Morning bool   `json:"morning"`
}

// Next is when the clock runs a rule again.
type Next struct {
	Day  string `json:"day"`
	Hour int    `json:"hour"`
	// Retry is the moment of the next try after a failure, or empty.
	Retry string `json:"retry"`
}

// Past is a run of the history.
type Past struct {
	ID      string   `json:"id"`
	At      string   `json:"at"`
	By      string   `json:"by"`
	Failed  bool     `json:"failed"`
	Told    []Person `json:"told"`
	Already int      `json:"already"`
}

// Person is someone who heard of so many records, or who hears of them now.
type Person struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Choice is someone of the team.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

func (s *Store) asMember(ctx context.Context, p *auth.Principal, readOnly bool, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, &sql.TxOptions{ReadOnly: readOnly}, fn)
}

// List returns every rule of the agency.
func (s *Store) List(ctx context.Context, p *auth.Principal, now time.Time) (all []Automation, err error) {
	err = s.asMember(ctx, p, true, func(ctx context.Context, tx *sql.Tx) error {
		all, err = s.list(ctx, tx, p, now)

		return err
	})

	return all, err
}

func (s *Store) list(ctx context.Context, tx *sql.Tx, p *auth.Principal, now time.Time) ([]Automation, error) {
	rules, err := rulesOf(ctx, tx, s.reg, p.TenantID)
	if err != nil {
		return nil, err
	}
	a, err := agencyOf(ctx, tx, p.TenantID, now)
	if err != nil {
		return nil, err
	}
	calendar, err := workdays.Of(ctx, tx, p.TenantID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, selectSaved, p.TenantID, a.today)
	stored, err := sdk.Collect(rows, err, scanSaved)
	if err != nil {
		return nil, err
	}
	last, err := history(ctx, tx, p.TenantID, now, `
		SELECT DISTINCT ON (rule) `+runColumns+` FROM core.automation_runs WHERE tenant_id = $1 AND ran_at > $2 ORDER BY rule, ran_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	team, err := teamOf(ctx, tx, p.TenantID)
	if err != nil {
		return nil, err
	}
	all := []Automation{}
	for _, r := range rules {
		one := saved{rule: r.id, enabled: r.startsOn(), raw: []byte(`{}`)}
		if at := slices.IndexFunc(stored, func(s saved) bool { return s.rule == r.id }); at >= 0 {
			one = stored[at]
		}
		settings, err := r.read(one.raw)
		if err != nil {
			return nil, err
		}
		// Whoever left hears of nothing, so they are not there either.
		settings.People = slices.DeleteFunc(settings.People, func(id string) bool { return team[id] == nil })
		shown := Automation{
			ID: r.id, Kind: r.kind, Texts: r.key + ".rule_" + r.name, Roots: r.key + ".rule_to_", Group: r.key + ".title", Count: r.key + ".count",
			Enabled: one.enabled, Settings: settings, Days: []int{}, Checks: []string{}, Roles: []Role{}, Others: []string{},
		}
		for _, id := range settings.People {
			shown.Others = append(shown.Others, team[id].FullName)
		}
		slices.Sort(shown.Others)
		if r.of == nil {
			shown.Group, shown.Count = "core.automations.hours", ""
		} else {
			of := r.of.Rule
			shown.Repeats, shown.Checks = of.Repeats, append(shown.Checks, of.Checks...)
			if of.Days != nil {
				shown.Days = of.Days.Choices
			}
			for _, role := range of.Roles {
				shown.Roles = append(shown.Roles, Role{role.Name, role.Hint, role.Morning})
			}
		}
		if runs := last[r.id]; len(runs) > 0 {
			shown.Last = &runs[0]
		}
		if one.enabled && r.kind != Timer {
			shown.Next = &Next{Day: one.nextDay(a, calendar), Hour: settings.Hour}
			if one.failed && one.done != a.today && one.next.Valid {
				shown.Next.Retry = one.next.Time.UTC().Format(time.RFC3339)
			}
		}
		all = append(all, shown)
	}

	return all, nil
}

const runColumns = `id::text, rule, COALESCE(membership_id::text, ''), ran_at, failed, told, already`

// history reads runs and names their people. The query receives the agency and from when.
func history(ctx context.Context, tx *sql.Tx, tenant string, now time.Time, query string, args ...any) (map[string][]Past, error) {
	type row struct {
		Past
		rule, by string
		heard    []Heard
	}
	rows, err := tx.QueryContext(ctx, query, append([]any{tenant, now.AddDate(0, 0, -keptDays)}, args...)...)
	all, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error {
		var at time.Time
		var raw []byte
		if err := s.Scan(&r.ID, &r.rule, &r.by, &at, &r.Failed, &raw, &r.Already); err != nil {
			return err
		}
		r.At = at.UTC().Format(time.RFC3339)

		return json.Unmarshal(raw, &r.heard)
	})
	if err != nil {
		return nil, fmt.Errorf("automations: read the history: %w", err)
	}
	ids := []string{}
	for _, one := range all {
		ids = append(ids, one.by)
		for _, heard := range one.heard {
			ids = append(ids, heard.Member)
		}
	}
	names, err := notices.NamesOf(ctx, tx, tenant, ids)
	if err != nil {
		return nil, err
	}
	found := map[string][]Past{}
	for _, one := range all {
		one.By, one.Told = names[one.by], []Person{}
		for _, heard := range one.heard {
			one.Told = append(one.Told, Person{names[heard.Member], heard.Count})
		}
		byName(one.Told)
		found[one.rule] = append(found[one.rule], one.Past)
	}

	return found, nil
}

func byName(people []Person) {
	slices.SortFunc(people, func(a, b Person) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
}

// Page is what the page of a rule has.
type Page struct {
	Automation Automation `json:"automation"`
	Runs       []Past     `json:"runs"`
	More       bool       `json:"more"`
	Team       []Choice   `json:"team"`
}

// Show returns the page of a rule with its latest runs, or [sdk.ErrNotFound].
func (s *Store) Show(ctx context.Context, p *auth.Principal, id string, runs int, now time.Time) (page Page, err error) {
	page.Runs, page.Team = []Past{}, []Choice{}
	err = s.asMember(ctx, p, true, func(ctx context.Context, tx *sql.Tx) error {
		all, err := s.list(ctx, tx, p, now)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(all, func(one Automation) bool { return one.ID == id })
		if at < 0 {
			return sdk.ErrNotFound
		}
		page.Automation = all[at]
		found, err := history(ctx, tx, p.TenantID, now, `
			SELECT `+runColumns+` FROM core.automation_runs WHERE tenant_id = $1 AND ran_at > $2 AND rule = $3 ORDER BY ran_at DESC, id DESC LIMIT $4`, id, runs+1)
		if err != nil {
			return err
		}
		page.Runs = append(page.Runs, found[id]...)
		if len(page.Runs) > runs {
			page.Runs, page.More = page.Runs[:runs], true
		}
		if page.Automation.Kind != Records {
			return nil
		}
		team, err := teamOf(ctx, tx, p.TenantID)
		for member, person := range team {
			page.Team = append(page.Team, Choice{member, person.FullName})
		}
		slices.SortFunc(page.Team, func(a, b Choice) int {
			return strings.Compare(strings.ToLower(a.Label)+a.Value, strings.ToLower(b.Label)+b.Value)
		})

		return err
	})

	return page, err
}

func teamOf(ctx context.Context, tx *sql.Tx, tenant string) (team map[string]*auth.Principal, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		team, err = auth.Members(ctx, tx, tenant)

		return err
	})

	return team, err
}

// change locks the settings of the agency and the row of a rule, and saves what fn decides.
func (s *Store) change(ctx context.Context, p *auth.Principal, id, ip string, now time.Time,
	fn func(ctx context.Context, tx *sql.Tx, r rule, one *saved, a agency) (action string, details map[string]any, err error)) error {
	return s.asMember(ctx, p, false, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}
		rules, err := rulesOf(ctx, tx, s.reg, p.TenantID)
		if err != nil {
			return err
		}
		r, ok := find(rules, id)
		if !ok {
			return sdk.ErrNotFound
		}
		a, err := agencyOf(ctx, tx, p.TenantID, now)
		if err != nil {
			return err
		}
		if err := keep(ctx, tx, p.TenantID, r); err != nil {
			return err
		}
		var one saved
		if err := scanSaved(tx.QueryRowContext(ctx, selectSaved+` AND a.rule = $3 FOR UPDATE OF a`, p.TenantID, a.today, id), &one); err != nil {
			return err
		}
		action, details, err := fn(ctx, tx, r, &one, a)
		if err != nil || action == "" {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.automations SET enabled = $3, settings = $4, done_on = NULLIF($5, '')::date, updated_at = NOW(), updated_by = $6 WHERE tenant_id = $1 AND rule = $2`,
			p.TenantID, id, one.enabled, string(one.raw), one.done, p.UserID); err != nil {
			return fmt.Errorf("automations: save %s: %w", id, err)
		}
		details["rule"] = id

		return auth.AuditChange(ctx, tx, p, action, "automation", p.TenantID, ip, details)
	})
}

// Turn turns a rule on or off. One that is turned on after its hour starts on the next day with work.
func (s *Store) Turn(ctx context.Context, p *auth.Principal, id string, on bool, ip string, now time.Time) error {
	return s.change(ctx, p, id, ip, now, func(_ context.Context, _ *sql.Tx, r rule, one *saved, a agency) (string, map[string]any, error) {
		settings, err := r.read(one.raw)
		if err != nil || one.enabled == on {
			return "", nil, err
		}
		one.enabled = on
		if !on {
			return "core.automations.turned_off", map[string]any{}, nil
		}
		if r.kind != Timer && settings.Hour <= a.hour {
			one.done = a.today
		}

		return "core.automations.turned_on", map[string]any{}, nil
	})
}

// Save changes the settings of a rule.
func (s *Store) Save(ctx context.Context, p *auth.Principal, id string, settings Settings, ip string, now time.Time) error {
	return s.change(ctx, p, id, ip, now, func(ctx context.Context, tx *sql.Tx, r rule, one *saved, a agency) (string, map[string]any, error) {
		before, err := r.read(one.raw)
		if err != nil {
			return "", nil, err
		}
		after, err := r.check(settings)
		if err != nil {
			return "", nil, err
		}
		team, err := teamOf(ctx, tx, p.TenantID)
		if err != nil {
			return "", nil, err
		}
		if slices.ContainsFunc(after.People, func(id string) bool { return team[id] == nil }) {
			return "", nil, &sdk.FieldError{Field: "people", Key: "core.automations.person_gone"}
		}
		from, err := json.Marshal(before)
		if err != nil {
			return "", nil, err
		}
		if one.raw, err = json.Marshal(after); err != nil || string(from) == string(one.raw) {
			return "", nil, err
		}
		// An hour that has passed today is for the next day.
		if after.Hour != before.Hour && after.Hour <= a.hour {
			one.done = a.today
		}

		return "core.automations.changed", map[string]any{"settings": auth.Change{From: before, To: after}}, nil
	})
}

// Preview returns who would hear of something if the rule ran now, with the settings that it has.
type Preview struct {
	People  []Person `json:"people"`
	Already int      `json:"already"`
}

// Look says what Execute would do.
func (s *Store) Look(ctx context.Context, p *auth.Principal, id string, now time.Time) (preview Preview, err error) {
	preview.People = []Person{}
	r, a, err := s.runnable(ctx, p, id, now)
	if err != nil {
		return preview, err
	}
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		one := saved{raw: []byte(`{}`)}
		if err := scanSaved(tx.QueryRowContext(ctx, selectSaved+` AND a.rule = $3`, a.id, a.today, id), &one); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		settings, err := r.read(one.raw)
		if err != nil {
			return err
		}
		calendar, err := workdays.Of(ctx, tx, a.id)
		if err != nil {
			return err
		}
		found, err := look(ctx, tx, s.reg, a, r, settings, calendar)
		for _, one := range found.tells {
			preview.People = append(preview.People, Person{one.to.FullName, len(one.matches)})
		}
		byName(preview.People)
		preview.Already = found.already

		return err
	})

	return preview, err
}

// Execute runs a rule now, also one that is off, which stays off.
func (s *Store) Execute(ctx context.Context, p *auth.Principal, id, ip string, now time.Time) (result Result, err error) {
	r, a, err := s.runnable(ctx, p, id, now)
	if err != nil {
		return result, err
	}
	if result, err = run(ctx, s.db, s.reg, a, r, p, now); err != nil {
		return result, fmt.Errorf("automations: run %s now: %w", id, err)
	}

	return result, s.asMember(ctx, p, false, func(ctx context.Context, tx *sql.Tx) error {
		return auth.AuditChange(ctx, tx, p, "core.automations.executed", "automation", p.TenantID, ip, map[string]any{"rule": id, "told": result.Told})
	})
}

// runnable finds a rule that somebody may run. The one of the timers has nothing to run: it is always looking.
func (s *Store) runnable(ctx context.Context, p *auth.Principal, id string, now time.Time) (r rule, a agency, err error) {
	err = s.asMember(ctx, p, true, func(ctx context.Context, tx *sql.Tx) error {
		rules, err := rulesOf(ctx, tx, s.reg, p.TenantID)
		if err != nil {
			return err
		}
		var ok bool
		if r, ok = find(rules, id); !ok || r.kind == Timer {
			return sdk.ErrNotFound
		}
		a, err = agencyOf(ctx, tx, p.TenantID, now)

		return err
	})

	return r, a, err
}
