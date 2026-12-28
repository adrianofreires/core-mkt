package feature_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/sdk"
)

func every(unit, name string, more func(*sdk.RepeatRule)) url.Values {
	rule := sdk.RepeatRule{Every: 1, Unit: unit, Weekdays: []int{0}, By: "date", End: "never", When: "calendar", Weekend: "keep", Name: name}
	if more != nil {
		more(&rule)
	}
	raw, err := json.Marshal(rule)
	if err != nil {
		panic(err)
	}

	return url.Values{"rule": {string(raw)}}
}

func (a *agencyTeam) repeating(browser *laraveltest.Client, record string) sdk.Repeating {
	a.t.Helper()

	return a.open(browser, record).AssertInertia("Record").Prop[sdk.Repeating]("record.repeating")
}

// titled returns the pages of the tasks with a title, the oldest first.
func (a *agencyTeam) titled(browser *laraveltest.Client, title string) (pages []string) {
	a.t.Helper()
	for _, row := range a.open(browser, tasksPath+"?status=&tab=all&search="+url.QueryEscape(title)).Prop[[]taskRow]("list.rows") {
		if row.Title == title {
			pages = append(pages, tasksPath+"/"+row.ID)
		}
	}
	slices.Sort(pages)

	return pages
}

func (a *agencyTeam) due(browser *laraveltest.Client, task string) string {
	a.t.Helper()

	return a.field(browser, task, "due").Value[0]
}

func TestATaskThatRepeats(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	task := a.newTask(a.owner, "Relatório de janeiro", url.Values{
		"people": {a.member("bia")}, "start": {"2030-01-29"}, "due": {"2030-01-31"}, "tags": {"SEO"}, "hours": {"2"},
	})
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Dados", "Texto"}})
	a.setStatus(a.owner, a.part(a.owner, task, "Dados"), "done")
	a.relay()
	a.clear(bia)

	a.act(bia, task, sdk.RepeatSet, every(sdk.RepeatMonth, "x", func(r *sdk.RepeatRule) { r.End, r.Until = "date", "2030-02-01" })).
		AssertProp("errors.rule", "No date fits this rule. Change the end.")
	a.act(bia, task, sdk.RepeatSet, url.Values{"rule": {`{"every":0}`}}).AssertNotFound()
	a.act(bia, task, sdk.RepeatSet, every(sdk.RepeatMonth, "Report of {month}", nil)).AssertProp("status", "The repetition is saved.")
	now := a.repeating(a.owner, task)
	if now.Rule == nil || now.Rule.Day != 31 || now.Born != "2030-02-26" || now.NextDue != "2030-02-28" || now.Turn != 1 || !now.Can {
		t.Fatalf("got %+v", now)
	}

	a.agenda(moment("2030-02-25", "12:00"))
	if born := a.titled(a.owner, "Report of February"); len(born) != 0 {
		t.Fatal("it was born too soon")
	}
	a.agenda(moment("2030-02-26", "00:01"))
	a.agenda(moment("2030-02-26", "00:02"))
	born := a.titled(a.owner, "Report of February")
	if len(born) != 1 {
		t.Fatalf("%d tasks were born", len(born))
	}
	second := born[0]
	page := a.open(bia, second).AssertInertia("Record").AssertProp("record.status", "todo")
	if got := a.due(bia, second); got != "2030-02-28" {
		t.Errorf("the second is due on %s", got)
	}
	for _, part := range a.parts(bia, second).List {
		if part.Status != "todo" {
			t.Errorf("the subtask %q starts as %s", part.Title, part.Status)
		}
	}
	a.assertParts(bia, second, "Dados", "Texto")
	if next := page.Prop[sdk.Repeating]("record.repeating"); next.Turn != 2 || next.NextDue != "2030-03-31" { // Back on the 31st.
		t.Errorf("got %+v", next)
	}
	// The text of the project has the title of the task, which the event of the task does not have.
	for _, panel := range page.Prop[[]sdk.Panel]("record.panels") {
		if panel.Kind == sdk.PanelEvents && panel.Entries[len(panel.Entries)-1].Label != "projects.activity.task_repeated" {
			t.Errorf("its history starts with %+v", panel.Entries[len(panel.Entries)-1])
		}
	}
	if a.repeating(a.owner, task).Rule != nil {
		t.Error("the first still repeats")
	}
	a.relay()
	if got := a.received(bia)[0]; got.Kind != "repeat" || got.Title != "Report of February" || len(got.Who) != 0 {
		t.Errorf("got %+v", got)
	}

	// Putting it off once leaves the next ones where they were, until someone asks for more.
	res := a.patch(a.owner, second, url.Values{"due": {"2030-03-04"}})
	res.AssertProp("status", "“Report of February” is now due on 2030-03-04, only this time. The next ones keep the rule.").
		AssertProp("offer.address", second+"/actions/"+sdk.RepeatFrom)
	if next := a.repeating(a.owner, second); next.NextDue != "2030-03-31" || next.Base != "2030-02-28" || next.Date != "2030-03-04" {
		t.Errorf("got %+v", next)
	}
	a.act(a.owner, second, sdk.RepeatFrom, nil).AssertProp("status", "The next ones follow the new date.")
	if next := a.repeating(a.owner, second); next.NextDue != "2030-04-04" {
		t.Errorf("got %+v", next)
	}

	// Deleting only this one brings the next at once, and stopping ends it.
	a.form(a.owner, http.MethodDelete, second, url.Values{"skip": {"1"}})
	a.open(a.owner, second).AssertNotFound()
	third := a.titled(a.owner, "Report of April")
	if len(third) != 1 || a.due(a.owner, third[0]) != "2030-04-04" {
		t.Fatalf("got %q", third)
	}
	a.act(a.owner, third[0], sdk.RepeatStop, nil).AssertProp("status", "This task does not repeat any more.")
	a.agenda(moment("2030-12-01", "12:00"))
	if more := a.titled(a.owner, "Report of May"); len(more) != 0 {
		t.Error("it still repeats")
	}
}

