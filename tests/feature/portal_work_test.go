package feature_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/showing"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	portalProjects = portalPath + "/projects"
	portalTasks    = portalPath + "/tasks"
	portalFiles    = portalPath + "/files"
)

func newWorkTeam(t *testing.T, with ...laraveltest.Option) *agencyTeam {
	t.Helper()
	a := newPortalTeam(t, with...)
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/projects", map[string]any{"on": true}).AssertPropMissing("errors.form")

	return a
}

// works invites someone who sees projects and tasks.
func (a *agencyTeam) works(client, name string) (browser *laraveltest.Client, address string) {
	a.t.Helper()
	email := strings.ToLower(name) + "@client-" + a.domain
	address = a.contactOf(client, name, email)

	return a.enters(a.invited(address, email, map[string]any{"areas": []string{"projects"}})), address
}

// turns shows a record to its client, or hides it.
func (a *agencyTeam) turns(browser *laraveltest.Client, record string, shown bool) *webtest.Response {
	a.t.Helper()
	action := "portal_hide"
	if shown {
		action = "portal_show"
	}

	return a.form(browser, http.MethodPost, record+"/actions/"+action, nil)
}

func (a *agencyTeam) shows(records ...string) {
	a.t.Helper()
	for _, record := range records {
		a.turns(a.owner, record, true).AssertPropMissing("errors.portal")
	}
}

// clientPage is the address of a record of the team in the portal.
func clientPage(record string) string {
	return portalPath + strings.TrimPrefix(strings.Replace(record, tasksPath, "/tasks", 1), "/app")
}

func (a *agencyTeam) assertItems(browser *laraveltest.Client, address, prop string, want ...string) {
	a.t.Helper()
	got := []string{}
	for _, item := range a.open(browser, address).AssertOK().Prop[[]sdk.PortalItem](prop) {
		got = append(got, item.Title)
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("%s has %q, want %q", address, got, want)
	}
}

func (a *agencyTeam) desk(browser *laraveltest.Client, record string) showing.Desk {
	a.t.Helper()

	return a.open(browser, record).AssertOK().Prop[showing.Desk]("portal")
}

func (a *agencyTeam) tells(browser *laraveltest.Client, task, text string) *webtest.Response {
	a.t.Helper()

	return a.sendJSON(browser, http.MethodPost, "/app/messages", map[string]any{"key": taskKey, "id": idIn(task), "text": text})
}

func (a *agencyTeam) answers(browser *laraveltest.Client, task, text string) *webtest.Response {
	a.t.Helper()

	return a.inPortal(browser, http.MethodPost, portalPath+"/messages", map[string]any{"kind": "tasks", "id": idIn(task), "text": text})
}

// texts are the lines of a conversation, with who wrote each one.
func (a *agencyTeam) texts(browser *laraveltest.Client, address, prop string) []string {
	a.t.Helper()
	got := []string{}
	for _, one := range a.open(browser, address).AssertOK().Prop[showing.Talk](prop).Messages {
		text := one.Text + one.File
		if one.Gone {
			text += "(gone)"
		}
		got = append(got, one.Name+": "+text)
	}

	return got
}

