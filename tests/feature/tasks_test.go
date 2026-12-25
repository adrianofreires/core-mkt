package feature_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const tasksPath = "/app/projects-tasks"

type taskRow struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Pending int    `json:"pending"`
}

// named is a field of a form, or a group of a list.
type named struct {
	Name  string   `json:"name"`
	Value []string `json:"value"`
}

// newTask creates a task and returns the path of its page.
func (a *agencyTeam) newTask(browser *laraveltest.Client, title string, more url.Values) string {
	a.t.Helper()
	fields := url.Values{"title": {title}, "status": {"todo"}, "priority": {"normal"}}
	for field, values := range more {
		fields[field] = values
	}
	a.form(browser, http.MethodPost, tasksPath, fields).AssertProp("status", "The task was created.")
	for _, scope := range []string{"all", "mine", "following"} {
		for _, row := range a.open(browser, tasksPath+"?status=&tab="+scope+"&search="+url.QueryEscape(title)).Prop[[]taskRow]("list.rows") {
			if row.Title == title {
				return tasksPath + "/" + row.ID
			}
		}
	}
	a.t.Fatalf("the task %q is in no list", title)

	return ""
}

func (a *agencyTeam) assertTasks(browser *laraveltest.Client, query string, want ...string) {
	a.t.Helper()
	got := []string{}
	for _, row := range a.open(browser, tasksPath+query).AssertInertia("RecordList").Prop[[]taskRow]("list.rows") {
		got = append(got, row.Title)
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("%q lists %q, want %q", query, got, want)
	}
}

func daysFromNow(days int) string { return time.Now().UTC().AddDate(0, 0, days).Format(time.DateOnly) }

