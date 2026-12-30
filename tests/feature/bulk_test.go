package feature_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const filtersPath = "/app/filters"

// changed is the answer to a change to many records.
type changed struct {
	Count int `json:"count"`
	Left  []struct {
		Why   string   `json:"why"`
		Count int      `json:"count"`
		Names []string `json:"names"`
		IDs   []string `json:"ids"`
	} `json:"left"`
	Fields []sdk.Field       `json:"fields"`
	Seen   *sdk.Outlook      `json:"seen"`
	Notice string            `json:"notice"`
	Errors map[string]string `json:"errors"`
}

// reasons are why records stayed out, with the names that the person may know.
func (c changed) reasons() string {
	found := []string{}
	for _, left := range c.Left {
		found = append(found, left.Why+": "+strings.Join(left.Names, ", "))
	}

	return strings.Join(found, "; ")
}

func (a *agencyTeam) json(browser *laraveltest.Client, path string, body any) *webtest.Response {
	a.t.Helper()
	sent, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, a.url(path), bytes.NewReader(sent))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")

	return browser.Do(request)
}

// bulk sends a change to the records whose pages are these. The options go over the usual question.
func (a *agencyTeam) bulk(browser *laraveltest.Client, list, action string, pages []string, values url.Values, options map[string]any) *webtest.Response {
	a.t.Helper()
	ids := []string{}
	for _, page := range pages {
		ids = append(ids, idIn(page))
	}
	body := map[string]any{"action": action, "ids": ids, "values": map[string][]string(values), "check": false, "confirm": 0}
	if values == nil {
		body["values"] = map[string][]string{}
	}
	for name, value := range options {
		body[name] = value
	}

	return a.json(browser, list+"/bulk", body)
}

func (a *agencyTeam) change(browser *laraveltest.Client, list, action string, pages []string, values url.Values) changed {
	a.t.Helper()

	return answerOf(a.t, a.bulk(browser, list, action, pages, values, nil))
}

func answerOf(t *testing.T, res *webtest.Response) (answer changed) {
	t.Helper()
	res.AssertOK()
	if err := json.Unmarshal([]byte(res.Body), &answer); err != nil {
		t.Fatal(err)
	}

	return answer
}

func (a *agencyTeam) ids(browser *laraveltest.Client, address string) []string {
	a.t.Helper()
	var answer struct{ IDs []string }
	if err := json.Unmarshal([]byte(a.open(browser, address).AssertOK().Body), &answer); err != nil {
		a.t.Fatal(err)
	}

	return answer.IDs
}

func assertChanged(t *testing.T, got changed, count int, reasons string) {
	t.Helper()
	if got.Count != count || got.reasons() != reasons || len(got.Errors) > 0 {
		t.Errorf("changed %d and left %q, with the errors %v. Want %d and %q", got.Count, got.reasons(), got.Errors, count, reasons)
	}
}

// What this delivery promises: a change to many records does to each one only what the person could do
// to it alone, and says nothing about what they do not see.
func TestChangingManyTasksKeepsThePermissionsOfEachOne(t *testing.T) {
	a := newProjectTeam(t)
	browser := a.limited("bia", "assigned_accounts")
	a.allowMembers("projects.read") // They may not write projects, but do their own tasks.
	owner, bia := a.member("owner"), a.member("bia")
	secret := idIn(a.newProject(a.owner, "Secreto", nil))
	own := a.newTask(a.owner, "Dela", url.Values{"people": {bia}})
	followed := a.newTask(a.owner, "Seguida", url.Values{"people": {owner}, "followers": {bia}})
	hidden := a.newTask(a.owner, "Oculta", url.Values{"people": {owner}, "relation": {"project:" + secret}})
	all := []string{own, followed, hidden}
	review := url.Values{"status": {"review"}}

	const left = "Only the assignees may change it: Seguida; It no longer exists, or you do not see it any more: "
	assertChanged(t, answerOf(t, a.bulk(browser, tasksPath, "status", all, review, map[string]any{"check": true})), 1, left)
	a.assertTasks(a.owner, "?tab=all&status=review") // The check changes nothing.
	assertChanged(t, a.change(browser, tasksPath, "status", all, review), 1, left)
	a.assertTasks(a.owner, "?tab=all&status=review", "Dela")
	assertAudited(t, a.domain, "projects.task.status")
	assertChanged(t, a.change(browser, tasksPath, "status", []string{own}, review), 0, "Already like that: Dela")

	// Without the permission, the action does not exist.
	names := []string{}
	for _, action := range a.open(browser, tasksPath).Prop[[]named]("bulk") {
		names = append(names, action.Name)
	}
	if slices.Contains(names, "delete") || slices.Contains(names, "assign") || !slices.Contains(names, "status") {
		t.Errorf("the person is offered %v", names)
	}
	a.bulk(browser, tasksPath, "delete", []string{own}, nil, map[string]any{"confirm": 1}).AssertNotFound()
	a.bulk(browser, tasksPath, "assign", []string{own}, url.Values{"mode": {"add"}, "people": {owner}}, nil).AssertNotFound()
	a.bulk(browser, tasksPath, "invented", []string{own}, nil, nil).AssertNotFound()
	a.bulk(browser, tasksPath, "status", []string{"/invented"}, review, nil).AssertNotFound()
	a.bulk(browser, tasksPath, "status", nil, review, nil).AssertNotFound()
	many := []string{}
	for range 501 {
		many = append(many, sdk.NewID())
	}
	a.bulk(browser, tasksPath, "status", many, review, nil).AssertNotFound()
	if answer := a.change(browser, tasksPath, "status", []string{own}, url.Values{"status": {"wrong"}}); answer.Errors["status"] == "" || answer.Count != 0 {
		t.Errorf("an invented status answers %+v", answer)
	}

	other := newProjectTeam(t)
	assertChanged(t, other.change(other.owner, tasksPath, "status", all, review), 0, "It no longer exists, or you do not see it any more: ")
}

