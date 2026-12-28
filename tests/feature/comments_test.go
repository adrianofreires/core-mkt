package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/sdk"
)

const commentsPath = "/app/comments"

func call(member string) string { return `<span data-mention="` + member + `">@someone</span>` }

// comment writes a comment on the page of a record, whose key is such as projects.task.
func (a *agencyTeam) comment(browser *laraveltest.Client, key, page, root, text string) *webtest.Response {
	a.t.Helper()

	return browser.From(a.url(page)).Post(a.url(commentsPath), url.Values{"key": {key}, "id": {idIn(page)}, "root": {root}, "text": {"<p>" + text + "</p>"}})
}

// talk returns the comments that a person sees on a page.
func (a *agencyTeam) talk(browser *laraveltest.Client, address string) comments.Talk {
	a.t.Helper()

	return a.open(browser, address).Prop[comments.Talk]("talk")
}

// wrote returns the last comment of a page, after someone wrote it.
func (a *agencyTeam) wrote(browser *laraveltest.Client, key, page, root, text string) comments.Comment {
	a.t.Helper()
	a.comment(browser, key, page, root, text).AssertValid()
	address := page
	if key == "projects.project" {
		address += "?tab=comments"
	}
	if key == "core.client" {
		address += "/comments"
	}
	all := a.talk(browser, address).Comments

	return all[len(all)-1]
}

const ofTask = "projects.task"

// The proof of the delivery: who does not see the project cannot be called, hears of nothing, and reaches no
// comment by any address.
func TestWhoDoesNotSeeTheRecordHasNoPartInItsComments(t *testing.T) {
	a := newProjectTeam(t)
	bia, davi := a.limited("bia", "assigned_accounts"), a.limited("davi", "assigned_accounts")
	project := a.newProject(a.owner, "Site", url.Values{"team": {a.member("bia")}})
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}, "relation": {"project:" + idIn(project)}})
	client := a.newClient(a.owner, "Aurora")
	a.relay()
	a.clear(bia)

	for key, page := range map[string]string{ofTask: task, "projects.project": project, "core.client": client} {
		// Nobody writes to who does not see it, not even as an answer or in a second text.
		a.comment(a.owner, key, page, "", call(a.member("davi"))+" olha isto").AssertInvalid("comment")
		mine := a.wrote(a.owner, key, page, "", "Combinado")
		a.comment(a.owner, key, page, mine.ID, call(a.member("davi"))).AssertInvalid("comment")
		a.owner.From(a.url(page)).Put(a.url(commentsPath+"/"+mine.ID), url.Values{"text": {"<p>" + call(a.member("davi")) + "</p>"}}).AssertInvalid("comment")

		// Everything about it answers as if it did not exist.
		a.comment(davi, key, page, "", "Oi").AssertNotFound()
		a.comment(davi, key, page, mine.ID, "Oi").AssertNotFound()
		at := a.url(commentsPath + "/" + mine.ID)
		davi.From(a.url("/app")).Put(at, url.Values{"text": {"<p>Oi</p>"}}).AssertNotFound()
		davi.From(a.url("/app")).Put(at+"/aware", url.Values{"aware": {"1"}}).AssertNotFound()
		davi.From(a.url("/app")).Delete(at).AssertNotFound()
		davi.From(a.url("/app")).Post(at+"/restore", nil).AssertNotFound()
		davi.Get(a.url(commentsPath + "/people?key=" + key + "&id=" + idIn(page))).AssertNotFound()
		a.open(davi, page).AssertNotFound()
	}
	a.relay()
	a.assertNotices(davi)

	// Whoever loses the record loses its notices' words, and gets no more of them.
	last := a.wrote(a.owner, ofTask, task, "", call(a.member("bia"))+" o segredo")
	a.relay()
	if got := a.received(bia)[0]; got.Kind != "mention" || got.Quote != "@bia o segredo" || got.Path != task+"?comment="+last.ID {
		t.Errorf("got %+v", got)
	}
	a.wrote(a.owner, ofTask, task, "", call(a.member("bia"))+" ainda não entregue")
	a.act(a.owner, project, "team_remove", url.Values{"person": {a.member("bia")}})
	a.relay()
	for _, got := range a.received(bia) {
		if got.Quote != "" || got.Title != "" || got.Path != "" {
			t.Errorf("it still shows %+v", got)
		}
	}
}

