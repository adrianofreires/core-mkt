package feature_test

import (
	"archive/zip"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// importRow is a row of a file, as the browser sends it.
type importRow struct {
	Values sdk.Values `json:"values"`
	Into   *int       `json:"into,omitempty"`
	Client string     `json:"client"`
	Part   *int       `json:"part,omitempty"`
}

type importInto struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Client string `json:"client"`
}

type imported struct {
	Counts []struct {
		Texts string `json:"texts"`
		Count int    `json:"count"`
	} `json:"counts"`
	Errors []struct {
		Row     int    `json:"row"`
		Field   string `json:"field"`
		Message string `json:"message"`
	} `json:"errors"`
}

// counts is such as "core.client. 1, projects.task. 2".
func (i imported) counts() string {
	all := []string{}
	for _, one := range i.Counts {
		all = append(all, one.Texts+" "+strconv.Itoa(one.Count))
	}
	slices.Sort(all)

	return strings.Join(all, ", ")
}

func (a *agencyTeam) batch(browser *laraveltest.Client, address, id string, into []importInto, rows ...importRow) *webtest.Response {
	a.t.Helper()
	batch, err := json.Marshal(map[string]any{"id": id, "file": "plano.csv", "into": into, "rows": rows})
	if err != nil {
		a.t.Fatal(err)
	}

	return a.json(browser, address, map[string]string{"batch": string(batch)})
}

// bring imports rows and returns the answer with the ID of the import.
func (a *agencyTeam) bring(browser *laraveltest.Client, list string, into []importInto, rows ...importRow) (imported, string) {
	a.t.Helper()
	id := sdk.NewID()

	return importedIn(a.t, a.batch(browser, list+"/import", id, into, rows...)), id
}

func importedIn(t *testing.T, res *webtest.Response) (answer imported) {
	t.Helper()
	if err := json.Unmarshal([]byte(res.AssertOK().Body), &answer); err != nil {
		t.Fatal(err)
	}

	return answer
}

func (a *agencyTeam) undo(browser *laraveltest.Client, list, id string) changed {
	a.t.Helper()

	return answerOf(a.t, a.json(browser, list+"/import/undo", map[string]string{"id": id}))
}

// find returns the path of a task by its name.
func (a *agencyTeam) find(browser *laraveltest.Client, title string) string {
	a.t.Helper()
	for _, row := range a.open(browser, tasksPath+"?tab=all&status=&search="+url.QueryEscape(title)).Prop[[]taskRow]("list.rows") {
		if row.Title == title {
			return tasksPath + "/" + row.ID
		}
	}
	a.t.Fatalf("there is no task %q", title)

	return ""
}

func at(position int) *int { return &position }

func assertCounts(t *testing.T, got imported, want string) {
	t.Helper()
	if got.counts() != want || len(got.Errors) > 0 {
		t.Fatalf("the import brought %q with the errors %v, want %q", got.counts(), got.Errors, want)
	}
}

// What this delivery promises: a plan becomes a project with its tasks, everything at once.
func TestAPlanBecomesAProject(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	bia := a.member("bia")
	plan := []importInto{{Name: "Plano tático 2027", Client: "Padaria Aurora"}}
	got, id := a.bring(a.owner, tasksPath, plan,
		importRow{Into: at(0), Values: sdk.Values{
			"title": {"Reescrever a página inicial"}, "status": {"doing"}, "people": {bia}, "start": {"2027-01-10"}, "due": {"2027-01-20"},
			"priority": {"high"}, "hours": {"6"}, "tags": {"Site"}, "description": {"<p>Por que: vender mais</p><script>x</script>"},
			"checklist": {`[{"name":"Como","items":[{"text":"Pesquisar","by":"x"},{"text":"Escrever","about":"Com a voz da marca"}]}]`},
		}},
		importRow{Into: at(0), Part: at(0), Values: sdk.Values{"title": {"Fotos"}, "due": {"2027-01-15"}}},
		importRow{Into: at(0), Values: sdk.Values{"title": {"Abrir o perfil"}, "finished": {"2026-03-05"}}},
	)
	assertCounts(t, got, "core.client. 1, projects.project. 1, projects.task. 3")

	a.assertProjects(a.owner, "", "Plano tático 2027")
	project := projectsPath + "/" + a.ids(a.owner, projectsPath+"/ids")[0]
	a.open(a.owner, project).AssertProp("record.title", "Plano tático 2027").AssertSee("Padaria Aurora").AssertSee("bia")
	task := a.find(a.owner, "Reescrever a página inicial")
	page := a.open(a.owner, task).AssertProp("record.status", "doing").AssertSee("vender mais").AssertDontSee("script>x").AssertSee("Com a voz da marca")
	for _, panel := range page.Prop[[]sdk.Panel]("record.panels") {
		if panel.Kind != sdk.PanelChecklists {
			continue
		}
		if len(panel.Checklists) != 1 || len(panel.Checklists[0].Items) != 2 || panel.Checklists[0].Items[0].By == "" || panel.Checklists[0].Items[1].By != "" {
			t.Errorf("the checklists are %+v", panel.Checklists)
		}
	}
	a.assertParts(a.owner, task, "Fotos")
	a.open(a.owner, a.find(a.owner, "Abrir o perfil")).AssertProp("record.status", "done")
	if n := countRows(t, a.domain, `SELECT COUNT(*) FROM mod_projects.tasks t JOIN core.tenant_domains d USING (tenant_id) WHERE done_at::date = '2026-03-05'`); n != 1 {
		t.Error("the task does not keep the day when it was finished")
	}

	// The same request again, after a lost answer, brings nothing more.
	again := importedIn(t, a.batch(a.owner, tasksPath+"/import", id, plan, importRow{Into: at(0), Values: sdk.Values{"title": {"Outra"}}}))
	if again.counts() != got.counts() || len(a.ids(a.owner, tasksPath+"/ids?tab=all&status=")) != 3 {
		t.Errorf("the same import ran twice: %v", again)
	}
}

