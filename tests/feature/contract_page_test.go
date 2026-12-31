package feature_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// contractTasks are the rows of the tab with the tasks of a contract, and what the person may do with them.
func (a *agencyTeam) contractTasks(browser *laraveltest.Client, contract string) (rows, turns []string) {
	a.t.Helper()
	panel := a.open(browser, contract+"?tab=tasks").AssertProp("record.tab", "tasks").Prop[sdk.Panel]("record.panels.0")
	for _, row := range panel.Table.Rows {
		rows = append(rows, row.Cells[0].Text+strings.TrimPrefix(row.Cells[0].Label, "contracts.tasks.")+": "+strings.Join(row.Cells[2].People, ", ")+" "+row.Cells[3].Text)
	}
	for _, turn := range panel.Turns {
		turns = append(turns, turn.Ask)
	}

	return rows, turns
}

// said is the history of a contract, the last event first, with the names that the person reads.
func (a *agencyTeam) said(browser *laraveltest.Client, contract string) (all []string) {
	a.t.Helper()
	for _, entry := range a.open(browser, contract+"?tab=activity").Prop[[]sdk.Entry]("record.panels.0.entries") {
		said := strings.TrimPrefix(entry.Label, "contracts.activity.")
		for _, name := range []string{"name", "text"} {
			if value, ok := entry.Values[name].(string); ok {
				said += " " + value
			}
		}
		all = append(all, said)
	}

	return all
}

func TestTheTasksOfAContract(t *testing.T) {
	a := newContractTeam(t)
	client, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	contract := a.newContract(client, "Marketing", nil)
	a.open(a.owner, contract).AssertDontSee(`"ask_project_new"`)
	if rows, turns := a.contractTasks(a.owner, contract); len(rows) > 0 || !slices.Equal(turns, []string{"task_new", "task_link"}) {
		t.Errorf("a new contract has %q, and offers %q", rows, turns)
	}
	a.open(a.owner, contract+"/asks/task_unlink").AssertNotFound()

	// A new one is of the client and of the contract, and needs no project.
	a.resolve(a.owner, contract, "task_new", url.Values{"name": {" "}}).AssertProp("errors.name", "Fill in this field.")
	a.resolve(a.owner, contract, "task_new", url.Values{"name": {"Call them"}, "due": {"2030-01-10"}}).AssertProp("status", "Task created.")
	if n := countSeen(t, a.domain, `SELECT count(*) FROM mod_projects.tasks WHERE title = 'Call them' AND project_id IS NULL AND client_id = '`+idIn(client)+`' AND due_on = '2030-01-10'`); n != 1 {
		t.Errorf("there are %d tasks of the client", n)
	}

	// Another one, only of the same client.
	mine := a.newTask(a.owner, "Review the agenda", url.Values{"relation": {"client:" + idIn(client)}})
	foreign := a.newTask(a.owner, "Of another client", url.Values{"relation": {"client:" + idIn(other)}})
	a.resolve(a.owner, contract, "task_link", url.Values{"task": {idIn(foreign)}}).AssertProp("errors.task", "Choose one of the options.")
	a.resolve(a.owner, contract, "task_link", url.Values{"task": {idIn(mine)}}).AssertProp("status", "Task linked to the contract.")
	a.resolve(a.owner, contract, "task_link", url.Values{"task": {idIn(mine)}}).AssertProp("errors.task", "Choose one of the options.")
	rows, turns := a.contractTasks(a.owner, contract)
	if len(rows) != 2 || !strings.HasPrefix(rows[0], "Call them: ") || !strings.HasSuffix(rows[0], " 2030-01-10") || !slices.Contains(turns, "task_unlink") {
		t.Errorf("the contract has %q, and offers %q", rows, turns)
	}

	// The task names the contract only to who sees it.
	a.open(a.owner, mine).AssertSee("contracts.told.contract").AssertSee(contract + "?tab=tasks")
	a.allow("Team member", "core.parties.read", "projects.read")
	bia := a.limited("bia", "all")
	a.open(bia, mine).AssertOK().AssertDontSee("contracts.told").AssertDontSee(idIn(contract))

	// Whoever reads the contract and not the task learns only that there is one, also in the history.
	a.allow("Team member", "core.parties.read", "contracts.read")
	if rows, turns := a.contractTasks(bia, contract); !slices.Equal(rows, []string{"hidden:  ", "hidden:  "}) || len(turns) > 0 {
		t.Errorf("without the tasks, they see %q, and %q", rows, turns)
	}
	if got := a.said(bia, contract); !slices.Equal(got, []string{"hidden_task_linked", "hidden_task_made", "created"}) {
		t.Errorf("without the tasks, the history says %q", got)
	}
	a.open(bia, contract+"/asks/task_unlink").AssertNotFound()

	// The link goes away, and the task stays. One that somebody deletes leaves by itself.
	a.resolve(a.owner, contract, "task_unlink", url.Values{"tasks": {idIn(mine)}}).AssertProp("status", "Unlinked. The tasks still exist, without the contract.")
	a.open(a.owner, mine).AssertOK().AssertDontSee("contracts.told")
	if got := a.said(a.owner, contract); !slices.Equal(got, []string{"task_unlinked Review the agenda", "task_linked Review the agenda", "task_made Call them", "created"}) {
		t.Errorf("the history says %q", got)
	}
	made := a.open(a.owner, contract+"?tab=tasks").Prop[sdk.Grid]("record.panels.0.table").Rows[0].Cells[0].Href
	a.form(a.owner, http.MethodDelete, made, nil)
	if rows, _ := a.contractTasks(a.owner, contract); len(rows) > 0 {
		t.Errorf("after the task was deleted, the contract has %q", rows)
	}
}