func TestChangingManyTasks(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	owner, bia := a.member("owner"), a.member("bia")
	project := idIn(a.newProject(a.owner, "Site", nil))
	dated := a.newTask(a.owner, "Datada", url.Values{"people": {owner}, "due": {"2030-02-10"}, "start": {"2030-02-08"}, "tags": {"Web"}})
	free := a.newTask(a.owner, "Livre", url.Values{"people": {owner}, "relation": {"project:" + project}})
	both := []string{dated, free}
	row := func(title, cell string) string {
		t.Helper()

		return a.open(a.owner, tasksPath+"?status=&tab=all&search="+title).Prop[string]("list.rows.0.cells." + cell)
	}

	assertChanged(t, a.change(a.owner, tasksPath, "due", both, url.Values{"mode": {"later"}, "days": {"7"}}), 1, "It has no due date to move: Livre")
	if day := row("Datada", "2.text"); day != "2030-02-17" {
		t.Errorf("the due date is %s", day)
	}
	assertChanged(t, a.change(a.owner, tasksPath, "due", both, url.Values{"mode": {"set"}, "date": {"2030-02-01"}}), 1, "It would be due before it starts: Datada")
	for _, days := range []string{"0", "366", "x", ""} {
		if answer := a.change(a.owner, tasksPath, "due", both, url.Values{"mode": {"later"}, "days": {days}}); answer.Errors["days"] == "" {
			t.Errorf("%q days answers %+v", days, answer)
		}
	}

	answer := a.change(a.owner, tasksPath, "assign", both, url.Values{"mode": {"add"}, "people": {bia}})
	if answer.Count != 1 || len(answer.Left) != 1 || !strings.Contains(answer.Left[0].Why, "bia") {
		t.Errorf("a person who is not in the project gets its task: %+v", answer)
	}
	assertChanged(t, a.change(a.owner, tasksPath, "assign", both, url.Values{"mode": {"remove"}, "people": {owner}}), 2, "")

	assertChanged(t, a.change(a.owner, tasksPath, "tags", both, url.Values{"mode": {"add"}, "added": {"Web"}}), 1, "Already like that: Datada")
	assertChanged(t, a.change(a.owner, tasksPath, "tags", both, url.Values{"mode": {"remove"}, "removed": {"Web"}}), 2, "")
	assertChanged(t, a.change(a.owner, tasksPath, "priority", both, url.Values{"priority": {"urgent"}}), 2, "")

	// Nobody can undo it, so the person says how many.
	a.bulk(a.owner, tasksPath, "delete", both, nil, map[string]any{"confirm": 1})
	a.assertTasks(a.owner, "?tab=all&status=&search=vre", "Livre")
	assertChanged(t, answerOf(t, a.bulk(a.owner, tasksPath, "delete", both, nil, map[string]any{"confirm": 2})), 2, "")
	a.assertTasks(a.owner, "?tab=all&status=")
}

