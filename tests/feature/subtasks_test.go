package feature_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// parts reads the subtasks on the page of a task.
func (a *agencyTeam) parts(browser *laraveltest.Client, task string) sdk.Parts {
	a.t.Helper()
	for _, panel := range a.open(browser, task).Prop[[]sdk.Panel]("record.panels") {
		if panel.Kind == sdk.PanelParts {
			return *panel.Parts
		}
	}
	a.t.Fatalf("the page %s has no subtasks", task)

	return sdk.Parts{}
}

// part returns the path of a subtask.
func (a *agencyTeam) part(browser *laraveltest.Client, task, title string) string {
	a.t.Helper()
	for _, part := range a.parts(browser, task).List {
		if part.Title == title {
			return tasksPath + "/" + part.ID
		}
	}
	a.t.Fatalf("the task has no subtask %q", title)

	return ""
}

func (a *agencyTeam) assertParts(browser *laraveltest.Client, task string, want ...string) {
	a.t.Helper()
	got := []string{}
	for _, part := range a.parts(browser, task).List {
		got = append(got, part.Title)
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("got the subtasks %q, want %q", got, want)
	}
}

func (a *agencyTeam) act(browser *laraveltest.Client, task, action string, values url.Values) *webtest.Response {
	a.t.Helper()

	return a.form(browser, http.MethodPost, task+"/actions/"+action, values)
}

// field finds one field of the page of a task.
func (a *agencyTeam) field(browser *laraveltest.Client, task, name string) *sdk.Field {
	a.t.Helper()
	for _, field := range a.open(browser, task).Prop[[]sdk.Field]("fields") {
		if field.Name == name {
			return &field
		}
	}

	return nil
}

func (a *agencyTeam) setStatus(browser *laraveltest.Client, task, status string) *webtest.Response {
	a.t.Helper()

	return browser.From(a.url(task)).Put(a.url(task+"/status"), url.Values{"status": {status}})
}

