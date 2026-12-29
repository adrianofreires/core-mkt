package feature_test

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/automations"
	"github.com/adrianofreires/core-mkt/sdk"
)

func TestCancellingATaskKeepsItsHours(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	a.allowMembers("projects.read") // They do their own tasks, and change no other.
	project := a.newProject(a.owner, "Site", url.Values{"team": {a.member("bia")}})
	in := "project:" + idIn(project)
	task := a.newTask(a.owner, "Banner", url.Values{"relation": {in}, "people": {a.member("bia")}, "due": {daysFromNow(-3)}})
	a.setStatus(a.owner, a.newTask(a.owner, "Texto", url.Values{"relation": {in}}), "done")
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Arte", "Revisão"}})
	art, review := a.part(a.owner, task, "Arte"), a.part(a.owner, task, "Revisão")
	a.setStatus(a.owner, art, "done")
	a.spend(bia, task, 90, nil).AssertProp("hours.spent", 90)
	a.relay()
	a.clear(bia)

	// Doing the work is not enough to cancel it, neither by the button nor by the status.
	a.open(bia, task).AssertPropMissing("cancels")
	a.act(bia, task, sdk.Cancel, nil).AssertNotFound()
	a.setStatus(bia, task, "cancelled")
	a.open(bia, task).AssertProp("record.status", "todo")
	a.act(a.owner, task, sdk.Cancel, url.Values{"why": {strings.Repeat("á", 501)}}).AssertProp("errors.why", "Write the reason in up to 500 characters.")

	a.open(a.owner, task).AssertProp("cancels", true)
	a.act(a.owner, task, sdk.Cancel, url.Values{"why": {" O cliente desistiu "}}).
		AssertProp("status", "“Banner” and 1 subtask are cancelled. The hours stay.")
	a.open(bia, task).AssertProp("record.status", "cancelled").AssertProp("hours.spent", 90)
	if why := a.fact(bia, task, "projects.task.cancel_reason"); why.Text != "O cliente desistiu" {
		t.Errorf("got the reason %+v", why)
	}
	a.open(a.owner, art).AssertProp("record.status", "done")
	a.open(a.owner, review).AssertProp("record.status", "cancelled")
	a.relay()
	if told := a.assertNotices(bia, "status Banner", "assigned Banner", "assigned Site"); told[0].Lines[0].Label == "" {
		t.Errorf("got %+v", told[0])
	}
	a.act(a.owner, task, sdk.Cancel, nil) // Again changes nothing.

	// It leaves the lists of what is open, is not late, and is no part of the progress.
	a.assertTasks(a.owner, "?tab=all")
	a.assertTasks(a.owner, "?tab=all&status=cancelled", "Banner")
	for _, panel := range a.open(a.owner, project).Prop[[]sdk.Panel]("record.panels") {
		if panel.Kind != sdk.PanelNumbers {
			continue
		}
		got := []int64{panel.Done, panel.Total}
		for _, number := range panel.Numbers {
			got = append(got, number.Value)
		}
		if !slices.Equal(got, []int64{1, 1, 1, 0, 1, 0, 1}) {
			t.Errorf("got the numbers %v", got)
		}
	}

	// Whoever does it opens it again, with its hours and without the old reason.
	a.act(bia, task, "reopen", nil)
	a.open(bia, task).AssertProp("record.status", "doing").AssertProp("hours.spent", 90)
	if why := a.fact(bia, task, "projects.task.cancel_reason"); why.Text != "" {
		t.Errorf("still has the reason %+v", why)
	}
}