// The proof of the delivery: a task that is internal is not in a list, in the search, in a number, in a notice, or at its
// own address, and neither is anything of another client.
func TestAnInternalTaskIsNowhereInThePortal(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newWorkTeam(t, disk.Env())
	ours, theirs := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	of := func(client string) url.Values { return url.Values{"client": {idIn(client)}} }
	in := func(project string) url.Values { return url.Values{"relation": {"project:" + idIn(project)}} }

	summer := a.newProject(a.owner, "Summer campaign", of(ours))
	carousel := a.newTask(a.owner, "Carousel", in(summer))
	budget := a.newTask(a.owner, "Hidden budget", url.Values{"relation": {"project:" + idIn(summer)}, "description": {"<p>Hidden margin</p>"}, "due": {daysFromNow(1)}})
	a.act(a.owner, carousel, sdk.PartAdd, url.Values{"titles": {"Hidden subtask"}})
	a.comment(a.owner, taskKey, carousel, "", "<p>Hidden comment</p>")
	hiddenFile := a.upload(a.owner, taskKey, carousel, "hidden-draft.png", picture(t))
	a.scan()
	secret := a.newProject(a.owner, "Hidden renewal", of(ours))
	marked := a.newTask(a.owner, "Hidden inside", in(secret))
	winter := a.newProject(a.owner, "Hidden of Boreal", of(theirs))
	other := a.newTask(a.owner, "Hidden of theirs", in(winter))
	home := a.newTask(a.owner, "Hidden chore", nil)
	a.shows(summer, carousel, marked, winter, other)
	a.tells(a.owner, other, "Hidden message").AssertPropMissing("errors.message")

	marina, contact := a.works(ours, "Marina")
	preview := a.previews(a.owner, ours, idIn(contact))
	part := a.part(a.owner, carousel, "Hidden subtask")
	internal := []string{budget, part, secret, marked, winter, other, home, tasksPath + "/019b0000-0000-7000-8000-000000000000", tasksPath + "/x"}
	for _, browser := range []*laraveltest.Client{marina, preview} {
		for _, address := range []string{
			portalPath, portalProjects, portalTasks, portalTasks + "?done=1", portalTasks + "?search=Hidden", portalTasks + "?search=margin", portalTasks + "?search=a",
			portalProjects + "?search=Hidden", portalTasks + "?after=" + idIn(budget), portalTasks + "?after=" + idIn(other), clientPage(summer), clientPage(carousel), portalPath + "/account",
		} {
			body := strings.ReplaceAll(a.open(browser, address).AssertOK().Body, "?search=Hidden", "")
			body = strings.ReplaceAll(body, `"search":"Hidden"`, "")
			for _, word := range []string{"Hidden", "hidden", "Boreal", "margin</p>", idIn(budget), idIn(part), idIn(secret), idIn(marked), idIn(other)} {
				if strings.Contains(strings.ReplaceAll(body, "?after="+word, ""), word) && !strings.Contains(address, word) {
					t.Errorf("%s has %q", address, word)
				}
			}
		}
		for _, record := range internal {
			a.open(browser, clientPage(record)).AssertNotFound().AssertInertia("PortalMissing")
			a.open(browser, portalProjects+"/"+idIn(record)).AssertNotFound()
		}
		a.open(browser, portalFiles+"/"+hiddenFile+"/open?save").AssertNotFound()
		a.open(browser, "/app/files/"+hiddenFile+"/open").AssertInertia("SignIn")

		// The numbers count only what is there.
		a.assertItems(browser, portalProjects, "list.items", "Summer campaign")
		a.assertItems(browser, portalTasks, "list.items", "Carousel")
		a.open(browser, portalTasks).AssertProp("list.open", float64(1)).AssertProp("list.ended", float64(0))
		a.open(browser, portalProjects).AssertProp("list.items.0.total", float64(1)).AssertProp("list.items.0.done", float64(0))
		a.assertItems(browser, clientPage(summer), "inside.items", "Carousel")
		a.assertItems(browser, portalTasks+"?search=Hidden", "list.items")
		a.assertItems(browser, portalTasks+"?search=carous", "list.items", "Carousel")
	}
	// Nor does it accept anything.
	for _, record := range internal {
		a.answers(marina, record, "Hello?").AssertNotFound()
		a.script(marina, portalFiles, map[string]any{"key": "tasks", "id": idIn(record), "name": "a.png", "size": 10}).AssertNotFound()
	}
	a.inPortal(marina, http.MethodPost, portalPath+"/messages", map[string]any{"kind": "projects", "id": idIn(summer), "text": "Hello?"}).AssertNotFound()
	if count := countRows(t, a.domain, `SELECT COUNT(*) FROM core.notifications n JOIN core.memberships m ON m.id = n.membership_id JOIN core.portal_accesses a ON a.membership_id = m.id`); count != 0 {
		t.Errorf("a contact has %d notices", count)
	}

	// What becomes internal leaves at once, and with a project everything in it.
	a.turns(a.owner, carousel, false).AssertProp("status", "The task left the portal. The conversation stays here.")
	a.open(marina, clientPage(carousel)).AssertNotFound()
	a.open(marina, portalProjects).AssertProp("list.items.0.total", float64(0))
	a.shows(carousel)
	a.turns(a.owner, summer, false)
	a.open(marina, clientPage(carousel)).AssertNotFound()
	a.assertItems(marina, portalTasks, "list.items")
	a.assertItems(marina, portalProjects, "list.items")
}

