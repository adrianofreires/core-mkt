package projects

import (
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestWorkingDays(t *testing.T) {
	// 2030-01-07 is a Monday.
	for _, tt := range []struct {
		from string
		days int
		want string
	}{
		{"2030-01-07", 0, "2030-01-07"},
		{"2030-01-07", 4, "2030-01-11"},
		{"2030-01-07", 5, "2030-01-14"},
		{"2030-01-11", 1, "2030-01-14"},
		{"2030-01-12", 0, "2030-01-14"},
		{"2030-01-13", 1, "2030-01-15"},
	} {
		if got := workdaysLater(tt.from, tt.days); got != tt.want {
			t.Errorf("%d working days after %s: got %s, want %s", tt.days, tt.from, got, tt.want)
		}
	}
	for _, tt := range []struct {
		from, to string
		want     int
	}{
		{"2030-01-07", "2030-01-07", 1},
		{"2030-01-10", "2030-01-15", 4},
		{"2030-01-12", "2030-01-13", 1},
		{"2030-01-09", "2030-01-07", 1},
		{"", "2030-01-07", 1},
	} {
		if got := workdaysOf(tt.from, tt.to); got != tt.want {
			t.Errorf("from %q to %s: got %d, want %d", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestTheDatesAfterALateStep(t *testing.T) {
	steps := []task{
		{ID: "a", Title: "Texto", StartsOn: "2030-01-07", DueOn: "2030-01-08", Status: "todo"},
		{ID: "b", Title: "Arte", StartsOn: "2030-01-09", DueOn: "2030-01-11", Status: "todo"},
		{ID: "c", Title: "Revisão", Status: "todo"},
		{ID: "d", Title: "Publicação", StartsOn: "2030-01-21", DueOn: "2030-01-21", Status: "todo"},
	}
	moved := replanned(steps, "a", "2030-01-10")
	if len(moved) != 1 || moved[0].ID != "b" || moved[0].StartsOn != "2030-01-11" || moved[0].DueOn != "2030-01-15" {
		t.Errorf("got %+v: only what no longer fits moves", moved)
	}
	if moved = replanned(steps, "a", "2030-01-08"); len(moved) != 0 {
		t.Errorf("got %+v without a delay", moved)
	}
}

func TestAFlowGivesDates(t *testing.T) {
	flow := workflow{Steps: []sdk.FlowStep{{Title: "Texto", Days: 2}, {Title: "Arte", Days: 3}}, Dated: true}
	if got := flow.dates("2030-01-12"); got[0].Start != "2030-01-14" || got[0].Due != "2030-01-15" || got[1].Start != "2030-01-16" || got[1].Due != "2030-01-18" {
		t.Errorf("got %+v", got)
	}
	flow.Dated = false
	if got := flow.dates("2030-01-12"); got[1].Due != "" {
		t.Errorf("got %+v without dates", got)
	}
}
