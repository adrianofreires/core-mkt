package feature_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/workdays"
	"github.com/adrianofreires/core-mkt/sdk"
)

const holidaysPath = settingsPath + "/holidays"

func holidayOf(name, from, to string, yearly bool) url.Values {
	fields := url.Values{"name": {name}, "from": {from}, "to": {to}}
	if yearly {
		fields.Set("yearly", "1")
	}

	return fields
}

func (a *agencyTeam) holiday(name, from, to string, yearly bool) {
	a.t.Helper()
	a.post(a.owner, holidaysPath, holidayOf(name, from, to, yearly)).AssertProp("status", "The holiday was created.")
}

// work sends the form with the details of the agency.
func (a *agencyTeam) work(days []string, longDay string) *webtest.Response {
	a.t.Helper()

	return a.put(a.owner, agencyPath, url.Values{
		"name": {"Agência"}, "country": {"BR"}, "timeZone": {"UTC"}, "locale": {"en"}, "currency": {"BRL"}, "workDays[]": days, "longDay": {longDay},
	})
}

func TestTheHolidaysOfTheAgency(t *testing.T) {
	a := newTeam(t)
	list := func() []workdays.Holiday {
		t.Helper()

		return a.open(a.owner, holidaysPath).AssertInertia("SettingsHolidays").Prop[[]workdays.Holiday]("holidays")
	}
	for name, c := range map[string]struct {
		fields url.Values
		field  string
	}{
		"without a name":           {holidayOf(" ", "2030-01-15", "", false), "name"},
		"without a day":            {holidayOf("A", "", "", false), "from"},
		"with a day that is not":   {holidayOf("A", "2030-02-30", "", false), "from"},
		"that ends before":         {holidayOf("A", "2030-01-15", "2030-01-14", false), "to"},
		"longer than the most":     {holidayOf("A", "2030-01-15", "2030-03-16", false), "to"},
		"with a name that is long": {holidayOf(strings.Repeat("á", 81), "2030-01-15", "", false), "name"},
	} {
		if a.post(a.owner, holidaysPath, c.fields).Prop[string]("errors."+c.field) == "" {
			t.Errorf("it takes one %s", name)
		}
	}
	a.holiday("  Natal ", "2020-12-25", "", true)
	a.holiday("Recesso", "2030-12-26", "2030-12-31", false)
	a.post(a.owner, holidaysPath, holidayOf("Outro", "2030-12-20", "2030-12-26", false)).
		AssertProp("errors.from", "Another holiday already has one of these days.")
	all := list()
	if len(all) != 2 || all[0].Holiday != (sdk.Holiday{Name: "Natal", From: "2020-12-25", To: "2020-12-25", Yearly: true}) || all[0].Source != "" {
		t.Fatalf("got %+v", all)
	}

	one := holidaysPath + "/" + all[0].ID
	a.put(a.owner, one, holidayOf("Christmas", "2020-12-25", "2020-12-25", true)).AssertProp("status", "The holiday was saved.")
	if got := list()[0].Name; got != "Christmas" {
		t.Errorf("got the name %q", got)
	}

	// Another agency and whoever does not manage this one reach none of it.
	b := newTeam(t)
	b.put(b.owner, one, holidayOf("Meu", "2020-12-25", "", true)).AssertNotFound()
	b.owner.From(b.url(holidaysPath)).Delete(b.url(one)).AssertNotFound()
	admin := a.joinAndSignIn("bia", "Administrator")
	a.open(admin, holidaysPath).AssertForbidden()
	a.post(admin, holidaysPath, holidayOf("Meu", "2030-01-15", "", false)).AssertForbidden()

	a.owner.From(a.url(holidaysPath)).Delete(a.url(one)).AssertProp("status", "The holiday was deleted.")
	a.owner.From(a.url(holidaysPath)).Delete(a.url(one)).AssertNotFound()
	a.owner.From(a.url(holidaysPath)).Delete(a.url(holidaysPath + "/x")).AssertNotFound()
	if got := list(); len(got) != 1 || got[0].Name != "Recesso" {
		t.Errorf("got %+v", got)
	}
}

func TestTheWorkDaysOfTheAgency(t *testing.T) {
	a := newTeam(t)
	a.open(a.owner, agencyPath).AssertProp("details.workDays", []int{0, 1, 2, 3, 4}).AssertProp("details.longDay", 12)
	for name, res := range map[string]*webtest.Response{
		"workDays": a.work([]string{"7"}, "12"),
		"longDay":  a.work([]string{"0"}, "7"),
	} {
		if res.Prop[string]("errors."+name) == "" {
			t.Errorf("it takes a wrong %s", name)
		}
	}
	a.work(nil, "12").AssertProp("errors.workDays", "Choose at least one day.")
	a.work([]string{"5", "0", "1", "0"}, "0").AssertProp("details.workDays", []int{0, 1, 5}).AssertProp("details.longDay", 0)
}