func TestATaskForWhoIsNotAClientYet(t *testing.T) {
	a := newContractTeam(t)
	fields := contractOf("/x/new", "Site", url.Values{"client": {"new"}, "lead_name": {"Maré Studio"}, "lead_email": {"mare@example.com"}})
	contract := contractsPath + "/" + a.sendContract(a.owner, http.MethodPost, contractsPath, fields).AssertInertia("Record").Prop[string]("id")
	if form := a.asked(a.owner, contract, "task_new"); form.About[0].Key != "contracts.tasks.about_lead" {
		t.Errorf("the form says %+v", form.About)
	}
	a.resolve(a.owner, contract, "task_new", url.Values{"name": {"Send the proposal"}}).AssertProp("status", "Task created.")
	task := a.open(a.owner, contract+"?tab=tasks").Prop[sdk.Grid]("record.panels.0.table").Rows[0].Cells[0]
	if task.Text != "Send the proposal" {
		t.Errorf("the contract has %+v", task)
	}
	a.open(a.owner, task.Href).AssertOK().AssertDontSee("Maré")
}

func TestTheNotesAndTheChecklistsOfAContract(t *testing.T) {
	a := newContractTeam(t)
	a.allow("Team member", "core.parties.read", "contracts.read")
	bia := a.limited("bia", "all")
	contract := a.newContract(a.newClient(a.owner, "Aurora"), "Marketing", nil)
	act := func(browser *laraveltest.Client, action string, fields url.Values) {
		t.Helper()
		a.sendFrom(browser, contract, http.MethodPost, contract+"/actions/"+action, map[string]any{"values": fields}).AssertOK().AssertPropMissing("errors.title")
	}

	// A note is of who wrote it, also for an owner, and leaves nothing in the history.
	a.form(bia, http.MethodPost, contract+"/actions/note_save", url.Values{"title": {" "}}).AssertProp("errors.title", "Give the note a title.")
	act(bia, "note_save", url.Values{"title": {"Talk to Ana"}, "text": {"<p>After lunch</p>"}})
	id := a.open(bia, contract+"?tab=notes").AssertProp("record.panels.0.entries.0.title", "Talk to Ana").Prop[string]("record.panels.0.entries.0.id")
	a.open(a.owner, contract+"?tab=notes").AssertPropMissing("record.panels.0.entries").AssertDontSee("Talk to Ana")
	a.form(a.owner, http.MethodPost, contract+"/actions/note_save", url.Values{"id": {id}, "title": {"x"}}).AssertNotFound()
	a.form(a.owner, http.MethodPost, contract+"/actions/note_delete", url.Values{"id": {id}}).AssertNotFound()
	act(bia, "note_delete", url.Values{"id": {id}})
	a.open(bia, contract+"?tab=notes").AssertPropMissing("record.panels.0.entries")

	// Whoever changes contracts changes the checklists, and the others read them.
	list, item := sdk.NewID(), sdk.NewID()
	change := func(browser *laraveltest.Client, change string) {
		t.Helper()
		act(browser, "checklist", url.Values{"change": {change}})
	}
	change(a.owner, `{"op":"list_add","list":"`+list+`","name":"Before we sign"}`)
	change(a.owner, `{"op":"item_add","list":"`+list+`","items":[{"id":"`+item+`","text":"Check the address"}]}`)
	change(a.owner, `{"op":"item_check","item":"`+item+`","on":true}`)
	a.open(bia, contract+"?tab=checklist").AssertPropMissing("record.panels.0.add").AssertProp("record.panels.0.checklists.0.items.0.text", "Check the address")
	a.form(bia, http.MethodPost, contract+"/actions/checklist", url.Values{"change": {`{"op":"list_remove","list":"` + list + `"}`}}).AssertNotFound()
	if got := a.said(a.owner, contract); !slices.Equal(got, []string{"item_check Check the address", "item_add Check the address", "list_add Before we sign", "created"}) {
		t.Errorf("the history says %q", got)
	}

	// Nobody reaches those of a contract through another one.
	second := a.newContract(a.newClient(a.owner, "Boreal"), "Second", nil)
	a.form(a.owner, http.MethodPost, second+"/actions/checklist", url.Values{"change": {`{"op":"list_remove","list":"` + list + `"}`}}).AssertNotFound()

	// They leave with the contract.
	a.form(a.owner, http.MethodDelete, contract, url.Values{"code": {a.open(a.owner, contract).Prop[string]("record.code")}})
	if n := countSeen(t, a.domain, `SELECT count(*) FROM mod_contracts.checklist_items`); n != 0 {
		t.Errorf("%d items stayed", n)
	}
}
