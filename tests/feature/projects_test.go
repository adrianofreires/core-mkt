package feature_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const projectsPath = "/app/projects"

// newProjectTeam is an agency whose team members read and write projects, which are always on.
func newProjectTeam(t *testing.T, options ...laraveltest.Option) *agencyTeam {
	t.Helper()
	a := newTeamOn(t, tests.New(t, options...))
	a.allowMembers("core.parties.read", "projects.read", "projects.write")

	return a
}

// newContractTeam is one that charges in dollars, as every agency of these tests, and also in reais and in euros.
func newContractTeam(t *testing.T, options ...laraveltest.Option) *agencyTeam {
	t.Helper()
	a := newProjectTeam(t, options...)
	a.charges("USD", "BRL", "EUR")

	return a
}

// charges changes the currencies of the agency, with the main one first.
func (a *agencyTeam) charges(currencies ...string) {
	a.t.Helper()
	details := a.open(a.owner, agencyPath).AssertInertia("SettingsAgency").Prop[map[string]any]("details")
	details["currency"], details["currencies"] = currencies[0], currencies[1:]
	a.sendFrom(a.owner, agencyPath, http.MethodPut, agencyPath, details)
	if got := a.open(a.owner, "/app").Prop[[]string]("agency.currencies"); !slices.Equal(got, currencies) {
		a.t.Fatalf("the agency charges in %v, want %v", got, currencies)
	}
}

func (a *agencyTeam) allowMembers(permissions ...string) {
	a.t.Helper()
	a.owner.From(a.url(rolesPath)).Put(a.url(rolesPath+"/"+a.role("Team member")), url.Values{
		"name": {"Team member"}, "dataScope": {"assigned_accounts"}, "permissions[]": permissions,
	}).AssertPropMissing("errors.name").AssertPropMissing("errors.form")
}