func TestAWorkflowGoesPastAHoliday(t *testing.T) {
	// 2030-01-07 is a Monday, and TestATaskWithAWorkflow has the same dates without a holiday.
	a, _, _, task := flowing(t, "2030-01-07")
	a.assertSteps(task, "Texto 2030-01-07 2030-01-08 todo", "Arte 2030-01-09 2030-01-11 todo, waits for Texto", "Publicação 2030-01-14 2030-01-14 todo, waits for Arte")

	a.holiday("Aniversário da cidade", "2020-01-10", "", true)
	// What already has dates keeps them.
	a.assertSteps(task, "Texto 2030-01-07 2030-01-08 todo", "Arte 2030-01-09 2030-01-11 todo, waits for Texto", "Publicação 2030-01-14 2030-01-14 todo, waits for Arte")

	flow := a.newTemplate("flows", "Outra", url.Values{"steps": encodedFlow("", true,
		sdk.FlowStep{Title: "Texto", Minutes: 60, Days: 2}, sdk.FlowStep{Title: "Arte", Minutes: 60, Days: 3}, sdk.FlowStep{Title: "Publicação", Minutes: 60, Days: 1},
	)})
	fields := a.filled(a.owner, tasksPath+"?new=1&start=2030-01-07&flow="+flow, url.Values{"title": {"Outro post"}})
	a.form(a.owner, http.MethodPost, tasksPath, fields).AssertProp("status", "The task was created.")
	other := a.taskCalled("Outro post")
	a.assertSteps(other, "Texto 2030-01-07 2030-01-08 todo", "Arte 2030-01-09 2030-01-14 todo, waits for Texto", "Publicação 2030-01-15 2030-01-15 todo, waits for Arte")
	calendar := a.open(a.owner, other).Prop[sdk.WorkCalendar]("workdays")
	if len(calendar.Holidays) != 1 || calendar.Holidays[0].Name != "Aniversário da cidade" || len(calendar.Week) != 5 {
		t.Errorf("the page has %+v", calendar)
	}

	// A late step moves the next ones past it too.
	res := a.form(a.owner, http.MethodPatch, a.part(a.owner, other, "Texto"), url.Values{"due": {"2030-01-09"}})
	if moves := res.Prop[sdk.Moves]("offer.moves"); len(moves.List) != 2 || moves.List[0].To != "2030-01-15" || moves.Ends != "2030-01-16" {
		t.Errorf("got the moves %+v", moves)
	}
}

func TestARepetitionGoesPastAHoliday(t *testing.T) {
	a := newProjectTeam(t)
	task := a.newTask(a.owner, "Relatório", url.Values{"due": {"2030-01-25"}})
	a.act(a.owner, task, sdk.RepeatSet, every(sdk.RepeatMonth, "Relatório", func(r *sdk.RepeatRule) { r.Weekend = "monday" })).
		AssertProp("status", "The repetition is saved.")
	if got := a.repeating(a.owner, task).NextDue; got != "2030-02-25" { // A Monday.
		t.Fatalf("the next one is due on %s", got)
	}
	a.holiday("Pausa", "2030-02-25", "2030-02-26", false)
	if got := a.repeating(a.owner, task).NextDue; got != "2030-02-27" {
		t.Errorf("the next one is due on %s", got)
	}
}

func TestTheSummaryRestsOnAHoliday(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	// Monday and Tuesday, 11 and 12 February 2030.
	a.holiday("Pausa", "2030-02-11", "2030-02-12", false)
	a.newTask(a.owner, "Atrasada", url.Values{"people": {a.member("bia")}, "due": {"2030-02-07"}})
	a.newProject(a.owner, "No feriado", url.Values{"lead": {a.member("bia")}, "start": {"2030-02-01"}, "due": {"2030-02-12"}})
	a.relay()
	a.clear(bia)
	kinds := func() (kinds []string) {
		for _, one := range a.received(bia) {
			if one.Kind == notices.Morning || one.Kind == string(sdk.NoticeDeadline) {
				kinds = append(kinds, one.Kind+" "+one.Title)
			}
		}
		slices.Sort(kinds)

		return kinds
	}
	a.agenda(moment("2030-02-11", "08:01"))
	a.agenda(moment("2030-02-12", "08:01"))
	if got := kinds(); len(got) != 0 {
		t.Fatalf("on a holiday: %q", got)
	}
	a.agenda(moment("2030-02-13", "08:01"))
	if got := kinds(); len(got) != 1 {
		t.Errorf("after it: %q", got)
	}

	// Whoever rests until Wednesday hears on Friday of what is due before.
	c := newProjectTeam(t)
	caio := c.limited("caio", "assigned_accounts")
	c.holiday("Pausa", "2030-02-11", "2030-02-12", false)
	c.newProject(c.owner, "No feriado", url.Values{"lead": {c.member("caio")}, "start": {"2030-02-01"}, "due": {"2030-02-12"}})
	c.relay()
	c.clear(caio)
	c.agenda(moment("2030-02-08", "08:01"))
	if got := c.received(caio); !slices.ContainsFunc(got, func(one notices.Notice) bool { return one.Kind == string(sdk.NoticeDeadline) && one.Days == 4 }) {
		t.Errorf("on the Friday before: %+v", got)
	}
}