func TestChangingManyProjects(t *testing.T) {
	a := newProjectTeam(t)
	browser := a.limited("bia", "assigned_accounts")
	bia := a.member("bia")
	shared := a.newProject(a.owner, "Dividido", url.Values{"team": {bia}, "due": {"2030-01-01"}})
	hidden := a.newProject(a.owner, "Oculto", nil)
	both := []string{shared, hidden}

	assertChanged(t, a.change(browser, projectsPath, "status", both, url.Values{"status": {"paused"}}), 1, "It no longer exists, or you do not see it any more: ")
	a.assertProjects(a.owner, "?status=paused", "Dividido")
	assertChanged(t, a.change(a.owner, projectsPath, "lead", both, url.Values{"lead": {bia}}), 2, "")
	a.assertProjects(a.owner, "?lead="+bia+"&status=", "Dividido", "Oculto")
	if answer := a.change(a.owner, projectsPath, "tags", both, url.Values{"mode": {"add"}, "added": {"Nova"}}); answer.Errors["added"] == "" {
		t.Errorf("a tag that nobody created answers %+v", answer)
	}
}

func TestTheRecordsOfEveryPage(t *testing.T) {
	a := newProjectTeam(t)
	owner := a.member("owner")
	project := idIn(a.newProject(a.owner, "Site", nil))
	a.newTask(a.owner, "Do site", url.Values{"people": {owner}, "relation": {"project:" + project}})
	a.newTask(a.owner, "Solta", url.Values{"people": {owner}, "priority": {"high"}})
	a.newTask(a.owner, "Pronta", url.Values{"people": {owner}, "status": {"done"}})

	for query, want := range map[string]int{
		"": 2, "?status=": 3, "?priority=high": 1, "?with.project=" + project: 1, "?tab=all&search=sol": 1, "?tab=following": 0,
		"?after=" + project: 2, // Every page, so there is no place to start from.
	} {
		if got := a.ids(a.owner, tasksPath+"/ids"+query); len(got) != want {
			t.Errorf("%q has %d tasks, want %d", query, len(got), want)
		}
	}
	a.open(a.owner, tasksPath+"/ids?with.project=x").AssertNotFound()
	browser := a.limited("bia", "assigned_accounts")
	if got := a.ids(browser, tasksPath+"/ids?status=&with.project="+project); len(got) != 0 {
		t.Errorf("a person gets %v of a project that they do not see", got)
	}
	a.allowMembers("core.parties.read")
	a.open(browser, tasksPath+"/ids").AssertNotFound()
}

func TestExportingManyRecords(t *testing.T) {
	a := newProjectTeam(t)
	owner := a.member("owner")
	secret := idIn(a.newProject(a.owner, "Reservado", url.Values{"hides_tasks": {"1"}}))
	open := a.newTask(a.owner, "Aberta", url.Values{"people": {owner}})
	kept := a.newTask(a.owner, "Guardada", url.Values{"people": {owner}, "relation": {"project:" + secret}})
	export := func(browser *laraveltest.Client, list, format string, pages ...string) *webtest.Response {
		ids := []string{}
		for _, page := range pages {
			ids = append(ids, idIn(page))
		}

		return browser.Post(a.url(list+"/bulk-export"), url.Values{"ids": {strings.Join(ids, ",")}, "format": {format}})
	}

	answer := answerOf(t, a.bulk(a.owner, tasksPath, "export", []string{open, kept}, nil, map[string]any{"check": true}))
	if answer.Count != 1 || len(answer.Left) != 1 || !slices.Equal(answer.Left[0].Names, []string{"Guardada"}) {
		t.Errorf("the export of tasks answers %+v", answer)
	}
	file := export(a.owner, tasksPath, "csv", open, kept).AssertOK().Body
	if !strings.Contains(file, "Aberta") || strings.Contains(file, "Guardada") {
		t.Errorf("the file has %q", file)
	}
	export(a.owner, tasksPath, "csv", kept).AssertNotFound()
	export(a.owner, tasksPath, "exe", open).AssertNotFound()
	export(a.owner, tasksPath, "csv", "/invented").AssertNotFound()
	if file := export(a.owner, tasksPath, "pdf", open).AssertOK().Body; !strings.HasPrefix(file, "%PDF") {
		t.Error("the PDF is not one")
	}
	assertAudited(t, a.domain, "projects.task.exported_many")

	mine, other := a.newClient(a.owner, "Dela"), a.newClient(a.owner, "De outro")
	a.newContact(a.owner, mine, "Zoé")
	browser := a.limited("bia", "assigned_accounts")
	a.put(a.owner, mine+"/team", url.Values{"team[]": {a.member("bia")}})
	file = export(browser, clientsPath, "csv", mine, other).AssertOK().Body
	if !strings.Contains(file, "Dela") || strings.Contains(file, "De outro") {
		t.Errorf("the file of clients has %q", file)
	}
	export(browser, clientsPath, "csv", other).AssertNotFound()
}