func TestDividingATask(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	a.join("caio", "Team member")
	owner, bia, caio := a.member("owner"), a.member("bia"), a.member("caio")
	client := idIn(a.newClient(a.owner, "Padaria"))
	project := idIn(a.newProject(a.owner, "Site", url.Values{"client": {client}, "team": {bia}}))
	task := a.newTask(a.owner, "Lançamento", url.Values{"people": {owner}, "relation": {"project:" + project}, "due": {"2030-02-10"}, "hours": {"24"}})

	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Texto", "Arte", "Publicação"}}).AssertProp("status", "3 subtasks were created.")
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {" "}}).AssertProp("errors.titles", "Type the name of the task, with up to 160 characters.")
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": slices.Repeat([]string{"x"}, 48)}).AssertProp("errors.titles", "A task has at most 50 subtasks.")
	a.assertParts(a.owner, task, "Texto", "Arte", "Publicação")
	text, art, post := a.part(a.owner, task, "Texto"), a.part(a.owner, task, "Arte"), a.part(a.owner, task, "Publicação")

	a.act(a.owner, task, sdk.PartMove, url.Values{"part": {idIn(post)}, "before": {idIn(text)}})
	a.act(a.owner, task, sdk.PartMove, url.Values{"part": {idIn(text)}})
	a.assertParts(a.owner, task, "Publicação", "Arte", "Texto")
	a.act(a.owner, task, sdk.PartMove, url.Values{"part": {idIn(task)}}).AssertNotFound()

	// A part has the project of its task, nobody at first, and no parts of its own.
	page := a.open(a.owner, text).AssertProp("record.part_of.title", "Lançamento").AssertProp("record.part_of.id", idIn(task)).
		AssertProp("record.parent.title", "Site").AssertProp("record.goes", sdk.PartOut)
	for _, panel := range page.Prop[[]sdk.Panel]("record.panels") {
		if panel.Kind == sdk.PanelParts {
			t.Error("a subtask has subtasks")
		}
	}
	if a.field(a.owner, text, "relation") != nil || a.field(a.owner, text, "everyone") != nil {
		t.Error("a subtask may leave the project of its task")
	}
	a.act(a.owner, text, sdk.PartAdd, url.Values{"titles": {"x"}}).AssertNotFound()
	a.form(a.owner, http.MethodPatch, text, url.Values{"people": {caio}}).AssertPropMissing("record.x")
	if people := a.field(a.owner, text, "people").Value; len(people) != 0 {
		t.Errorf("someone out of the project does a subtask: %v", people)
	}

	// The hours of the task are the sum of its parts.
	a.form(a.owner, http.MethodPatch, text, url.Values{"hours": {"5"}, "people": {bia}, "due": {"2030-02-12"}})
	a.form(a.owner, http.MethodPatch, art, url.Values{"hours": {"6.5"}, "people": {bia, owner}, "due": {"2030-02-05"}, "start": {"2030-02-01"}})
	parts := a.parts(a.owner, task)
	if parts.Minutes != 690 || parts.Late != 1 || len(parts.People) != 2 || parts.List[1].Minutes != 390 {
		t.Errorf("got %+v", parts)
	}
	hours := a.field(a.owner, task, "hours")
	if hours.Kind != sdk.FieldShown || hours.Shown.Number != 690 || hours.Below.Key != "projects.task.hours_missing" ||
		hours.Below.Values["own"] != 24.0 || hours.Below.Values["rest"] != 12.5 {
		t.Errorf("got %+v, %+v", hours, hours.Below)
	}
	a.form(a.owner, http.MethodPatch, task, url.Values{"hours": {"99"}}) // It is not a field any more.
	a.act(a.owner, task, "keep_sum", nil)
	if hours = a.field(a.owner, task, "hours"); hours.Shown.Number != 690 || hours.Below != nil {
		t.Errorf("got %+v, %+v", hours, hours.Below)
	}
	if notice := a.field(a.owner, text, "due").Below; notice == nil || notice.Key != "projects.task.ends_after" {
		t.Errorf("got %+v for a subtask that ends too late", notice)
	}

	// A new due date leaves the parts alone, until someone asks.
	res := a.form(a.owner, http.MethodPatch, task, url.Values{"due": {"2030-02-13"}}).
		AssertProp("offer.label", "Also postpone the 2 open ones by 3 days")
	if due := a.parts(a.owner, task).List[1].Due; due != "2030-02-05" {
		t.Errorf("the subtask moved to %s by itself", due)
	}
	a.accept(a.owner, res).AssertProp("status", "2 subtasks have new due dates.").AssertPropMissing("offer.label")
	if part := a.parts(a.owner, task).List[1]; part.Due != "2030-02-08" || part.Start != "2030-02-04" {
		t.Errorf("got %s to %s", part.Start, part.Due)
	}

	// The parts follow their task to another client, and its name.
	a.form(a.owner, http.MethodPatch, task, url.Values{"title": {"Campanha"}, "relation": {"client:" + client}})
	a.open(a.owner, art).AssertProp("record.part_of.title", "Campanha").AssertPropMissing("record.parent")

	// The history of the task has what happened in the parts.
	var labels []string
	for _, panel := range a.open(a.owner, task).Prop[[]sdk.Panel]("record.panels") {
		for _, entry := range panel.Entries {
			if panel.Kind == sdk.PanelEvents && entry.Title == "Arte" {
				labels = append(labels, entry.Label)
			}
		}
	}
	for _, label := range []string{"changed_hours", "changed_people", "changed_due"} {
		if !slices.Contains(labels, "projects.activity."+label) {
			t.Errorf("the history has no %s of a subtask, only %v", label, labels)
		}
	}
}

// accept runs the change that a page offered.
func (a *agencyTeam) accept(browser *laraveltest.Client, res *webtest.Response) *webtest.Response {
	a.t.Helper()

	return a.form(browser, http.MethodPost, res.Prop[string]("offer.address"), res.Prop[url.Values]("offer.values"))
}

