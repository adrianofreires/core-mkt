package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// serviceNamed creates a service of the catalog and returns its ID.
func (a *agencyTeam) serviceNamed(name string, more map[string]any) string {
	a.t.Helper()
	fields := map[string]any{"name": name}
	for key, value := range more {
		fields[key] = value
	}
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, fields).AssertPropMissing("errors.name")
	for _, one := range a.open(a.owner, servicesPath).Prop[[]sdk.Service]("services") {
		if one.Name == name {
			return one.ID
		}
	}
	a.t.Fatalf("the catalog has no %s", name)

	return ""
}

// deliveries are the rows of the tab with the projects of a contract.
func (a *agencyTeam) deliveries(browser *laraveltest.Client, contract string) (rows []string) {
	a.t.Helper()
	page := a.open(browser, contract+"?tab=projects").AssertInertia("Record").AssertProp("record.tab", "projects")
	for _, row := range page.Prop[sdk.Grid]("record.panels.0.table").Rows {
		said := row.Cells[0].Text
		if mark := row.Cells[0].Mark; mark != nil {
			said += " (" + strings.TrimPrefix(mark.Label, "contracts.works.") + ")"
		}
		said += ": " + row.Cells[1].Text + strings.TrimPrefix(row.Cells[1].Label, "contracts.works.")
		if row.Cells[2].Values != nil {
			said += fmt.Sprintf(", %v of %v", row.Cells[2].Values["done"], row.Cells[2].Values["total"])
		}
		if mark := row.Cells[2].Mark; mark != nil {
			said += fmt.Sprintf(", %d open", mark.Count)
		}
		rows = append(rows, said)
	}

	return rows
}

func (a *agencyTeam) assertDeliveries(browser *laraveltest.Client, contract string, want ...string) {
	a.t.Helper()
	if got := a.deliveries(browser, contract); !slices.Equal(got, want) {
		a.t.Errorf("the services are %q, and not %q", got, want)
	}
}

func (a *agencyTeam) tasksOf(project string) (titles []string) {
	a.t.Helper()
	for _, row := range a.open(a.owner, tasksPath+"?tab=all&status=&project="+idIn(project)).Prop[[]taskRow]("list.rows") {
		titles = append(titles, row.Title)
	}
	slices.Sort(titles)

	return titles
}

// projectOf is the path of the project that a contract names in its tab.
func (a *agencyTeam) projectOf(contract string, row int) string {
	a.t.Helper()

	return a.open(a.owner, contract+"?tab=projects").Prop[sdk.Grid]("record.panels.0.table").Rows[row].Cells[1].Href
}