func TestSavedFilters(t *testing.T) {
	a := newProjectTeam(t)
	browser := a.limited("bia", "assigned_accounts")
	save := func(browser *laraveltest.Client, list, name string, values url.Values) *webtest.Response {
		sent := url.Values{"list": {list}, "name": {name}}
		for filter, chosen := range values {
			sent["values["+filter+"][]"] = chosen
		}

		return browser.From(a.url(tasksPath)).Post(a.url(filtersPath), sent)
	}
	key := a.open(a.owner, tasksPath).AssertPropCount("saved", 0).Prop[string]("listKey")

	save(a.owner, key, "Urgentes", url.Values{"priority": {"urgent"}}).AssertPropCount("saved", 1)
	// The same name takes the place of the one before.
	page := save(a.owner, key, "urgentes ", url.Values{"priority": {"urgent", "high"}}).AssertPropCount("saved", 1).
		AssertProp("saved.0.name", "urgentes").AssertPropCount("saved.0.values.priority", 2)
	save(a.owner, key, " ", url.Values{"priority": {"urgent"}}).AssertPropCount("saved", 1).AssertProp("errors.name", "Fill in this field.")
	save(a.owner, "projects.invented", "x", url.Values{"priority": {"urgent"}}).AssertNotFound()
	a.open(a.owner, projectsPath).AssertPropCount("saved", 0)

	// They belong to one person.
	address := a.url(filtersPath + "/" + page.Prop[string]("saved.0.id"))
	a.open(browser, tasksPath).AssertPropCount("saved", 0)
	browser.From(a.url(tasksPath)).Delete(address)
	a.open(a.owner, tasksPath).AssertPropCount("saved", 1)
	a.owner.From(a.url(tasksPath)).Delete(address).AssertPropCount("saved", 0)

	a.allowMembers("projects.read")
	save(browser, "core.client", "x", url.Values{"status": {"active"}}).AssertNotFound()
}

func TestAClientWithAnOpenProjectIsNotArchived(t *testing.T) {
	a := newProjectTeam(t)
	busy, free := a.newClient(a.owner, "Ocupada"), a.newClient(a.owner, "Livre")
	project := a.newProject(a.owner, "Site", url.Values{"client": {idIn(busy)}})
	// Someone who works with the client, but does not read projects, gets the same answer.
	browser := a.limited("bia", "assigned_accounts")
	a.allowMembers("core.parties.read", "core.parties.write")
	for _, client := range []string{busy, free} {
		a.put(a.owner, client+"/team", url.Values{"team[]": {a.member("bia")}})
	}

	a.assertList(a.owner, "?projects=with", "Ocupada")
	a.assertList(a.owner, "?projects=without", "Livre")
	a.open(a.owner, clientsPath).AssertProp("list.rows.1.cells.3.number", 1).AssertProp("list.rows.0.cells.3.label", "core.records.none")
	a.assertList(browser, "?projects=with", "Livre", "Ocupada") // Not a filter of theirs.

	a.post(browser, busy+"/archive", nil).AssertProp("errors.form", "It has an open project")
	a.open(a.owner, busy).AssertProp("client.archived", false)
	assertChanged(t, a.change(browser, clientsPath, "archive", []string{busy, free}, nil), 1, "It has an open project: Ocupada")
	a.assertList(a.owner, "?status=inactive", "Livre")
	assertChanged(t, a.change(browser, clientsPath, "restore", []string{busy, free}, nil), 1, "Already like that: Ocupada")

	a.owner.From(a.url(projectsPath)).Put(a.url(project+"/status"), url.Values{"status": {"done"}})
	a.post(browser, busy+"/archive", nil).AssertProp("client.archived", true)
}