// form sends the fields as the browser does.
func (a *agencyTeam) form(browser *laraveltest.Client, method, path string, fields url.Values) *webtest.Response {
	a.t.Helper()
	sent := url.Values{}
	for name, values := range fields {
		sent["values["+name+"][]"] = values
	}
	browser = browser.From(a.url(projectsPath))
	switch method {
	case http.MethodPut:
		return browser.Put(a.url(path), sent)
	case http.MethodPatch, http.MethodDelete: // As JSON, which also says that a list is empty.
		body, err := json.Marshal(map[string]any{"values": fields})
		if err != nil {
			a.t.Fatal(err)
		}
		request := httptest.NewRequest(method, a.url(path), bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")

		return browser.Do(request)
	}

	return browser.Post(a.url(path), sent)
}

// newProject creates a project and returns the path of its page.
func (a *agencyTeam) newProject(browser *laraveltest.Client, name string, more url.Values) string {
	a.t.Helper()
	fields := url.Values{"name": {name}, "status": {"active"}, "lead": {a.member("owner")}}
	for _, tab := range []string{"tasks", "checklist", "notes", "activity"} {
		fields.Set("tab_"+tab, "1")
	}
	for field, values := range more {
		fields[field] = values
	}

	return projectsPath + "/" + a.form(browser, http.MethodPost, projectsPath, fields).
		AssertInertia("Record").AssertProp("record.title", name).AssertProp("status", "The project was created.").Prop[string]("id")
}

func (a *agencyTeam) projects(browser *laraveltest.Client, query string) []string {
	a.t.Helper()
	names := []string{}
	for _, row := range a.open(browser, projectsPath+query).AssertInertia("RecordList").Prop[[]struct {
		Title string `json:"title"`
	}]("list.rows") {
		names = append(names, row.Title)
	}

	return names
}

func (a *agencyTeam) assertProjects(browser *laraveltest.Client, query string, want ...string) {
	a.t.Helper()
	if got := a.projects(browser, query); !slices.Equal(got, want) {
		a.t.Errorf("%q lists %q, want %q", query, got, want)
	}
}

func idIn(path string) string { return path[strings.LastIndex(path, "/")+1:] }

func TestTheProjectsOfTheAgency(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	owner, bia := a.member("owner"), a.member("bia")
	client := a.newClient(a.owner, "Padaria São João")
	year := time.Now().UTC().Year()

	a.open(a.owner, "/app").AssertProp("menu.1.path", projectsPath).AssertProp("menu.1.label", "projects.project.title")
	a.open(a.owner, projectsPath).AssertPropCount("list.rows", 0).AssertProp("list.empty", "projects.project.empty")

	launch := a.newProject(a.owner, "Site novo", url.Values{
		"client": {idIn(client)}, "start": {"2020-01-10"}, "due": {"2020-02-10"}, "hours": {"12.5"},
		"tags": {"Web", "web", "Urgente"}, "description": {"Loja e blog."}, "team": {bia},
	})
	a.open(a.owner, launch).
		AssertProp("record.tab", "overview").AssertProp("record.status", "active").
		AssertProp("record.code", fmt.Sprintf("PRJ-%d-0001", year)).
		AssertProp("record.facts.0.cell.text", "Padaria São João").AssertProp("record.facts.0.cell.href", client).
		AssertProp("record.facts.1.cell.text", "Ana").AssertProp("record.facts.2.cell.text", "2020-01-10").
		AssertProp("record.facts.4.cell.total", 750).AssertPropCount("record.facts.5.cell.tags", 2).
		AssertProp("record.panels.0.text", "Loja e blog.").
		AssertPropCount("record.panels.1.people", 2).AssertProp("record.panels.1.people.0.role", "projects.project.lead")
	// Without a due date, and for the agency itself.
	a.newProject(a.owner, "Blog da agência", nil)
	a.newProject(a.owner, "Natal", url.Values{"due": {"2099-12-01"}, "tags": {"urgente"}, "status": {"paused"}})

	a.open(a.owner, projectsPath).
		AssertProp("list.rows.0.cells.0.text", "Padaria São João").AssertProp("list.rows.0.tags.0.name", "Urgente").
		AssertProp("list.rows.1.cells.4.text", "2099-12-01").AssertPropMissing("list.rows.1.cells.4.days").
		AssertProp("list.rows.2.cells.0.label", "projects.project.internal")
	if days := a.open(a.owner, projectsPath).Prop[int]("list.rows.0.cells.4.days"); days > -365 {
		t.Errorf("got %d days left, want a project that is years late", days)
	}
	a.assertProjects(a.owner, "", "Site novo", "Natal", "Blog da agência")
	a.assertProjects(a.owner, "?search=SAO+joao", "Site novo")
	a.assertProjects(a.owner, "?search=urg", "Site novo", "Natal")
	a.assertProjects(a.owner, "?search=0002", "Blog da agência")
	a.assertProjects(a.owner, "?search=%25")
	a.assertProjects(a.owner, "?status=paused", "Natal")
	a.assertProjects(a.owner, "?client="+idIn(client), "Site novo")
	a.assertProjects(a.owner, "?client=none", "Natal", "Blog da agência")
	a.assertProjects(a.owner, "?status=wrong%00&client=x&tag=y")
	a.assertProjects(a.owner, "?tag="+a.open(a.owner, projectsPath).Prop[string]("list.filters.6.options.0.value"), "Site novo", "Natal")

	// The shortcut in the list.
	a.owner.From(a.url(projectsPath)).Put(a.url(launch+"/status"), url.Values{"status": {"done"}}).
		AssertInertia("RecordList").AssertProp("status", "Site novo: Done.").AssertPropCount("list.rows", 2)
	a.owner.Put(a.url(launch+"/status"), url.Values{"status": {"wrong"}}).AssertNotFound()
	a.assertProjects(a.owner, "?status=done", "Site novo")
	a.assertProjects(a.owner, "?status=", "Site novo", "Natal", "Blog da agência")

	// The form starts with what is there, and keeps the code.
	a.open(a.owner, launch+"/edit").AssertInertia("RecordForm").AssertProp("operation", "edit").AssertProp("title", "Site novo").
		AssertProp("fields.0.max", 160).AssertPropMissing("fields.9.max"). // A limit of zero would refuse every text.
		AssertProp("fields.6.options.0.detail", "Owner").AssertProp("fields.7.value", []string{"12.5"}).AssertProp("fields.8.value", []string{"Urgente", "Web"})
	a.form(a.owner, http.MethodPut, launch, url.Values{"name": {"Site"}, "status": {"active"}, "lead": {bia}}).
		AssertProp("status", "The project was saved.").AssertProp("record.title", "Site").
		AssertProp("record.code", fmt.Sprintf("PRJ-%d-0001", year)).
		AssertProp("record.facts.0.cell.label", "projects.project.internal").AssertPropCount("record.panels.1.people", 1).
		// Nobody checked any tab in this form.
		AssertPropCount("record.tabs", 4).AssertPropMissing("children") // The overview, the hours, the files, and the comments.
	a.form(a.owner, http.MethodPut, launch, url.Values{"name": {"Site"}, "status": {"active"}, "lead": {bia}, "tab_activity": {"1"}, "hides_tasks": {"1"}}).
		AssertPropCount("record.tabs", 5)

	// The team, whose lead stays.
	act := func(name string, fields url.Values) *webtest.Response {
		return a.form(a.owner, http.MethodPost, launch+"/actions/"+name, fields)
	}
	act("team_add", url.Values{"person": {owner}}).AssertProp("status", "The team was changed.")
	act("team_remove", url.Values{"person": {bia}}).AssertProp("errors.person", "Choose another lead before removing this person.")
	act("team_add", url.Values{"person": {"nobody"}}).AssertProp("errors.person", "Choose someone of the agency's team.")
	act("team_remove", url.Values{"person": {owner}}).AssertPropMissing("errors.person")
	act("missing", nil).AssertNotFound()

	events := a.open(a.owner, launch+"?tab=activity").AssertProp("record.tab", "activity").Prop[[]struct {
		Person string            `json:"person"`
		Label  string            `json:"label"`
		Values map[string]string `json:"values"`
		From   struct {
			Text   string   `json:"text"`
			People []string `json:"people"`
		} `json:"from"`
	}]("record.panels.0.entries")
	labels := []string{}
	for _, event := range events {
		labels = append(labels, strings.TrimPrefix(event.Label, "projects.activity."))
	}
	// The history keeps what each field was before.
	if want := []string{
		"person_removed", "person_added", "changed_settings", "changed_settings", "changed_tags", "changed_team", "changed_lead", "changed_hours",
		"changed_due", "changed_start", "changed_status", "changed_client", "changed_description", "changed_name", "changed_status", "created",
	}; !slices.Equal(labels, want) || events[4].From.Text != "Urgente, Web" || !slices.Equal(events[6].From.People, []string{"Ana"}) ||
		events[11].From.Text != "Padaria São João" || events[13].From.Text != "Site novo" || events[0].Person != "Ana" || events[0].Values["person"] != "Ana" {
		t.Errorf("got the events %v, %v, want %v", labels, events[0], want)
	}
	assertAudited(t, a.domain, "projects.project.created")
	assertAudited(t, a.domain, "projects.project.team_add")
}

func TestProjectFormsRefuseBadValues(t *testing.T) {
	a := newProjectTeam(t)
	owner := a.member("owner")
	for name, test := range map[string]struct {
		fields         url.Values
		field, message string
	}{
		"no name":            {url.Values{"name": {"  "}}, "name", "Fill in this field."},
		"long name":          {url.Values{"name": {strings.Repeat("é", 161)}}, "name", "Use at most 160 characters."},
		"unknown status":     {url.Values{"status": {"late"}}, "status", "Choose one of the options."},
		"unknown client":     {url.Values{"client": {owner}}, "client", "Choose one of the options."},
		"unknown lead":       {url.Values{"lead": {""}}, "lead", "Choose one of the options."},
		"wrong date":         {url.Values{"due": {"2026-02-30"}}, "due", "Type a valid date."},
		"due before start":   {url.Values{"start": {"2026-03-02"}, "due": {"2026-03-01"}}, "due", "The due date cannot come before the start."},
		"negative hours":     {url.Values{"hours": {"-1"}}, "hours", "Type a number from 0 to 100000."},
		"hours not a number": {url.Values{"hours": {"NaN"}}, "hours", "Type a number from 0 to 100000."},
		"long tag":           {url.Values{"tags": {strings.Repeat("x", 31)}}, "tags", "Each tag has at most 30 characters."},
		"many tags":          {url.Values{"tags": strings.Split("abcdefghijk", "")}, "tags", "Choose at most 10 tags."},
	} {
		t.Run(name, func(t *testing.T) {
			fields := url.Values{"name": {"Site"}, "status": {"planned"}, "lead": {owner}}
			for field, values := range test.fields {
				fields[field] = values
			}
			a.form(a.owner, http.MethodPost, projectsPath, fields).AssertInertia("RecordList").
				AssertProp("errors."+test.field, test.message).AssertPropCount("list.rows", 0)
		})
	}
	// A code is not spent on what was refused.
	a.open(a.owner, a.newProject(a.owner, "Site", nil)).AssertProp("record.code", fmt.Sprintf("PRJ-%d-0001", time.Now().UTC().Year()))
}

// Whoever has a limited scope does not see, even by its address, a project that is not theirs.
func TestOnlyTheProjectsInReachExist(t *testing.T) {
	a := newProjectTeam(t)
	onTeam, ofClient, own := a.limited("bia", "assigned_records"), a.limited("caio", "assigned_accounts"), a.limited("davi", "own_only")
	client, other := a.newClient(a.owner, "Padaria"), a.newClient(a.owner, "Oficina")
	a.put(a.owner, client+"/team", url.Values{"team[]": {a.member("caio")}}).AssertPropMissing("errors.form")

	padaria := a.newProject(a.owner, "Da padaria", url.Values{"client": {idIn(client)}, "due": {"2030-01-01"}, "tags": {"Secreta"}})
	oficina := a.newProject(a.owner, "Da oficina", url.Values{"client": {idIn(other)}, "due": {"2030-01-02"}, "team": {a.member("bia"), a.member("davi")}})
	interno := a.newProject(a.owner, "Interno", nil)

	a.assertProjects(a.owner, "", "Da padaria", "Da oficina", "Interno")
	a.assertProjects(onTeam, "", "Da oficina")
	a.assertProjects(ofClient, "", "Da padaria")
	a.assertProjects(own, "")
	a.assertProjects(onTeam, "?search=padaria")
	a.assertProjects(onTeam, "?search=secreta")
	a.assertProjects(onTeam, "?status=&client="+idIn(client))
	a.open(own, projectsPath).AssertProp("list.empty", "projects.project.empty_limited")

	hidden := func(browser *laraveltest.Client, project string) {
		t.Helper()
		for _, path := range []string{"", "?tab=notes", "?tab=tasks", "/edit", "/copy", "/export?format=json&parts=project"} {
			a.open(browser, project+path).AssertNotFound()
		}
		fields := url.Values{"name": {"Meu"}, "status": {"done"}, "lead": {a.member("owner")}}
		a.form(browser, http.MethodPut, project, fields).AssertNotFound()
		a.form(browser, http.MethodPost, project+"/copy", fields).AssertNotFound()
		browser.Put(a.url(project+"/status"), url.Values{"status": {"done"}}).AssertNotFound()
		a.form(browser, http.MethodPost, project+"/actions/team_add", url.Values{"person": {a.member("bia")}}).AssertNotFound()
		a.form(browser, http.MethodPost, project+"/actions/team_remove", url.Values{"person": {a.member("bia")}}).AssertNotFound()
		a.form(browser, http.MethodPost, project+"/actions/note_save", url.Values{"title": {"x"}}).AssertNotFound()
		a.form(browser, http.MethodPost, project+"/actions/task_add", url.Values{"name": {"x"}}).AssertNotFound()
		a.form(browser, http.MethodPost, project+"/actions/checklist", url.Values{"change": {`{"op":"list_add","list":"` + sdk.NewID() + `","name":"x"}`}}).AssertNotFound()
		a.form(browser, http.MethodDelete, project, url.Values{"code": {"PRJ"}}).AssertNotFound()
	}
	hidden(onTeam, padaria)
	hidden(onTeam, interno)
	hidden(ofClient, oficina)
	hidden(ofClient, interno)
	hidden(own, oficina)
	a.open(a.owner, projectsPath+"/new-one").AssertNotFound()

	// On the team, one knows for whom it is, but not the client's record.
	a.open(onTeam, oficina).AssertProp("record.facts.0.cell.text", "Oficina").AssertPropMissing("record.facts.0.cell.href")
	a.open(onTeam, other).AssertNotFound()
	if options := a.open(onTeam, projectsPath+"/new").Prop[[]any]("fields.1.options"); len(options) != 1 {
		t.Errorf("got %d clients to choose, want only the internal project", len(options))
	}
	a.form(onTeam, http.MethodPost, projectsPath, url.Values{
		"name": {"Site"}, "status": {"planned"}, "lead": {a.member("bia")}, "client": {idIn(other)},
	}).AssertProp("errors.client", "Choose one of the options.")

	// Whoever creates a project sees it, and nobody leaves the only thing that shows it to them.
	mine := a.newProject(onTeam, "Da Bia", nil)
	a.assertProjects(onTeam, "?team="+a.member("bia"), "Da oficina", "Da Bia")
	a.form(onTeam, http.MethodPost, mine+"/actions/team_remove", url.Values{"person": {a.member("bia")}}).AssertPropMissing("errors.person")
	a.assertProjects(onTeam, "", "Da oficina", "Da Bia")
	a.form(onTeam, http.MethodPost, oficina+"/actions/team_remove", url.Values{"person": {a.member("bia")}}).
		AssertProp("errors.person", "Without you on the team, you would no longer see this project. Someone who sees every project can remove you.")
	a.newProject(own, "Do Davi", nil)
	a.assertProjects(own, "", "Do Davi")

	// Leaving the team closes the door at once.
	a.form(a.owner, http.MethodPost, oficina+"/actions/team_remove", url.Values{"person": {a.member("bia")}})
	hidden(onTeam, oficina)
}

func TestProjectsNeedPermission(t *testing.T) {
	a := newProjectTeam(t)
	reader := a.limited("bia", "all")
	project := a.newProject(a.owner, "Site", nil)

	a.allowMembers("projects.read")
	a.open(reader, project).AssertProp("canWrite", false).AssertPropMissing("record.panels.1.add").
		AssertProp("record.facts.0.cell.label", "projects.project.internal")
	for _, path := range []string{projectsPath + "/new", project + "/edit", project + "/copy"} {
		a.open(reader, path).AssertNotFound()
	}
	a.form(reader, http.MethodPost, projectsPath, url.Values{"name": {"x"}}).AssertNotFound()
	a.form(reader, http.MethodPut, project, url.Values{"name": {"x"}}).AssertNotFound()
	reader.Put(a.url(project+"/status"), url.Values{"status": {"done"}}).AssertNotFound()
	a.form(reader, http.MethodPost, project+"/actions/team_add", url.Values{"person": {a.member("bia")}}).AssertNotFound()
	a.form(reader, http.MethodPost, project+"/actions/note_save", url.Values{"title": {"Minha"}}).AssertProp("status", "The note was saved.")

	a.allowMembers("core.parties.read")
	a.open(reader, project).AssertNotFound()
	a.open(reader, projectsPath).AssertNotFound()
	a.open(reader, "/app").AssertPropCount("menu", 0)

	// Projects are a part of the system, so nobody turns them off or finds them among the modules.
	activation(a.owner, a.domain, "projects", false).AssertNotFound()
	a.open(a.owner, modulesPath).AssertPropCount("modules", 3).AssertProp("modules.0.id", "approvals").AssertProp("modules.1.id", "brazil").AssertProp("modules.2.id", "finance")
	a.open(a.owner, project).AssertOK()
}

func TestNotesArePrivateToTheirAuthor(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "all")
	project := a.newProject(a.owner, "Site", nil)
	note := func(browser *laraveltest.Client, action string, fields url.Values) *webtest.Response {
		return a.form(browser, http.MethodPost, project+"/actions/"+action, fields)
	}

	note(bia, "note_save", url.Values{"title": {" "}}).AssertProp("errors.title", "Give the note a title.")
	note(bia, "note_save", url.Values{"title": {"Senha do wi-fi"}, "text": {"abc"}}).AssertProp("status", "The note was saved.")
	id := a.open(bia, project+"?tab=notes").AssertProp("record.tabs.7.count", 1).
		AssertProp("record.panels.0.entries.0.title", "Senha do wi-fi").Prop[string]("record.panels.0.entries.0.id")

	// Not even the owner of the agency.
	a.open(a.owner, project+"?tab=notes").AssertProp("record.tabs.7.count", 0).AssertPropMissing("record.panels.0.entries")
	note(a.owner, "note_save", url.Values{"id": {id}, "title": {"x"}}).AssertNotFound()
	note(a.owner, "note_delete", url.Values{"id": {id}}).AssertNotFound()
	note(bia, "note_delete", url.Values{"id": {"wrong"}}).AssertNotFound()

	note(bia, "note_save", url.Values{"id": {id}, "title": {"Wi-fi"}, "text": {"def"}}).AssertProp("status", "The note was saved.")
	a.open(bia, project+"?tab=notes").AssertPropCount("record.panels.0.entries", 1).AssertProp("record.panels.0.entries.0.text", "def")
	note(bia, "note_delete", url.Values{"id": {id}}).AssertProp("status", "The note was deleted.")
	a.open(bia, project+"?tab=notes").AssertProp("record.tabs.7.count", 0)

	// The activity, which the whole team reads, says nothing about them.
	a.open(a.owner, project+"?tab=activity").AssertPropCount("record.panels.0.entries", 1)
}

