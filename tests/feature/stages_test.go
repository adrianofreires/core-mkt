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

// stages reads the tab of a project.
func (a *agencyTeam) stages(browser *laraveltest.Client, project string) sdk.Stages {
	a.t.Helper()

	return a.open(browser, project+"?tab=stages").AssertInertia("Record").Prop[sdk.Stages]("stages.stages")
}

// newStage creates a stage and returns its ID.
func (a *agencyTeam) newStage(project, name string, more url.Values) string {
	a.t.Helper()
	fields := url.Values{"name": {name}, "color": {"#0D9488"}}
	for field, values := range more {
		fields[field] = values
	}
	a.act(a.owner, project, sdk.StageSave, fields).AssertProp("status", "The stage “"+name+"” was created.")
	list := a.stages(a.owner, project).List

	return list[len(list)-1].ID
}

// assertStages compares the stages with what is in each one.
func (a *agencyTeam) assertStages(project string, want ...string) {
	a.t.Helper()
	tab, got := a.stages(a.owner, project), []string{}
	inside := func(id string) string {
		titles := []string{}
		for _, card := range tab.Cards {
			if card.Group == id {
				titles = append(titles, card.Title)
			}
		}
		slices.Sort(titles)

		return strings.Join(titles, ", ")
	}
	for _, stage := range tab.List {
		got = append(got, stage.Name+": "+inside(stage.ID))
	}
	if loose := inside(""); loose != "" {
		got = append(got, "-: "+loose)
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("got the stages %q, want %q", got, want)
	}
}

func TestTheStagesOfAProject(t *testing.T) {
	a := newProjectTeam(t)
	project := a.newProject(a.owner, "Site", url.Values{"due": {"2030-03-31"}})
	in := "project:" + idIn(project)
	a.newTask(a.owner, "Mapa", url.Values{"relation": {in}})

	for field, wrong := range map[string]url.Values{
		"name":  {"name": {" "}, "color": {"#0D9488"}},
		"color": {"name": {"x"}, "color": {"red"}},
		"start": {"name": {"x"}, "color": {"#0D9488"}, "start": {"2030-02-31"}},
		"due":   {"name": {"x"}, "color": {"#0D9488"}, "start": {"2030-02-02"}, "due": {"2030-02-01"}},
	} {
		if a.act(a.owner, project, sdk.StageSave, wrong).Prop[string]("errors."+field) == "" {
			t.Errorf("a wrong %s has no error", field)
		}
	}

	plan := a.newStage(project, "Planejar", url.Values{"about": {"Entender"}, "color": {"#7c3aed"}, "start": {"2030-01-01"}, "due": {"2030-01-10"}})
	build := a.newStage(project, "Fazer", nil)
	launch := a.newStage(project, "Publicar", nil)
	a.assertStages(project, "Planejar: ", "Fazer: ", "Publicar: ", "-: Mapa")
	if first := a.stages(a.owner, project).List[0]; first.About != "Entender" || first.Color != "#7C3AED" || first.Start != "2030-01-01" || first.Due != "2030-01-10" {
		t.Errorf("got %+v", first)
	}

	a.act(a.owner, project, sdk.StageMove, url.Values{"id": {launch}, "to": {"0"}})
	a.act(a.owner, project, sdk.StageMove, url.Values{"id": {plan}, "to": {"2"}})
	a.act(a.owner, project, sdk.StageMove, url.Values{"id": {plan}, "to": {"3"}}).AssertNotFound()
	a.assertStages(project, "Publicar: ", "Fazer: ", "Planejar: ", "-: Mapa")

	// A task born in a stage takes its due date.
	quick := a.stages(a.owner, project).Quick
	a.act(a.owner, project, quick, url.Values{"name": {"Entrevistas"}, "stage": {plan}})
	a.act(a.owner, project, quick, url.Values{"name": {"Telas"}, "stage": {build}})
	a.assertStages(project, "Publicar: ", "Fazer: Telas", "Planejar: Entrevistas", "-: Mapa")
	interviews := a.find(a.owner, "Entrevistas")
	if due := a.due(a.owner, interviews); due != "2030-01-10" {
		t.Errorf("the task is due on %q", due)
	}

	// The tasks stay when the stage moves, until someone accepts.
	res := a.act(a.owner, project, sdk.StageSave, url.Values{"id": {plan}, "name": {"Planejar"}, "color": {"#7C3AED"}, "due": {"2030-01-13"}}).
		AssertProp("offer.label", "Move 1 open task 3 days later")
	if due := a.due(a.owner, interviews); due != "2030-01-10" {
		t.Errorf("the task moved to %q by itself", due)
	}
	a.accept(a.owner, res).AssertProp("status", "1 task moved with the stage.")
	if due := a.due(a.owner, interviews); due != "2030-01-13" {
		t.Errorf("the task is due on %q", due)
	}

	a.act(a.owner, project, sdk.StageDelete, url.Values{"id": {plan}, "to": {plan}}).AssertNotFound()
	a.act(a.owner, project, sdk.StageDelete, url.Values{"id": {plan}, "to": {build}})
	a.assertStages(project, "Publicar: ", "Fazer: Entrevistas, Telas", "-: Mapa")
	a.act(a.owner, project, sdk.StageDelete, url.Values{"id": {build}})
	a.assertStages(project, "Publicar: ", "-: Entrevistas, Mapa, Telas")
	a.act(a.owner, project, sdk.StageSave, url.Values{"id": {build}, "name": {"x"}, "color": {"#7C3AED"}}).AssertNotFound()

	labels := []string{}
	for _, panel := range a.open(a.owner, project+"?tab=activity").Prop[[]sdk.Panel]("record.panels") {
		for _, entry := range panel.Entries {
			labels = append(labels, entry.Label)
		}
	}
	for _, label := range []string{"stage_added", "changed_stage_due", "stage_deleted"} {
		if !slices.Contains(labels, "projects.activity."+label) {
			t.Errorf("the history has no %s, only %v", label, labels)
		}
	}
}

