package feature_test

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/modules/example"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	searchPath     = "/app/search"
	appearancePath = accountPath + "/appearance"
)

func searchFor(browser *laraveltest.Client, domain, text string) []modules.Found {
	return searchIn(browser, domain, "names", text)
}

func searchIn(browser *laraveltest.Client, domain, where, text string) []modules.Found {
	return browser.Do(tests.Request(domain, searchPath+"?in="+where+"&q="+url.QueryEscape(text))).AssertOK().JSON[struct {
		Found []modules.Found `json:"found"`
	}]().Found
}

// linesOf writes what a search found as "kind: title (about) status".
func linesOf(found []modules.Found) []string {
	lines := []string{}
	for _, one := range found {
		for _, hit := range one.Hits {
			line := strings.TrimPrefix(one.Key, "projects.") + ": " + hit.Title
			if hit.Within != "" {
				line += " in " + hit.Within
			}
			if len(hit.About) > 0 {
				line += " (" + strings.Join(hit.About, ", ") + ")"
			}
			if hit.Status != nil {
				line += " " + hit.Status.Value
			}
			lines = append(lines, line)
		}
		if one.Total > 0 {
			lines = append(lines, fmt.Sprintf("%s: %d", strings.TrimPrefix(one.Key, "projects."), one.Total))
		}
	}

	return lines
}

