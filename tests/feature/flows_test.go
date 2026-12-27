package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

func encodedFlow(from string, dated bool, steps ...sdk.FlowStep) []string {
	return []string{sdk.EncodeFlow(sdk.Flow{From: from, Dated: dated, Steps: steps})}
}

// piece is a workflow with three steps: two working days of bia, three of caio, and one of whoever does the task.
func piece(a *agencyTeam) string {
	return a.newTemplate("flows", "Peça", url.Values{"steps": encodedFlow("", true,
		sdk.FlowStep{Title: "Texto", Person: a.member("bia"), Minutes: 180, Days: 2},
		sdk.FlowStep{Title: "Arte", Person: a.member("caio"), Minutes: 300, Days: 3},
		sdk.FlowStep{Title: "Publicação", Person: "doer", Minutes: 60, Days: 1},
	)})
}

// flowing is a team with a task that has the steps of piece, from a day on. bia and caio only see what is theirs.
func flowing(t *testing.T, start string) (a *agencyTeam, bia, caio *laraveltest.Client, task string) {
	t.Helper()
	a = newTeam(t)
	a.allowMembers("core.parties.read", "projects.read")
	bia, caio = a.limited("bia", "own_only"), a.limited("caio", "own_only")
	flow := piece(a)
	fields := a.filled(a.owner, tasksPath+"?new=1&start="+start+"&flow="+flow, url.Values{"title": {"Post"}})
	a.form(a.owner, http.MethodPost, tasksPath, fields).AssertProp("status", "The task was created.")

	return a, bia, caio, a.taskCalled("Post")
}