func TestTheListsOfTasks(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	owner, bia := a.member("owner"), a.member("bia")
	client := idIn(a.newClient(a.owner, "Padaria São João"))
	project := idIn(a.newProject(a.owner, "Site novo", url.Values{"client": {client}, "team": {bia}}))
	secret := idIn(a.newProject(a.owner, "Oculto", url.Values{"hides_tasks": {"1"}}))

	me := url.Values{"people": {owner}}
	with := func(pairs ...string) url.Values {
		fields := url.Values{"people": me["people"]}
		for i := 0; i < len(pairs); i += 2 {
			fields[pairs[i]] = strings.Split(pairs[i+1], ",")
		}

		return fields
	}
	a.open(a.owner, tasksPath).AssertPropCount("list.rows", 0).AssertProp("list.empty", "projects.task.empty").AssertProp("list.tab", "mine")
	a.newTask(a.owner, "Sem prazo", with())
	a.newTask(a.owner, "Depois", with("due", daysFromNow(30), "relation", "client:"+client))
	a.newTask(a.owner, "Semana", with("due", daysFromNow(7), "relation", "project:"+project, "priority", "urgent", "tags", "Web,Loja"))
	a.newTask(a.owner, "Hoje", with("due", daysFromNow(0), "relation", "project:"+secret))
	a.newTask(a.owner, "Atrasada", with("due", daysFromNow(-3), "priority", "high"))
	a.newTask(a.owner, "Da Bia", with("people", bia, "followers", owner, "relation", "project:"+project, "description", "<p>Trocar o <b>banner</b></p>"))
	a.newTask(a.owner, "Pronta", with("due", daysFromNow(-9), "status", "done"))

	page := a.open(a.owner, tasksPath)
	a.assertTasks(a.owner, "", "Atrasada", "Hoje", "Semana", "Depois", "Sem prazo")
	groups := []string{}
	for _, group := range page.Prop[[]named]("list.groups") {
		groups = append(groups, group.Name)
	}
	if want := []string{"late", "today", "week", "later", "undated"}; !slices.Equal(groups, want) {
		t.Errorf("got the groups %v, want %v", groups, want)
	}
	page.AssertProp("list.rows.0.cells.2.days", -3).AssertPropMissing("list.rows.0.own.x").
		AssertProp("list.rows.2.cells.2.mark.label", "projects.priority.urgent").AssertProp("list.rows.2.for.text", "Padaria São João").
		AssertProp("list.rows.2.within", "Site novo").AssertProp("list.rows.4.for.label", "projects.task.internal_short").AssertPropMissing("list.rows.4.within")
	a.assertTasks(a.owner, "?status=", "Atrasada", "Hoje", "Semana", "Depois", "Sem prazo", "Pronta")
	a.assertTasks(a.owner, "?tab=following", "Da Bia")

	// A project may leave its tasks out of the list of all.
	a.assertTasks(a.owner, "?tab=all", "Atrasada", "Semana", "Depois", "Sem prazo", "Da Bia")
	a.open(a.owner, tasksPath+"?tab=all").AssertProp("list.hint", "projects.task.hidden").AssertProp("list.hint_values.count", 1)
	a.assertTasks(a.owner, "?tab=all&people="+bia, "Da Bia")
	a.assertTasks(a.owner, "?tab=all&project="+project, "Semana", "Da Bia")
	a.assertTasks(a.owner, "?tab=all&client="+client, "Semana", "Depois", "Da Bia")
	a.assertTasks(a.owner, "?tab=all&client=none", "Atrasada", "Sem prazo")
	a.assertTasks(a.owner, "?priority=high", "Atrasada")
	a.assertTasks(a.owner, "?status=done", "Pronta")
	a.assertTasks(a.owner, "?tab=all&search=sao+joao", "Semana", "Depois", "Da Bia")
	a.assertTasks(a.owner, "?tab=all&search=BANNER", "Da Bia")
	a.assertTasks(a.owner, "?tab=all&search=loja", "Semana")
	a.assertTasks(a.owner, "?tab=wrong&status=wrong&people=x&tag=y&project=z&priority=%27")

	// In the project, with its tab open.
	a.open(a.owner, projectsPath+"/"+project+"?tab=tasks").AssertInertia("Record").
		AssertPropCount("children.list.rows", 2).AssertProp("children.list.rows.0.title", "Semana").AssertProp("children.path", tasksPath).
		AssertProp("children.quick", "task_add").AssertPropMissing("children.form").AssertPropMissing("children.list.tabs")
	a.open(a.owner, projectsPath+"/"+project).AssertPropMissing("children.list").AssertProp("record.panels.0.kind", "numbers").
		AssertProp("record.panels.0.total", 2)
	a.open(a.owner, projectsPath).AssertProp("list.rows.0.cells.3.total", 2)

	// The drawer of a new task starts with the project.
	form := a.open(a.owner, projectsPath+"/"+project+"?new=1").AssertProp("children.form.0.name", "title")
	form.AssertProp("children.form.1.value", []string{"project:" + project})
	a.form(a.owner, http.MethodPost, projectsPath+"/"+project+"/actions/task_add", url.Values{"name": {"Rápida"}}).AssertPropMissing("errors.name")
	a.form(a.owner, http.MethodPost, projectsPath+"/"+project+"/actions/task_add", url.Values{"name": {" "}}).
		AssertProp("errors.name", "Type the name of the task, with up to 160 characters.")
	a.open(a.owner, projectsPath+"/"+project+"?tab=tasks").AssertProp("children.list.rows.2.title", "Rápida")
}