func TestTheListsOfClientsAndContacts(t *testing.T) {
	a := newTeam(t)
	mine, other := a.newClient(a.owner, "Dela"), a.newClient(a.owner, "De outro")
	contact := a.newContact(a.owner, mine, "Mia")
	hidden := a.newContact(a.owner, other, "Oscar")
	browser := a.limited("bia", "assigned_accounts")
	bia := a.member("bia")
	contacts := func(browser *laraveltest.Client, query string, want ...string) {
		t.Helper()
		got := []string{}
		for _, row := range a.open(browser, contactsPath+query).AssertInertia("RecordList").Prop[[]taskRow]("list.rows") {
			got = append(got, row.Title)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q lists the contacts %q, want %q", query, got, want)
		}
	}

	assertChanged(t, a.change(a.owner, clientsPath, "assign", []string{mine}, url.Values{"mode": {"add"}, "people": {bia}}), 1, "")
	a.assertList(browser, "", "Dela")
	a.assertList(a.owner, "?team="+bia, "Dela")
	a.assertList(a.owner, "?team=none", "De outro")
	// Whoever is limited does not choose who works with a client.
	a.bulk(browser, clientsPath, "assign", []string{mine}, url.Values{"mode": {"add"}, "people": {bia}}, nil).AssertNotFound()

	contacts(a.owner, "", "Mia", "Oscar")
	contacts(browser, "", "Mia")
	contacts(browser, "?search=oscar")
	contacts(a.owner, "?client="+idIn(other), "Oscar")
	contacts(a.owner, "?missing=phone", "Mia", "Oscar")
	contacts(a.owner, "?missing=email")

	// Tags come from the form and from the list, and the lists find by them.
	a.put(a.owner, mine, url.Values{"kind": {"organization"}, "name": {"Dela"}, "tags[]": {"VIP", "vip", "Mensal"}}).AssertPropCount("client.tags", 2)
	a.assertList(a.owner, "?search=vip", "Dela")
	assertChanged(t, a.change(browser, contactsPath, "tags", []string{contact, hidden}, url.Values{"mode": {"add"}, "added": {"VIP"}}), 1, "It no longer exists, or you do not see it any more: ")
	contacts(a.owner, "?search=vip", "Mia")
	assertChanged(t, a.change(a.owner, clientsPath, "tags", []string{mine, other}, url.Values{"mode": {"remove"}, "removed": {"VIP"}}), 1, "Already like that: De outro")
	a.open(a.owner, mine).AssertPropCount("client.tags", 1).AssertProp("client.tags.0", "Mensal")
	contacts(a.owner, "?search=vip", "Mia") // Those of the contact are its own.

	answer := answerOf(t, a.bulk(a.owner, contactsPath, "delete", []string{contact, hidden}, nil, map[string]any{"confirm": 2}))
	assertChanged(t, answer, 2, "")
	contacts(a.owner, "")
	assertAudited(t, a.domain, "core.contacts.removed")
}

// The dialog that takes tags away offers those of the chosen records, but not of the ones that the
// person does not see.
func TestTheDialogOfTagsSaysNothingAboutHiddenRecords(t *testing.T) {
	a := newProjectTeam(t)
	browser := a.limited("bia", "assigned_accounts")
	secret := url.Values{"tags": {"Segredo"}}
	client := a.newClient(a.owner, "Oculto")
	a.put(a.owner, client, url.Values{"kind": {"organization"}, "name": {"Oculto"}, "tags[]": {"Segredo"}})
	contact := a.newContact(a.owner, client, "Oscar")
	a.put(a.owner, contact, url.Values{"name": {"Oscar"}, "tags[]": {"Segredo"}})
	project := a.newProject(a.owner, "Oculto", secret)
	secret["people"], secret["relation"] = []string{a.member("owner")}, []string{"project:" + idIn(project)}
	task := a.newTask(a.owner, "Oculta", secret)
	a.allowMembers("core.parties.read", "core.parties.write", "projects.read", "projects.write")

	offered := func(browser *laraveltest.Client, list, page string) int {
		t.Helper()
		var answer struct {
			Fields []struct {
				Name    string
				Options []any
			}
		}
		res := a.bulk(browser, list, "tags", []string{page}, nil, map[string]any{"check": true, "values": nil}).AssertOK()
		if err := json.Unmarshal([]byte(res.Body), &answer); err != nil {
			t.Fatal(err)
		}

		return len(answer.Fields[2].Options)
	}
	for list, page := range map[string]string{clientsPath: client, contactsPath: contact, projectsPath: project, tasksPath: task} {
		if n := offered(a.owner, list, page); n != 1 {
			t.Errorf("%s offers the owner %d tags to take away, want 1", list, n)
		}
		if n := offered(browser, list, page); n != 0 {
			t.Errorf("%s offers %d tags of a record that the person does not see", list, n)
		}
	}
}