func TestAFileWithOneMistakeSavesNothing(t *testing.T) {
	a := newProjectTeam(t)
	good := importRow{Into: at(0), Values: sdk.Values{"title": {"Certa"}}}
	into := []importInto{{Name: "Projeto novo", Client: "Cliente novo"}}
	for name, wrong := range map[string]importRow{
		"title":    {Into: at(0), Values: sdk.Values{"title": {""}}},
		"due":      {Into: at(0), Values: sdk.Values{"title": {"x"}, "due": {"31/02/2027"}}},
		"status":   {Into: at(0), Values: sdk.Values{"title": {"x"}, "status": {"nope"}}},
		"tags":     {Into: at(0), Values: sdk.Values{"title": {"x"}, "tags": {strings.Repeat("x", 31)}}},
		"":         {Into: at(5), Values: sdk.Values{"title": {"x"}}},
		"priority": {Into: at(0), Values: sdk.Values{"title": {"x"}, "priority": {"nope"}}},
	} {
		got, _ := a.bring(a.owner, tasksPath, into, good, wrong)
		if len(got.Counts) > 0 || len(got.Errors) != 1 || got.Errors[0].Row != 1 || got.Errors[0].Field != name || got.Errors[0].Message == "" {
			t.Errorf("%q answered %+v", name, got)
		}
	}
	// This one only the module finds, after the project and the client are there.
	late, _ := a.bring(a.owner, tasksPath, into, good, importRow{Into: at(0), Values: sdk.Values{"title": {"x"}, "start": {"2027-02-01"}, "due": {"2027-01-01"}}})
	if len(late.Errors) != 1 || late.Errors[0].Row != 1 || late.Errors[0].Field != "due" {
		t.Errorf("a due date before the start answered %+v", late)
	}
	a.assertProjects(a.owner, "")
	a.assertTasks(a.owner, "")
	a.assertList(a.owner, "")
	for _, sent := range []importRow{{Into: at(0), Part: at(1), Values: good.Values}, {Into: at(0), Part: at(9), Values: good.Values}} {
		if got, _ := a.bring(a.owner, tasksPath, into, good, sent); len(got.Errors) != 1 {
			t.Errorf("a part of nothing answered %+v", got)
		}
	}
}