func TestTheListOfTasksHasPages(t *testing.T) {
	a := newProjectTeam(t)
	rows := []string{}
	for i := range 55 {
		due := ""
		if i%2 == 0 {
			due = daysFromNow(3)
		}
		rows = append(rows, sdk.EncodeRow("Tarefa", a.member("owner"), due, ""))
	}
	a.newProject(a.owner, "Site", url.Values{"tasks": rows})
	first := a.open(a.owner, tasksPath).AssertProp("list.more", true).AssertProp("list.groups.0.count", 28).AssertProp("list.groups.1.count", 27)
	next := a.open(a.owner, tasksPath+"?after="+first.Prop[string]("list.rows.49.id")).AssertProp("list.more", false).AssertProp("laterPage", true)
	ids := []string{}
	for _, page := range []*webtest.Response{first, next} {
		for _, row := range page.Prop[[]taskRow]("list.rows") {
			ids = append(ids, row.ID)
		}
	}
	slices.Sort(ids)
	if len(slices.Compact(ids)) != 55 {
		t.Errorf("got %d tasks", len(ids))
	}
}

func TestChangingATask(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	owner, bia := a.member("owner"), a.member("bia")
	project := idIn(a.newProject(a.owner, "Site", nil))
	task := a.newTask(a.owner, "Banner", url.Values{"people": {owner}, "due": {"2030-02-10"}, "tags": {"Web"}, "hours": {"2"}})
	patch := func(field string, values ...string) *webtest.Response {
		return a.form(a.owner, http.MethodPatch, task, url.Values{field: values})
	}
	field := func(name string) []string {
		t.Helper()
		for _, field := range a.open(a.owner, task).Prop[[]named]("fields") {
			if field.Name == name {
				return field.Value
			}
		}
		t.Fatalf("the task has no field %s", name)

		return nil
	}

	// One field at a time, and the others stay.
	patch("title", "Banner novo").AssertPropMissing("errors.title")
	patch("due", "2030-02-12")
	patch("description", `<p onclick="x()">Oi <script>alert(1)</script><a href="javascript:x()">aqui</a></p>`)
	patch("people", bia)
	a.open(a.owner, task).AssertProp("record.title", "Banner novo")
	if got := field("due"); !slices.Equal(got, []string{"2030-02-12"}) {
		t.Errorf("got the due date %v", got)
	}
	if got := field("tags"); !slices.Equal(got, []string{"Web"}) {
		t.Errorf("got the tags %v", got)
	}
	if got := strings.Join(field("description"), ""); strings.Contains(got, "script") || strings.Contains(got, "onclick") || !strings.Contains(got, "Oi ") {
		t.Errorf("got the description %q", got)
	}
	patch("title", " ").AssertProp("errors.title", "Fill in this field.")
	patch("start", "2030-03-01").AssertProp("errors.start", "The due date cannot come before the start.")
	patch("priority", "wrong").AssertProp("errors.priority", "Choose one of the options.")
	patch("relation", "project:"+sdk.NewID()).AssertProp("errors.relation", "Choose one of the options.")

	// Only who works on a project does its tasks, so moving a task there leaves out the others.
	patch("relation", "project:"+project)
	if got := field("people"); len(got) != 0 {
		t.Errorf("got %v, want nobody: Bia is not on the team", got)
	}
	patch("people", bia)
	if got := field("people"); len(got) != 0 {
		t.Errorf("got %v from outside the team", got)
	}
	a.open(a.owner, task).AssertProp("record.parent.title", "Site").AssertProp("record.parent.href", projectsPath+"/"+project+"?tab=tasks")

	a.owner.From(a.url(task)).Put(a.url(task+"/status"), url.Values{"status": {"done"}}).AssertProp("status", "Banner novo: Done.").AssertProp("record.status", "done")
	a.owner.From(a.url(task)).Put(a.url(task+"/status"), url.Values{"status": {"doing"}}).AssertProp("record.status", "doing")

	// Links open only what is safe to open.
	link := func(address string) *webtest.Response {
		return a.form(a.owner, http.MethodPost, task+"/actions/link_add", url.Values{"url": {address}})
	}
	link("javascript:alert(1)").AssertProp("errors.url", "Check the address. It starts with https://.")
	link("exemplo.com/briefing").AssertPropMissing("errors.url")
	links := a.open(a.owner, task).AssertProp("record.panels.1.kind", "links").AssertProp("record.panels.1.entries.0.text", "https://exemplo.com/briefing").
		AssertProp("record.panels.1.entries.0.title", "exemplo.com")
	a.form(a.owner, http.MethodPost, task+"/actions/link_remove", url.Values{"id": {links.Prop[string]("record.panels.1.entries.0.id")}})

	labels := []string{}
	type end struct {
		Kind string `json:"kind"`
		Text string `json:"text"`
	}
	type change struct {
		Label string `json:"label"`
		From  end    `json:"from"`
		To    end    `json:"to"`
	}
	events := a.open(a.owner, task).AssertProp("record.panels.3.kind", "events").Prop[[]change]("record.panels.3.entries")
	for _, event := range events {
		labels = append(labels, strings.TrimPrefix(event.Label, "projects.activity."))
	}
	if want := []string{
		"link_removed", "link_added", "changed_task_status", "changed_task_status", "changed_people", "changed_relation",
		"changed_people", "changed_description", "changed_due", "changed_title", "task_created",
	}; !slices.Equal(labels, want) {
		t.Errorf("got the events %v, want %v", labels, want)
	} else if due := events[8]; due.From.Text != "2030-02-10" || due.To.Text != "2030-02-12" || due.To.Kind != "date" {
		t.Errorf("got the change %+v", due)
	}

	// A copy starts from the beginning.
	a.form(a.owner, http.MethodPost, task+"/copy", nil).AssertProp("status", "The task was copied: “Copy of Banner novo”.")
	a.open(a.owner, tasksPath+"?tab=all&search=copy").AssertProp("list.rows.0.status", "todo").AssertProp("list.rows.0.tags.0.name", "Web")

	// Deleting goes back to the project, which remembers it.
	a.owner.From(a.url(task))
	a.form(a.owner, http.MethodDelete, task, nil).AssertProp("status", "The task “Banner novo” was deleted.")
	a.open(a.owner, task).AssertNotFound()
	a.open(a.owner, projectsPath+"/"+project+"?tab=activity").AssertProp("record.panels.0.entries.0.label", "projects.activity.task_deleted").
		AssertProp("record.panels.0.entries.0.values.title", "Banner novo")
	assertAudited(t, a.domain, "projects.task.deleted")
	assertAudited(t, a.domain, "projects.task.saved")
}