func (a *agencyTeam) assertFound(browser *laraveltest.Client, text string, want ...string) {
	a.t.Helper()
	if got := linesOf(searchFor(browser, a.domain, text)); !slices.Equal(got, want) {
		a.t.Errorf("%q finds\n%s\nwant\n%s", text, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// assertInside checks what is found inside the texts, as "kind place: title: excerpt".
func (a *agencyTeam) assertInside(browser *laraveltest.Client, text string, want ...string) []modules.Found {
	a.t.Helper()
	found, got := searchIn(browser, a.domain, "texts", text), []string{}
	for _, one := range found {
		if one.Failed {
			a.t.Errorf("%q: %s failed", text, one.Key)
		}
		for _, hit := range one.Hits {
			got = append(got, strings.TrimPrefix(one.Key, "projects.")+" "+strings.TrimPrefix(hit.In, "core.search.in_")+": "+hit.Title+": "+hit.Excerpt)
		}
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("inside, %q finds\n%s\nwant\n%s", text, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	return found
}

// checklist adds a checklist with one item to a record.
func (a *agencyTeam) checklist(browser *laraveltest.Client, record, name, item string) (list, line string) {
	a.t.Helper()
	list, line = sdk.NewID(), sdk.NewID()
	for _, change := range []string{
		`{"op":"list_add","list":"` + list + `","name":"` + name + `"}`,
		`{"op":"item_add","list":"` + list + `","items":[{"id":"` + line + `","text":"` + item + `"}]}`,
	} {
		a.act(browser, record, "checklist", url.Values{"change": {change}}).AssertPropMissing("errors.form")
	}

	return list, line
}

func TestTheSearchFindsContacts(t *testing.T) {
	a := newProjectTeam(t)
	padaria, oficina := a.newClient(a.owner, "Padaria"), a.newClient(a.owner, "Oficina")
	for _, one := range []struct{ client, name, job, email, phone string }{
		{padaria, "Maria José", "Compras", "maria@padaria.test", "+55 11 98765-4321"},
		{oficina, "Maria Souza", "", "", ""},
		{oficina, "João", "Dono", "jj@oficina.test", ""},
	} {
		a.post(a.owner, one.client+"/contacts", url.Values{"name": {one.name}, "jobTitle": {one.job}, "email": {one.email}, "phone": {one.phone}}).AssertPropMissing("errors.name")
	}
	const maria = "core.contact: Maria José (Compras, Padaria)"
	a.assertFound(a.owner, "maria", maria, "core.contact: Maria Souza (Oficina)")
	for _, text := range []string{"jose maria", "maria padaria", "maria@", "98765", "(11) 98765-4321", "11987654321"} {
		a.assertFound(a.owner, text, maria)
	}
	// The name of the client alone finds the client, and three numbers are not a phone.
	a.assertFound(a.owner, "padaria", "core.client: Padaria", maria)
	a.assertFound(a.owner, "oficina", "core.client: Oficina", "core.contact: João (Dono, Oficina)")
	a.assertFound(a.owner, "987")

	found := searchFor(a.owner, a.domain, "maria jose")
	a.open(a.owner, found[0].Hits[0].Href).AssertInertia("Client").AssertProp("tab", "contacts").AssertProp("editing.contact.name", "Maria José")
	a.open(a.owner, "/app/contacts?search=maria+padaria").AssertProp("list.total", 1)

	// A contact is as visible as its client, and whoever may only read goes to the contacts of the client.
	bia := a.limited("bia", "assigned_accounts")
	a.assertFound(bia, "maria")
	a.assertFound(bia, "98765")
	a.put(a.owner, padaria+"/team", url.Values{"team[]": {a.member("bia")}}).AssertPropMissing("errors.form")
	a.assertFound(bia, "maria", maria)
	a.allowMembers("core.parties.read")
	if got := searchFor(bia, a.domain, "maria")[0].Hits[0].Href; got != padaria+"/contacts" {
		t.Errorf("got the address %q, want %q", got, padaria+"/contacts")
	}
}

func TestTheSearchInsideTheTexts(t *testing.T) {
	a := newProjectTeam(t)
	client := a.newClient(a.owner, "Padaria")
	project := a.newProject(a.owner, "Site novo", url.Values{"client": {idIn(client)}, "description": {"<p>Trocar o <strong>domín</strong>io &amp; o servidor</p><p>até março</p>"}})
	task := a.newTask(a.owner, "Fotos", url.Values{"relation": {"project:" + idIn(project)}, "description": {"<p>No estúdio da Paulista</p>"}})
	list, _ := a.checklist(a.owner, task, "Antes de publicar", "Conferir a ortografia")
	a.checklist(a.owner, project, "Entrega", "Enviar as senhas")
	wrote := a.wrote(a.owner, "projects.task", task, "", "A luz ficou <strong>estour</strong>ada")
	a.wrote(a.owner, "projects.project", project, "", "O contrato chegou")
	a.wrote(a.owner, "core.client", client, "", "Prefere falar de manhã")

	// Marks inside a word do not break it, and those of the HTML are not text.
	a.assertInside(a.owner, "dominio & servidor", "project description: Site novo: Trocar o domínio & o servidor até março")
	a.assertInside(a.owner, "strong")
	a.assertInside(a.owner, "amp")
	a.assertInside(a.owner, "PAULISTA estudio", "task description: Fotos: No estúdio da Paulista")
	a.assertInside(a.owner, "ortografia", "task checklist: Fotos: Conferir a ortografia")
	a.assertInside(a.owner, "antes de publicar", "task checklist: Fotos: Antes de publicar")
	found := a.assertInside(a.owner, "senhas", "project checklist: Site novo: Enviar as senhas")
	a.open(a.owner, found[0].Hits[0].Href).AssertInertia("Record").AssertProp("record.tab", "checklist")
	found = a.assertInside(a.owner, "estourada", "task comment: Fotos: A luz ficou estourada")
	a.open(a.owner, found[0].Hits[0].Href).AssertProp("talk.focus", wrote.ID)
	a.assertInside(a.owner, "contrato", "project comment: Site novo: O contrato chegou")
	a.assertInside(a.owner, "manha", "core.client comment: Padaria: Prefere falar de manhã")

	// What someone removed is not there any more, nor is the checklist of a project that shows none.
	a.act(a.owner, task, "checklist", url.Values{"change": {`{"op":"list_remove","list":"` + list + `"}`}}).AssertPropMissing("errors.form")
	a.assertInside(a.owner, "ortografia")
	a.owner.From(a.url(task)).Delete(a.url(commentsPath + "/" + wrote.ID))
	a.assertInside(a.owner, "estourada")

	// Only some of each place, and the page says that there are others.
	for i := range 5 {
		a.wrote(a.owner, "projects.task", a.newTask(a.owner, fmt.Sprintf("Nota %d", i), nil), "", "repetido")
	}
	if found = searchIn(a.owner, a.domain, "texts", "repetido"); len(found) != 1 || len(found[0].Hits) != 3 || !found[0].More {
		t.Errorf("got %+v, want 3 records and more", found)
	}
}

// Nobody reads a piece of a text of a record that they do not see, however many of those there are.
func TestTheSearchInsideTheTextsFindsOnlyWhatThePersonSees(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_records")
	client := a.newClient(a.owner, "Padaria")
	a.wrote(a.owner, "core.client", client, "", "segredo do cliente")
	project := a.newProject(a.owner, "Site", url.Values{"client": {idIn(client)}, "description": {"<p>segredo do projeto</p>"}})
	a.checklist(a.owner, project, "Lista", "segredo da lista")
	a.wrote(a.owner, "projects.project", project, "", "segredo da conversa")
	mine := a.newTask(a.owner, "Da Bia", url.Values{"people": {a.member("bia")}, "description": {"<p>segredo dela</p>"}})
	a.wrote(a.owner, "projects.task", mine, "", "segredo para ela")
	other := a.newTask(a.owner, "Da dona", url.Values{"description": {"<p>segredo da tarefa</p>"}})
	a.checklist(a.owner, other, "Lista", "segredo do item")
	a.wrote(a.owner, "projects.task", other, "", "segredo da dona")
	// More comments that she may not read than the search reads at once, all after the one that she may.
	if _, err := a.admin().Exec(`
		INSERT INTO core.comments (id, tenant_id, author_id, record_key, record_id, body)
		SELECT ('ffffffff-ffff-7fff-bfff-' || LPAD(n::text, 12, '0'))::uuid, c.tenant_id, c.author_id, c.record_key, c.record_id, c.body
		FROM core.comments c, GENERATE_SERIES(1, 250) n WHERE c.record_id = $1`, idIn(other)); err != nil {
		t.Fatal(err)
	}

	if got := searchIn(a.owner, a.domain, "texts", "segredo"); len(got) != 5 {
		t.Fatalf("the owner finds %+v, want 5 kinds", got)
	}
	a.assertInside(bia, "segredo", "task description: Da Bia: segredo dela", "task comment: Da Bia: segredo para ela")
	a.allowMembers()
	a.assertInside(bia, "segredo")
	other2 := newProjectTeam(t)
	other2.assertInside(other2.owner, "segredo")
}

func TestTheSearchOfEveryPage(t *testing.T) {
	a := newProjectTeam(t)
	padaria := clientsPath + "/" + a.post(a.owner, clientsPath, url.Values{
		"kind": {"organization"}, "name": {"Padaria São João"}, "legalName": {"Pães Aurora Ltda"}, "country": {"BR"}, "document": {"11.222.333/0001-81"},
	}).AssertInertia("Client").Prop[string]("client.id")
	a.newClient(a.owner, "Oficina")
	project := a.newProject(a.owner, "Lançamento da coleção", url.Values{"client": {idIn(padaria)}})
	old := a.newProject(a.owner, "Lançamento antigo", nil)
	a.owner.From(a.url(projectsPath)).Put(a.url(old+"/status"), url.Values{"status": {"done"}})
	task := a.newTask(a.owner, "Carrossel do lançamento", url.Values{"relation": {"project:" + idIn(project)}})
	a.act(a.owner, task, "part_add", url.Values{"titles": {"Legenda do carrossel"}})

	// Accents, capital letters, and the order of the words do not matter, but every word does. What is over goes last.
	a.assertFound(a.owner, "LANCAMENTO", "project: Lançamento da coleção (Padaria São João)", "project: Lançamento antigo done",
		"task: Carrossel do lançamento (Padaria São João, Lançamento da coleção) todo")
	a.assertFound(a.owner, " colecao  lanc ", "project: Lançamento da coleção (Padaria São João)")
	a.assertFound(a.owner, "carrossel", "task: Carrossel do lançamento (Padaria São João, Lançamento da coleção) todo", "task: Legenda do carrossel in Carrossel do lançamento todo")
	a.assertFound(a.owner, "carrossel colecao")
	const bakery = "core.client: Padaria São João (11.222.333/0001-81)"
	for _, text := range []string{"joao padaria", "aurora", "11222333", "11.222", "padaria 11.222.333/0001-81"} {
		a.assertFound(a.owner, text, bakery)
	}
	code := a.open(a.owner, project).Prop[string]("record.code")
	a.assertFound(a.owner, code, "project: Lançamento da coleção (Padaria São João)")
	for _, text := range []string{"", "l", " l ", "%%", "'; --", "nada disso"} {
		a.assertFound(a.owner, text)
	}
	a.owner.Do(tests.Request(a.domain, searchPath+"?q="+strings.Repeat("x", 101))).AssertUnprocessable()
	a.owner.Do(tests.Request(a.domain, searchPath+"?q=%00%ff%00a")).AssertOK()

	a.client.NewBrowser().Do(tests.Request(a.domain, searchPath+"?q=padaria")).AssertInertia("SignIn")
}

// The page shows the first ones and how many the list has, and the list has all of them.
func TestTheSearchAndTheListAgree(t *testing.T) {
	a := newProjectTeam(t)
	hidden := idIn(a.newProject(a.owner, "Reservado", url.Values{"hides_tasks": {"1"}}))
	for i := range 7 {
		a.newProject(a.owner, fmt.Sprintf("Site da loja %d", i), nil)
		a.newClient(a.owner, fmt.Sprintf("Site da loja %d", i))
		a.act(a.owner, projectsPath+"/"+hidden, "task_add", url.Values{"name": {fmt.Sprintf("Site da loja %d", i)}})
	}
	// The list also finds by what a search does not look at.
	a.newTask(a.owner, "Outra coisa", url.Values{"description": {"<p>O site da loja</p>"}})

	found := searchFor(a.owner, a.domain, "loja site")
	if len(found) != 3 {
		t.Fatalf("got %d kinds, want 3", len(found))
	}
	for _, one := range found {
		if len(one.Hits) != 5 || one.Total != 7 {
			t.Errorf("%s: %d of %d, want 5 of 7", one.Key, len(one.Hits), one.Total)
		}
		a.open(a.owner, one.Path+"?tab="+one.Tab+"&status=&search=loja+site").AssertInertia("RecordList").
			AssertProp("list.total", one.Total).AssertPropCount("list.rows", one.Total)
	}
	if found = searchFor(a.owner, a.domain, "site da loja"); found[2].Total != 8 {
		t.Errorf("got %d tasks, want the one whose description has the text too", found[2].Total)
	}
	// Without a search, the project still keeps its tasks out of the list of all.
	a.open(a.owner, tasksPath+"?tab=all").AssertProp("list.total", 1)
}

// Nobody finds a record that they may not see, nor learns from a line about one that they may not open.
func TestTheSearchFindsOnlyWhatThePersonSees(t *testing.T) {
	a := newProjectTeam(t)
	padaria, oficina := a.newClient(a.owner, "Site Padaria"), a.newClient(a.owner, "Site Oficina")
	bia, caio, davi := a.limited("bia", "assigned_records"), a.limited("caio", "assigned_accounts"), a.limited("davi", "own_only")
	a.put(a.owner, padaria+"/team", url.Values{"team[]": {a.member("caio")}}).AssertPropMissing("errors.form")
	theirs := a.newProject(a.owner, "Site da padaria", url.Values{"client": {idIn(padaria)}})
	a.newProject(a.owner, "Site da oficina", url.Values{"client": {idIn(oficina)}})
	a.newProject(a.owner, "Site interno", nil)
	task := a.newTask(a.owner, "Site: fotos", url.Values{"relation": {"project:" + idIn(theirs)}})
	a.act(a.owner, task, "part_add", url.Values{"titles": {"Site: recorte"}})
	a.newTask(a.owner, "Site: textos", url.Values{"relation": {"client:" + idIn(padaria)}, "people": {a.member("bia")}})

	if got := linesOf(searchFor(a.owner, a.domain, "site")); len(got) != 8 {
		t.Fatalf("the owner finds %q, want 8 lines", got)
	}
	// The scope of Bia reaches one task. The client of it stays out of the line.
	a.assertFound(bia, "site", "task: Site: textos todo")
	a.assertFound(bia, "padaria")
	a.assertFound(davi, "padaria")
	a.assertFound(davi, "oficina")
	a.assertFound(caio, "padaria", "core.client: Site Padaria", "project: Site da padaria (Site Padaria)")
	a.assertFound(caio, "oficina")
	a.assertFound(caio, "interno")

	// Without the permission, not even the kind of record is there.
	a.allowMembers("projects.read")
	if got := a.open(caio, "/app").Prop[[]string]("searched"); !slices.Equal(got, []string{"projects.project.title", "projects.task.title"}) {
		t.Errorf("got the kinds %q", got)
	}
	for _, line := range linesOf(searchFor(caio, a.domain, "padaria")) {
		if strings.Contains(line, "Site Padaria") {
			t.Errorf("%q names a client", line)
		}
	}
	a.allowMembers()
	a.assertFound(caio, "site")

	// Another agency has another world.
	other := newProjectTeam(t)
	other.assertFound(other.owner, "site")
}

// faulty is the example module with a search that does not work.
type faulty struct {
	sdk.Module
	search sdk.Search
}

func (f faulty) Resources() []sdk.Resource {
	resources := f.Module.(sdk.ResourceProvider).Resources()
	resources[0].Search = f.search

	return resources
}

// A module that breaks, or that takes too long, never takes the others with it.
func TestASearchThatBreaksLeavesTheOthers(t *testing.T) {
	for name, search := range map[string]sdk.Search{
		"a panic": func(context.Context, sdk.Tx, sdk.SearchQuery) (*sdk.SearchResult, error) { panic("broken") },
		"a slow one": func(ctx context.Context, tx sdk.Tx, _ sdk.SearchQuery) (*sdk.SearchResult, error) {
			var nothing any

			return nil, tx.QueryRow(ctx, `SELECT pg_sleep(30)`).Scan(&nothing)
		},
	} {
		t.Run(name, func(t *testing.T) {
			module := faulty{example.New(), search}
			app := tests.NewFrom(t, bootstrap.OptionsWith([]modules.Entry{
				{ID: "example", Version: module.Manifest().Version, Module: module, Fixed: true},
			}), tests.EmptyDatabase(t))
			app.Command("erp:migrate").AssertSuccessful()
			domain := tests.NewAgency(t, app)
			owner := tests.SignIn(t, app, domain, tests.NewPassword(t, app, domain))
			owner.From("http://"+domain+clientsPath).Post("http://"+domain+clientsPath, url.Values{"kind": {"organization"}, "name": {"Padaria"}}).AssertInertia("Client")

			found := searchFor(owner, domain, "padaria")
			if len(found) != 2 || found[0].Failed || len(found[0].Hits) != 1 || !found[1].Failed || found[1].Key != "example.idea" {
				t.Errorf("got %+v", found)
			}
		})
	}
}

func TestEachPersonHasATheme(t *testing.T) {
	a := newTeam(t)
	html := func(browser *laraveltest.Client) string {
		return a.open(browser, appearancePath).AssertInertia("Appearance").Body
	}
	a.open(a.owner, "/app").AssertProp("user.theme", "light")
	if page := html(a.owner); !strings.Contains(page, `data-theme="light"`) || strings.Contains(page, "prefers-color-scheme") {
		t.Error("a new person does not start with the light theme")
	}
	choose := func(theme string) {
		t.Helper()
		a.put(a.owner, appearancePath, url.Values{"theme": {theme}})
	}
	choose("dark")
	if page := html(a.owner); !strings.Contains(page, `data-theme="dark"`) || !strings.Contains(page, `data-appearance="dark"`) {
		t.Error("the page does not start dark")
	}
	choose("purple")
	a.open(a.owner, "/app").AssertProp("user.theme", "dark")
	// That of the device needs the browser, before anything shows.
	choose("system")
	if page := html(a.owner); !strings.Contains(page, `data-appearance="system"`) || !strings.Contains(page, "prefers-color-scheme") {
		t.Error("the page does not follow the device")
	}
	assertAudited(t, a.domain, "core.account.changed")

	bia := a.joinAndSignIn("bia", "Administrator")
	a.open(bia, "/app").AssertProp("user.theme", "light")
	a.client.NewBrowser().Do(tests.Request(a.domain, appearancePath)).AssertInertia("SignIn")
}