func TestATaskChangesItsStage(t *testing.T) {
	a := newProjectTeam(t)
	project, other := a.newProject(a.owner, "Site", nil), a.newProject(a.owner, "Loja", nil)
	plan, build, elsewhere := a.newStage(project, "Planejar", nil), a.newStage(project, "Fazer", nil), a.newStage(other, "Fotos", nil)
	in := "project:" + idIn(project)
	task := a.newTask(a.owner, "Mapa", url.Values{"relation": {in}, "stage": {plan}})
	a.assertStages(project, "Planejar: Mapa", "Fazer: ")

	put := func(to, seen string) map[string]string {
		body, _ := json.Marshal(map[string]any{"values": url.Values{"stage": {to}}, "seen": url.Values{"stage": {seen}}})
		request, _ := http.NewRequest(http.MethodPatch, a.url(task), strings.NewReader(string(body)))
		request.Header.Set("Content-Type", "application/json")

		return a.owner.From(a.url(project + "?tab=stages")).Do(request).AssertInertia("Record").Prop[map[string]string]("errors")
	}
	if errors := put(build, plan); len(errors) != 0 {
		t.Fatalf("got %v", errors)
	}
	a.assertStages(project, "Planejar: ", "Fazer: Mapa")
	// Someone who still sees it in the first stage hears of the change.
	if errors := put("", plan); errors["conflict"] == "" {
		t.Errorf("got %v", errors)
	}
	// The stage of another project is not a choice.
	put(elsewhere, build)
	a.assertStages(project, "Planejar: ", "Fazer: Mapa")
	if errors := put("", build); len(errors) != 0 {
		t.Errorf("got %v", errors)
	}
	a.assertStages(project, "Planejar: ", "Fazer: ", "-: Mapa")

	// It leaves the stage together with the project.
	put(plan, "")
	a.patch(a.owner, task, url.Values{"relation": {"project:" + idIn(other)}})
	a.assertStages(project, "Planejar: ", "Fazer: ")
	a.assertStages(other, "Fotos: ", "-: Mapa")

	// A subtask has no stage: it gets that of its task when it leaves it.
	a.patch(a.owner, task, url.Values{"stage": {elsewhere}})
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Parte"}})
	part := a.part(a.owner, task, "Parte")
	a.assertStages(other, "Fotos: Mapa")
	if field := a.field(a.owner, part, "stage"); field != nil {
		t.Errorf("a subtask has the field %+v", field)
	}
	a.act(a.owner, part, sdk.PartOut, nil)
	a.assertStages(other, "Fotos: Mapa, Parte")
}