func TestCancellingManyTasks(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	a.allowMembers("projects.read")
	first := a.newTask(a.owner, "Um", url.Values{"people": {a.member("bia")}})
	second, closed := a.newTask(a.owner, "Dois", nil), a.newTask(a.owner, "Pronta", nil)
	a.setStatus(a.owner, closed, "done")
	a.bulk(bia, tasksPath, sdk.Cancel, []string{first}, nil, nil).AssertNotFound()
	got := a.change(a.owner, tasksPath, sdk.Cancel, []string{first, second, closed}, url.Values{"why": {"Sem verba"}})
	if got.Count != 2 {
		t.Errorf("got %+v", got)
	}
	for _, task := range []string{first, second} {
		a.open(a.owner, task).AssertProp("record.status", "cancelled")
	}
	a.open(a.owner, closed).AssertProp("record.status", "done")
	if why := a.fact(a.owner, second, "projects.task.cancel_reason"); why.Text != "Sem verba" {
		t.Errorf("got the reason %+v", why)
	}
}

func TestCancellingAStepPassesTheTurn(t *testing.T) {
	a, _, caio, task := flowing(t, "2030-01-07")
	text, art := a.part(a.owner, task, "Texto"), a.part(a.owner, task, "Arte")
	a.act(a.owner, text, sdk.Cancel, nil)
	a.assertSteps(task, "Texto 2030-01-07 2030-01-08 cancelled", "Arte 2030-01-09 2030-01-11 todo", "Publicação 2030-01-14 2030-01-14 todo, waits for Arte")
	a.relay()
	a.assertNotices(caio, "assigned Arte")

	// A step that waits can be cancelled too, and the one after it does not wait for it.
	a.act(a.owner, text, "reopen", nil)
	a.act(a.owner, art, sdk.Cancel, nil)
	a.open(a.owner, art).AssertProp("record.status", "cancelled")
	step := a.open(a.owner, a.part(a.owner, task, "Publicação")).Prop[sdk.Step]("record.step")
	if step.Waits == nil || step.Waits.Title != "Texto" {
		t.Errorf("got the step %+v", step)
	}
	a.act(a.owner, task, sdk.Cancel, nil)
	a.open(a.owner, task).AssertProp("record.status", "cancelled")
	for _, part := range a.parts(a.owner, task).List {
		if part.Status != "cancelled" || part.Waits != nil {
			t.Errorf("got the step %+v", part)
		}
	}
}

func TestCancellingATaskThatRepeats(t *testing.T) {
	a := newProjectTeam(t)
	due := url.Values{"due": {"2030-01-31"}}
	once, ended := a.newTask(a.owner, "Uma vez", due), a.newTask(a.owner, "Todas", due)
	a.act(a.owner, once, sdk.RepeatSet, every(sdk.RepeatMonth, "Uma vez", nil))
	a.act(a.owner, ended, sdk.RepeatSet, every(sdk.RepeatMonth, "Todas", nil))
	a.act(a.owner, once, sdk.Cancel, nil)
	a.act(a.owner, ended, sdk.Cancel, url.Values{"ends": {"1"}})
	a.agenda(moment("2030-03-01", "12:00"))
	if born := a.titled(a.owner, "Uma vez"); len(born) < 2 {
		t.Errorf("the next one did not come: %q", born)
	}
	if born := a.titled(a.owner, "Todas"); len(born) != 1 {
		t.Errorf("it still repeats: %q", born)
	}
}

func TestTheClientSeesACancelledTaskAsEnded(t *testing.T) {
	a := newWorkTeam(t)
	client := a.newClient(a.owner, "Aurora")
	project := a.newProject(a.owner, "Summer", url.Values{"client": {idIn(client)}})
	in := url.Values{"relation": {"project:" + idIn(project)}}
	task, other := a.newTask(a.owner, "Carousel", in), a.newTask(a.owner, "Video", in)
	a.shows(project, task, other)
	marina, _ := a.works(client, "Marina")
	a.act(a.owner, task, sdk.Cancel, url.Values{"why": {"Hidden reason"}})
	page := a.open(marina, clientPage(task)).AssertOK()
	if strings.Contains(page.Body, "Hidden reason") {
		t.Error("the client reads the reason")
	}
	a.open(marina, portalProjects).AssertProp("list.items.0.total", float64(1)).AssertProp("list.items.0.done", float64(0))
	a.assertItems(marina, portalTasks, "list.items", "Video")
	a.assertItems(marina, portalTasks+"?done=1", "list.items", "Carousel")
}

