// Package automations runs the rules that come ready with the Core and with the modules (EM-78). The agency
// chooses which ones are on, when they run, and who hears of what they find. A run is one transaction, with its
// notices, with what each person has now heard of, and with its line in the history: a server that stops in the
// middle leaves nothing behind, and the next one does all of it, once.
package automations

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The kinds of rule that the screen knows.
const (
	// Records is a rule of a module.
	Records = "records"
	// EmptyDay and Timer are the rules of the Core about hours, only for the person themself.
	EmptyDay = notices.EmptyDay
	Timer    = notices.Forgotten
)

// How often a rule tells again about the same record.
const (
	Once   = "once"
	Weekly = "week"
	Daily  = "day"
)

var repeats = []string{Once, Weekly, Daily}

const (
	firstHour = 7
	lastHour  = 18
	startHour = 9
	// maxPeople is how many people a rule takes besides those of the record.
	maxPeople = 50
)

// TimerHours are those that a timer may run before its person hears of it.
var TimerHours = []int{2, 4, 6, 8, 10, 12}

const startTimerHours = 8

// rule is one of the Core or of a module.
type rule struct {
	id, kind, key, name string
	// of is nil for those of the Core.
	of *modules.Rule
}

// Settings are what the agency chose for a rule. What the rule does not have is empty.
type Settings struct {
	Hour   int      `json:"hour"`
	Days   int      `json:"days"`
	Repeat string   `json:"repeat"`
	Checks []string `json:"checks"`
	To     []string `json:"to"`     // Roles.
	People []string `json:"people"` // Memberships.
	// Hours is for how long a timer runs before its person hears of it.
	Hours int `json:"hours"`
}

func rulesOf(ctx context.Context, tx *sql.Tx, reg *modules.Registry, tenant string) ([]rule, error) {
	found, err := reg.Rules(ctx, tx, tenant)
	if err != nil {
		return nil, fmt.Errorf("automations: find the rules: %w", err)
	}
	rules := []rule{}
	for _, one := range found {
		rules = append(rules, rule{one.Key(), Records, one.ListKey(), one.Rule.Name, &one})
	}
	for _, name := range []string{EmptyDay, Timer} {
		rules = append(rules, rule{notices.HoursKey + "." + name, name, notices.HoursKey, name, nil})
	}

	return rules, nil
}

func find(rules []rule, id string) (rule, bool) {
	at := slices.IndexFunc(rules, func(r rule) bool { return r.id == id })
	if at < 0 {
		return rule{}, false
	}

	return rules[at], true
}

// startsOn is true for the timer, because everyone already heard of a forgotten one before it was a rule, and for what a module
// says that nobody should miss.
func (r rule) startsOn() bool { return r.kind == Timer || r.of != nil && r.of.Rule.On }

// start returns the settings of a rule that nobody has touched.
func (r rule) start() Settings {
	s := Settings{Hour: startHour, Checks: []string{}, To: []string{}, People: []string{}}
	if r.kind == Timer {
		return Settings{Hours: startTimerHours, Checks: s.Checks, To: s.To, People: s.People}
	}
	if r.of == nil {
		return s
	}
	of := r.of.Rule
	if of.Days != nil {
		s.Days = of.Days.Start
	}
	if of.Repeats {
		s.Repeat = Weekly
	}
	if of.Once {
		s.Repeat = Once
	}
	s.Checks = append(s.Checks, of.Checks...)
	for _, role := range of.Roles {
		if role.Start {
			s.To = append(s.To, role.Name)
		}
	}

	return s
}

// read returns what the agency saved. A value that the rule does not take any more, after an update of the module,
// becomes the one that it starts with.
func (r rule) read(raw []byte) (Settings, error) {
	s, start := r.start(), r.start()
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, fmt.Errorf("automations: read the settings of %s: %w", r.id, err)
	}
	if r.kind == Timer {
		if !slices.Contains(TimerHours, s.Hours) {
			s.Hours = start.Hours
		}

		return Settings{Hours: s.Hours, Checks: start.Checks, To: start.To, People: start.People}, nil
	}
	if s.Hour < firstHour || s.Hour > lastHour {
		s.Hour = start.Hour
	}
	s.Hours = 0
	if r.of == nil {
		return Settings{Hour: s.Hour, Checks: start.Checks, To: start.To, People: start.People}, nil
	}
	of := r.of.Rule
	if of.Days == nil || !slices.Contains(of.Days.Choices, s.Days) {
		s.Days = start.Days
	}
	if !of.Repeats || !slices.Contains(repeats, s.Repeat) {
		s.Repeat = start.Repeat
	}
	s.Checks = only(of.Checks, s.Checks)
	if len(s.Checks) == 0 {
		s.Checks = start.Checks
	}
	s.To = only(roles(of), s.To)
	s.People = unique(s.People)

	return s, nil
}

// check refuses what the screen never sends, and what would tell nobody.
func (r rule) check(s Settings) (Settings, error) {
	refuse := func(field, key string) (Settings, error) { return s, &sdk.FieldError{Field: field, Key: key} }
	raw, err := json.Marshal(s)
	if err != nil {
		return s, err
	}
	known, err := r.read(raw)
	if err != nil {
		return s, err
	}
	if r.of == nil {
		if r.kind == Timer && known.Hours != s.Hours || r.kind == EmptyDay && known.Hour != s.Hour {
			return refuse("form", "core.automations.invalid")
		}

		return known, nil
	}
	of := r.of.Rule
	switch {
	case known.Hour != s.Hour, of.Days != nil && known.Days != s.Days, of.Repeats && known.Repeat != s.Repeat, len(known.To) != len(unique(s.To)), len(known.People) > maxPeople:
		return refuse("form", "core.automations.invalid")
	case len(of.Checks) > 0 && len(only(of.Checks, s.Checks)) == 0:
		return refuse("checks", "core.automations.nothing")
	case len(known.To)+len(known.People) == 0:
		return refuse("to", "core.automations.nobody")
	}

	return known, nil
}

func roles(of sdk.Rule) (names []string) {
	for _, role := range of.Roles {
		names = append(names, role.Name)
	}

	return names
}

// only returns those of all that are chosen, in the order of the rule.
func only(all, chosen []string) []string {
	found := []string{}
	for _, one := range all {
		if slices.Contains(chosen, one) {
			found = append(found, one)
		}
	}

	return found
}

func unique(ids []string) []string {
	return append([]string{}, slices.Compact(slices.Sorted(slices.Values(ids)))...)
}