func TestTheNextOneWaitsForTheEndOfThisOne(t *testing.T) {
	a := newProjectTeam(t)
	task := a.newTask(a.owner, "Pauta", url.Values{"people": {a.member("owner")}, "due": {"2030-01-07"}})
	a.act(a.owner, task, sdk.RepeatSet, every(sdk.RepeatWeek, "Pauta", func(r *sdk.RepeatRule) { r.When, r.End, r.Count = "done", "count", 1 }))
	a.agenda(moment("2030-03-01", "12:00"))
	if got := a.titled(a.owner, "Pauta"); len(got) != 1 {
		t.Fatalf("got %d tasks", len(got))
	}
	a.setStatus(a.owner, task, "done").AssertProp("status", "The next one was created, due on 2030-01-14.")
	a.setStatus(a.owner, task, "todo")
	a.setStatus(a.owner, task, "done")
	got := slices.DeleteFunc(a.titled(a.owner, "Pauta"), func(page string) bool { return page == task })
	if len(got) != 1 {
		t.Fatalf("%d were born", len(got))
	}
	if last := a.repeating(a.owner, got[0]); !last.Last {
		t.Errorf("got %+v", last)
	}
	a.setStatus(a.owner, got[0], "done")
	if all := a.titled(a.owner, "Pauta"); len(all) != 2 {
		t.Errorf("got %d tasks", len(all))
	}
}

func TestACrashDoesNotCreateATaskTwice(t *testing.T) {
	a := newProjectTeam(t)
	task := a.newTask(a.owner, "Pauta", url.Values{"people": {a.member("owner")}, "due": {"2030-01-07"}, "tags": {"Reunião"}})
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Ata"}})
	a.act(a.owner, task, sdk.RepeatSet, every(sdk.RepeatWeek, "Pauta", nil))
	when := moment("2030-01-14", "06:00")

	// The server dies when the task already exists and its series still is on the one before.
	stop := a.crashOn("mod_projects.activity")
	if err := notices.Agenda(t.Context(), a.app(), registry(), when); err == nil {
		t.Fatal("the server did not die")
	}
	if got := a.titled(a.owner, "Pauta"); len(got) != 1 {
		t.Fatalf("half of a task stayed: %d", len(got))
	}
	stop()

	// Then several servers come back at once.
	app, done := a.app(), make(chan error)
	for range 6 {
		go func() { done <- notices.Agenda(t.Context(), app, registry(), when) }()
	}
	for range 6 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	got := a.titled(a.owner, "Pauta")
	if len(got) != 2 {
		t.Fatalf("got %d tasks", len(got))
	}
	a.assertParts(a.owner, got[1], "Ata")
}