// A contact who reached the database would find two tables of the module, and could not write in any.
func TestAContactReachesNoOtherTableOfTheModule(t *testing.T) {
	a := newWorkTeam(t)
	client := a.newClient(a.owner, "Aurora")
	project := a.newProject(a.owner, "Summer", url.Values{"client": {idIn(client)}})
	task := a.newTask(a.owner, "Carousel", url.Values{"relation": {"project:" + idIn(project)}})
	a.newTask(a.owner, "Internal", url.Values{"relation": {"project:" + idIn(project)}})
	a.act(a.owner, task, sdk.PartAdd, url.Values{"titles": {"Subtask"}})
	a.form(a.owner, http.MethodPost, task+"/actions/checklist", url.Values{"change": {`{"op":"list_add","list":"` + sdk.NewID() + `","name":"x"}`}})
	a.shows(project, task)
	a.tells(a.owner, task, "Hello!")

	contact := sdk.TenantContext{
		TenantID: a.tenant(), ActorType: sdk.ActorClientUser, DataScope: sdk.DataScopeOwnOnly, PartyID: idIn(client), UserID: sdk.NewID(), MembershipID: sdk.NewID(),
	}
	count := func(table string) (rows int) {
		if err := rls.WithTenantTx(sdk.WithTenantContext(t.Context(), contact), a.app(), nil, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&rows)
		}); err != nil {
			t.Fatal(table, err)
		}

		return rows
	}
	rows, err := a.admin().QueryContext(t.Context(), `SELECT format('%I.%I', schemaname, tablename) FROM pg_tables WHERE schemaname = 'mod_projects' AND tablename <> 'schema_migrations'`)
	tables, err := sdk.Collect(rows, err, func(row sdk.Scanner, name *string) error { return row.Scan(name) })
	if err != nil || len(tables) < 10 {
		t.Fatal(tables, err)
	}
	for _, table := range append(tables, "core.client_messages", "core.attachments", "core.comments", "core.time_entries", "core.custom_values") {
		want := 0
		if table == "mod_projects.projects" || table == "mod_projects.tasks" {
			want = 1
		}
		if got := count(table); got != want {
			t.Errorf("a contact reads %d rows of %s, want %d", got, table, want)
		}
	}
	for _, change := range []string{
		`UPDATE mod_projects.tasks SET title = 'x'`, `DELETE FROM mod_projects.tasks`, `UPDATE mod_projects.projects SET name = 'x'`, `DELETE FROM mod_projects.projects`,
	} {
		if err := rls.WithTenantTx(sdk.WithTenantContext(t.Context(), contact), a.app(), nil, func(ctx context.Context, tx *sql.Tx) error {
			done, err := tx.ExecContext(ctx, change)
			if err != nil {
				return nil //nolint:nilerr // It is refused, which is as good.
			}
			if changed, _ := done.RowsAffected(); changed != 0 {
				t.Errorf("%s changed %d rows", change, changed)
			}

			return nil
		}); err != nil && !strings.Contains(err.Error(), "aborted") && !strings.Contains(err.Error(), "rollback") {
			t.Fatal(err)
		}
	}
}

