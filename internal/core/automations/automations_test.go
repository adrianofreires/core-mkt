package automations

import (
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

func late() rule {
	return rule{id: "a.b.late", kind: Records, name: "late", of: &modules.Rule{Rule: sdk.Rule{
		Name: "late", Repeats: true, Checks: []string{"person", "due"}, Days: &sdk.RuleDays{Choices: []int{1, 3}, Start: 3},
		Roles: []sdk.RuleRole{{Name: "who", Start: true}, {Name: "lead"}},
	}}}
}

func TestSavedSettingsThatNoLongerExist(t *testing.T) {
	got, err := late().read([]byte(`{"hour": 3, "days": 2, "repeat": "never", "checks": ["gone"], "to": ["lead", "gone"], "people": ["b", "a", "b"], "hours": 4}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Hour != startHour || got.Days != 3 || got.Repeat != Weekly || got.Hours != 0 || !slices.Equal(got.Checks, []string{"person", "due"}) ||
		!slices.Equal(got.To, []string{"lead"}) || !slices.Equal(got.People, []string{"a", "b"}) {
		t.Errorf("got %+v", got)
	}
	timer := rule{kind: Timer}
	if got, _ := timer.read([]byte(`{"hours": 5, "hour": 9}`)); got.Hours != startTimerHours || got.Hour != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestSettingsThatTheScreenNeverSends(t *testing.T) {
	good := Settings{Hour: 9, Days: 1, Repeat: Once, Checks: []string{"due"}, To: []string{"who"}}
	if _, err := late().check(good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Settings){
		"form hour":   func(s *Settings) { s.Hour = 23 },
		"form days":   func(s *Settings) { s.Days = 2 },
		"form repeat": func(s *Settings) { s.Repeat = "year" },
		"form role":   func(s *Settings) { s.To = []string{"who", "boss"} },
		"checks":      func(s *Settings) { s.Checks = []string{"gone"} },
		"to":          func(s *Settings) { s.To = nil },
	} {
		s := good
		change(&s)
		_, err := late().check(s)
		var field *sdk.FieldError
		if !errors.As(err, &field) || field.Field != name[:len(field.Field)] {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestWhenSomeoneHearsAgain(t *testing.T) {
	for _, c := range []struct {
		repeat, on string
		want       bool
	}{
		{Once, "2020-01-01", false}, {"", "2020-01-01", false},
		{Daily, "2030-01-14", false}, {Daily, "2030-01-13", true},
		{Weekly, "2030-01-08", false}, {Weekly, "2030-01-07", true},
	} {
		if got := again(c.repeat, c.on, "2030-01-14"); got != c.want {
			t.Errorf("%s since %s: got %v", c.repeat, c.on, got)
		}
	}
}

func TestWhenTheClockRunsARule(t *testing.T) {
	now := time.Date(2030, 1, 14, 9, 0, 0, 0, time.UTC)
	today := agency{today: "2030-01-14", hour: 9}
	nine := Settings{Hour: 9}
	for name, c := range map[string]struct {
		saved    saved
		settings Settings
		want     bool
	}{
		"at its hour":         {saved{enabled: true, done: "2030-01-11"}, nine, true},
		"off":                 {saved{}, nine, false},
		"before its hour":     {saved{enabled: true}, Settings{Hour: 10}, false},
		"done today":          {saved{enabled: true, done: "2030-01-14"}, nine, false},
		"before the next try": {saved{enabled: true, next: sql.NullTime{Time: now.Add(time.Minute), Valid: true}}, nine, false},
		"at the next try":     {saved{enabled: true, next: sql.NullTime{Time: now, Valid: true}}, nine, true},
		"later, the same day": {saved{enabled: true}, Settings{Hour: 7}, true},
	} {
		if got := c.saved.due(c.settings, today, now); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