func TestAProjectThatRepeats(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	client := idIn(a.newClient(a.owner, "Padaria"))
	project := a.newProject(a.owner, "Mensal January", url.Values{
		"client": {client}, "team": {a.member("bia")}, "start": {"2030-01-01"}, "due": {"2030-01-31"},
	})
	in := "project:" + idIn(project)
	a.newTask(a.owner, "Calendário", url.Values{"people": {a.member("bia")}, "relation": {in}, "due": {"2030-01-10"}})
	weekly := a.newTask(a.owner, "Reunião", url.Values{"people": {a.member("bia")}, "relation": {in}, "due": {"2030-01-21"}})
	a.act(a.owner, weekly, sdk.RepeatSet, every(sdk.RepeatWeek, "Reunião", nil))
	a.relay()
	a.act(a.owner, project, sdk.RepeatSet, every(sdk.RepeatMonth, "Mensal {month}", func(r *sdk.RepeatRule) { r.Ahead = 7 })).
		AssertProp("status", "The repetition is saved.")
	if got := a.repeating(a.owner, project); got.Born != "2030-01-25" || got.NextStart != "2030-02-01" || got.NextDue != "2030-03-03" {
		t.Fatalf("got %+v", got)
	}

	a.agenda(moment("2030-01-25", "00:01"))
	a.agenda(moment("2030-01-25", "00:02"))
	var next string
	for _, row := range a.open(a.owner, projectsPath+"?status=&search=Mensal").Prop[[]struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}]("list.rows") {
		if row.Title == "Mensal February" {
			if next != "" {
				t.Fatal("it was born twice")
			}
			next = projectsPath + "/" + row.ID
		}
	}
	if next == "" {
		t.Fatalf("the next project was not born: %q", a.projects(a.owner, ""))
	}
	a.open(bia, next).AssertInertia("Record").AssertProp("record.status", "planned")
	tasks := func() (titles []string) {
		for _, row := range a.open(a.owner, next+"?tab=tasks&status=").Prop[[]taskRow]("children.list.rows") {
			titles = append(titles, row.Title)
		}
		slices.Sort(titles)

		return titles
	}
	if got := tasks(); !slices.Equal(got, []string{"Calendário"}) {
		t.Errorf("the new project has %q", got)
	}

	// The meeting repeats on its own: those of January stay, and those of February are born in the new project.
	for day := moment("2030-01-26", "06:00"); day.Before(moment("2030-02-05", "06:00")); day = day.AddDate(0, 0, 1) {
		a.agenda(day)
	}
	if got := tasks(); !slices.Equal(got, []string{"Calendário", "Reunião"}) {
		t.Errorf("the new project has %q", got)
	}
	if got := a.titled(a.owner, "Reunião"); len(got) != 3 {
		t.Errorf("there are %d meetings", len(got))
	}
}

func TestNobodyRepeatsWhatTheyMayNotChange(t *testing.T) {
	a := newProjectTeam(t)
	a.allowMembers("core.parties.read", "projects.read")
	bia := a.limited("bia", "assigned_accounts")
	task := a.newTask(a.owner, "Pauta", url.Values{"people": {a.member("bia")}, "due": {"2030-01-07"}})
	refused := func(res *webtest.Response) {
		t.Helper()
		res.AssertNotFound()
	}
	refused(a.act(bia, task, sdk.RepeatSet, every(sdk.RepeatWeek, "Pauta", nil)))
	part := func() string {
		a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Ata"}})

		return a.part(a.owner, task, "Ata")
	}()
	refused(a.act(a.owner, part, sdk.RepeatSet, every(sdk.RepeatWeek, "Ata", nil)))
	if len(a.titled(a.owner, "Pauta")) != 1 || a.repeating(a.owner, task).Rule != nil {
		t.Error("it repeats")
	}
}
