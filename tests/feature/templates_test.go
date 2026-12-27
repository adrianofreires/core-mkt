package feature_test

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const templatesPath = projectsPath + "-templates"

func (a *agencyTeam) templates(shelf string) []sdk.Template {
	a.t.Helper()

	return a.open(a.owner, templatesPath+"?shelf="+shelf).AssertInertia("Templates").Prop[[]sdk.Template]("list")
}

// filled are the fields of a form as they come, with some of them changed.
func (a *agencyTeam) filled(browser *laraveltest.Client, path string, more url.Values) url.Values {
	a.t.Helper()
	fields := url.Values{}
	prop := "fields"
	if strings.Contains(path, "new=1") {
		prop = "form"
	}
	for _, field := range a.open(browser, path).AssertOK().Prop[[]sdk.Field](prop) {
		fields[field.Name] = field.Value
	}
	for name, values := range more {
		fields[name] = values
	}

	return fields
}

// newTemplate creates a template and returns its ID.
func (a *agencyTeam) newTemplate(shelf, name string, more url.Values) string {
	a.t.Helper()
	fields := a.filled(a.owner, templatesPath+"/"+shelf+"/new", more)
	fields.Set("name", name)
	a.form(a.owner, http.MethodPost, templatesPath+"/"+shelf, fields).AssertProp("status", "The template “"+name+"” was saved. What exists did not change.")

	return a.templateNamed(shelf, name)
}

func (a *agencyTeam) templateNamed(shelf, name string) string {
	a.t.Helper()
	for _, one := range a.templates(shelf) {
		if one.Name == name {
			return one.ID
		}
	}
	a.t.Fatalf("no template of %s is called %q", shelf, name)

	return ""
}

// summary is what the list says of each template, such as "Post: hours 2, due 3".
func (a *agencyTeam) summary(shelf string) (all []string) {
	a.t.Helper()
	for _, one := range a.templates(shelf) {
		said := []string{}
		for _, notice := range one.Details {
			value := notice.Values["count"]
			if value == nil {
				value = notice.Values["hours"]
			}
			switch count := value.(type) {
			case float64:
				value = strconv.FormatFloat(count, 'f', -1, 64)
			}
			said = append(said, strings.TrimPrefix(notice.Key, "projects.template.")+" "+value.(string))
		}
		all = append(all, one.Name+": "+strings.Join(said, ", "))
	}

	return all
}