func TestWhoSeesAndChangesStages(t *testing.T) {
	a, b := newProjectTeam(t), newProjectTeam(t)
	bia, caio := a.limited("bia", "assigned_accounts"), a.limited("caio", "assigned_accounts")
	project := a.newProject(a.owner, "Site", url.Values{"team": {a.member("bia")}})
	plan := a.newStage(project, "Planejar", nil)

	a.open(caio, project+"?tab=stages").AssertNotFound()
	a.act(caio, project, sdk.StageSave, url.Values{"name": {"x"}, "color": {"#7C3AED"}}).AssertNotFound()
	b.act(b.owner, project, sdk.StageDelete, url.Values{"id": {plan}}).AssertNotFound()
	if !a.stages(bia, project).Can {
		t.Error("someone who writes cannot change the stages")
	}

	a.allowMembers("projects.read")
	if tab := a.stages(bia, project); tab.Can || tab.Quick != "" || len(tab.List) != 1 {
		t.Errorf("got %+v for someone who only reads", tab)
	}
	a.act(bia, project, sdk.StageDelete, url.Values{"id": {plan}}).AssertNotFound()
	a.assertStages(project, "Planejar: ")
}

func TestTheHistoryOfATaskKeepsTheStagesPrivate(t *testing.T) {
	a := newProjectTeam(t)
	caio := a.limited("caio", "assigned_accounts")
	project := a.newProject(a.owner, "Site", nil)
	plan, twin := a.newStage(project, "Sigilo", nil), a.newStage(project, "Sigilo", nil)
	task := a.newTask(a.owner, "Mapa", url.Values{"relation": {"project:" + idIn(project)}, "stage": {plan}, "everyone": {"1"}})
	a.patch(a.owner, task, url.Values{"stage": {twin}})

	moves := func(page *webtest.Response) (found []sdk.Entry) {
		for _, panel := range page.Prop[[]sdk.Panel]("record.panels") {
			for _, entry := range panel.Entries {
				if entry.Label == "projects.activity.changed_stage" {
					found = append(found, entry)
				}
			}
		}

		return found
	}
	// Two stages may have the same name, and the task moved all the same.
	if found := moves(a.open(a.owner, task)); len(found) != 1 || found[0].From == nil || found[0].From.Text != "Sigilo" || found[0].To == nil {
		t.Errorf("the owner sees %+v", found)
	}
	a.act(a.owner, project, sdk.StageDelete, url.Values{"id": {twin}, "to": {plan}})

	// Whoever sees the task without its project learns that it moved, and nothing else.
	a.open(caio, project).AssertNotFound()
	page := a.open(caio, task).AssertOK()
	if found := moves(page); len(found) != 2 || found[0].From != nil || found[0].To != nil || found[1].From != nil || found[1].To != nil {
		t.Errorf("someone without the project sees %+v", found)
	}
	if strings.Contains(page.Body, "Sigilo") {
		t.Error("the page of the task has the name of a stage")
	}
}