// Who does a task may change it, a follower only reads it, and for everyone else it does not exist.
func TestWhoSeesAndChangesATask(t *testing.T) {
	a := newProjectTeam(t)
	doer, follower, other := a.limited("bia", "assigned_records"), a.limited("caio", "own_only"), a.limited("davi", "assigned_accounts")
	bia, caio := a.member("bia"), a.member("caio")
	a.allowMembers("projects.read")
	client := idIn(a.newClient(a.owner, "Padaria"))
	list := `{"op":"list_add","list":"` + sdk.NewID() + `","name":"Revisão"}`

	task := a.newTask(a.owner, "Banner", url.Values{"people": {bia}, "followers": {caio}, "relation": {"client:" + client}})
	a.assertTasks(doer, "", "Banner")
	a.assertTasks(follower, "?tab=following", "Banner")
	a.assertTasks(other, "?tab=all")

	a.open(doer, task).AssertProp("record.own", true).AssertProp("canWrite", false).AssertProp("fields.0.name", "title").
		AssertProp("fields.1.name", "status") // Only who may change any task moves it elsewhere.
	a.form(doer, http.MethodPatch, task, url.Values{"title": {"Banner da Bia"}, "relation": {""}}).AssertPropMissing("errors.title")
	a.open(a.owner, task).AssertProp("record.title", "Banner da Bia").AssertProp("fields.1.value", []string{"client:" + client})
	doer.From(a.url(tasksPath)).Put(a.url(task+"/status"), url.Values{"status": {"doing"}}).AssertProp("status", "Banner da Bia: In progress.")
	a.form(doer, http.MethodPost, task+"/actions/checklist", url.Values{"change": {list}}).AssertPropMissing("errors.checklist")
	a.form(doer, http.MethodPatch, task, url.Values{"people": {}}).
		AssertProp("errors.people", "With this change, you would no longer see the task. Someone who sees every project can make it.")
	a.form(doer, http.MethodPost, tasksPath, url.Values{"title": {"x"}, "status": {"todo"}, "priority": {"low"}}).AssertNotFound()
	a.form(doer, http.MethodPost, task+"/copy", nil).AssertNotFound()
	a.form(doer, http.MethodDelete, task, nil).AssertNotFound()
	a.open(doer, tasksPath+"?new=1").AssertPropMissing("form")

	refused := func(browser *laraveltest.Client) {
		t.Helper()
		a.form(browser, http.MethodPatch, task, url.Values{"title": {"x"}}).AssertNotFound()
		browser.Put(a.url(task+"/status"), url.Values{"status": {"done"}}).AssertNotFound()
		a.form(browser, http.MethodPost, task+"/actions/checklist", url.Values{"change": {list}}).AssertNotFound()
		a.form(browser, http.MethodPost, task+"/actions/link_add", url.Values{"url": {"https://exemplo.com"}}).AssertNotFound()
		a.form(browser, http.MethodDelete, task, nil).AssertNotFound()
	}
	a.open(follower, task).AssertPropMissing("record.own").AssertPropMissing("fields").AssertProp("record.hint", "projects.task.you_follow").
		AssertPropMissing("record.panels.1.add")
	refused(follower)
	// Notes are of who writes them.
	a.form(follower, http.MethodPost, task+"/actions/note_save", url.Values{"title": {"Minha"}, "text": {"<p>oi</p>"}}).AssertProp("status", "The note was saved.")
	a.open(follower, task).AssertProp("record.panels.2.entries.0.title", "Minha")
	a.open(a.owner, task).AssertProp("record.panels.2.kind", "notes").AssertPropMissing("record.panels.2.entries")

	a.open(other, task).AssertNotFound()
	refused(other)
	a.form(other, http.MethodPost, task+"/actions/note_save", url.Values{"title": {"x"}}).AssertNotFound()
	b := newProjectTeam(t)
	b.open(b.owner, task).AssertNotFound()
	b.form(b.owner, http.MethodPatch, task, url.Values{"title": {"x"}}).AssertNotFound()
	b.form(b.owner, http.MethodDelete, task, nil).AssertNotFound()

	// Until it is for the whole agency, and even so to read.
	a.form(a.owner, http.MethodPatch, task, url.Values{"everyone": {"1"}})
	a.assertTasks(other, "?tab=all", "Banner da Bia")
	a.open(other, task).AssertProp("record.hint", "projects.task.read_only")
	refused(other)
}

