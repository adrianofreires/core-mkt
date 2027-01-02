package finance

import (
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The week of 2090-05-01, a Monday. The invoice is due on Wednesday, the 10th, so 3 days after it is a Saturday.
func TestWhenAReminderGoes(t *testing.T) {
	const due = "2090-05-10"
	r := &reminding{days: []int{-3, 0, 3, 7}, since: "2090-01-01"}
	for _, one := range []struct {
		name, today string
		r           *reminding
		done        int
		doneDue     string
		step        int
		now         bool
		next        string
	}{
		{name: "before the first one", today: "2090-05-06", next: "2090-05-07"},
		{name: "on the day", today: "2090-05-07", step: -3, now: true, next: "2090-05-10"},
		{name: "a day later", today: "2090-05-08", step: -3, now: true, next: "2090-05-10"},
		{name: "once", today: "2090-05-08", done: -3, doneDue: due, next: "2090-05-10"},
		{name: "only the last one that is ready", today: "2090-05-10", step: 0, now: true, next: "2090-05-15"},
		{name: "nobody says that it will be due after it was", today: "2090-05-11", next: "2090-05-15"},
		{name: "not on a Saturday", today: "2090-05-13", next: "2090-05-15"},
		{name: "on the Monday after it", today: "2090-05-15", step: 3, now: true, next: "2090-05-17"},
		{name: "two at once are one", today: "2090-05-17", step: 7, now: true},
		{name: "the last one is over", today: "2090-05-18", done: 7, doneDue: due},
		{name: "never one of an old debt", today: "2090-05-30"},
		{name: "another due date starts again", today: "2090-05-07", done: 7, doneDue: "2090-04-10", step: -3, now: true, next: "2090-05-10"},
		{name: "what was before the agency turned it on", today: "2090-05-15", r: &reminding{days: r.days, since: "2090-05-14"}, next: "2090-05-17"},
	} {
		t.Run(one.name, func(t *testing.T) {
			if one.r == nil {
				one.r = r
			}
			step, now, next := one.r.ready(invoice{Due: due, reminded: one.done, remindedDue: one.doneDue}, one.today, sdk.WorkCalendar{})
			if step != one.step || now != one.now || next != one.next {
				t.Errorf("got %d %t %q, want %d %t %q", step, now, next, one.step, one.now, one.next)
			}
		})
	}
}