func TestCopiesAndRepetitionsKeepTheStages(t *testing.T) {
	a := newProjectTeam(t)
	project := a.newProject(a.owner, "Mensal January", url.Values{"start": {"2030-01-01"}, "due": {"2030-01-31"}})
	plan := a.newStage(project, "Planejar", url.Values{"start": {"2030-01-02"}, "due": {"2030-01-10"}})
	a.newStage(project, "Fazer", nil)
	a.newTask(a.owner, "Mapa", url.Values{"relation": {"project:" + idIn(project)}, "stage": {plan}, "due": {"2030-01-09"}})

	fields := url.Values{}
	for _, field := range a.open(a.owner, project+"/copy").Prop[[]sdk.Field]("fields") {
		fields[field.Name] = field.Value
	}
	start, _ := time.Parse(time.DateOnly, fields.Get("start"))
	copied := projectsPath + "/" + a.form(a.owner, http.MethodPost, project+"/copy", fields).AssertInertia("Record").Prop[string]("id")
	if list := a.stages(a.owner, copied).List; len(list) != 2 || list[0].ID == plan || list[0].Start != start.AddDate(0, 0, 1).Format(time.DateOnly) {
		t.Errorf("the copy has %+v", list)
	}

	a.act(a.owner, project, sdk.RepeatSet, every(sdk.RepeatMonth, "Mensal {month}", nil)).AssertProp("status", "The repetition is saved.")
	a.agenda(moment("2030-02-01", "00:01"))
	next := ""
	for _, row := range a.open(a.owner, projectsPath+"?status=&search=February").Prop[[]taskRow]("list.rows") {
		next = projectsPath + "/" + row.ID
	}
	a.assertStages(next, "Planejar: Mapa", "Fazer: ")
	if first := a.stages(a.owner, next).List[0]; first.Start != "2030-02-02" || first.Due != "2030-02-10" {
		t.Errorf("got %+v", first)
	}
}

func TestALateStageTellsTheLeadOnce(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "all")
	project := a.newProject(a.owner, "Site", url.Values{"lead": {a.member("bia")}})
	in := "project:" + idIn(project)
	plan := a.newStage(project, "Planejar", url.Values{"due": {"2030-01-10"}})
	a.newStage(project, "Vazia", url.Values{"due": {"2030-01-10"}})
	a.newTask(a.owner, "Mapa", url.Values{"relation": {in}, "stage": {plan}})
	a.relay()
	a.clear(bia)

	a.agenda(moment("2030-01-10", "12:00"))
	a.relay()
	a.agenda(moment("2030-01-11", "12:00"))
	a.agenda(moment("2030-01-12", "12:00"))
	a.relay()
	late := []string{}
	for _, one := range a.received(bia) {
		if one.Kind != string(sdk.NoticeStage) {
			continue
		}
		for _, line := range one.Lines {
			late = append(late, line.Label+" "+line.From)
			if line.Count != 1 {
				t.Errorf("got %d open tasks", line.Count)
			}
		}
	}
	if !slices.Equal(late, []string{"projects.notice.stage_late Planejar"}) {
		t.Errorf("got %q", late)
	}
}

func TestExportingTheStages(t *testing.T) {
	a := newProjectTeam(t)
	project := a.newProject(a.owner, "Site", nil)
	plan := a.newStage(project, "Planejar", url.Values{"about": {"Entender"}, "due": {"2030-01-10"}})
	a.newTask(a.owner, "Mapa", url.Values{"relation": {"project:" + idIn(project)}, "stage": {plan}})

	var document map[string][]map[string]string
	if err := json.Unmarshal([]byte(a.open(a.owner, project+"/export?format=json&parts=stages&parts=tasks").Body), &document); err != nil {
		t.Fatal(err)
	}
	if len(document["stages"]) != 1 || document["stages"][0]["name"] != "Planejar" || document["tasks"][0]["stage"] != "Planejar" {
		t.Errorf("got %v", document)
	}
	if pdf := a.open(a.owner, project+"/export?format=pdf&parts=stages").Body; !strings.HasPrefix(pdf, "%PDF") {
		t.Error("the document is not a PDF")
	}
}