func TestTheProjectsOfAnotherAgencyDoNotExist(t *testing.T) {
	a, b := newProjectTeam(t), newProjectTeam(t)
	project := a.newProject(a.owner, "Site", url.Values{"tags": {"Web"}})

	b.assertProjects(b.owner, "?status=")
	b.open(b.owner, project).AssertNotFound()
	b.open(b.owner, project+"/edit").AssertNotFound()
	b.form(b.owner, http.MethodPost, project+"/copy", url.Values{"name": {"x"}, "status": {"active"}, "lead": {b.member("owner")}}).AssertNotFound()
	b.owner.Put(b.url(project+"/status"), url.Values{"status": {"done"}}).AssertNotFound()
	b.open(b.owner, projectsPath).AssertPropCount("list.filters.6.options", 0)
	b.open(b.owner, b.newProject(b.owner, "Meu", nil)).AssertProp("record.code", fmt.Sprintf("PRJ-%d-0001", time.Now().UTC().Year()))
}

func TestCopyingAProject(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	project := a.newProject(a.owner, "Site", url.Values{
		"start": {"2020-01-10"}, "due": {"2020-01-30"}, "tags": {"Web"}, "team": {a.member("bia")}, "status": {"done"}, "hours": {"8"},
	})
	a.form(a.owner, http.MethodPost, project+"/actions/note_save", url.Values{"title": {"Minha"}})

	fields := url.Values{}
	page := a.open(a.owner, project+"/copy").AssertInertia("RecordForm").AssertProp("operation", "copy")
	for _, field := range page.Prop[[]struct {
		Name  string   `json:"name"`
		Value []string `json:"value"`
	}]("fields") {
		fields[field.Name] = field.Value
	}
	start, _ := time.Parse(time.DateOnly, fields.Get("start"))
	due, _ := time.Parse(time.DateOnly, fields.Get("due"))
	if fields.Get("name") != "Copy of Site" || fields.Get("status") != "planned" || due.Sub(start) != 20*24*time.Hour ||
		time.Since(start).Abs() > 48*time.Hour || len(fields["team"]) != 2 {
		t.Errorf("got the form %v", fields)
	}

	copied := a.form(a.owner, http.MethodPost, project+"/copy", fields).AssertInertia("Record").AssertProp("record.title", "Copy of Site").
		AssertProp("record.facts.5.cell.tags.0.name", "Web").AssertPropCount("record.panels.1.people", 2).Prop[string]("id")
	if copied == idIn(project) {
		t.Fatal("the copy is the original")
	}
	year := time.Now().UTC().Year()
	a.open(a.owner, projectsPath+"/"+copied+"?tab=activity").AssertProp("record.tabs.7.count", 0).
		AssertPropCount("record.panels.0.entries", 1).AssertProp("record.panels.0.entries.0.values.code", fmt.Sprintf("PRJ-%d-0001", year))
}