func TestShowingToTheClient(t *testing.T) {
	a := newWorkTeam(t)
	ours, theirs := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	project := a.newProject(a.owner, "Summer", url.Values{"client": {idIn(ours)}})
	task := a.newTask(a.owner, "Carousel", url.Values{"relation": {"project:" + idIn(project)}})
	second := a.newTask(a.owner, "Video", url.Values{"relation": {"project:" + idIn(project)}})
	house := a.newProject(a.owner, "House", url.Values{"client": {""}, "reason": {"internal"}})
	marina, _ := a.works(ours, "Marina")

	if desk := a.desk(a.owner, project); desk.Shown || !desk.Reveals || desk.Parts != 2 || len(desk.Readers) != 1 || desk.Readers[0].Name != "Marina" || desk.Files {
		t.Errorf("a new project: %+v", desk)
	}
	// The project is internal, so the task waits for it.
	a.shows(task)
	if desk := a.desk(a.owner, task); desk.Shown || !desk.Marked || desk.Inside == nil || desk.Inside.Title != "Summer" || desk.InsidePath != project {
		t.Errorf("inside an internal project: %+v", desk)
	}
	a.open(a.owner, project+"?tab=tasks").AssertSee(`"portal":"held"`).AssertDontSee(`"portal":"shown"`)
	a.turns(a.owner, project, true).AssertProp("status", "The client sees this project now.").AssertProp("offer.label", "Undo")
	a.open(a.owner, project+"?tab=tasks").AssertSee(`"portal":"shown"`).AssertDontSee(`"portal":"held"`)
	if desk := a.desk(a.owner, project); !desk.Shown || desk.Seen != 1 || !desk.Previews {
		t.Errorf("after showing it: %+v", desk)
	}
	if desk := a.desk(a.owner, task); !desk.Shown || desk.State != sdk.PortalWaiting || portalPath+"/"+desk.Path != clientPage(task) {
		t.Errorf("the task is there too: %+v", desk)
	}
	a.open(marina, clientPage(task)).AssertProp("item.title", "Carousel").AssertProp("item.within.title", "Summer")
	a.turns(a.owner, house, true).AssertProp("errors.portal", "It has no client to show it to.")

	// Many at once, and back.
	assertChanged(t, a.change(a.owner, tasksPath, "portal_show", []string{task, second}, nil), 1, "Already like that: Carousel")
	a.assertItems(marina, clientPage(project), "inside.items", "Carousel", "Video")
	assertChanged(t, a.change(a.owner, tasksPath, "portal_hide", []string{task, second}, nil), 2, "")
	a.assertItems(marina, clientPage(project), "inside.items")

	// Another client never inherits what somebody showed to this one.
	a.shows(task)
	rafael, _ := a.works(theirs, "Rafael")
	a.form(a.owner, http.MethodPut, project, url.Values{"name": {"Summer"}, "client": {idIn(theirs)}, "status": {"active"}, "lead": {a.member("owner")}}).AssertProp("status", "The project was saved.")
	for _, browser := range []*laraveltest.Client{marina, rafael} {
		a.open(browser, clientPage(project)).AssertNotFound()
		a.open(browser, clientPage(task)).AssertNotFound()
	}
	if desk := a.desk(a.owner, project); desk.Marked {
		t.Errorf("with another client: %+v", desk)
	}

	// Only who has the permission shows something.
	a.allowMembers("projects.read", "projects.write")
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/projects", map[string]any{"on": true})
	bia := a.limited("bia", "all")
	a.turns(bia, project, true).AssertNotFound()
	a.bulk(bia, tasksPath, "portal_show", []string{task}, nil, nil).AssertNotFound()
	if desk := a.desk(bia, project); desk.Reveals || desk.Previews {
		t.Errorf("without the permission: %+v", desk)
	}
	a.shows(project, task)
	a.tells(bia, task, "Hello").AssertNotFound()
}