func TestChecklists(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "all")
	project := a.newProject(a.owner, "Site", nil)
	list, one, two, three := sdk.NewID(), sdk.NewID(), sdk.NewID(), sdk.NewID()
	change := func(browser *laraveltest.Client, change sdk.ChecklistChange) *webtest.Response {
		t.Helper()
		raw, _ := json.Marshal(change)

		return a.form(browser, http.MethodPost, project+"/actions/checklist", url.Values{"change": {string(raw)}})
	}
	items := func() (names []string, by []string) {
		for _, item := range a.open(a.owner, project+"?tab=checklist").Prop[[]sdk.ChecklistItem]("record.panels.0.checklists.0.items") {
			names, by = append(names, item.Text), append(by, item.By)
		}

		return names, by
	}

	a.allowMembers("projects.read")
	change(bia, sdk.ChecklistChange{Op: sdk.ListAdd, List: list, Name: "Entrega"}).AssertNotFound() // She only reads the project.
	change(a.owner, sdk.ChecklistChange{Op: sdk.ListAdd, List: list, Name: "Entrega"}).AssertPropMissing("errors.checklist")
	change(a.owner, sdk.ChecklistChange{Op: sdk.ItemAdd, List: list, Items: []sdk.ChecklistItem{{ID: one, Text: "Um"}, {ID: two, Text: "Dois"}}})
	a.form(a.owner, http.MethodPost, project+"/actions/team_add", url.Values{"person": {a.member("bia")}})
	change(bia, sdk.ChecklistChange{Op: sdk.ItemAdd, List: list, Items: []sdk.ChecklistItem{{ID: three, Text: "Três"}}}) // Now on the team.
	change(bia, sdk.ChecklistChange{Op: sdk.ItemCheck, Item: one, On: true})
	change(a.owner, sdk.ChecklistChange{Op: sdk.ItemCheck, Item: one, On: true}) // The first one did it.
	change(a.owner, sdk.ChecklistChange{Op: sdk.ItemMove, Item: three, Before: one})
	if names, by := items(); !slices.Equal(names, []string{"Três", "Um", "Dois"}) || !slices.Equal(by, []string{"", "bia", ""}) {
		t.Errorf("got %v by %v", names, by)
	}
	change(a.owner, sdk.ChecklistChange{Op: sdk.ItemMove, Item: three})
	change(a.owner, sdk.ChecklistChange{Op: sdk.ItemRemove, Item: two})
	change(a.owner, sdk.ChecklistChange{Op: sdk.ItemEdit, Item: one, Text: "Primeiro", About: "Com calma"})
	if names, _ := items(); !slices.Equal(names, []string{"Primeiro", "Três"}) {
		t.Errorf("got %v", names)
	}
	change(a.owner, sdk.ChecklistChange{Op: sdk.ItemRestore, Item: two})
	if names, _ := items(); !slices.Equal(names, []string{"Primeiro", "Dois", "Três"}) {
		t.Errorf("got %v", names)
	}
	change(a.owner, sdk.ChecklistChange{Op: sdk.ListRename, List: list, Name: " "}).
		AssertProp("errors.checklist", "This checklist could not be saved. Reload the page and try again.")

	// An item of one record does not change through another one.
	task := a.newTask(a.owner, "Banner", nil)
	raw, _ := json.Marshal(sdk.ChecklistChange{Op: sdk.ItemCheck, Item: two, On: true})
	a.form(a.owner, http.MethodPost, task+"/actions/checklist", url.Values{"change": {string(raw)}}).AssertNotFound()
	b := newProjectTeam(t)
	b.form(b.owner, http.MethodPost, b.newProject(b.owner, "Meu", nil)+"/actions/checklist", url.Values{"change": {string(raw)}}).AssertNotFound()

	change(a.owner, sdk.ChecklistChange{Op: sdk.ListRemove, List: list})
	a.open(a.owner, project+"?tab=checklist").AssertPropMissing("record.panels.0.checklists")
	change(a.owner, sdk.ChecklistChange{Op: sdk.ListRestore, List: list})
	if names, _ := items(); len(names) != 3 {
		t.Errorf("got %v", names)
	}
}