func TestTheLoadLeavesHolidaysOut(t *testing.T) {
	a := newProjectTeam(t)
	a.work([]string{"0", "1", "2", "3", "4", "5"}, "12").AssertProp("details.longDay", 12)
	// The whole second week from now is a holiday but its Saturday.
	at, _ := time.Parse(time.DateOnly, daysFromNow(14))
	monday := at.AddDate(0, 0, -(int(at.Weekday())+6)%7)
	day := func(n int) string { return monday.AddDate(0, 0, n).Format(time.DateOnly) }
	a.holiday("Pausa", day(0), day(4), false)
	a.newTask(a.owner, "Texto", url.Values{"people": {a.member("owner")}, "hours": {"3"}, "start": {day(0)}, "due": {day(5)}})

	load := a.open(a.owner, hoursPath+"?at="+day(0)).Prop[hours.Load]("load")
	if load.Days != 6 || len(load.Columns) != 6 || len(load.Holidays) != 5 || load.Holidays[day(4)] != "Pausa" {
		t.Fatalf("got %+v", load)
	}
	for i, cell := range load.Rows[0].Cells {
		if want := map[int]int64{5: 180}[i]; cell.Minutes != want {
			t.Errorf("the column %d has %d minutes, want %d", i, cell.Minutes, want)
		}
	}
	if weeks := a.open(a.owner, hoursPath+"?by=week&at="+day(0)).Prop[hours.Load]("load"); len(weeks.Columns) != 5 || len(weeks.Columns[0]) != 6 {
		t.Errorf("the weeks have %+v", weeks.Columns)
	}
}

func TestTheWeekOfAPersonHasFewerHoursWithAHoliday(t *testing.T) {
	a := newProjectTeam(t)
	at, _ := time.Parse(time.DateOnly, daysFromNow(0))
	monday := at.AddDate(0, 0, -(int(at.Weekday())+6)%7).Format(time.DateOnly)
	mine := func() hours.Week {
		t.Helper()

		return *a.open(a.owner, hoursPath+"/mine").Prop[hours.Summary]("summary").Week
	}
	before := mine()
	if before.Goal == 0 || before.Each != before.Goal/5 {
		t.Fatalf("got %+v", before)
	}
	a.holiday("Pausa", monday, "", false)
	if after := mine(); after.Goal != before.Goal/5*4 || after.Each != before.Each || after.Holidays[monday] != "Pausa" {
		t.Errorf("got %+v", after)
	}
}

func TestALongDayAsksOnce(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia"), a.member("owner")}})
	const wrong = "errors.long_day"
	sure := map[string]any{"sure": true}

	a.spend(a.owner, task, 13*60, nil).AssertProp(wrong, "You will have 13h00 on this day. Is this right?")
	a.spend(a.owner, task, 12*60, nil).AssertPropMissing(wrong)
	a.spend(a.owner, task, 30, nil).AssertProp(wrong, "You will have 12h30 on this day, with the 12h00 that it already had. Is this right?")
	a.spend(a.owner, task, 30, sure).AssertPropMissing(wrong)
	entries := a.card(a.owner, task).Entries
	if len(entries) != 2 {
		t.Fatalf("got %d entries", len(entries))
	}
	// Only a day that gets longer asks, and one that is too long is refused.
	short := entries[slices.IndexFunc(entries, func(e hours.Entry) bool { return e.Minutes == 30 })]
	change := func(minutes int, more map[string]any) *webtest.Response {
		return a.send(a.owner, http.MethodPut, task, entriesPath+"/"+short.ID, draft(task, minutes, more))
	}
	change(20, nil).AssertPropMissing(wrong)
	change(40, nil).AssertProp(wrong, "You will have 12h40 on this day, with the 12h00 that it already had. Is this right?")
	change(40, sure).AssertPropMissing(wrong)
	if a.spend(a.owner, task, 12*60, sure).Prop[string]("errors.minutes") == "" {
		t.Error("a day takes more than 24 hours")
	}

	a.spend(a.owner, task, 13*60, map[string]any{"person": a.member("bia")}).AssertProp(wrong, "bia will have 13h00 on this day. Is this right?")
	a.work([]string{"0", "1", "2", "3", "4"}, "0").AssertProp("details.longDay", 0)
	a.spend(a.owner, task, 13*60, map[string]any{"person": a.member("bia")}).AssertPropMissing(wrong)
}