func TestFinishingATaskWithSubtasks(t *testing.T) {
	a := newProjectTeam(t)
	task := a.newTask(a.owner, "Campanha", url.Values{"people": {a.member("owner")}})
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Um", "Dois"}})
	one, two := a.part(a.owner, task, "Um"), a.part(a.owner, task, "Dois")

	a.setStatus(a.owner, one, "done").AssertProp("status", "Um: Done.").AssertPropMissing("offer.label")
	last := a.setStatus(a.owner, two, "done").AssertProp("status", "It was the last open subtask of “Campanha”.").
		AssertProp("offer.label", "Finish the main task")
	a.open(a.owner, task).AssertProp("record.status", "todo") // Never by itself.
	a.accept(a.owner, last)
	a.open(a.owner, task).AssertProp("record.status", "done")

	again := a.setStatus(a.owner, one, "doing").AssertProp("status", "“Campanha” is still finished.").AssertProp("offer.label", "Reopen the main task")
	a.open(a.owner, task).AssertProp("record.status", "done")
	a.accept(a.owner, again)
	a.open(a.owner, task).AssertProp("record.status", "doing")

	// Only the task, and then everything.
	a.setStatus(a.owner, task, "done")
	a.open(a.owner, one).AssertProp("record.status", "doing")
	a.setStatus(a.owner, task, "todo")
	a.act(a.owner, task, sdk.FinishAll, url.Values{"parts": {"1"}}).AssertProp("status", "“Campanha” and 1 subtask are finished.")
	a.open(a.owner, one).AssertProp("record.status", "done")

	// A board gets the same offer.
	a.setStatus(a.owner, task, "todo")
	a.setStatus(a.owner, one, "todo")
	moved := a.move(a.owner, one, url.Values{"status": {"done"}}, url.Values{"status": {"todo"}}).AssertOK().Body
	if !strings.Contains(moved, "Finish the main task") || !strings.Contains(moved, "It was the last open subtask of “Campanha”.") {
		t.Errorf("got %s", moved)
	}
}

func TestWhoSeesAndChangesASubtask(t *testing.T) {
	a := newProjectTeam(t)
	doer, helper, other := a.limited("bia", "assigned_records"), a.limited("caio", "own_only"), a.limited("davi", "assigned_accounts")
	bia, caio := a.member("bia"), a.member("caio")
	a.allowMembers("projects.read")
	task := a.newTask(a.owner, "Campanha", url.Values{"people": {bia}})
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Texto", "Arte"}})
	text, art := a.part(a.owner, task, "Texto"), a.part(a.owner, task, "Arte")
	a.form(a.owner, http.MethodPatch, text, url.Values{"people": {caio}})

	// Whoever does only a part learns the name of the task, and nothing else.
	a.assertTasks(helper, "", "Texto")
	a.open(helper, tasksPath).AssertProp("list.rows.0.part_of.title", "Campanha").AssertPropMissing("list.rows.0.part_of.id")
	a.open(helper, text).AssertProp("record.own", true).AssertProp("record.part_of.title", "Campanha").AssertPropMissing("record.part_of.id").
		AssertPropMissing("record.goes")
	a.open(helper, task).AssertNotFound()
	a.open(helper, art).AssertNotFound()
	a.form(helper, http.MethodPatch, text, url.Values{"due": {"2030-01-01"}, "people": {bia}}).AssertPropMissing("errors.due")
	if people := a.field(a.owner, text, "people").Value; !slices.Equal(people, []string{caio}) {
		t.Errorf("whoever does a subtask gave it to %v", people)
	}
	a.act(helper, task, sdk.PartAdd, url.Values{"titles": {"x"}}).AssertNotFound()
	a.act(helper, text, sdk.PartOut, nil).AssertNotFound()
	a.form(helper, http.MethodDelete, text, nil).AssertNotFound()
	a.setStatus(helper, text, "done").AssertProp("status", "Texto: Done.").AssertPropMissing("offer.label")

	// Whoever does the task divides it and changes every part, but does not choose who does them.
	a.act(doer, task, sdk.PartAdd, url.Values{"titles": {"Revisão"}}).AssertPropMissing("errors.titles")
	review := a.part(doer, task, "Revisão")
	if people := a.field(a.owner, review, "people").Value; !slices.Equal(people, []string{bia}) {
		t.Errorf("the new subtask is of %v", people)
	}
	if parts := a.parts(doer, task); parts.People != nil {
		t.Errorf("got the choices %v", parts.People)
	}
	a.setStatus(doer, art, "doing").AssertProp("status", "Arte: In progress.")
	a.act(doer, task, sdk.PartMove, url.Values{"part": {idIn(review)}, "before": {idIn(text)}})
	a.assertParts(doer, task, "Revisão", "Texto", "Arte")
	a.form(doer, http.MethodDelete, art, nil).AssertNotFound()

	for _, path := range []string{task, text, art} {
		a.open(other, path).AssertNotFound()
	}
	a.act(other, task, sdk.FinishAll, url.Values{"parts": {"1"}}).AssertNotFound()
	other.Get(a.url(task + "/wholes")).AssertNotFound()
	doer.Get(a.url(task + "/wholes")).AssertNotFound()

	// Whoever may see the task sees its parts, and reads them.
	a.form(a.owner, http.MethodPatch, task, url.Values{"everyone": {"1"}})
	a.open(other, art).AssertProp("record.part_of.id", idIn(task)).AssertPropMissing("record.own")
	a.setStatus(other, art, "done").AssertNotFound()
	a.act(other, task, sdk.PartAdd, url.Values{"titles": {"x"}}).AssertNotFound()

	b := newProjectTeam(t)
	b.open(b.owner, text).AssertNotFound()
	mine := b.newTask(b.owner, "Dela", nil)
	b.act(b.owner, mine, sdk.PartInto, url.Values{"whole": {idIn(task)}}).AssertNotFound()
}