func TestExportingAProject(t *testing.T) {
	a := newProjectTeam(t)
	project := a.newProject(a.owner, "=1+1", url.Values{"hours": {"1.5"}, "description": {"Olá, \"mundo\""}})
	code := fmt.Sprintf("PRJ-%d-0001", time.Now().UTC().Year())
	export := func(query string) *webtest.Response { return a.open(a.owner, project+"/export?"+query) }

	sheet := export("format=csv&parts=description").AssertDownload(code + ".csv").Body
	if !strings.HasPrefix(sheet, "\ufeffcode,name,") || !strings.Contains(sheet, code+",'=1+1,") || !strings.Contains(sheet, `"Olá, ""mundo"""`) {
		t.Errorf("got the spreadsheet %q", sheet)
	}

	var document map[string][]map[string]string
	if err := json.Unmarshal([]byte(export("format=json&parts=project&parts=activity").AssertDownload(code+".json").Body), &document); err != nil {
		t.Fatal(err)
	}
	if document["project"][0]["name"] != "=1+1" || document["project"][0]["estimated_hours"] != "1.5" || document["activity"][0]["event"] != "created the project" {
		t.Errorf("got %v", document)
	}

	both := []byte(export("format=csv&parts=project&parts=activity&parts=notes").AssertDownload(code + ".zip").Body)
	archive, err := zip.NewReader(bytes.NewReader(both), int64(len(both)))
	if err != nil || len(archive.File) != 2 {
		t.Fatalf("got %v, %v, want two spreadsheets", archive, err)
	}
	file, err := archive.Open("activity.csv")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(file); !strings.Contains(string(got), "Ana,created the project") {
		t.Errorf("got %q", got)
	}

	// The same, on paper.
	paper := export("format=pdf&parts=project&parts=description&parts=tasks&parts=checklists&parts=activity").AssertDownload(code + ".pdf").Body
	if !strings.HasPrefix(paper, "%PDF-") {
		t.Errorf("got %.40q", paper)
	}

	// What the settings of the project hide leaves its export too.
	hidden := a.newProject(a.owner, "Quiet", url.Values{"tasks": {sdk.EncodeRow("Secret", "", "", "")}, "tab_tasks": {}, "tab_checklist": {}, "tab_activity": {}})
	a.open(a.owner, hidden).AssertPropCount("exports", 2)
	a.open(a.owner, project).AssertPropCount("exports", 5)
	document = nil
	left := a.open(a.owner, hidden+"/export?format=json&parts=project&parts=tasks&parts=checklists&parts=activity").Body
	if err := json.Unmarshal([]byte(left), &document); err != nil || len(document) != 1 || document["project"] == nil {
		t.Errorf("got %v, %v, want only the project", document, err)
	}
	a.open(a.owner, hidden+"/export?format=pdf&parts=tasks").AssertNotFound()

	export("format=csv").AssertNotFound()
	export("format=xml&parts=project").AssertNotFound()
	assertAudited(t, a.domain, "projects.project.exported")
}