func TestTheListOfWhoToMention(t *testing.T) {
	a := newProjectTeam(t)
	a.allowMembers("projects.read")
	bia := a.limited("bia", "assigned_accounts")
	a.limited("caio", "assigned_accounts")
	project := a.newProject(a.owner, "Site", url.Values{"team": {a.member("bia")}})
	circle := func(browser *laraveltest.Client) (sees, hidden []string, all int) {
		t.Helper()
		got := browser.Get(a.url(commentsPath + "/people?key=projects.project&id=" + idIn(project))).AssertOK().JSON[comments.Circle]()
		for _, one := range got.Sees {
			sees = append(sees, one.Name)
		}
		for _, one := range got.Hidden {
			hidden = append(hidden, one.Name)
		}

		return sees, hidden, len(got.All)
	}
	if sees, hidden, all := circle(a.owner); strings.Join(sees, " ") != "Ana bia" || strings.Join(hidden, " ") != "caio" || all != 2 {
		t.Errorf("got %q, %q, %d", sees, hidden, all)
	}
	if _, hidden, _ := circle(bia); len(hidden) != 0 {
		t.Errorf("who only reads learned of %q", hidden)
	}
}

func TestConversations(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "all")
	a.allowMembers("projects.read", "projects.write")
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}})
	a.comment(a.owner, ofTask, task, "", " ").AssertInvalid("comment")
	a.comment(a.owner, ofTask, task, "", strings.Repeat("a", 10001)).AssertInvalid("comment")

	first := a.wrote(a.owner, ofTask, task, "", `Oi <script>alert(1)</script><strong onclick="x">bia</strong> `+call(a.member("bia")))
	if want := `<p>Oi <strong>bia</strong> <span data-mention="` + a.member("bia") + `">@bia</span></p>`; first.Text != want || first.Name != "Ana" {
		t.Errorf("got  %s by %s\nwant %s", first.Text, first.Name, want)
	}
	answer := a.wrote(bia, ofTask, task, first.ID, "Feito")
	// An answer to an answer stays in the same conversation.
	if again := a.wrote(a.owner, ofTask, task, answer.ID, "Obrigada"); answer.Root != first.ID || again.Root != first.ID {
		t.Errorf("got the conversations %q and %q, want %q", answer.Root, again.Root, first.ID)
	}
	other := a.newTask(a.owner, "Outra", nil)
	a.comment(a.owner, ofTask, other, first.ID, "Fora do lugar").AssertInvalid("comment")

	// Each person changes only what they wrote, and the owner may delete what others wrote.
	at := func(id string) string { return a.url(commentsPath + "/" + id) }
	bia.From(a.url(task)).Put(at(first.ID), url.Values{"text": {"<p>Mudei</p>"}}).AssertNotFound()
	bia.From(a.url(task)).Delete(at(first.ID)).AssertNotFound()
	a.owner.From(a.url(task)).Put(at(answer.ID), url.Values{"text": {"<p>Mudei</p>"}}).AssertNotFound()
	bia.From(a.url(task)).Put(at(answer.ID), url.Values{"text": {"<p>Feito agora</p>"}}).AssertValid()
	if got := a.talk(a.owner, task).Comments[1]; got.Text != "<p>Feito agora</p>" || got.Edited == "" {
		t.Errorf("got %+v", got)
	}

	// Who has seen it says so, except for who wrote it.
	bia.From(a.url(task)).Put(at(first.ID)+"/aware", url.Values{"aware": {"1"}}).AssertValid()
	bia.From(a.url(task)).Put(at(first.ID)+"/aware", url.Values{"aware": {"1"}}).AssertValid()
	a.owner.From(a.url(task)).Put(at(first.ID)+"/aware", url.Values{"aware": {"1"}}).AssertNotFound()
	if got := a.talk(a.owner, task).Comments[0].Aware; len(got) != 1 || got[0].Name != "bia" {
		t.Errorf("got %+v", got)
	}
	bia.From(a.url(task)).Put(at(first.ID)+"/aware", url.Values{"aware": {"0"}}).AssertValid()

	// The answers of a deleted comment stay, and nobody reads it any more.
	a.owner.From(a.url(task)).Delete(at(first.ID)).AssertProp("status", "The comment was deleted. The answers stay.").AssertProp("offer.label", "Undo")
	talk := a.talk(bia, task)
	if gone := talk.Comments[0]; !gone.Gone || gone.Text != "" || gone.Name != "" || len(talk.Comments) != 3 || talk.Count != 2 {
		t.Errorf("got %+v", talk)
	}
	bia.From(a.url(task)).Post(at(first.ID)+"/restore", nil).AssertNotFound()
	a.owner.From(a.url(task)).Post(at(first.ID)+"/restore", nil).AssertValid()
	a.owner.From(a.url(task)).Delete(at(answer.ID)).AssertProp("status", "The comment was deleted.")
	bia.From(a.url(task)).Post(at(answer.ID)+"/restore", nil).AssertNotFound() // Someone else deleted it.
	if got := a.talk(bia, task); got.Count != 2 || got.Comments[0].Gone {
		t.Errorf("got %+v", got)
	}

	// The lists count what is there.
	list := a.open(a.owner, "/app/projects-tasks?tab=all").Prop[sdk.List]("list")
	for _, row := range list.Rows {
		if want := map[string]int{"Texto": 2}[row.Title]; row.Comments != want {
			t.Errorf("%s has %d comments, want %d", row.Title, row.Comments, want)
		}
	}

	// A day later the text is gone from the database too, and a deleted record takes all of them.
	if _, err := a.admin().Exec(`UPDATE core.comments SET deleted_at = NOW() - INTERVAL '3 days' WHERE deleted_at IS NOT NULL AND record_id = $1`, idIn(task)); err != nil {
		t.Fatal(err)
	}
	stored := func() (count int) {
		if err := a.admin().QueryRow(`SELECT count(*) FROM core.comments WHERE record_id = $1`, idIn(task)).Scan(&count); err != nil {
			t.Fatal(err)
		}

		return count
	}
	if got := stored(); got != 3 {
		t.Fatalf("got %d stored comments, want 3", got)
	}
	a.agenda(time.Date(2030, 1, 7, 8, 0, 0, 0, time.UTC)) // A Monday, when everyone has their morning.
	if got := stored(); got != 2 {
		t.Errorf("got %d stored comments, want 2", got)
	}
	a.form(a.owner, http.MethodDelete, task, nil)
	if got := stored(); got != 0 {
		t.Errorf("%d comments stayed after their task", got)
	}
}