func TestTheDateThatATaskHadAtFirst(t *testing.T) {
	a := newProjectTeam(t)
	task := a.newTask(a.owner, "Arte", nil)
	first := func() sdk.Cell { return a.fact(a.owner, task, "projects.task.first_due") }
	a.patch(a.owner, task, url.Values{"due": {"2030-01-10"}}) // The first one is no change of a date.
	if got := first(); got.Text != "" {
		t.Errorf("got %+v", got)
	}
	a.patch(a.owner, task, url.Values{"due": {"2030-01-14"}})
	a.patch(a.owner, task, url.Values{"due": {"2030-01-20"}})
	if got := first(); got.Text != "2030-01-10" || got.Mark == nil || got.Mark.Count != 10 || got.Mark.Label != "projects.task.due_later" {
		t.Errorf("got %+v", got)
	}
	if below := a.field(a.owner, task, "due").Below; below == nil || below.Key != "projects.task.due_was" { // Next to the date.
		t.Errorf("got %+v", below)
	}
	a.patch(a.owner, task, url.Values{"due": {"2030-01-08"}})
	if got := first(); got.Mark == nil || got.Mark.Count != 2 || got.Mark.Label != "projects.task.due_earlier" {
		t.Errorf("got %+v", got)
	}
	a.patch(a.owner, task, url.Values{"due": {"2030-01-10"}})
	if got := first(); got.Text != "" {
		t.Errorf("got %+v", got)
	}
}

func TestARuleTellsOfHoursOverTheEstimate(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	task := a.newTask(a.owner, "Arte", url.Values{"people": {a.member("bia")}, "hours": {"1"}})
	free := a.newTask(a.owner, "Sem estimativa", nil)
	a.spend(bia, task, 60, nil)
	a.spend(a.owner, free, 600, nil)
	a.turn(ruleHours, true)
	a.agenda(moment("2030-01-07", "09:00"))
	a.assertRuled(a.owner) // All of the estimate is not over it.

	a.spend(bia, task, 1, nil)
	a.agenda(moment("2030-01-08", "09:00"))
	a.assertRuled(a.owner, "hours 1: Arte")
	a.assertRuled(bia)
	a.spend(bia, task, 30, nil)
	a.agenda(moment("2030-01-09", "09:00"))
	a.assertRuled(a.owner, "hours 1: Arte")

	// Another estimate is news, once the hours pass it too, and whoever does the task hears of it when the agency wants.
	a.patch(a.owner, task, url.Values{"hours": {"2"}})
	a.choose(ruleHours, func(s *automations.Settings) { s.To = append(s.To, "who") }).AssertPropMissing("errors.to")
	a.agenda(moment("2030-01-10", "09:00"))
	a.assertRuled(a.owner, "hours 1: Arte")
	a.spend(bia, task, 60, nil)
	a.agenda(moment("2030-01-11", "09:00"))
	a.assertRuled(a.owner, "hours 1: Arte", "hours 1: Arte")
	a.assertRuled(bia, "hours 1: Arte")

	// The hours of a subtask are of its task, and one that somebody closed is past.
	whole := a.newTask(a.owner, "Site", nil)
	a.act(a.owner, whole, sdk.PartAdd, url.Values{"titles": {"Texto"}})
	part := a.part(a.owner, whole, "Texto")
	a.patch(a.owner, part, url.Values{"hours": {"1"}})
	a.spend(a.owner, part, 90, nil)
	if preview := a.preview(ruleHours); len(preview.People) == 0 {
		t.Errorf("got %+v", preview)
	}
	a.act(a.owner, whole, sdk.Cancel, nil)
	a.act(a.owner, task, sdk.Cancel, nil)
	if preview := a.preview(ruleHours); len(preview.People) != 0 {
		t.Errorf("got %+v", preview)
	}
}