func TestTheRowsThatTheSystemHas(t *testing.T) {
	a := newProjectTeam(t)
	a.newClient(a.owner, "Café Ágil")
	project := a.newProject(a.owner, "Site", nil)
	a.newTask(a.owner, "Página inicial", url.Values{"relation": {"project:" + idIn(project)}})
	known := func(list string, into []importInto, rows ...importRow) string {
		res := a.batch(a.owner, list+"/import/known", "", into, rows...).AssertOK()

		return res.Body
	}
	task := func(name string, into *int) importRow {
		return importRow{Into: into, Values: sdk.Values{"title": {name}}}
	}
	into := []importInto{{Name: "SITE"}, {Name: "Outro"}}
	if got := known(tasksPath, into, task("pagina INICIAL", at(0)), task("Página inicial", at(1)), task("Página inicial", nil)); !strings.Contains(got, `"known":[0]`) {
		t.Errorf("the known tasks are %s", got)
	}
	name := func(name string) importRow { return importRow{Values: sdk.Values{"name": {name}}} }
	if got := known(projectsPath, nil, name("Novo"), name("site")); !strings.Contains(got, `"known":[1]`) {
		t.Errorf("the known projects are %s", got)
	}
	if got := known(clientsPath, nil, name("cafe agil"), name("Novo")); !strings.Contains(got, `"known":[0]`) {
		t.Errorf("the known clients are %s", got)
	}

	// The rows of a project that exists enter it, and it stays as it was.
	got, id := a.bring(a.owner, tasksPath, []importInto{{Name: "site"}}, task("Blog", at(0)))
	assertCounts(t, got, "projects.task. 1")
	a.open(a.owner, project+"?tab=tasks").AssertSee("Blog")
	assertChanged(t, a.undo(a.owner, tasksPath, id), 0, "")
	a.open(a.owner, project+"?tab=tasks").AssertDontSee("Blog").AssertSee("Página inicial")
}

func TestTakingAnImportBack(t *testing.T) {
	a := newProjectTeam(t)
	other := a.limited("bia", "all")
	a.allowMembers("projects.read", "projects.write")
	into := []importInto{{Name: "Campanha", Client: "Padaria Aurora"}, {Name: "Vazio"}}
	rows := []importRow{}
	for _, title := range []string{"Texto", "Arte", "Vídeo", "Nota", "Lista"} {
		rows = append(rows, importRow{Into: at(0), Values: sdk.Values{"title": {title}, "tags": {"Nova"}}})
	}
	rows = append(rows, importRow{Into: at(0), Part: at(1), Values: sdk.Values{"title": {"Recorte"}}}, importRow{Into: at(1), Values: sdk.Values{"title": {"Só esta"}}})
	got, id := a.bring(a.owner, tasksPath, into, rows...)
	assertCounts(t, got, "core.client. 1, projects.project. 2, projects.task. 7")
	a.open(a.owner, tasksPath+"/import").AssertProp("past.0.file", "plano.csv").AssertProp("past.0.undone", false)

	// Another person neither sees the import nor takes it back.
	if past := a.open(other, tasksPath+"/import").Prop[[]any]("past"); len(past) != 0 {
		t.Errorf("another person sees the import: %v", past)
	}
	a.json(other, tasksPath+"/import/undo", map[string]string{"id": id}).AssertNotFound()
	a.json(a.owner, projectsPath+"/import/undo", map[string]string{"id": id}).AssertNotFound()

	// What someone used since stays, and the reason does not tell whose the note is.
	a.form(other, "PATCH", a.find(other, "Texto"), url.Values{"due": {"2030-01-01"}})
	a.setStatus(other, a.find(other, "Recorte"), "done")
	a.act(other, a.find(other, "Nota"), "note_save", url.Values{"title": {"Segredo"}}).AssertProp("status", "The note was saved.")
	list := `{"op":"list_add","list":"` + sdk.NewID() + `","name":"Passos"}`
	a.act(other, a.find(other, "Lista"), "checklist", url.Values{"change": {list}}).AssertPropMissing("errors.form")
	left := a.undo(a.owner, tasksPath, id)
	if len(left.Left) != 2 || left.Left[0].Count != 6 || left.Left[1].Count != 1 {
		t.Fatalf("what stayed is %+v", left.Left)
	}
	names := left.Left[0].Names
	slices.Sort(names)
	if !slices.Equal(names, []string{"Arte", "Campanha", "Lista", "Nota", "Recorte", "Texto"}) {
		t.Errorf("what stayed is %q", names)
	}
	a.assertProjects(a.owner, "", "Campanha")
	if n := len(a.ids(a.owner, tasksPath+"/ids?tab=all&status=")); n != 5 {
		t.Errorf("%d tasks stayed, want 5", n)
	}
	a.assertList(a.owner, "", "Padaria Aurora")
	a.json(a.owner, tasksPath+"/import/undo", map[string]string{"id": id}).AssertNotFound()
	a.open(a.owner, tasksPath+"/import").AssertProp("past.0.undone", true)

	// Without any change, nothing stays.
	got, id = a.bring(a.owner, tasksPath, []importInto{{Name: "Outra", Client: "Outro cliente"}}, importRow{Into: at(0), Values: sdk.Values{"title": {"Única"}}})
	assertCounts(t, got, "core.client. 1, projects.project. 1, projects.task. 1")
	assertChanged(t, a.undo(a.owner, tasksPath, id), 0, "")
	a.assertProjects(a.owner, "", "Campanha")
	a.assertList(a.owner, "", "Padaria Aurora")
}

