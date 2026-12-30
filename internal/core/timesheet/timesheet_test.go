package timesheet

import (
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func euros(amount int64) sdk.Money { return sdk.Money{AmountMinor: amount, Currency: "EUR"} }

func TestWorth(t *testing.T) {
	for _, c := range []struct {
		e    Entry
		want sdk.Money
	}{
		{Entry{Minutes: 90, Billable: true, Rate: euros(15000)}, euros(22500)},
		{Entry{Minutes: 90, Rate: euros(15000)}, sdk.Money{}},
		{Entry{Minutes: 90, Billable: true}, sdk.Money{}},
		{Entry{Minutes: 1, Billable: true, Rate: euros(10000)}, euros(167)},
		{Entry{Minutes: DayMinutes, Billable: true, Rate: euros(MaxRate)}, euros(24 * MaxRate)},
	} {
		if got := c.e.Worth(); got != c.want {
			t.Errorf("%+v is worth %+v, want %+v", c.e, got, c.want)
		}
	}
}

func TestWhoseRateCounts(t *testing.T) {
	task := Place{Key: "task", ID: "t", GroupKey: "project", Group: "p", Charged: true}
	part := Place{Key: "task", ID: "s", Whole: "t", GroupKey: "project", Group: "p", Charged: true}
	book := func(own, group Value) Book {
		return Book{
			values: map[string]map[string]Value{"task": {"t": own}, "project": {"p": group}},
			terms:  map[string]Terms{"ana": {Rate: euros(100)}},
		}
	}
	for name, c := range map[string]struct {
		book  Book
		place Place
		want  Rate
	}{
		"of the person":        {Book{terms: map[string]Terms{"ana": {Rate: euros(100)}}}, task, Rate{euros(100), FromPerson, true}},
		"of the project":       {book(Value{Billable: true}, Value{true, euros(200)}), task, Rate{euros(200), FromGroup, true}},
		"of the task":          {book(Value{true, euros(300)}, Value{true, euros(200)}), task, Rate{euros(300), FromRecord, true}},
		"of the task, in part": {book(Value{true, euros(300)}, Value{true, euros(200)}), part, Rate{euros(300), FromRecord, true}},
		"not billable":         {book(Value{}, Value{true, euros(200)}), part, Rate{euros(200), FromGroup, false}},
		"nobody pays":          {book(Value{true, euros(300)}, Value{}), Place{Key: "task", ID: "t"}, Rate{euros(300), FromRecord, false}},
	} {
		if got := c.book.Of(c.place, "ana"); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}