func TestAProjectWithItsFirstTasks(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	owner, bia := a.member("owner"), a.member("bia")
	project := a.newProject(a.owner, "Site", url.Values{"team": {bia}, "start": {"2020-01-10"}, "tasks": {
		sdk.EncodeRow("Briefing", bia, "2020-01-12", ""), sdk.EncodeRow("", "", "", ""), sdk.EncodeRow("Layout", "", "", ""),
	}})
	rows := a.open(a.owner, project+"?tab=tasks").AssertPropCount("children.list.rows", 2).AssertProp("children.list.rows.0.cells.1.people", []string{"bia"})
	briefing := tasksPath + "/" + rows.Prop[string]("children.list.rows.0.id")
	checklists := `[{"name":"Reunião","items":[{"text":"Marcar"},{"text":"Anotar"}]}]`
	other := a.newTask(a.owner, "Com checklist", url.Values{"relation": {"project:" + idIn(project)}, "people": {bia, owner}, "checklists": {checklists}})
	a.open(a.owner, other).AssertProp("record.pending", 2)
	a.owner.Put(a.url(other+"/status"), url.Values{"status": {"done"}})

	// The copy takes the tasks, as many days later, and nothing done.
	fields := url.Values{}
	for _, field := range a.open(a.owner, project+"/copy").Prop[[]named]("fields") {
		fields[field.Name] = field.Value
	}
	if len(fields["tasks"]) != 3 {
		t.Fatalf("got the tasks %q", fields["tasks"])
	}
	copied := a.form(a.owner, http.MethodPost, project+"/copy", fields).AssertInertia("Record").Prop[string]("id")
	page := a.open(a.owner, projectsPath+"/"+copied+"?tab=tasks&status=").AssertPropCount("children.list.rows", 3).
		AssertProp("children.list.rows.0.title", "Briefing").AssertProp("children.list.rows.0.cells.2.days", 2)
	for _, row := range page.Prop[[]taskRow]("children.list.rows") {
		if row.Status != "todo" || row.Title == "Com checklist" && row.Pending != 2 {
			t.Errorf("got the copied task %+v", row)
		}
	}
	// The tasks of a project that someone does not name stay out of reach.
	stolen := url.Values{"name": {"x"}, "status": {"active"}, "lead": {owner}, "tasks": {sdk.EncodeRow("x", "", "", idIn(briefing))}}
	elsewhere := a.newProject(a.owner, "Outro", nil)
	a.form(a.owner, http.MethodPost, elsewhere+"/copy", stolen).AssertNotFound()

	// Who leaves the team leaves its open tasks, and someone hears of it.
	a.form(a.owner, http.MethodPost, project+"/actions/team_remove", url.Values{"person": {bia}}).
		AssertProp("status", "The team was changed. 1 open task now has no assignee.")
	a.open(a.owner, project+"?tab=tasks&who=none").AssertPropCount("children.list.rows", 2)
	a.open(a.owner, other).AssertProp("fields.4.value", []string{bia, owner}) // It was done.
}