func TestTheConversationWithTheClient(t *testing.T) {
	a := newWorkTeam(t)
	client := a.newClient(a.owner, "Aurora")
	project := a.newProject(a.owner, "Summer", url.Values{"client": {idIn(client)}})
	task := a.newTask(a.owner, "Carousel", url.Values{"relation": {"project:" + idIn(project)}, "people": {a.member("owner")}})
	marina, contact := a.works(client, "Marina")
	a.tells(a.owner, task, "Too soon").AssertProp("errors.message", "This is internal now, so the client would not see it. Open the page again.")
	a.shows(project, task)

	a.tells(a.owner, task, "  ").AssertProp("errors.message", "Write the message before sending it.")
	a.tells(a.owner, task, strings.Repeat("a", 5001)).AssertProp("errors.message", "The message has more than 5000 characters.")
	a.tells(a.owner, task, "Is the <b>red</b> one good?").AssertProp("status", "The message went to the client.")
	a.answers(marina, task, " It is!\nThanks ").AssertPropMissing("errors.message")
	// The agency does not say who works on what, unless it chooses to.
	want := []string{": Is the <b>red</b> one good?", "Marina: It is!\nThanks"}
	if got := a.texts(marina, clientPage(task), "talk"); !slices.Equal(got, want) {
		t.Errorf("the contact reads %q", got)
	}
	team := a.texts(a.owner, task, "portal.talk")
	if len(team) != 2 || strings.HasPrefix(team[0], ":") || team[1] != want[1] {
		t.Errorf("the team reads %q", team)
	}
	a.open(marina, clientPage(task)).AssertDontSee(strings.SplitN(team[0], ":", 2)[0]).AssertDontSee(a.member("owner"))
	rule := func(replies, uploads, names bool) {
		t.Helper()
		a.sendJSON(a.owner, http.MethodPut, portalSettings+"/rules", map[string]any{"replies": replies, "uploads": uploads, "names": names}).AssertProp("status", "The settings of the portal were saved.")
	}
	rule(true, true, true)
	if got := a.texts(marina, clientPage(task), "talk"); got[0] != team[0] {
		t.Errorf("with the names: %q", got)
	}

	// Who does the task hears of it.
	a.relay()
	kinds := []string{}
	for _, one := range a.received(a.owner) {
		kinds = append(kinds, one.Kind)
	}
	if !slices.Contains(kinds, "client_wrote") {
		t.Errorf("the notices are %q", kinds)
	}

	rule(false, true, true)
	a.open(marina, clientPage(task)).AssertProp("talk.writes", false)
	a.answers(marina, task, "Hello?").AssertNotFound()
	rule(true, true, true)

	// Whoever previews reads it and writes nothing.
	viewer := a.previews(a.owner, client, idIn(contact))
	if got := a.texts(viewer, clientPage(task), "talk"); len(got) != 2 {
		t.Errorf("the preview reads %q", got)
	}
	if got := a.answers(viewer, task, "As Marina"); got.Status != http.StatusForbidden {
		t.Errorf("a preview wrote: %d", got.Status)
	}

	// Its author erases a message for everyone, and nobody erases what the client wrote.
	lines := a.desk(a.owner, task).Talk.Messages
	a.remove(a.owner, "/app/messages/"+lines[1].ID).AssertNotFound()
	a.remove(a.owner, "/app/messages/"+lines[0].ID).AssertOK()
	if got := a.texts(marina, clientPage(task), "talk"); !strings.HasSuffix(got[0], ": (gone)") {
		t.Errorf("after it was erased: %q", got)
	}

	// An internal task keeps the conversation for the team only.
	a.turns(a.owner, task, false)
	if desk := a.desk(a.owner, task); desk.Talk == nil || len(desk.Talk.Messages) != 2 || desk.Talk.Writes {
		t.Errorf("the conversation of an internal task: %+v", desk.Talk)
	}
	a.answers(marina, task, "Still there?").AssertNotFound()
}