// assertSteps compares each step, such as "Arte 2030-01-09 2030-01-11 todo, waits for Texto".
func (a *agencyTeam) assertSteps(task string, want ...string) {
	a.t.Helper()
	got := []string{}
	for _, part := range a.parts(a.owner, task).List {
		said := strings.Join([]string{part.Title, part.Start, part.Due, part.Status}, " ")
		if part.Waits != nil {
			said += ", waits for " + part.Waits.Title
		}
		got = append(got, said)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		a.t.Errorf("got the steps\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestATaskWithAWorkflow(t *testing.T) {
	a, bia, caio, task := flowing(t, "2030-01-10") // A Thursday.
	a.assertValues(task, "due", "2030-01-17")
	a.assertSteps(task, "Texto 2030-01-10 2030-01-11 todo", "Arte 2030-01-14 2030-01-16 todo, waits for Texto", "Publicação 2030-01-17 2030-01-17 todo, waits for Arte")
	text, art, last := a.part(a.owner, task, "Texto"), a.part(a.owner, task, "Arte"), a.part(a.owner, task, "Publicação")
	if with := a.fact(a.owner, task, "projects.step.with"); len(with.People) != 1 {
		t.Errorf("got %+v for who has it", with)
	}

	// Only the first one has work. The other learns whom the step waits for, and nothing about the task.
	a.relay()
	a.assertNotices(bia, "assigned Texto")
	a.assertNotices(caio)
	a.open(caio, task).AssertNotFound()
	a.open(caio, text).AssertNotFound()
	step := a.open(caio, art).Prop[sdk.Step]("record.step")
	if step.Waits == nil || step.Waits.Title != "Texto" || len(step.Waits.People) != 1 || step.Frees || step.Before != nil {
		t.Errorf("got the step %+v", step)
	}
	a.setStatus(caio, art, "doing").AssertProp("errors.status", "It is not the turn of this step yet: the one before it is still open.")
	a.setStatus(a.owner, art, "done").AssertProp("errors.status", "It is not the turn of this step yet: the one before it is still open.")
	a.act(caio, art, sdk.StepFree, nil).AssertNotFound()
	if got := a.change(a.owner, tasksPath, "status", []string{art}, url.Values{"status": {"done"}}); got.Count != 0 || len(got.Left) != 1 {
		t.Errorf("got %+v for a change to a step that waits", got)
	}

	a.setStatus(bia, text, "done")
	a.assertSteps(task, "Texto 2030-01-10 2030-01-11 done", "Arte 2030-01-14 2030-01-16 todo", "Publicação 2030-01-17 2030-01-17 todo, waits for Arte")
	a.relay()
	a.assertNotices(caio, "assigned Arte")

	// Opening it again takes the turn back, with what the next one had begun.
	a.setStatus(caio, art, "doing")
	a.act(a.owner, text, "reopen", nil)
	a.assertSteps(task, "Texto 2030-01-10 2030-01-11 doing", "Arte 2030-01-14 2030-01-16 todo, waits for Texto", "Publicação 2030-01-17 2030-01-17 todo, waits for Arte")
	res := a.setStatus(a.owner, text, "done")
	res.AssertProp("offer.label", "Undo").AssertProp("status", "“Texto” is done. It is the turn of “Arte”, by caio.")
	a.accept(a.owner, res)
	a.assertSteps(task, "Texto 2030-01-10 2030-01-11 doing", "Arte 2030-01-14 2030-01-16 todo, waits for Texto", "Publicação 2030-01-17 2030-01-17 todo, waits for Arte")

	// The last one offers the end of the task.
	for _, one := range []string{text, art} {
		a.setStatus(a.owner, one, "done")
	}
	a.setStatus(a.owner, last, "done").AssertProp("offer.label", "Finish the main task")
}

func TestAWorkflowGoesBackAndAhead(t *testing.T) {
	a, bia, caio, task := flowing(t, "2030-01-07")
	text, art, last := a.part(a.owner, task, "Texto"), a.part(a.owner, task, "Arte"), a.part(a.owner, task, "Publicação")
	a.setStatus(bia, text, "done")
	a.relay()
	a.clear(bia)

	back := func(values url.Values) url.Values {
		all := url.Values{"to": {idIn(text)}, "why": {"Falta o preço"}, "due": {"2030-01-10"}}
		for name, value := range values {
			all[name] = value
		}

		return all
	}
	a.act(caio, art, sdk.StepBack, back(url.Values{"why": {" "}})).AssertProp("errors.why", "Say what has to change, in up to 500 characters.")
	a.act(caio, art, sdk.StepBack, back(url.Values{"due": {"2020-01-01"}})).AssertProp("errors.due", "Choose a date from today on.")
	a.act(caio, art, sdk.StepBack, back(url.Values{"to": {idIn(last)}})).AssertNotFound()
	a.act(caio, last, sdk.StepBack, back(nil)).AssertNotFound()
	a.act(caio, art, sdk.StepBack, back(nil)).AssertProp("status", "“Texto” is open again. Whoever does it was told, with the reason.").AssertPropMissing("offer.label")
	a.relay()
	if told := a.assertNotices(bia, "assigned Texto", "assigned Texto"); told[0].Lines[0].From != "Falta o preço" {
		t.Errorf("got %+v", told[0])
	}
	step := a.open(bia, text).Prop[sdk.Step]("record.step")
	if step.Back == nil || step.Back.Person != "caio" || step.Back.Why != "Falta o preço" {
		t.Errorf("got the step %+v", step)
	}
	steps := a.parts(a.owner, task)
	if steps.List[0].Due != "2030-01-10" || steps.List[1].Waits == nil || steps.Flow.Moves == nil || steps.Flow.Moves.Ends != "2030-01-16" {
		t.Errorf("got %+v, %+v", steps, steps.Flow.Moves)
	}

	// Nothing moves before someone says so.
	a.act(a.owner, task, sdk.DatesKeep, url.Values{"seen": {steps.Flow.Moves.Seen}})
	if steps = a.parts(a.owner, task); steps.Flow.Moves != nil || steps.List[1].Due != "2030-01-11" {
		t.Errorf("got %+v", steps)
	}

	a.act(a.owner, art, sdk.StepFree, nil).AssertProp("status", "“Arte” may start now.")
	a.setStatus(caio, art, "doing")
	step = a.open(a.owner, art).Prop[sdk.Step]("record.step")
	if !step.Freed || step.Waits == nil {
		t.Errorf("got the step %+v", step)
	}
	a.setStatus(caio, art, "done")
	if waits := a.parts(a.owner, task).List[2].Waits; waits == nil || waits.Title != "Texto" {
		t.Errorf("the last step waits for %+v", waits)
	}
	a.setStatus(bia, text, "done")
	if step := a.open(bia, text).Prop[sdk.Step]("record.step"); step.Back != nil {
		t.Errorf("a step that is done is still back: %+v", step)
	}
	a.assertSteps(task, "Texto "+a.parts(a.owner, task).List[0].Start+" 2030-01-10 done", "Arte 2030-01-09 2030-01-11 done", "Publicação 2030-01-14 2030-01-14 todo")
}

func TestWhoeverSeesOnlyTheirStepReturnsToTheOneBefore(t *testing.T) {
	a, bia, caio, task := flowing(t, "2030-01-07")
	text, art, last := a.part(a.owner, task, "Texto"), a.part(a.owner, task, "Arte"), a.part(a.owner, task, "Publicação")
	a.form(a.owner, http.MethodPatch, text, url.Values{"people": {a.member("owner")}})
	a.form(a.owner, http.MethodPatch, last, url.Values{"people": {a.member("bia")}})
	a.setStatus(a.owner, text, "done")
	a.setStatus(caio, art, "done")
	before := func(browser *laraveltest.Client) (titles []string) {
		for _, one := range a.open(browser, last).Prop[sdk.Step]("record.step").Before {
			titles = append(titles, one.Text)
		}

		return titles
	}
	if got := before(bia); len(got) != 1 || got[0] != "Arte, caio" {
		t.Errorf("whoever sees only the last step may return to %q", got)
	}
	if got := before(a.owner); len(got) != 2 {
		t.Errorf("whoever sees the task may return to %q", got)
	}
	values := url.Values{"to": {idIn(text)}, "why": {"x"}, "due": {"2030-01-10"}}
	a.act(bia, last, sdk.StepBack, values).AssertNotFound()
	a.act(a.owner, last, sdk.StepBack, values).AssertProp("status", "“Texto” is open again. Whoever does it was told, with the reason.")
}

func TestALateStepMovesTheNextOnes(t *testing.T) {
	a, bia, caio, task := flowing(t, "2030-01-07")
	text, art := a.part(a.owner, task, "Texto"), a.part(a.owner, task, "Arte")
	res := a.form(a.owner, http.MethodPatch, text, url.Values{"due": {"2030-01-11"}}) // From Tuesday to Friday.
	moves := res.Prop[sdk.Moves]("offer.moves")
	if len(moves.List) != 2 || moves.List[0] != (sdk.DateMove{Title: "Arte", From: "2030-01-11", To: "2030-01-16"}) || moves.Due != "2030-01-14" || moves.Ends != "2030-01-17" {
		t.Errorf("got the moves %+v", moves)
	}

	// What they accept is what they saw.
	a.form(a.owner, http.MethodPatch, text, url.Values{"due": {"2030-01-14"}})
	for _, action := range []string{sdk.DatesMove, sdk.DatesKeep} {
		a.act(a.owner, task, action, url.Values{"seen": {moves.Seen}}).AssertProp("status", "The steps changed meanwhile, and no date moved.").
			AssertProp("offer.moves.day", "2030-01-14")
	}
	if now := a.parts(a.owner, task).Flow.Moves; now == nil || now.Day != "2030-01-14" {
		t.Errorf("got the moves %+v", now)
	}
	res = a.form(a.owner, http.MethodPatch, text, url.Values{"due": {"2030-01-11"}})
	a.accept(a.owner, res).AssertProp("status", "2 due dates moved.")
	a.assertSteps(task, "Texto 2030-01-07 2030-01-11 todo", "Arte 2030-01-14 2030-01-16 todo, waits for Texto", "Publicação 2030-01-17 2030-01-17 todo, waits for Arte")
	a.assertValues(task, "due", "2030-01-17")

	// Whoever only does the step tells the person of the task.
	a.relay()
	a.clear(a.owner)
	a.form(bia, http.MethodPatch, text, url.Values{"due": {"2030-01-14"}}).AssertPropMissing("offer.label")
	a.relay()
	a.assertNotices(a.owner, "due Post")
	if a.parts(a.owner, task).Flow.Moves == nil {
		t.Error("nobody can see the new dates")
	}
	a.form(bia, http.MethodPatch, text, url.Values{"due": {"2030-01-10"}}) // The gap takes it.
	if moves := a.parts(a.owner, task).Flow.Moves; moves != nil {
		t.Errorf("got %+v without a delay", moves)
	}

	// One that waits is not late, and is in a group of its own.
	a.form(a.owner, http.MethodPatch, art, url.Values{"start": {"2020-01-06"}, "due": {"2020-01-07"}})
	row := a.open(caio, tasksPath).Prop[[]sdk.Row]("list.rows")[0]
	if row.Group != "waiting" || row.Waits == nil || row.Cells[2].Days != nil {
		t.Errorf("got %+v", row)
	}
}

func TestChangingTheStepsOfATask(t *testing.T) {
	a, _, _, task := flowing(t, "2030-01-07")
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Relatório"}})
	report := a.part(a.owner, task, "Relatório")
	a.act(a.owner, task, sdk.PartMove, url.Values{"part": {idIn(report)}, "before": {idIn(a.part(a.owner, task, "Texto"))}})
	a.assertSteps(task, "Relatório   todo", "Texto 2030-01-07 2030-01-08 todo, waits for Relatório", "Arte 2030-01-09 2030-01-11 todo, waits for Texto", "Publicação 2030-01-14 2030-01-14 todo, waits for Arte")
	a.act(a.owner, report, sdk.PartOut, nil)
	a.open(a.owner, report).AssertPropMissing("record.step")
	a.act(a.owner, report, sdk.PartInto, url.Values{"whole": {idIn(task)}})
	a.assertSteps(task, "Texto 2030-01-07 2030-01-08 todo", "Arte 2030-01-09 2030-01-11 todo, waits for Texto", "Publicação 2030-01-14 2030-01-14 todo, waits for Arte", "Relatório   todo, waits for Publicação")
	a.remove(a.owner, a.part(a.owner, task, "Texto"))
	a.relay()
	a.assertSteps(task, "Arte 2030-01-09 2030-01-11 todo", "Publicação 2030-01-14 2030-01-14 todo, waits for Arte", "Relatório   todo, waits for Publicação")

	// A copy has its own order, and every step at once finishes too.
	a.act(a.owner, task, "copy", nil)
	a.form(a.owner, http.MethodPost, task+"/copy", nil)
	copied := a.taskCalled("Copy of Post")
	a.assertSteps(copied, "Arte 2030-01-09 2030-01-11 todo", "Publicação 2030-01-14 2030-01-14 todo, waits for Arte", "Relatório   todo, waits for Publicação")
	a.act(a.owner, task, sdk.FinishAll, url.Values{"parts": {"1"}})
	a.assertSteps(task, "Arte 2030-01-09 2030-01-11 done", "Publicação 2030-01-14 2030-01-14 done", "Relatório   done")
}

func TestAWorkflowForATaskThatExists(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	a.join("caio", "Team member")
	flow := piece(a)
	task := a.newTask(a.owner, "Post", url.Values{"people": {a.member("owner")}, "start": {"2030-01-07"}, "due": {"2030-01-09"}})
	flows := a.parts(a.owner, task).Flows
	if len(flows) != 1 || flows[0].Ends != "2030-01-14" || flows[0].Steps[2].Who != "Ana" || flows[0].Steps[1].Due != "2030-01-11" {
		t.Fatalf("got the workflows %+v", flows)
	}
	a.act(a.owner, task, sdk.FlowUse, url.Values{"flow": {"x"}}).AssertProp("errors.flow", "Someone deleted this template. Choose another one.")
	a.act(a.owner, task, sdk.FlowUse, url.Values{"flow": {flow}}).AssertProp("status", "The task now has 3 steps.")
	a.assertValues(task, "due", "2030-01-14")
	a.assertParts(a.owner, task, "Texto", "Arte", "Publicação")
	a.act(a.owner, task, sdk.FlowUse, url.Values{"flow": {flow}}).AssertNotFound()
}

func TestATemplateFollowsAWorkflow(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	a.join("caio", "Team member")
	flow := piece(a)
	a.assertSummary("flows", "Peça: steps_count 3, hours 9, workdays 6")
	same := a.newTemplate("tasks", "Igual", url.Values{"flow": encodedFlow(flow, true)})
	other := a.newTemplate("tasks", "Outro", url.Values{"flow": encodedFlow(flow, true,
		sdk.FlowStep{Title: "Texto", Person: a.member("caio"), Minutes: 60, Days: 1},
		sdk.FlowStep{Title: "Publicação", Person: "doer", Minutes: 60, Days: 1},
	)})

	fields := a.filled(a.owner, templatesPath+"/flows/edit/"+flow, nil)
	fields["steps"] = encodedFlow("", false, sdk.FlowStep{Title: "Roteiro", Minutes: 60}, sdk.FlowStep{Title: "Vídeo", Minutes: 60})
	a.form(a.owner, http.MethodPut, templatesPath+"/flows/"+flow, fields).AssertPropMissing("errors.steps")
	begin := func(template, title string) string {
		t.Helper()
		form := a.filled(a.owner, tasksPath+"?new=1&start=2030-01-07&template="+template, url.Values{"title": {title}})
		a.form(a.owner, http.MethodPost, tasksPath, form).AssertProp("status", "The task was created.")

		return a.taskCalled(title)
	}
	a.assertParts(a.owner, begin(same, "Dois"), "Roteiro", "Vídeo")
	changed := begin(other, "Três")
	a.assertParts(a.owner, changed, "Texto", "Publicação")

	// What exists becomes a template that follows it too, and a project takes the steps along.
	a.act(a.owner, changed, "template_keep", url.Values{"name": {"Guardado"}})
	a.assertParts(a.owner, begin(a.templateNamed("tasks", "Guardado"), "Quatro"), "Texto", "Publicação")
	plan := sdk.EncodePlan(sdk.Plan{Tasks: []sdk.PlanTask{{ID: sdk.NewID(), Title: "Vídeo do mês", Due: 1, Template: same}}})
	project := a.newTemplate("projects", "Mês", url.Values{"plan": {plan}})
	form := a.filled(a.owner, projectsPath+"/new?start=2030-01-07&template="+project, url.Values{"name": {"Janeiro"}})
	a.form(a.owner, http.MethodPost, projectsPath, form)
	a.assertParts(a.owner, a.taskCalled("Vídeo do mês"), "Roteiro", "Vídeo")

	a.templateChange(http.MethodDelete, "flows", flow, "")
	a.assertParts(a.owner, begin(same, "Um"))
	a.assertParts(a.owner, changed, "Texto", "Publicação")
	few := a.filled(a.owner, templatesPath+"/flows/new", url.Values{"name": {"Curto"}, "steps": encodedFlow("", true, sdk.FlowStep{Title: "Só um"})})
	a.form(a.owner, http.MethodPost, templatesPath+"/flows", few).AssertProp("errors.steps", "A workflow needs at least two steps, each with a name.")
}