func TestMovingTasksInAndOut(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	owner, bia := a.member("owner"), a.member("bia")
	project := idIn(a.newProject(a.owner, "Site", nil))
	task := a.newTask(a.owner, "Campanha", url.Values{"relation": {"project:" + project}})
	loose := a.newTask(a.owner, "Banner", url.Values{"people": {owner}, "everyone": {"1"}})
	hers := a.newTask(a.owner, "Da Bia", url.Values{"people": {bia}})

	var found struct {
		Options []struct {
			ID, Title, Detail, Why string
			Moves                  bool
		} `json:"options"`
	}
	search := func(task, words string) {
		t.Helper()
		found.Options = nil
		res := a.owner.Get(a.url(task + "/wholes?search=" + url.QueryEscape(words))).AssertOK()
		if err := json.Unmarshal([]byte(res.Body), &found); err != nil {
			t.Fatal(err)
		}
	}
	search(loose, "site")
	if len(found.Options) != 1 || found.Options[0].ID != idIn(task) || found.Options[0].Detail != "Site" || !found.Options[0].Moves || found.Options[0].Why != "" {
		t.Errorf("got %+v", found.Options)
	}
	search(hers, "campa")
	if len(found.Options) != 1 || !strings.Contains(found.Options[0].Why, "bia") {
		t.Errorf("got %+v", found.Options)
	}
	a.act(a.owner, hers, sdk.PartInto, url.Values{"whole": {idIn(task)}}).
		AssertProp("errors.whole", "Someone who does this task is not in the team of that project. Add them to it, or change the assignee first.")

	a.act(a.owner, loose, sdk.PartInto, url.Values{"whole": {idIn(task)}}).AssertProp("status", "“Banner” is a subtask of “Campanha” now.")
	a.assertParts(a.owner, task, "Banner")
	a.open(a.owner, loose).AssertProp("record.parent.title", "Site")
	search(hers, "")
	if len(found.Options) != 1 { // Not the subtask, nor itself.
		t.Errorf("got %+v", found.Options)
	}
	// One level, no circles, and nothing inside a finished task.
	a.act(a.owner, hers, sdk.PartInto, url.Values{"whole": {idIn(loose)}}).AssertNotFound()
	a.act(a.owner, task, sdk.PartInto, url.Values{"whole": {idIn(hers)}}).AssertNotFound()
	a.act(a.owner, hers, sdk.PartInto, url.Values{"whole": {idIn(hers)}}).AssertNotFound()

	a.act(a.owner, loose, sdk.PartOut, nil).AssertProp("status", "“Banner” is a task of its own now.")
	a.open(a.owner, loose).AssertPropMissing("record.part_of").AssertProp("record.parent.title", "Site")
	a.setStatus(a.owner, task, "done")
	a.act(a.owner, loose, sdk.PartInto, url.Values{"whole": {idIn(task)}}).AssertNotFound()

	// An item of a checklist becomes a part, with all that it says.
	list, item, finished := sdk.NewID(), sdk.NewID(), sdk.NewID()
	long := strings.Repeat("palavra ", 24)
	for _, change := range []string{
		`{"op":"list_add","list":"` + list + `","name":"Revisão"}`,
		`{"op":"item_add","list":"` + list + `","items":[{"id":"` + item + `","text":"` + long + `"},{"id":"` + finished + `","text":"Feito"}]}`,
		`{"op":"item_check","item":"` + finished + `","on":true}`,
	} {
		a.act(a.owner, hers, "checklist", url.Values{"change": {change}}).AssertPropMissing("errors.checklist")
	}
	a.act(a.owner, hers, sdk.PartFrom, url.Values{"item": {item}}).AssertPropMissing("errors.titles")
	a.act(a.owner, hers, sdk.PartFrom, url.Values{"item": {finished}}).AssertProp("status", "“Feito” is a subtask now. Who does it and its due date are missing.")
	a.act(a.owner, hers, sdk.PartFrom, url.Values{"item": {finished}}).AssertNotFound()
	parts := a.parts(a.owner, hers).List
	if len(parts) != 2 || len([]rune(parts[0].Title)) > 160 || parts[1].Status != "done" {
		t.Fatalf("got %+v", parts)
	}
	if about := a.field(a.owner, tasksPath+"/"+parts[0].ID, "description").Value; len(about) != 1 || !strings.Contains(about[0], strings.TrimSpace(long)) {
		t.Errorf("the rest of the text is gone: %q", about)
	}
}