func TestTheListOfProjectsHasPages(t *testing.T) {
	a := newProjectTeam(t)
	for i := range 52 {
		more := url.Values{}
		if i%2 == 0 {
			more.Set("due", "2030-01-01")
		}
		a.newProject(a.owner, fmt.Sprintf("Projeto %02d", i), more)
	}
	first := a.projects(a.owner, "")
	last := a.open(a.owner, projectsPath).AssertProp("list.more", true).Prop[string]("list.rows.49.id")
	second := a.projects(a.owner, "?after="+last)
	a.open(a.owner, projectsPath+"?after="+last).AssertProp("list.more", false).AssertProp("laterPage", true)
	all := append(slices.Clone(first), second...)
	slices.Sort(all)
	if len(first) != 50 || len(second) != 2 || len(slices.Compact(all)) != 52 {
		t.Errorf("got pages of %d and %d", len(first), len(second))
	}
}

func TestTheLogoOfAClient(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_records")
	client := a.newClient(a.owner, "Padaria")
	project := a.newProject(a.owner, "Site", url.Values{"client": {idIn(client)}, "team": {a.member("bia")}})
	upload := func(browser *laraveltest.Client, file webtest.File) *webtest.Response {
		return browser.From(a.url(client)).Upload(a.url(client+"/logo"), url.Values{}, file)
	}

	upload(a.owner, webtest.FakeFile("logo", "logo.png", 100)).AssertProp("errors.logo", "Choose a PNG or JPEG image of up to 2 MB and 40 megapixels.")
	logo := upload(a.owner, webtest.FakeImage("logo", "logo.png", 400, 200)).AssertInertia("Client").
		AssertProp("status", "The logo was saved.").Prop[string]("client.logo")
	a.open(a.owner, logo).AssertOK().AssertHeader("Content-Type", "image/png").
		AssertHeader("Cache-Control", "private, max-age=31536000, immutable").AssertHeader("X-Content-Type-Options", "nosniff")
	a.open(a.owner, projectsPath).AssertProp("list.rows.0.cells.0.image", logo)

	// On the team of the project, one sees the logo but not the client.
	a.open(bia, project).AssertProp("record.facts.0.cell.image", logo)
	a.open(bia, logo).AssertOK()
	a.open(bia, clientsPath+"/"+idIn(client)).AssertNotFound()
	a.open(bia, "/app/logos/"+idIn(client)+"/"+strings.Repeat("0", 64)).AssertNotFound()
	upload(bia, webtest.FakeImage("logo", "logo.png", 10, 10)).AssertForbidden()
	stranger := newTeam(t)
	stranger.open(stranger.owner, logo).AssertNotFound()
	a.client.NewBrowser().WithoutRedirects().Do(tests.Request(a.domain, logo)).AssertRedirect("/auth/agency/login")

	a.remove(a.owner, client+"/logo").AssertProp("status", "The logo was removed.").AssertProp("client.logo", "")
	a.open(a.owner, logo).AssertNotFound()
	assertAudited(t, a.domain, "core.clients.logo_changed")
	assertAudited(t, a.domain, "core.clients.logo_removed")
}
