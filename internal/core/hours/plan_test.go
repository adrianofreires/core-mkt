package hours

import (
	"maps"
	"slices"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// 2026-12-25 is a Friday.
func TestPlanOf(t *testing.T) {
	const friday, monday, tuesday, wednesday = "2026-12-25", "2026-12-28", "2026-12-29", "2026-12-30"
	for name, c := range map[string]struct {
		today string
		work  sdk.OpenWork
		spent int64
		want  map[string]map[string]int64
		why   string
		over  int64
	}{
		"in equal parts, without the weekend": {
			friday, sdk.OpenWork{Planned: 180, Due: tuesday, People: []string{"ana"}}, 0,
			map[string]map[string]int64{"ana": {friday: 60, monday: 60, tuesday: 60}}, "", 0,
		},
		"between people, and no minute is lost": {
			monday, sdk.OpenWork{Planned: 123, Due: tuesday, People: []string{"ana", "bia"}}, 0,
			map[string]map[string]int64{"ana": {monday: 31, tuesday: 31}, "bia": {monday: 31, tuesday: 30}}, "", 0,
		},
		"only what is left": {
			monday, sdk.OpenWork{Planned: 180, Due: monday, People: []string{"ana"}}, 150,
			map[string]map[string]int64{"ana": {monday: 30}}, "", 0,
		},
		"what did not start waits": {
			friday, sdk.OpenWork{Planned: 60, Start: wednesday, Due: wednesday, People: []string{"ana"}}, 0,
			map[string]map[string]int64{"ana": {wednesday: 60}}, "", 0,
		},
		"what is late falls on the next work day": {
			"2026-12-26", sdk.OpenWork{Planned: 60, Due: "2026-12-01", People: []string{"ana"}}, 0,
			map[string]map[string]int64{"ana": {monday: 60}}, "", 0,
		},
		"what is due on a weekend": {
			friday, sdk.OpenWork{Planned: 60, Start: "2026-12-26", Due: "2026-12-27", People: []string{"ana"}}, 0,
			map[string]map[string]int64{"ana": {monday: 60}}, "", 0,
		},
		"of nobody":           {monday, sdk.OpenWork{Planned: 60, Due: monday}, 0, map[string]map[string]int64{"": {monday: 60}}, "", 0},
		"without an estimate": {monday, sdk.OpenWork{Due: monday}, 0, nil, noHours, 0},
		"without a due date":  {monday, sdk.OpenWork{Planned: 60}, 0, nil, noDue, 0},
		"without either":      {monday, sdk.OpenWork{}, 0, nil, noneOfTwo, 0},
		"past the estimate":   {monday, sdk.OpenWork{Planned: 60, Due: monday}, 90, nil, overrun, 30},
	} {
		t.Run(name, func(t *testing.T) {
			c.work.ID = "one"
			into := &plan{days: map[string]map[string][]piece{}}
			planOf("projects.task", []sdk.OpenWork{c.work}, map[string]int64{"one": c.spent}, c.today, into)
			got := map[string]map[string]int64{}
			for person, days := range into.days {
				got[person] = map[string]int64{}
				for day, pieces := range days {
					for _, one := range pieces {
						got[person][day] += one.Minutes
					}
				}
			}
			if !maps.EqualFunc(got, c.want, maps.Equal) {
				t.Errorf("got %v, want %v", got, c.want)
			}
			if c.why == "" && len(into.out) > 0 || c.why != "" && (len(into.out) != 1 || into.out[0].Why != c.why || into.out[0].Over != c.over) {
				t.Errorf("got %+v left out, want %q with %d minutes over", into.out, c.why, c.over)
			}
		})
	}
}

func TestDays(t *testing.T) {
	if got := monday("2026-12-27"); got != "2026-12-21" {
		t.Errorf("the week of a Sunday begins on %s", got)
	}
	if got := workdays("2026-12-25", "2026-12-29"); !slices.Equal(got, []string{"2026-12-25", "2026-12-28", "2026-12-29"}) {
		t.Errorf("got the work days %v", got)
	}
	if got := len(workdays("2026-01-01", "2099-01-01")); got != longest {
		t.Errorf("got %d work days, want at most %d", got, longest)
	}
	for day, want := range map[string]bool{"2026-12-25": true, "2026-02-30": false, "": false, "0001-01-01": false, "2026-12-25x": false} {
		if isDay(day) != want {
			t.Errorf("isDay(%q) is not %t", day, want)
		}
	}
}

func TestDecimal(t *testing.T) {
	for _, c := range []struct {
		minor int64
		unit  string
		want  string
	}{{15005, "BRL", "150.05"}, {7, "USD", "0.07"}, {1500, "JPY", "1500"}, {0, "EUR", "0.00"}, {1234567, "KWD", "1234.567"}} {
		if got := decimal(c.minor, c.unit); got != c.want {
			t.Errorf("got %s for %d %s, want %s", got, c.minor, c.unit, c.want)
		}
	}
}

func TestPlain(t *testing.T) {
	if got := sdk.Plain("Reunião de PAUTA às 9h"); got != "reuniao de pauta as 9h" {
		t.Errorf("got %q", got)
	}
}