func TestTheServicesOfAContractStartAProject(t *testing.T) {
	a := newContractTeam(t)
	stage := func(name string, from, to int) sdk.PlanStage {
		return sdk.PlanStage{ID: sdk.NewID(), Name: name, Color: "#0F6B5C", From: from, To: to}
	}
	plan := func(title, stageName string, from, to int) url.Values {
		first := stage(stageName, from, to)

		return url.Values{"plan": {sdk.EncodePlan(sdk.Plan{Stages: []sdk.PlanStage{first}, Tasks: []sdk.PlanTask{
			{ID: sdk.NewID(), Title: title + " 1", Stage: first.ID, Due: 2}, {ID: sdk.NewID(), Title: title + " 2", Stage: first.ID, Due: 3},
		}})}}
	}
	social := a.newTemplate("projects", "Monthly posts", plan("Post", "Production", 1, 5))
	ads := a.newTemplate("projects", "Ads", plan("Campaign", "Production", 3, 9))
	a.open(a.owner, servicesPath).AssertPropCount("templates", 2)
	first := monthlyLine("Social media", 5000_00)
	first.Service = a.serviceNamed("Social media", map[string]any{"template": social})
	first.Includes, first.Needs, first.Base = "Feed and stories", "Photos", ""
	second := monthlyLine("Paid ads", 3219_87)
	second.Service = a.serviceNamed("Paid ads", map[string]any{"template": ads})
	third := onceLine("Shooting", 900_00)
	others := monthlyLine("Ads of the client", 7000_00)
	others.Money = sdk.MoneyOthers
	client, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	contract, _, today := a.signedContract(client, "Marketing", url.Values{"deal": {dealOf(nil, first, second, third, others)}, "at_end": {"open"}})
	a.assertDeliveries(a.owner, contract, "Social media: nobody", "Paid ads: nobody", "Shooting: nobody")

	draft := a.newContract(client, "Draft", nil)
	a.assertDeliveries(a.owner, draft, "Social media: later", "Setup: later")
	a.open(a.owner, draft+"/asks/project_new").AssertNotFound()

	form := a.asked(a.owner, contract, "project_new")
	if len(form.About) != 4 || form.About[1].Values["template"] != "Monthly posts" || form.About[3].Key != "contracts.works.brings_one" {
		t.Errorf("the form says %+v", form.About)
	}
	services := form.Fields[1].Value
	if len(services) != 3 || form.Fields[3].Value[0] != "Marketing, Aurora" {
		t.Errorf("the form has %+v", form.Fields)
	}

	// Two services in one project share the stage with the same name, and their tasks say which service they are of.
	a.resolve(a.owner, contract, "project_new", url.Values{"services": {}}).AssertProp("errors.services", "Choose one of the options.")
	a.resolve(a.owner, contract, "project_new", url.Values{"due": {sdk.AddDays(today, -1)}, "start": {today}}).AssertProp("errors.due", "The due date cannot come before the start.")
	a.resolve(a.owner, contract, "project_new", url.Values{"services": services[:2], "start": {today}, "due": {""}}).AssertProp("status", "Project created, with 4 tasks.")
	project := a.projectOf(contract, 0)
	if again := a.projectOf(contract, 1); again != project || project == "" {
		t.Fatalf("the projects are %q and %q", project, again)
	}
	a.assertDeliveries(a.owner, contract, "Social media: Marketing, Aurora, 0 of 4", "Paid ads: Marketing, Aurora, 0 of 4", "Shooting: nobody")
	if got := a.tasksOf(project); !slices.Equal(got, []string{"Campaign 1", "Campaign 2", "Post 1", "Post 2"}) {
		t.Errorf("the project has %q", got)
	}
	if n := countSeen(t, a.domain, `SELECT count(*) FROM mod_projects.stages`); n != 1 {
		t.Errorf("the project has %d stages", n)
	}
	if n := countSeen(t, a.domain, `SELECT count(*) FROM mod_projects.tasks WHERE service_name = 'Paid ads'`); n != 2 {
		t.Errorf("%d tasks are of the ads", n)
	}
	a.resolve(a.owner, contract, "project_new", nil).AssertProp("status", "Project created, with 1 task.")
	if got := a.tasksOf(a.projectOf(contract, 2)); !slices.Equal(got, []string{"Shooting"}) {
		t.Errorf("without a template, the project has %q", got)
	}
	a.open(a.owner, contract+"/asks/project_new").AssertNotFound()

	// The link goes away and comes back, only to a project of the same client.
	a.resolve(a.owner, contract, "project_unlink", url.Values{"services": services[1:2]}).AssertProp("status", "Services unlinked. The project and its tasks stay as they are.")
	a.assertDeliveries(a.owner, contract, "Social media: Marketing, Aurora, 0 of 4", "Paid ads: nobody", "Shooting: Shooting, Aurora, 0 of 1")
	foreign := a.newProject(a.owner, "Of another client", url.Values{"client": {idIn(other)}})
	a.resolve(a.owner, contract, "project_link", url.Values{"project": {idIn(foreign)}}).AssertProp("errors.project", "Choose one of the options.")
	a.resolve(a.owner, contract, "project_link", url.Values{"project": {idIn(project)}}).AssertProp("status", "Services linked to the project.")

	// Everybody of the project reads what was agreed, and nothing about its price or its contract.
	bia := a.limited("bia", "all")
	page := a.open(bia, project).AssertInertia("Record").AssertDontSee("5000").AssertDontSee("500000").AssertDontSee("321987").AssertDontSee(idIn(contract))
	told := []sdk.Panel{}
	for _, panel := range page.Prop[[]sdk.Panel]("record.panels") {
		if panel.Label == "contracts.told.title" {
			told = append(told, panel)
		}
	}
	if len(told) != 1 || len(told[0].Table.Rows) != 2 || told[0].Table.Rows[0].Details[0].Cell.Text != "Feed and stories" {
		t.Errorf("the project says %+v", told)
	}
	a.open(a.owner, project).AssertSee(idIn(contract)).AssertSee("Feed and stories")
	a.allow("Team member", "core.parties.read", "projects.read", "projects.write", "contracts.read")
	a.open(bia, project).AssertSee(idIn(contract))

	// Whoever does not see projects learns that there is one, and not its name.
	a.allow("Team member", "core.parties.read", "contracts.read")
	a.assertDeliveries(bia, contract, "Social media: hidden", "Paid ads: hidden", "Shooting: hidden")
	a.open(bia, contract+"?tab=projects").AssertDontSee("Marketing, Aurora").AssertDontSee(idIn(project))
	a.open(bia, contract+"/asks/project_unlink").AssertNotFound()

	// Closing says what stays open, and closes nothing.
	seen, _ := a.looks(a.owner, contract+"/asks/close/look", url.Values{"asked_on": {today}, "last": {today}, "why": {"client"}})
	counts := []any{}
	for _, note := range seen.Notes {
		if note.Key == "contracts.works.stays_open" {
			counts = append(counts, note.Values["count"])
		}
	}
	if fmt.Sprint(counts) != "[4 1]" {
		t.Errorf("the notes are %+v", seen.Notes)
	}

	// An addendum takes a service away, and its tasks still show.
	first.ID = services[0]
	addendum := addendaPath + "/" + a.form(a.owner, http.MethodPost, addendaPath, url.Values{"contract": {idIn(contract)}, "revision": {"0"}, "currency": {"BRL"}, "start": {today}, "lasts": {"open"}, "reason": {"Without ads"},
		"deal": {dealOf(nil, first, monthlyLine("E-mail", 400_00))}}).AssertInertia("Record").AssertProp("record.title", "Addendum 1").Prop[string]("id")
	a.resolve(a.owner, addendum, "sign", url.Values{"names": {"Ana"}}).AssertProp("record.tab", "term")
	a.assertDeliveries(a.owner, contract, "Social media: Marketing, Aurora, 0 of 4", "E-mail: nobody", "Shooting: Shooting, Aurora, 0 of 1", "Paid ads (gone): Marketing, Aurora, 0 of 4, 2 open")

	// A project that somebody deleted counts as none.
	a.form(a.owner, http.MethodDelete, project, url.Values{"code": {a.open(a.owner, project).Prop[string]("record.code")}})
	a.assertDeliveries(a.owner, contract, "Social media: nobody", "E-mail: nobody", "Shooting: Shooting, Aurora, 0 of 1")
}
