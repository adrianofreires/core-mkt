package timesheet

import "testing"

func TestWorth(t *testing.T) {
	for _, c := range []struct {
		e    Entry
		want int64
	}{
		{Entry{Minutes: 90, Billable: true, Rate: 15000}, 22500},
		{Entry{Minutes: 90, Rate: 15000}, 0},
		{Entry{Minutes: 90, Billable: true}, 0},
		{Entry{Minutes: 1, Billable: true, Rate: 10000}, 167},
		{Entry{Minutes: DayMinutes, Billable: true, Rate: MaxRate}, 24 * MaxRate},
	} {
		if got := c.e.Worth(); got != c.want {
			t.Errorf("%+v is worth %d, want %d", c.e, got, c.want)
		}
	}
}

func TestWhoseRateCounts(t *testing.T) {
	task := Place{Key: "task", ID: "t", GroupKey: "project", Group: "p", Charged: true}
	part := Place{Key: "task", ID: "s", Whole: "t", GroupKey: "project", Group: "p", Charged: true}
	book := func(own, group Value) Book {
		return Book{
			values: map[string]map[string]Value{"task": {"t": own}, "project": {"p": group}},
			terms:  map[string]Terms{"ana": {Rate: 100}},
		}
	}
	for name, c := range map[string]struct {
		book  Book
		place Place
		want  Rate
	}{
		"of the person":        {Book{terms: map[string]Terms{"ana": {Rate: 100}}}, task, Rate{100, FromPerson, true}},
		"of the project":       {book(Value{Billable: true}, Value{true, 200}), task, Rate{200, FromGroup, true}},
		"of the task":          {book(Value{true, 300}, Value{true, 200}), task, Rate{300, FromRecord, true}},
		"of the task, in part": {book(Value{true, 300}, Value{true, 200}), part, Rate{300, FromRecord, true}},
		"not billable":         {book(Value{}, Value{true, 200}), part, Rate{200, FromGroup, false}},
		"nobody pays":          {book(Value{true, 300}, Value{}), Place{Key: "task", ID: "t"}, Rate{300, FromRecord, false}},
	} {
		if got := c.book.Of(c.place, "ana"); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}
