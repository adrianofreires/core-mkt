package sdk_test

import (
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestWhereNumbersTheValues(t *testing.T) {
	where := sdk.NewWhere("first")
	where.And("a = ? OR b = ?", 1, 2)
	where.And("c")
	where.Day("due_on", sdk.DayToday, "2026-03-01", "")
	want := "\n\t\t  AND (a = $2 OR b = $3)\n\t\t  AND (c)\n\t\t  AND (due_on = $4::date)"
	if got := where.String(); got != want || len(where.Args) != 4 || where.Arg("last") != "$5" {
		t.Errorf("got %q with %v", got, where.Args)
	}

	defer func() {
		if recover() == nil {
			t.Error("a value without a place was accepted")
		}
	}()
	where.And("d = ?")
}

func TestDayChoice(t *testing.T) {
	for _, good := range []string{"late", "none", "2026-03-01..2026-03-31", "2026-03-01..", "..2026-03-31"} {
		if got := sdk.DayChoice([]string{good}); got != good {
			t.Errorf("%q became %q", good, got)
		}
	}
	for _, bad := range []string{"", "..", "ever", "2026-13-01..", "2026-03-01", "'..2026-03-01"} {
		if got := sdk.DayChoice([]string{bad}); got != "" {
			t.Errorf("%q was accepted as %q", bad, got)
		}
	}
	if sdk.DayChoice(nil) != "" {
		t.Error("nothing became a choice")
	}
}