func TestTheNoticesOfComments(t *testing.T) {
	a := newProjectTeam(t)
	bia, caio := a.limited("bia", "assigned_accounts"), a.limited("caio", "assigned_accounts")
	project := a.newProject(a.owner, "Site", url.Values{"team": {a.member("bia"), a.member("caio")}})
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}, "followers": {a.member("caio")}, "relation": {"project:" + idIn(project)}})
	a.relay()
	fresh := func() {
		t.Helper()
		for _, browser := range []*laraveltest.Client{a.owner, bia, caio} {
			a.clear(browser)
		}
		if _, err := a.admin().Exec(`DELETE FROM core.notifications WHERE tenant_id = (SELECT tenant_id FROM core.memberships WHERE id = $1)`, a.member("bia")); err != nil {
			t.Fatal(err)
		}
	}
	fresh()

	// Each person has one notice of a comment, for the best reason.
	both := a.wrote(a.owner, ofTask, task, "", call(a.member("bia"))+" "+call(sdk.EveryoneID)+" reunião às 15h")
	a.relay()
	if got := a.assertNotices(bia, "mention Texto")[0]; got.Quote != "@bia @Everyone reunião às 15h" || got.Mutes != true || got.Who[0] != "Ana" {
		t.Errorf("got %+v", got)
	}
	a.assertNotices(caio, "everyone Texto")
	a.assertNotices(a.owner)
	bia.From(a.url(noticesPath)).Post(a.url(noticesPath+"/"+a.received(bia)[0].ID+"/open"), nil).AssertInertia("Record").AssertProp("talk.focus", both.ID)
	fresh()

	// An answer reaches who is in the conversation, and the others hear that someone commented. Those join.
	a.wrote(caio, ofTask, task, both.ID, "Posso")
	a.wrote(caio, ofTask, task, "", "Outra coisa")
	last := a.wrote(caio, ofTask, task, "", "E mais uma")
	a.relay()
	a.assertNotices(a.owner, "reply Texto") // Ana neither does nor follows the task.
	if got := a.assertNotices(bia, "comment Texto")[0]; got.Changes != 3 || got.Quote != "E mais uma" {
		t.Errorf("got %+v", got)
	}
	// What somebody deletes leaves the notices, and comes back once.
	at := a.url(commentsPath + "/" + last.ID)
	caio.From(a.url(task)).Delete(at).AssertValid()
	if got := a.assertNotices(bia, "comment Texto")[0]; got.Changes != 2 || got.Quote != "Outra coisa" {
		t.Errorf("got %+v", got)
	}
	caio.From(a.url(task)).Post(at+"/restore", nil).AssertValid()
	a.relay()
	if got := a.assertNotices(bia, "comment Texto")[0]; got.Changes != 3 {
		t.Errorf("got %+v", got)
	}
	fresh()
	hasty := a.wrote(caio, ofTask, task, "", call(a.member("bia"))+" errei")
	caio.From(a.url(task)).Delete(a.url(commentsPath + "/" + hasty.ID)).AssertValid()
	a.relay()
	a.assertNotices(bia)
	caio.From(a.url(task)).Post(a.url(commentsPath+"/"+hasty.ID+"/restore"), nil).AssertValid()
	a.relay()
	a.assertNotices(bia, "mention Texto")
	fresh()

	// A new text calls only who is new in it.
	a.wrote(a.owner, ofTask, task, "", "x")
	mine := a.wrote(a.owner, ofTask, task, "", call(a.member("bia")))
	a.relay()
	fresh()
	a.owner.From(a.url(task)).Put(a.url(commentsPath+"/"+mine.ID), url.Values{"text": {"<p>" + call(a.member("bia")) + call(a.member("caio")) + "</p>"}}).AssertValid()
	a.relay()
	a.assertNotices(bia)
	a.assertNotices(caio, "mention Texto")
	fresh()

	// Silence, and the preferences, stop everything but the own name.
	bia.From(a.url(task)).Put(a.url(noticesPath+"/mutes"), url.Values{"key": {ofTask}, "id": {idIn(task)}, "muted": {"1"}}).AssertProp("about.muted", true)
	caio.From(a.url(noticesPath)).Post(a.url(noticesPath+"/off"), url.Values{"kind": {"comment"}}).AssertValid()
	caio.From(a.url(noticesPath)).Post(a.url(noticesPath+"/off"), url.Values{"kind": {"mention"}}).AssertNotFound()
	a.wrote(a.owner, ofTask, task, "", call(sdk.EveryoneID))
	a.relay()
	a.assertNotices(bia)
	a.assertNotices(caio, "everyone Texto")
	fresh()
	a.wrote(a.owner, ofTask, task, "", "Só para constar")
	a.wrote(a.owner, ofTask, task, "", call(a.member("bia"))+" urgente")
	a.relay()
	a.assertNotices(bia, "mention Texto")
	a.assertNotices(caio)
	fresh()

	// Of a project only who answers for it hears, and of a client only who is called.
	a.wrote(bia, "projects.project", project, "", "Sobre o projeto")
	a.relay()
	if got := a.assertNotices(a.owner, "comment Site")[0]; !strings.HasSuffix(got.Path, "&tab=comments") {
		t.Errorf("got the address %s", got.Path)
	}
	a.assertNotices(caio)
	fresh()
	client := a.newClient(a.owner, "Aurora")
	a.wrote(a.owner, "core.client", client, "", "Sobre o cliente")
	a.relay()
	a.assertNotices(bia)
}

