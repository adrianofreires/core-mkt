package sdk

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestTheNextDayWithWork(t *testing.T) {
	raw, err := os.ReadFile("../web/ui-kit/testdata/workdays.json") // The browser reads it too.
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		WorkCalendar
		Why, From, Workday string
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("there are no cases")
	}
	for _, c := range cases {
		if got := c.WorkCalendar.Workday(c.From); got != c.Workday {
			t.Errorf("%s: got %s, want %s", c.Why, got, c.Workday)
		}
	}
}

func TestCountingDaysWithWork(t *testing.T) {
	// 1 January 2027 is a Friday.
	c := WorkCalendar{Holidays: []Holiday{{Name: "New Year", From: "2026-01-01", To: "2026-01-01", Yearly: true}}}
	if got := c.Later("2026-12-31", 1); got != "2027-01-04" {
		t.Errorf("the day after New Year's Eve is %s", got)
	}
	if got := c.Earlier("2027-01-04", 1); got != "2026-12-31" {
		t.Errorf("the day before is %s", got)
	}
	if got := c.Earlier("2027-01-03", 0); got != "2026-12-31" {
		t.Errorf("the last day with work is %s", got)
	}
	if got := c.Days("2026-12-30", "2027-01-05", 10); !slices.Equal(got, []string{"2026-12-30", "2026-12-31", "2027-01-04", "2027-01-05"}) {
		t.Errorf("got the days %v", got)
	}
	if got := c.Days("2026-12-30", "2099-01-01", 3); len(got) != 3 {
		t.Errorf("got %d days, want 3", len(got))
	}
	if c.Workday("") != "" || c.Later("", 2) != "" || len(c.Days("", "2027-01-01", 3)) != 0 {
		t.Error("what has no date got one")
	}
	if !c.InWeek("2027-01-01") || c.Works("2027-01-01") || c.WeekDays() != 5 {
		t.Error("a holiday is a day of the week without work")
	}
}