func TestTheFilesOfAClient(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newWorkTeam(t, disk.Env())
	client := a.newClient(a.owner, "Aurora")
	task := a.newTask(a.owner, "Carousel", url.Values{"relation": {"client:" + idIn(client)}, "people": {a.member("owner")}})
	draft := a.upload(a.owner, taskKey, task, "draft.png", picture(t))
	final := a.upload(a.owner, taskKey, task, "final.png", picture(t))
	a.scan()
	marina, _ := a.works(client, "Marina")
	show := func(file string, shown bool) *webtest.Response {
		return a.sendJSON(a.owner, http.MethodPut, filesPath+"/"+file+"/shown", map[string]any{"shown": shown})
	}
	names := func() (found []string) {
		for _, one := range a.open(marina, clientPage(task)).Prop[[]struct {
			Name string `json:"name"`
		}]("files.files") {
			found = append(found, one.Name)
		}

		return found
	}
	show(final, true).AssertProp("errors.form", "This is internal now, so the client would not see it. Open the page again.")
	a.shows(task)
	if got := names(); len(got) != 0 {
		t.Errorf("the files from before: %q", got)
	}
	show(final, true).AssertProp("status", "The client can download the file now.")
	if got := names(); !slices.Equal(got, []string{"final.png"}) {
		t.Errorf("the client has %q", got)
	}
	opened := a.open(marina, portalFiles+"/"+final+"/open").AssertStatus(http.StatusFound)
	if at := opened.Header.Get("Location"); !strings.Contains(at, "attachment") {
		t.Errorf("a file opens in the page: %s", at)
	}
	a.open(marina, portalFiles+"/"+draft+"/open").AssertNotFound()
	show(final, false)
	a.open(marina, portalFiles+"/"+final+"/open").AssertNotFound()

	// What a client sends waits for the antivirus, and the team hears of it only then.
	body := picture(t)
	start := func(name string, size int) *webtest.Response {
		return a.script(marina, portalFiles, map[string]any{"key": "tasks", "id": idIn(task), "name": name, "size": size})
	}
	start("virus.exe", 10).AssertStatus(http.StatusUnprocessableEntity)
	sending := start("logo.png", len(body)).AssertOK().JSON[struct {
		ID     string `json:"id"`
		Upload struct {
			URL string `json:"url"`
		} `json:"upload"`
	}]()
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, sending.Upload.URL, strings.NewReader(body))
	answer, err := http.DefaultClient.Do(request)
	if err != nil || answer.StatusCode != http.StatusOK {
		t.Fatal(answer, err)
	}
	_ = answer.Body.Close()
	a.script(marina, portalFiles+"/"+sending.ID+"/sent", map[string]any{}).AssertStatus(http.StatusNoContent)
	a.open(marina, portalFiles+"/"+sending.ID+"/open").AssertNotFound()
	a.scan()
	a.open(marina, portalFiles+"/"+sending.ID+"/open").AssertStatus(http.StatusFound)
	for _, one := range a.folder(a.owner, taskKey, task).Files {
		if one.ID == sending.ID && (!one.Client || one.By != "Marina") {
			t.Errorf("the team sees %+v", one)
		}
	}
	if got := a.texts(a.owner, task, "portal.talk"); !slices.Contains(got, "Marina: logo.png") {
		t.Errorf("the conversation is %q", got)
	}
	a.relay()
	if kinds := a.received(a.owner); !slices.ContainsFunc(kinds, func(one notices.Notice) bool { return one.Kind == "client_sent" }) {
		t.Error("nobody heard of the file")
	}
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/rules", map[string]any{"replies": true, "uploads": false, "names": false})
	start("logo.png", len(body)).AssertNotFound()
	a.open(marina, clientPage(task)).AssertProp("files.sends", false)
}

