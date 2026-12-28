package sdk

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
)

func TestTheDatesOfARepetition(t *testing.T) {
	raw, err := os.ReadFile("../web/ui-kit/testdata/repeat.json") // The browser reads it too.
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Why  string     `json:"why"`
		Base string     `json:"base"`
		Rule RepeatRule `json:"rule"`
		Next []string   `json:"next"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		got := c.Rule.Next(c.Base, max(1, len(c.Next)))
		if c.Rule.End != "never" {
			got = c.Rule.Next(c.Base, 10)
		}
		for i := range got {
			got[i] = c.Rule.Settle(got[i], WorkCalendar{})
		}
		if !slices.Equal(got, c.Next) {
			t.Errorf("%s: got %q, want %q", c.Why, got, c.Next)
		}

		// One at a time, as the server goes, gives the same dates.
		base, rule, next := c.Base, c.Rule, []string{}
		for range c.Next {
			dates := rule.Next(base, 1)
			if len(dates) == 0 {
				break
			}
			base, rule, next = dates[0], rule.After(), append(next, rule.Settle(dates[0], WorkCalendar{}))
		}
		if !slices.Equal(next, c.Next) {
			t.Errorf("%s, one at a time: got %q, want %q", c.Why, next, c.Next)
		}
	}
}

func TestParseRepeat(t *testing.T) {
	good := RepeatRule{Every: 1, Unit: RepeatMonth, By: "date", Day: 31, End: "never", When: "calendar", Weekend: "keep"}
	parse := func(change func(*RepeatRule), base string) (RepeatRule, error) {
		rule := good
		change(&rule)
		raw, err := json.Marshal(rule)
		if err != nil {
			t.Fatal(err)
		}

		return ParseRepeat(string(raw), base)
	}
	for base, day := range map[string]int{"2030-02-28": 31, "2030-01-31": 31, "2030-01-30": 30, "2030-02-27": 27} {
		if got, err := parse(func(*RepeatRule) {}, base); err != nil || got.Day != day {
			t.Errorf("from %s: got the day %d and %v, want %d", base, got.Day, err, day)
		}
	}
	for why, change := range map[string]func(*RepeatRule){
		"never":                      func(r *RepeatRule) { r.Every = 0 },
		"too far":                    func(r *RepeatRule) { r.Every = 100 },
		"an unknown unit":            func(r *RepeatRule) { r.Unit = "hour" },
		"a week of no day":           func(r *RepeatRule) { r.Unit = RepeatWeek },
		"an eighth day":              func(r *RepeatRule) { r.Unit, r.Weekdays = RepeatWeek, []int{7} },
		"a day twice":                func(r *RepeatRule) { r.Unit, r.Weekdays = RepeatWeek, []int{1, 1} },
		"a sixth Monday":             func(r *RepeatRule) { r.By, r.Nth = "weekday", 6 },
		"no last date":               func(r *RepeatRule) { r.End = "date" },
		"a date that does not exist": func(r *RepeatRule) { r.End, r.Until = "date", "2030-02-30" },
		"no times":                   func(r *RepeatRule) { r.End = "count" },
		"an unknown moment":          func(r *RepeatRule) { r.When = "later" },
		"too early":                  func(r *RepeatRule) { r.Ahead = 91 },
	} {
		if _, err := parse(change, "2030-01-31"); !errors.Is(err, ErrRepeat) {
			t.Errorf("%s: got %v", why, err)
		}
	}
}

func TestTheNextOnesFollowANewDate(t *testing.T) {
	for _, c := range []struct {
		why, to, next string
		nth, weekday  int
	}{
		{"from the second Tuesday to the second Thursday", "2030-01-10", "2030-02-14", 2, 1},
		{"to another week", "2030-01-15", "2030-02-19", 2, 1},
		{"from the last Friday to the last Thursday", "2030-01-31", "2030-02-28", 5, 4},
		{"from the last Friday to the second one", "2030-01-11", "2030-02-08", 5, 4},
	} {
		rule := RepeatRule{Every: 1, Unit: RepeatMonth, By: "weekday", Nth: c.nth, Weekday: c.weekday, End: "never"}
		if got := rule.From(c.to).Next(c.to, 1); got[0] != c.next {
			t.Errorf("%s: got %s, want %s", c.why, got[0], c.next)
		}
	}
}