func TestImportsNeedPermission(t *testing.T) {
	a := newProjectTeam(t)
	reader, manager := a.limited("bia", "all"), a.limited("caio", "assigned_records")
	a.allowMembers("projects.read")
	a.open(reader, tasksPath).AssertPropMissing("imports")
	a.open(reader, tasksPath+"/import").AssertNotFound()
	a.open(reader, tasksPath+"/import/model").AssertNotFound()
	row := importRow{Values: sdk.Values{"title": {"x"}}}
	a.batch(reader, tasksPath+"/import", sdk.NewID(), nil, row).AssertNotFound()
	a.batch(reader, tasksPath+"/import/known", "", nil, row).AssertNotFound()
	a.batch(reader, clientsPath+"/import", sdk.NewID(), nil, importRow{Values: sdk.Values{"name": {"x"}}}).AssertNotFound()

	// Whoever may not create clients brings the tasks without one, and does not learn that one exists.
	a.newClient(a.owner, "Secreto")
	hidden := a.newProject(a.owner, "Escondido", nil)
	a.allowMembers("projects.read", "projects.write")
	a.open(manager, tasksPath+"/import").AssertProp("createsClients", false).AssertDontSee("Secreto").AssertDontSee("Escondido")
	a.batch(manager, tasksPath+"/import", sdk.NewID(), []importInto{{ID: idIn(hidden)}}, importRow{Into: at(0), Values: row.Values}).AssertNotFound()
	got, _ := a.bring(manager, tasksPath, []importInto{{Name: "Meu", Client: "Secreto"}}, importRow{Into: at(0), Values: row.Values})
	assertCounts(t, got, "projects.project. 1, projects.task. 1")
	a.assertProjects(manager, "", "Meu")
	a.assertList(a.owner, "", "Secreto")

	// An address of someone of the team, and not of another agency.
	var answer struct{ People map[string]string }
	res := a.json(manager, tasksPath+"/import/people", map[string]any{"emails": []string{strings.ToUpper(a.email("bia")), "nobody@example.com"}})
	if err := json.Unmarshal([]byte(res.AssertOK().Body), &answer); err != nil || len(answer.People) != 1 || answer.People[a.email("bia")] != a.member("bia") {
		t.Errorf("the people are %v (%v)", answer.People, err)
	}
}

func TestImportingProjectsClientsAndContacts(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	got, _ := a.bring(a.owner, projectsPath, nil, importRow{Client: "Padaria", Values: sdk.Values{"name": {"Marca"}, "status": {"planned"}, "people": {a.member("bia")}, "tags": {"Branding"}}})
	assertCounts(t, got, "core.client. 1, projects.project. 1")
	a.open(a.owner, projectsPath+"/"+a.ids(a.owner, projectsPath+"/ids")[0]).AssertProp("record.status", "planned").AssertSee("Branding").AssertSee("Padaria")

	got, clients := a.bring(a.owner, clientsPath, nil, importRow{Values: sdk.Values{"name": {"Oficina"}, "email": {"oi@oficina.com"}, "phone": {"11 9"}}})
	assertCounts(t, got, "core.client. 1")
	got, contacts := a.bring(a.owner, "/app/contacts", nil,
		importRow{Client: "oficina", Values: sdk.Values{"name": {"Marina"}, "job": {"Dona"}, "email": {"marina@oficina.com"}}},
		importRow{Client: "Loja nova", Values: sdk.Values{"name": {"Pedro"}}})
	assertCounts(t, got, "core.client. 1, core.contact. 2")
	bad, _ := a.bring(a.owner, "/app/contacts", nil, importRow{Values: sdk.Values{"name": {"Sem cliente"}}}, importRow{Client: "Oficina", Values: sdk.Values{"name": {"x"}, "email": {"nada"}}})
	if len(bad.Errors) != 2 || bad.Errors[0].Field != "client" || bad.Errors[1].Field != "email" {
		t.Errorf("bad contacts answered %+v", bad)
	}

	// The client has a contact now.
	left := a.undo(a.owner, clientsPath, clients)
	if len(left.Left) != 1 || left.Left[0].Names[0] != "Oficina" {
		t.Errorf("what stayed is %+v", left.Left)
	}
	assertChanged(t, a.undo(a.owner, "/app/contacts", contacts), 0, "")
	a.assertList(a.owner, "", "Oficina", "Padaria")
}