func TestTheCustomFieldsThatAClientSees(t *testing.T) {
	a := newWorkTeam(t)
	client := a.newClient(a.owner, "Aurora")
	shape := a.newField(taskKey, "Shape", custom.Text, nil)
	margin := a.newField(taskKey, "Margin", custom.Text, func(field *custom.Field) { field.Restricted = true })
	task := a.newTask(a.owner, "Carousel", url.Values{"relation": {"client:" + idIn(client)}, "c_" + shape.ID: {"Square"}, "c_" + margin.ID: {"40%"}})
	a.shows(task)
	marina, _ := a.works(client, "Marina")
	turn := func(field string, on bool) *webtest.Response {
		return a.sendJSON(a.owner, http.MethodPut, portalSettings+"/fields/"+field, map[string]any{"on": on})
	}
	a.open(marina, clientPage(task)).AssertPropCount("custom", 0).AssertDontSee("Square")
	turn(shape.ID, true).AssertProp("status", "The settings of the portal were saved.").AssertPropCount("fields", 2)
	a.open(marina, clientPage(task)).AssertProp("custom.0.name", "Shape").AssertSee("Square").AssertDontSee("Margin").AssertDontSee("40%")
	if got := a.desk(a.owner, task).Fields; !slices.Equal(got, []string{"Shape"}) {
		t.Errorf("the team reads %q", got)
	}
	// A restricted field never goes, not even by asking the server.
	turn(margin.ID, true)
	a.open(marina, clientPage(task)).AssertPropCount("custom", 1).AssertDontSee("40%")
	turn(sdk.NewID(), true).AssertNotFound()
	contact := a.newField("core.contact", "Origin", custom.Text, nil) // No area shows the fields of a contact.
	turn(contact.ID, true).AssertNotFound()
	turn(shape.ID, false)
	a.open(marina, clientPage(task)).AssertPropCount("custom", 0)
}

func TestTheAreaOfTheWork(t *testing.T) {
	a := newWorkTeam(t)
	client := a.newClient(a.owner, "Aurora")
	task := a.newTask(a.owner, "Carousel", url.Values{"relation": {"client:" + idIn(client)}})
	a.shows(task)
	outsider, _ := a.contact(client, "Rafael") // Only the brand, whose files are on the page of files.
	a.open(outsider, portalPath).AssertPropCount("portal.works", 1).AssertProp("portal.works.0.path", portalFiles).AssertPropCount("works", 0).AssertDontSee("Carousel")
	for _, address := range []string{portalTasks, portalProjects, clientPage(task)} {
		a.open(outsider, address).AssertNotFound()
	}
	marina, contact := a.works(client, "Marina")
	a.open(marina, portalPath).AssertPropCount("portal.works", 3).AssertSee("Carousel")
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/projects", map[string]any{"on": false})
	a.open(marina, portalTasks).AssertNotFound()
	a.answers(marina, task, "Hello?").AssertNotFound()
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/projects", map[string]any{"on": true})

	// "See as" opens the page of the task.
	request := httptest.NewRequest(http.MethodPost, a.url(client+"/preview"), strings.NewReader(`{"contact":"`+idIn(contact)+`","path":"`+clientPage(task)+`"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Inertia", "true")
	answer := a.owner.From(a.url(task)).Do(request)
	at, _ := url.Parse(answer.Header.Get("X-Inertia-Location"))
	openLink(a.client.NewBrowser(), a.domain, at.Path, at.Fragment).AssertInertia("PortalWork").AssertProp("item.title", "Carousel")

	// With the portal closed, the team has none of it.
	browser := tests.SignIn(t, tests.New(t, portalIn("off")), a.domain, tests.NewPassword(t, a.client, a.domain))
	page := browser.Do(tests.Request(a.domain, task)).AssertInertia("Record").AssertPropMissing("portal")
	for _, one := range page.Prop[[]named]("bulk") {
		if strings.HasPrefix(one.Name, "portal") {
			t.Errorf("the change %s is there", one.Name)
		}
	}
	browser.From(a.url(task)).Post(a.url(task+"/actions/portal_show"), nil).AssertNotFound()
}