func (a *agencyTeam) assertSummary(shelf string, want ...string) {
	a.t.Helper()
	if got := a.summary(shelf); !slices.Equal(got, want) {
		a.t.Errorf("got the %s\n%s\nwant\n%s", shelf, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func (a *agencyTeam) templateChange(method, shelf, id, more string) *webtest.Response {
	a.t.Helper()
	path := a.url(templatesPath + "/" + shelf + "/" + id + more)
	if method == http.MethodDelete {
		return a.owner.From(a.url(templatesPath)).Delete(path)
	}

	return a.owner.From(a.url(templatesPath)).Post(path, nil)
}

// lists are the checklists of a page, such as "Revisar: Links, Textos".
func (a *agencyTeam) lists(record string) (all []string) {
	a.t.Helper()
	for _, panel := range a.open(a.owner, record).Prop[[]sdk.Panel]("record.panels") {
		for _, list := range panel.Checklists {
			texts := []string{}
			for _, item := range list.Items {
				texts = append(texts, item.Text)
			}
			all = append(all, list.Name+": "+strings.Join(texts, ", "))
		}
	}

	return all
}

func (a *agencyTeam) taskCalled(title string) string {
	a.t.Helper()
	for _, row := range a.open(a.owner, tasksPath+"?status=&tab=all&search="+url.QueryEscape(title)).Prop[[]taskRow]("list.rows") {
		if row.Title == title {
			return tasksPath + "/" + row.ID
		}
	}
	a.t.Fatalf("no task is called %q", title)

	return ""
}

func (a *agencyTeam) valueOf(record, name string) string {
	a.t.Helper()
	field := a.field(a.owner, record, name)
	if field == nil {
		return "no field"
	}

	return strings.Join(field.Value, " ")
}

func (a *agencyTeam) assertValues(record string, want ...string) {
	a.t.Helper()
	for pair := range slices.Chunk(want, 2) {
		if got := a.valueOf(record, pair[0]); got != pair[1] {
			a.t.Errorf("%s: got %q, want %q", pair[0], got, pair[1])
		}
	}
}

func review(a *agencyTeam) string {
	return a.newTemplate("checklists", "Revisar", url.Values{"items": {sdk.EncodeRow("Links", ""), sdk.EncodeRow("Textos", "Com calma"), sdk.EncodeRow("", "")}, "on": {"task", "project"}})
}

func TestTheLibraryOfTemplates(t *testing.T) {
	a := newProjectTeam(t)
	checklist := review(a)
	a.newTemplate("tasks", "Post", url.Values{
		"hours": {"2"}, "days": {"3"}, "checks": {sdk.EncodeRow(checklist)}, "pieces": pieces("instagram", "4"),
		"parts": {sdk.EncodeRow("Texto", "1"), sdk.EncodeRow("Arte", "")},
	})
	a.assertSummary("checklists", "Revisar: items 2")
	a.assertSummary("tasks", "Post: hours 2, due 3, pieces 4, parts 2, checklists 1")
	a.assertSummary("projects")
	if list := a.templates("checklists"); !slices.Equal(list[0].Users, []string{"Post"}) {
		t.Errorf("the checklist is in %q", list[0].Users)
	}

	empty := a.filled(a.owner, templatesPath+"/checklists/new", url.Values{"name": {"Vazio"}, "on": {"task"}})
	a.form(a.owner, http.MethodPost, templatesPath+"/checklists", empty).AssertProp("errors.items", "Add at least one item.")
	again := a.filled(a.owner, templatesPath+"/tasks/new", url.Values{"name": {" post "}})
	a.form(a.owner, http.MethodPost, templatesPath+"/tasks", again).AssertProp("errors.name", "There is already a template with this name.")

	edit := templatesPath + "/checklists/edit/" + checklist
	changed := a.filled(a.owner, edit, url.Values{"name": {"Revisão"}})
	stale := a.filled(a.owner, edit, url.Values{"name": {"Outra"}})
	a.form(a.owner, http.MethodPut, templatesPath+"/checklists/"+checklist, changed).AssertPropMissing("errors.form")
	a.form(a.owner, http.MethodPut, templatesPath+"/checklists/"+checklist, stale).
		AssertProp("errors.form", "Someone else changed this template meanwhile. Reload the page and do it again.")

	a.templateChange(http.MethodPost, "checklists", checklist, "/copy").AssertProp("status", "“Copy of Revisão” was created.")
	a.templateChange(http.MethodPost, "checklists", checklist, "/copy").AssertProp("status", "“Copy of Revisão (2)” was created.")
	a.templateChange(http.MethodDelete, "checklists", checklist, "").AssertProp("status", "The template “Revisão” was deleted.")
	a.templateChange(http.MethodDelete, "checklists", checklist, "").AssertNotFound()
	a.assertSummary("checklists", "Copy of Revisão: items 2", "Copy of Revisão (2): items 2")
	a.assertSummary("tasks", "Post: hours 2, due 3, pieces 4, parts 2")

	// The kind of a template is part of its address.
	a.open(a.owner, templatesPath+"/projects/edit/"+a.templateNamed("tasks", "Post")).AssertNotFound()
	a.open(a.owner, templatesPath+"/others/new").AssertNotFound()
}

func TestOnlyWhoManagesTheTemplatesChangesThem(t *testing.T) {
	a := newProjectTeam(t)
	post := a.newTemplate("tasks", "Post", nil)
	ana := a.limited("ana", "assigned_accounts")
	for _, path := range []string{templatesPath, templatesPath + "/tasks/new", templatesPath + "/tasks/edit/" + post} {
		a.open(ana, path).AssertNotFound()
	}
	a.form(ana, http.MethodPost, templatesPath+"/tasks", url.Values{"name": {"Outro"}}).AssertNotFound()
	a.form(ana, http.MethodPut, templatesPath+"/tasks/"+post, url.Values{"name": {"Outro"}}).AssertNotFound()
	ana.From(a.url(tasksPath)).Delete(a.url(templatesPath + "/tasks/" + post)).AssertNotFound()
	ana.From(a.url(tasksPath)).Post(a.url(templatesPath+"/tasks/"+post+"/copy"), nil).AssertNotFound()
	own := a.newTask(ana, "Minha", url.Values{"people": {a.member("ana")}})
	a.act(ana, own, sdk.TemplateKeep, url.Values{"name": {"Minha"}}).AssertNotFound()
	if a.open(ana, own).Prop[map[string]any]("record")["keeping"] != nil {
		t.Error("the page offers to save the task as a template")
	}
	a.assertSummary("tasks", "Post: due 3")

	// But they use it. A task starts today.
	if fields := a.filled(ana, tasksPath+"?new=1&template="+post, nil); fields.Get("title") != "Post" || fields.Get("start") == "" || fields.Get("due") <= fields.Get("start") {
		t.Errorf("the form of a new task has %v", fields)
	}
}

func TestAnAgencyDoesNotSeeTheTemplatesOfAnother(t *testing.T) {
	a := newProjectTeam(t)
	post := a.newTemplate("tasks", "Post", nil)
	b := newProjectTeam(t)
	b.assertSummary("tasks")
	b.open(b.owner, templatesPath+"/tasks/edit/"+post).AssertNotFound()
	b.templateChange(http.MethodDelete, "tasks", post, "").AssertNotFound()
	b.form(b.owner, http.MethodPost, tasksPath, url.Values{"title": {"X"}, "status": {"todo"}, "priority": {"normal"}, "template": {post}}).
		AssertProp("errors.template", "Choose one of the options.")
	b.newTemplate("tasks", "Post", nil)
	a.assertSummary("tasks", "Post: due 3")
}

func TestATaskStartsWithATemplate(t *testing.T) {
	a := newProjectTeam(t)
	checklist := review(a)
	post := a.newTemplate("tasks", "Post", url.Values{
		"about": {"<p>Como fazer</p>"}, "person": {a.member("owner")}, "priority": {"high"}, "days": {"3"}, "pieces": pieces("instagram", "4"),
		"airs": {"1"}, "airs_days": {"2"}, "airs_time": {"10:30"}, "checks": {sdk.EncodeRow(checklist)},
		"parts": {sdk.EncodeRow("Texto", "1"), sdk.EncodeRow("Arte", "2")},
	})
	fields := a.filled(a.owner, tasksPath+"?new=1&start=2030-01-07&template="+post, nil)
	a.form(a.owner, http.MethodPost, tasksPath, fields).AssertProp("status", "The task was created.")
	task := a.taskCalled("Post")
	a.assertValues(task, "description", "<p>Como fazer</p>", "priority", "high", "people", a.member("owner"), "start", "2030-01-07", "due", "2030-01-10", "airs", "2030-01-12T10:30")
	a.assertParts(a.owner, task, "Texto", "Arte")
	if got := a.lists(task); !slices.Equal(got, []string{"Revisar: Links, Textos"}) {
		t.Errorf("the task has the checklists %q", got)
	}

	// It is a copy.
	a.templateChange(http.MethodDelete, "tasks", post, "")
	a.templateChange(http.MethodDelete, "checklists", checklist, "")
	a.assertParts(a.owner, task, "Texto", "Arte")
	fields.Set("title", "Post 2")
	a.form(a.owner, http.MethodPost, tasksPath, fields).AssertProp("errors.template", "Choose one of the options.")
}

// launch is a template with two stages: the first ends on a Saturday when it starts on a Monday.
func launch(a *agencyTeam) string {
	first, second := sdk.NewID(), sdk.NewID()
	checklist := review(a)
	post := a.newTemplate("tasks", "Post", url.Values{
		"about": {"<p>Como fazer</p>"}, "days": {"2"}, "pieces": pieces("instagram", "4"), "airs": {"1"}, "airs_days": {"1"}, "airs_time": {"09:00"},
		"checks": {sdk.EncodeRow(checklist)}, "parts": {sdk.EncodeRow("Texto", "1"), sdk.EncodeRow("Arte", "2")},
	})
	return a.newTemplate("projects", "Lançamento", url.Values{"checks": {sdk.EncodeRow(checklist)}, "plan": {sdk.EncodePlan(sdk.Plan{
		Stages: []sdk.PlanStage{
			{ID: first, Name: "Preparar", About: "Tudo antes", Color: "#0D9488", From: 1, To: 6},
			{ID: second, Name: "Publicar", Color: "#2563EB", From: 8, To: 12},
		},
		Tasks: []sdk.PlanTask{
			{ID: sdk.NewID(), Title: "Briefing", Stage: first, Person: "lead", Minutes: 90, Due: 2},
			{ID: sdk.NewID(), Title: "Posts", Stage: second, Minutes: 180, Due: 10, Template: post},
			{ID: sdk.NewID(), Title: "Relatório", Due: 12},
		},
	})}})
}

func TestAProjectStartsWithATemplate(t *testing.T) {
	a := newProjectTeam(t)
	template := launch(a)
	a.assertSummary("projects", "Lançamento: stages 2, tasks 3, days 12")

	fields := a.filled(a.owner, projectsPath+"/new?start=2030-01-07&template="+template, url.Values{"name": {"Loja nova"}})
	if fields.Get("due") != "2030-01-18" || len(fields["tasks"]) != 3 {
		t.Errorf("the form has the due date %s and the tasks %q", fields.Get("due"), fields["tasks"])
	}
	// The person leaves the last task out, renames the first one, and adds their own.
	fields["tasks"] = []string{strings.Replace(fields["tasks"][0], "Briefing", "Reunião", 1), fields["tasks"][1], sdk.EncodeRow("Avulsa", "", "2030-01-15", "")}
	project := projectsPath + "/" + a.form(a.owner, http.MethodPost, projectsPath, fields).AssertInertia("Record").Prop[string]("id")
	a.assertStages(project, "Preparar: Reunião", "Publicar: Posts", "-: Avulsa")
	if list := a.stages(a.owner, project).List; list[0].Start != "2030-01-07" || list[0].Due != "2030-01-14" || list[1].Start != "2030-01-14" || list[0].About != "Tudo antes" {
		t.Errorf("the project has the stages %+v", list)
	}
	if got := a.lists(project + "?tab=checklist"); !slices.Equal(got, []string{"Revisar: Links, Textos"}) {
		t.Errorf("the project has the checklists %q", got)
	}
	a.assertValues(a.taskCalled("Reunião"), "people", a.member("owner"), "start", "2030-01-07", "due", "2030-01-08", "hours", "1.5")
	posts := a.taskCalled("Posts")
	a.assertValues(posts, "description", "<p>Como fazer</p>", "start", "2030-01-14", "due", "2030-01-16", "airs", "2030-01-17T09:00")
	a.assertParts(a.owner, posts, "Texto", "Arte")
	if got := a.lists(posts); !slices.Equal(got, []string{"Revisar: Links, Textos"}) {
		t.Errorf("the task has the checklists %q", got)
	}
	a.assertValues(a.taskCalled("Avulsa"), "due", "2030-01-15", "start", "")

	// A template that someone changed meanwhile does not lose a task in silence.
	edit := a.filled(a.owner, templatesPath+"/projects/edit/"+template, nil)
	edit.Set("plan", sdk.EncodePlan(sdk.Plan{Tasks: []sdk.PlanTask{{ID: sdk.NewID(), Title: "Só esta", Due: 1}}}))
	a.form(a.owner, http.MethodPut, templatesPath+"/projects/"+template, edit).AssertPropMissing("errors.form")
	a.form(a.owner, http.MethodPost, projectsPath, fields).AssertProp("errors.template", "Someone else changed this template meanwhile. Reload the page and do it again.")
}

func TestWhatExistsBecomesATemplate(t *testing.T) {
	a := newProjectTeam(t)
	fields := a.filled(a.owner, projectsPath+"/new?start=2030-01-07&template="+launch(a), url.Values{"name": {"Loja nova"}})
	project := projectsPath + "/" + a.form(a.owner, http.MethodPost, projectsPath, fields).AssertInertia("Record").Prop[string]("id")
	a.act(a.owner, project, sdk.TemplateKeep, url.Values{"name": {"Lançamento"}, "people": {"1"}}).AssertProp("errors.name", "There is already a template with this name.")
	a.act(a.owner, project, sdk.TemplateKeep, url.Values{"name": {"Da loja"}, "people": {"1"}}).AssertProp("status", "Template saved. It is in Settings, Templates.")
	a.assertSummary("checklists", "Revisar: items 2") // It is the same one.
	kept := a.templateNamed("projects", "Da loja")
	again := a.filled(a.owner, projectsPath+"/new?start=2030-02-04&template="+kept, url.Values{"name": {"Outra loja"}})
	if len(again["tasks"]) != 3 || !strings.Contains(again["tasks"][0], a.member("owner")) || again.Get("due") != "2030-02-15" {
		t.Errorf("the kept template brings %q until %s", again["tasks"], again.Get("due"))
	}
	other := projectsPath + "/" + a.form(a.owner, http.MethodPost, projectsPath, again).AssertInertia("Record").Prop[string]("id")
	a.assertStages(other, "Preparar: Briefing", "Publicar: Posts", "-: Relatório")

	posts := a.taskCalled("Posts")
	a.act(a.owner, posts, sdk.TemplateKeep, url.Values{"name": {"Posts da loja"}}).AssertPropMissing("errors.name")
	a.assertSummary("tasks", "Post: due 2, pieces 4, parts 2, checklists 1", "Posts da loja: hours 3, due 2, pieces 4, parts 2, checklists 1")
}

func TestAChecklistComesFromATemplate(t *testing.T) {
	a := newProjectTeam(t)
	checklist := review(a)
	only := a.newTemplate("checklists", "Do projeto", url.Values{"items": {sdk.EncodeRow("Contrato", "")}, "on": {"project"}})
	task := a.newTask(a.owner, "Post", nil)
	offered := []string{}
	for _, panel := range a.open(a.owner, task).Prop[[]sdk.Panel]("record.panels") {
		for _, one := range panel.Templates {
			offered = append(offered, one.ID)
		}
	}
	if !slices.Equal(offered, []string{checklist}) || slices.Contains(offered, only) {
		t.Errorf("the task offers %q", offered)
	}
	a.act(a.owner, task, sdk.ChecklistFrom, url.Values{"template": {checklist}}).AssertPropMissing("errors.list")
	if got := a.lists(task); !slices.Equal(got, []string{"Revisar: Links, Textos"}) {
		t.Errorf("the task has the checklists %q", got)
	}
	list := ""
	for _, panel := range a.open(a.owner, task).Prop[[]sdk.Panel]("record.panels") {
		for _, one := range panel.Checklists {
			list = one.ID
		}
	}
	a.act(a.owner, task, sdk.ChecklistKeep, url.Values{"name": {"Da tarefa"}, "list": {list}}).AssertProp("status", "Checklist template saved. It is in Settings, Templates.")
	a.assertSummary("checklists", "Da tarefa: items 2", "Do projeto: items 1", "Revisar: items 2")

	hidden := a.limited("ana", "assigned_accounts")
	a.act(hidden, task, sdk.ChecklistFrom, url.Values{"template": {checklist}}).AssertNotFound()
}

func TestATemplateKeepsItsChannel(t *testing.T) {
	a := newProjectTeam(t)
	a.newTemplate("tasks", "Post", url.Values{"pieces": pieces("instagram", "4")})
	for _, item := range a.channels() {
		if (item.Name == "Instagram") != (item.Used == 1) {
			t.Errorf("the channel %s is used by %d", item.Name, item.Used)
		}
	}
}

func TestDeletingATemplateWaitsForWhoIsSavingIt(t *testing.T) {
	a := newProjectTeam(t)
	post := a.newTemplate("tasks", "Post", nil)
	saving, err := a.admin().Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer saving.Rollback()
	if _, err := saving.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('mod_projects.templates:' || tenant_id::text, 0)) FROM core.memberships WHERE id = $1`, a.member("owner")); err != nil {
		t.Fatal(err)
	}
	answers := make(chan *webtest.Response, 1)
	go func() { answers <- a.templateChange(http.MethodDelete, "tasks", post, "") }()
	a.waitsForLock(answers)
	if err := saving.Commit(); err != nil {
		t.Fatal(err)
	}
	(<-answers).AssertProp("status", "The template “Post” was deleted.")
	a.assertSummary("tasks")
}