func TestManyConversations(t *testing.T) {
	a := newProjectTeam(t)
	task := a.newTask(a.owner, "Texto", nil)
	oldest := a.wrote(a.owner, ofTask, task, "", "Primeiro")
	answer := a.wrote(a.owner, ofTask, task, oldest.ID, "Resposta")
	if _, err := a.admin().Exec(`
		INSERT INTO core.comments (id, tenant_id, author_id, record_key, record_id, body)
		SELECT gen_random_uuid(), tenant_id, author_id, record_key, record_id, '<p>' || n || '</p>' FROM core.comments, generate_series(1, 40) n WHERE id = $1`, oldest.ID); err != nil {
		t.Fatal(err)
	}
	// Those IDs are random, and the first one goes back in time to stay the oldest.
	if _, err := a.admin().Exec(`UPDATE core.comments SET id = OVERLAY(id::text PLACING 'f' FROM 1)::uuid WHERE record_id = $1 AND body ~ '^<p>[0-9]+</p>$'`, idIn(task)); err != nil {
		t.Fatal(err)
	}
	for address, want := range map[string][2]int{task: {30, 11}, task + "?talk=35": {35, 6}, task + "?talk=x": {30, 11}, task + "?comment=" + answer.ID: {42, 0}, task + "?comment=nada": {30, 11}} {
		if got := a.talk(a.owner, address); len(got.Comments) != want[0] || got.Earlier != want[1] || got.Count != 42 {
			t.Errorf("%s: got %d comments and %d before, want %v", address, len(got.Comments), got.Earlier, want)
		}
	}
	// A link reaches its comment, however many conversations came after it.
	if _, err := a.admin().Exec(`
		INSERT INTO core.comments (id, tenant_id, author_id, record_key, record_id, body)
		SELECT OVERLAY(gen_random_uuid()::text PLACING 'f' FROM 1)::uuid, tenant_id, author_id, record_key, record_id, '<p>x</p>' FROM core.comments, generate_series(1, 1000) WHERE id = $1`, oldest.ID); err != nil {
		t.Fatal(err)
	}
	got := a.talk(a.owner, task+"?comment="+answer.ID)
	if len(got.Comments) != 1002 || got.Comments[0].ID != oldest.ID || got.Comments[1].ID != answer.ID || got.Earlier != 40 {
		t.Errorf("got %d comments, %d before, and %+v first", len(got.Comments), got.Earlier, got.Comments[0])
	}
}

func TestAnImportWithCommentsStays(t *testing.T) {
	a := newProjectTeam(t)
	_, id := a.bring(a.owner, "/app/projects-tasks", nil, importRow{Values: map[string][]string{"title": {"Vinda"}}}, importRow{Values: map[string][]string{"title": {"Outra"}}})
	a.wrote(a.owner, ofTask, a.find(a.owner, "Vinda"), "", "Já começamos")
	if left := a.undo(a.owner, "/app/projects-tasks", id).Left; len(left) != 1 || left[0].Names[0] != "Vinda" {
		t.Errorf("got %+v", left)
	}
}

func TestASubtaskFromAComment(t *testing.T) {
	a := newProjectTeam(t)
	a.limited("bia", "all")
	task := a.newTask(a.owner, "Texto", nil)
	a.act(a.owner, task, "part_add", url.Values{"titles": {"Trocar a foto"}, "text": {`<p onclick="x">Trocar ` + call(a.member("bia")) + `</p>`}}).
		AssertProp("offer.label", "Open")
	if got := a.field(a.owner, a.part(a.owner, task, "Trocar a foto"), "description"); got.Value[0] != "<p>Trocar @someone</p>" {
		t.Errorf("got %q", got.Value)
	}
}