func TestDeletingAProject(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "all")
	project := a.newProject(a.owner, "Site", url.Values{"tags": {"Web"}, "tasks": {sdk.EncodeRow("Briefing", "", "", "")}})
	task := tasksPath + "/" + a.open(a.owner, project+"?tab=tasks").Prop[string]("children.list.rows.0.id")
	code := a.open(a.owner, project).AssertProp("deletion.typed", true).Prop[string]("record.code")
	a.form(a.owner, http.MethodPost, project+"/actions/note_save", url.Values{"title": {"Minha"}})
	a.form(bia, http.MethodPost, project+"/actions/note_save", url.Values{"title": {"Dela"}})

	// It has its own permission.
	a.open(bia, project).AssertPropMissing("deletion")
	a.form(bia, http.MethodDelete, project, url.Values{"code": {code}}).AssertNotFound()
	a.form(a.owner, http.MethodDelete, project, url.Values{"code": {"PRJ"}}).AssertProp("errors.code", "Type the code exactly as it appears.")
	a.open(a.owner, project).AssertOK()

	a.form(a.owner, http.MethodDelete, project, url.Values{"code": {strings.ToLower(code) + " "}}).
		AssertProp("status", "The project “Site” was deleted.").AssertPropCount("list.rows", 0)
	a.open(a.owner, project).AssertNotFound()
	a.open(a.owner, task).AssertNotFound()
	assertAudited(t, a.domain, "projects.project.deleted")
	// Its code is not used again.
	if next := a.open(a.owner, a.newProject(a.owner, "Outro", nil)).Prop[string]("record.code"); next == code {
		t.Errorf("got the code %s again", next)
	}
}