func TestTheModelSpreadsheet(t *testing.T) {
	a := newProjectTeam(t)
	for _, list := range []string{tasksPath, projectsPath, clientsPath, "/app/contacts"} {
		body := a.open(a.owner, list+"/import/model").AssertOK().Body
		file, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
		if err != nil {
			t.Fatal(err)
		}
		sheet, err := file.Open("xl/worksheets/sheet1.xml")
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(sheet)
		if err != nil || strings.Count(string(content), "<row>") != 2 || !strings.Contains(string(content), "Name</t>") {
			t.Errorf("the model of %s is %s (%v)", list, content, err)
		}
		if regexp.MustCompile(`>(core|projects)\.[a-z_.]+<`).Match(content) {
			t.Errorf("a text of the model of %s is missing: %s", list, content)
		}
	}
}

// The largest file still answers in the time of a request.
func TestTheLargestFile(t *testing.T) {
	a := newProjectTeam(t)
	a.join("bia", "Team member")
	bia := a.member("bia")
	rows := make([]importRow, 5001)
	for i := range rows {
		rows[i] = importRow{Into: at(i % 100), Values: sdk.Values{"title": {"Tarefa " + strconv.Itoa(i)}, "people": {bia}, "tags": {"A", "B"}, "checklist": {`[{"name":"Como","items":[{"text":"a"},{"text":"b"}]}]`}}}
	}
	into := make([]importInto, 100)
	for i := range into {
		into[i] = importInto{Name: "Projeto " + strconv.Itoa(i), Client: "Cliente " + strconv.Itoa(i%10)}
	}
	a.batch(a.owner, tasksPath+"/import", sdk.NewID(), into, rows...).AssertNotFound()
	started := time.Now()
	got, id := a.bring(a.owner, tasksPath, into, rows[:5000]...)
	assertCounts(t, got, "core.client. 10, projects.project. 100, projects.task. 5000")
	brought := time.Since(started)
	assertChanged(t, a.undo(a.owner, tasksPath, id), 0, "")
	t.Logf("5000 tasks came in %s and left in %s", brought, time.Since(started)-brought)
	a.assertList(a.owner, "")
}

func TestAnImportSeesTheChannelsThatWentAwayMeanwhile(t *testing.T) {
	a := newProjectTeam(t)
	settings, err := a.admin().Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer settings.Rollback()
	var tenant, user string
	if err := settings.QueryRow(`SELECT tenant_id::text, user_id::text FROM core.memberships WHERE id = $1`, a.member("owner")).Scan(&tenant, &user); err != nil {
		t.Fatal(err)
	}
	// Someone is saving the channels: Instagram stops, and the blog goes away.
	if _, err := settings.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('mod_projects.channels:' || $1, 0))`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Exec(`INSERT INTO mod_projects.channels (tenant_id, id, position, off, updated_by) VALUES ($1, 'instagram', 1, true, $2), ($1, 'email', 2, false, $2)`, tenant, user); err != nil {
		t.Fatal(err)
	}

	answers := make(chan *webtest.Response, 1)
	go func() {
		answers <- a.batch(a.owner, tasksPath+"/import", sdk.NewID(), nil,
			importRow{Values: sdk.Values{"title": {"Fica"}, "pieces": pieces("email", "1")}},
			importRow{Values: sdk.Values{"title": {"Parou"}, "pieces": pieces("instagram", "1")}})
	}()
	a.waitsForLock(answers)
	if err := settings.Commit(); err != nil {
		t.Fatal(err)
	}
	answer := importedIn(t, <-answers)
	if len(answer.Errors) != 1 || answer.Errors[0].Row != 1 || answer.Errors[0].Field != "pieces" || answer.Errors[0].Message != "This channel no longer exists. Choose another one." {
		t.Errorf("the import answered %+v", answer)
	}
}

// waitsForLock returns once a request waits for a lock that the test holds.
func (a *agencyTeam) waitsForLock(answers chan *webtest.Response) {
	a.t.Helper()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		if err := a.admin().QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waiting); err != nil {
			a.t.Fatal(err)
		}
		if a.t.Context().Err() != nil || len(answers) > 0 {
			a.t.Fatalf("the request did not wait: %.600s", (<-answers).Body)
		}
	}
}