func TestListsWithSubtasks(t *testing.T) {
	a := newProjectTeam(t)
	owner := a.member("owner")
	project := a.newProject(a.owner, "Site", nil)
	task := a.newTask(a.owner, "Campanha", url.Values{"relation": {"project:" + idIn(project)}, "people": {owner}, "hours": {"4"}})
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Texto", "Arte"}})
	text, art := a.part(a.owner, task, "Texto"), a.part(a.owner, task, "Arte")
	a.form(a.owner, http.MethodPatch, text, url.Values{"people": {owner}, "due": {daysFromNow(3)}, "hours": {"2"}, "tags": {"Blog"}})
	a.newTask(a.owner, "Outra", url.Values{"people": {owner}})

	// What a person has to do has each part on a line. The list of all has them inside.
	a.assertTasks(a.owner, "", "Texto", "Campanha", "Outra")
	a.open(a.owner, tasksPath).AssertPropMissing("list.nested").AssertProp("list.rows.0.part_of.id", idIn(task)).AssertPropCount("list.rows.1.parts", 2)
	a.assertTasks(a.owner, "?tab=all", "Campanha", "Outra")
	a.open(a.owner, tasksPath+"?tab=all").AssertProp("list.nested", true).AssertProp("list.total", 4).AssertProp("list.parts", 2).
		AssertPropCount("list.rows.0.parts", 2).AssertProp("list.rows.0.parts.0.cells.0.kind", "status")
	a.assertTasks(a.owner, "?tab=all&search=blog", "Texto") // Alone, because its task does not match.
	a.assertTasks(a.owner, "?tab=all&level=part", "Texto", "Arte")
	a.assertTasks(a.owner, "?tab=all&level=main", "Campanha", "Outra")
	// A part that the filter leaves out only counts, and has no cells to show.
	a.open(a.owner, tasksPath+"?tab=all&people="+owner).AssertProp("list.total", 3).AssertPropCount("list.rows.0.parts", 2).
		AssertProp("list.rows.0.parts.0.cells.0.kind", "status").AssertPropCount("list.rows.0.parts.1.cells", 0)
	if ids := a.ids(a.owner, tasksPath+"/ids?tab=all"); len(ids) != 4 {
		t.Errorf("got %d records to choose", len(ids))
	}
	a.open(a.owner, project+"?tab=tasks").AssertPropCount("children.list.rows", 1).AssertProp("children.list.rows.0.title", "Campanha")
	a.open(a.owner, project).AssertProp("record.panels.0.total", 1)
	a.assertCards(a.owner, tasksPath+"?tab=all&view=board", "Arte todo", "Campanha todo", "Outra todo", "Texto todo")

	// Each hour is there once.
	res := a.owner.Post(a.url(tasksPath+"/bulk-export"), url.Values{"ids": {strings.Join([]string{idIn(art), idIn(text), idIn(task)}, ",")}, "format": {"csv"}}).AssertOK()
	body := res.Body
	if strings.Count(body, "Texto") != 1 || strings.Index(body, "Campanha") > strings.Index(body, "Arte") {
		t.Errorf("the export is out of order: %s", body)
	}

	// Many at once, also a task together with its parts.
	pages := []string{task, text, art}
	res = a.bulk(a.owner, tasksPath, "status", pages[:1], url.Values{"status": {"done"}}, map[string]any{"check": true})
	if notice := answerOf(t, res).Notice; notice != "1 of them has open subtasks, which stay open." {
		t.Errorf("got %q", notice)
	}
	res = a.bulk(a.owner, tasksPath, "delete", pages[:2], nil, map[string]any{"check": true})
	if answer := answerOf(t, res); answer.Notice != "1 subtask of theirs is deleted too." || answer.Count != 2 {
		t.Errorf("got %+v", answer)
	}

	a.form(a.owner, http.MethodPost, task+"/copy", nil).AssertProp("status", "The task was copied with 2 subtasks: “Copy of Campanha”.")
	assertChanged(t, answerOf(t, a.bulk(a.owner, tasksPath, "delete", pages, nil, map[string]any{"confirm": 3})), 3, "")
	a.assertTasks(a.owner, "?tab=all", "Outra", "Copy of Campanha")

	copied := tasksPath + "/" + a.open(a.owner, tasksPath+"?tab=all").Prop[string]("list.rows.1.id")
	a.assertParts(a.owner, copied, "Texto", "Arte")
	part := a.part(a.owner, copied, "Arte")
	a.form(a.owner, http.MethodDelete, part, nil).AssertProp("status", "The task “Arte” was deleted.")
	a.assertParts(a.owner, copied, "Texto")
	a.form(a.owner, http.MethodDelete, copied, nil).AssertProp("status", "The task “Copy of Campanha” and its subtask were deleted.")
	a.assertTasks(a.owner, "?tab=all", "Outra")

	// The copy of a project has the parts of its tasks, as many days later.
	whole := a.newTask(a.owner, "Com partes", url.Values{"relation": {"project:" + idIn(project)}, "due": {"2030-01-10"}})
	a.act(a.owner, whole, sdk.PartAdd, url.Values{"titles": {"Parte"}})
	a.form(a.owner, http.MethodPatch, a.part(a.owner, whole, "Parte"), url.Values{"due": {"2030-01-08"}})
	a.form(a.owner, http.MethodPatch, project, url.Values{"start": {"2030-01-01"}})
	a.form(a.owner, http.MethodPut, project, url.Values{"name": {"Site"}, "status": {"active"}, "lead": {owner}, "start": {"2030-01-01"}, "tab_tasks": {"1"}})
	fields := url.Values{}
	for _, field := range a.open(a.owner, project+"/copy").Prop[[]named]("fields") {
		fields[field.Name] = field.Value
	}
	if len(fields["tasks"]) != 1 {
		t.Fatalf("got the tasks %q", fields["tasks"])
	}
	fields.Set("start", "2030-01-11")
	other := a.form(a.owner, http.MethodPost, project+"/copy", fields).AssertInertia("Record").Prop[string]("id")
	inside := a.open(a.owner, projectsPath+"/"+other+"?tab=tasks").AssertPropCount("children.list.rows", 1).Prop[string]("children.list.rows.0.id")
	if parts := a.parts(a.owner, tasksPath+"/"+inside).List; len(parts) != 1 || parts[0].Due != "2030-01-18" || parts[0].Status != "todo" {
		t.Errorf("got the subtasks %+v", parts)
	}
}
