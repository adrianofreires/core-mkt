package feature_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const statusesPath = tasksPath + "/statuses"

// move changes fields of a task from a board. The person saw what seen has, unless it is nil.
func (a *agencyTeam) move(browser *laraveltest.Client, task string, values, seen url.Values) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"values": values}
	if seen != nil {
		body["seen"] = seen
	}

	return a.json(browser, task+"/move", body)
}

// conflict is the text of a refused move.
func conflict(t *testing.T, res *webtest.Response) string {
	t.Helper()
	var answer struct{ Message string }
	if err := json.Unmarshal([]byte(res.AssertStatus(http.StatusPreconditionFailed).Body), &answer); err != nil {
		t.Fatal(err)
	}

	return answer.Message
}

type boardCard struct {
	Title  string `json:"title"`
	Status string `json:"status"`
	Group  string `json:"group"`
	Start  string `json:"start"`
	Due    string `json:"due"`
	Own    bool   `json:"own"`
}

func (a *agencyTeam) assertCards(browser *laraveltest.Client, address string, want ...string) {
	a.t.Helper()
	got := []string{}
	for _, card := range a.open(browser, address).Prop[[]boardCard]("board.cards") {
		got = append(got, strings.TrimSpace(card.Title+" "+card.Status))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		a.t.Errorf("%q has the cards %q, want %q", address, got, want)
	}
}

// saveStatuses sends pairs of value and name. What the agency does not know yet is new.
func (a *agencyTeam) saveStatuses(browser *laraveltest.Client, seen []string, moves map[string]string, statuses ...[3]string) *webtest.Response {
	a.t.Helper()
	list := []map[string]string{}
	for _, status := range statuses {
		list = append(list, map[string]string{"value": status[0], "name": status[1], "kind": status[2]})
	}
	body, err := json.Marshal(map[string]any{"seen": seen, "statuses": list, "moves": moves})
	if err != nil {
		a.t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPut, a.url(statusesPath), bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")

	return browser.From(a.url(statusesPath)).Do(request)
}

type statusRow struct {
	Value string `json:"value"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Used  int    `json:"used"`
}

func (a *agencyTeam) statuses() (rows []statusRow, values []string) {
	a.t.Helper()
	rows = a.open(a.owner, statusesPath).AssertInertia("RecordStatuses").Prop[[]statusRow]("list")
	for _, row := range rows {
		values = append(values, row.Value)
	}

	return rows, values
}

// What this delivery promises: two people move the same card and no change gets lost.
func TestTwoPeopleMoveTheSameCard(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_records")
	task := a.newTask(a.owner, "Banner", url.Values{"people": {a.member("bia")}, "due": {"2026-12-30"}})
	one := func(field, value string) url.Values { return url.Values{field: {value}} }

	// Both saw it in the first column.
	a.move(bia, task, one("status", "doing"), one("status", "todo")).AssertOK()
	name := a.open(a.owner, task).Prop[string]("record.panels.4.entries.0.person")
	if got, want := conflict(t, a.move(a.owner, task, one("status", "review"), one("status", "todo"))), name+" has just changed “Banner” to “In progress”."; got != want {
		t.Errorf("the second person reads %q, want %q", got, want)
	}
	a.open(a.owner, task).AssertProp("record.status", "doing")
	// What the other person did not touch is no conflict, and neither is what both wanted.
	a.move(a.owner, task, one("due", "2027-01-05"), one("due", "2026-12-30")).AssertOK()
	a.move(a.owner, task, one("status", "doing"), one("status", "todo")).AssertOK()
	if got := conflict(t, a.move(bia, task, one("due", "2027-01-09"), one("due", "2026-12-30"))); !strings.Contains(got, "Banner") || !strings.Contains(got, "2027") {
		t.Errorf("the conflict of a date reads %q", got)
	}
	// Who insists knows of it.
	a.move(a.owner, task, one("status", "review"), nil).AssertOK()
	a.open(a.owner, task).AssertProp("record.status", "review").AssertPropCount("record.panels.4.entries", 4) // With who created it.

	// At the same time, only one of them wins, and the others know it.
	columns, results := []string{"todo", "doing", "client", "done"}, make([]int, 4)
	var all sync.WaitGroup
	for at, column := range columns {
		browser := a.client.NewBrowser()
		signIn(browser, a.domain, a.email("bia"), newPassword).AssertInertia("Home")
		all.Go(func() {
			results[at] = a.move(browser, task, one("status", column), one("status", "review")).Status
		})
	}
	all.Wait()
	slices.Sort(results)
	if !slices.Equal(results, []int{200, 412, 412, 412}) {
		t.Errorf("four moves at once answered %v", results)
	}
	a.open(a.owner, task).AssertPropCount("record.panels.4.entries", 5)
}

func TestMovingACardKeepsThePermissions(t *testing.T) {
	a := newProjectTeam(t)
	follower, other := a.limited("caio", "own_only"), a.limited("davi", "assigned_accounts")
	a.allowMembers("projects.read")
	task := a.newTask(a.owner, "Banner", url.Values{"followers": {a.member("caio")}, "start": {"2026-12-01"}, "due": {"2026-12-30"}})
	doing := url.Values{"status": {"doing"}}

	a.move(follower, task, doing, nil).AssertNotFound()
	a.move(other, task, doing, nil).AssertNotFound()
	b := newProjectTeam(t)
	b.move(b.owner, task, doing, nil).AssertNotFound()
	b.assertCards(b.owner, tasksPath+"?tab=all&view=board")
	a.open(follower, tasksPath+"?tab=following&view=board").AssertProp("board.cards.0.title", "Banner").AssertPropMissing("board.cards.0.own").
		AssertPropMissing("statusEditor")
	a.assertCards(other, tasksPath+"?tab=all&view=timeline")

	// The rules of the form are the same.
	a.move(a.owner, task, url.Values{"due": {"2026-11-01"}}, nil).AssertStatus(http.StatusUnprocessableEntity)
	a.move(a.owner, task, url.Values{"status": {"nothing"}}, nil).AssertStatus(http.StatusUnprocessableEntity)
	a.move(a.owner, tasksPath+"/"+sdk.NewID(), doing, nil).AssertNotFound()
	a.move(a.owner, a.newProject(a.owner, "Site", nil), doing, nil).AssertNotFound()
	a.open(a.owner, task).AssertProp("record.status", "todo")
}

func TestTheViewsOfTasks(t *testing.T) {
	a := newProjectTeam(t)
	client := idIn(a.newClient(a.owner, "Padaria"))
	site := a.newProject(a.owner, "Site", url.Values{"client": {client}})
	inSite := "project:" + idIn(site)
	a.newTask(a.owner, "Antiga", url.Values{"start": {daysFromNow(-200)}, "due": {daysFromNow(-150)}})
	a.newTask(a.owner, "Textos", url.Values{"relation": {inSite}, "status": {"doing"}, "start": {daysFromNow(-1)}, "due": {daysFromNow(1)}})
	a.newTask(a.owner, "Mapa", url.Values{"relation": {inSite}, "start": {daysFromNow(2)}})
	a.newTask(a.owner, "Sem data", nil)
	a.newTask(a.owner, "Pronta", url.Values{"status": {"done"}, "due": {daysFromNow(0)}})
	all := tasksPath + "?tab=all&view="

	a.assertCards(a.owner, all+"board", "Antiga todo", "Textos doing", "Mapa todo", "Sem data todo")
	// Each column says how many it has, even the one that the filter hides.
	counts := a.open(a.owner, all+"board").Prop[map[string]int]("board.counts")
	if fmt.Sprint(counts) != "map[doing:1 done:1 todo:3]" {
		t.Errorf("the columns have %v", counts)
	}
	a.assertCards(a.owner, all+"board&status=done", "Pronta done")
	a.assertCards(a.owner, all+"board&search=mapa", "Mapa todo")
	a.assertCards(a.owner, all+"calendar&status=&at="+daysFromNow(0), "Mapa todo", "Pronta done", "Sem data todo", "Textos doing")
	a.open(a.owner, all+"calendar").AssertProp("board.undated", 2).AssertProp("period.by", "month").AssertProp("period.at", daysFromNow(0))
	a.assertCards(a.owner, all+"calendar&by=week&at="+daysFromNow(-150), "Antiga todo", "Mapa todo", "Sem data todo")
	a.open(a.owner, all+"calendar&by=year&at=2026-99-99").AssertProp("period.by", "month").AssertProp("period.at", daysFromNow(0))

	a.open(a.owner, all+"timeline&status=").AssertProp("board.undated", 1).AssertPropCount("board.groups", 2).
		AssertProp("board.groups.0.title", "Site").AssertProp("board.groups.0.for.text", "Padaria").AssertProp("board.groups.1.label", "projects.task.no_project")
	a.assertCards(a.owner, all+"timeline", "Textos doing", "Mapa todo") // The old one is before the start.

	// Inside a project, and never what is no view.
	a.open(a.owner, site+"?tab=tasks&view=board").AssertPropCount("children.board.cards", 2).AssertProp("children.view", "board").
		AssertPropMissing("children.board.cards.0.for").AssertPropMissing("children.board.cards.0.within")
	a.open(a.owner, all+"table").AssertPropMissing("board").AssertPropCount("list.rows", 4)
	a.open(a.owner, projectsPath+"?view=board").AssertPropMissing("board")
}

func TestTheStatusesOfTasks(t *testing.T) {
	a := newProjectTeam(t)
	bia, caio := a.limited("bia", "assigned_records"), a.limited("caio", "own_only")
	a.newTask(a.owner, "Da dona", url.Values{"status": {"review"}})
	hidden := a.newTask(caio, "Do Caio", url.Values{"status": {"review"}, "people": {a.member("caio")}})
	rows, seen := a.statuses()
	if fmt.Sprint(rows) != "[{todo To do todo 0} {doing In progress doing 0} {review In review review 2} {client Waiting for the client client 0} {done Done finished 0}]" {
		t.Errorf("an agency starts with %v", rows)
	}
	first, last := [3]string{"todo", "Fila", ""}, [3]string{"done", "Done", ""}
	doing, client := [3]string{"doing", "In progress", "doing"}, [3]string{"client", "Waiting for the client", "client"}
	refused := func(want string, moves map[string]string, statuses ...[3]string) {
		t.Helper()
		a.saveStatuses(a.owner, seen, moves, statuses...).AssertProp("errors.statuses", want)
	}

	// Only who has the permission, which nobody but owners has at first.
	a.open(bia, statusesPath).AssertNotFound()
	a.saveStatuses(bia, seen, nil, first, last).AssertNotFound()
	a.open(bia, tasksPath).AssertPropMissing("statusEditor")
	a.open(a.owner, projectsPath+"/statuses").AssertNotFound()

	refused("The first and the last status cannot be deleted or change places.", nil, doing, last)
	refused("The first and the last status cannot be deleted or change places.", nil, first, doing)
	refused("Every status needs a name of up to 40 characters.", nil, first, [3]string{"doing", "  ", "doing"}, last)
	refused("Two statuses have the same name.", nil, first, [3]string{"doing", "FILA", "doing"}, last)
	refused("Choose what each status means.", nil, first, [3]string{"doing", "Fazendo", "finished"}, last)
	refused("A status that you deleted has tasks. Choose where they go.", nil, first, doing, client, last)
	refused("A status that you deleted has tasks. Choose where they go.", map[string]string{"review": "review"}, first, doing, client, last)
	many := [][3]string{first}
	for at := range 11 {
		many = append(many, [3]string{fmt.Sprint("new-", at), fmt.Sprint("Novo ", at), "doing"})
	}
	refused("The limit is 12 statuses.", map[string]string{"review": "todo"}, append(many, last)...)

	// The tasks go to the new status, even those that whoever changes it does not see.
	a.saveStatuses(a.owner, seen, map[string]string{"review": "new-1"}, first, [3]string{"new-1", "Aprovação  interna", "review"}, doing, client, last).
		AssertProp("status", "The statuses were saved.")
	rows, now := a.statuses()
	if len(rows) != 5 || rows[0].Name != "Fila" || rows[1].Name != "Aprovação interna" || rows[1].Used != 2 || rows[1].Value == "new-1" || rows[2].Name != "In progress" {
		t.Fatalf("the agency has %v", rows)
	}
	approval := rows[1].Value
	a.assertCards(caio, tasksPath+"?view=board", "Do Caio "+approval)
	a.open(caio, hidden).AssertProp("record.status", approval).
		AssertProp("record.panels.4.entries.0.from.label", "projects.task_status.review").AssertProp("record.panels.4.entries.0.to.text", approval)

	// A person with an old screen changes nothing, and a deleted status takes no more tasks.
	a.saveStatuses(a.owner, seen, nil, first, last).AssertProp("errors.statuses", "Someone changed the statuses meanwhile. Reload the page and try again.")
	a.move(caio, hidden, url.Values{"status": {"review"}}, nil).AssertStatus(http.StatusUnprocessableEntity)
	a.move(caio, hidden, url.Values{"status": {"done"}}, url.Values{"status": {approval}}).AssertOK()
	a.saveStatuses(a.owner, now, map[string]string{approval: "done"}, first, last).AssertProp("status", "The statuses were saved.")
	a.assertCards(a.owner, tasksPath+"?tab=all&view=board&status=done", "Da dona done")
	a.open(caio, hidden).AssertProp("record.panels.4.entries.0.from.text", "Aprovação interna") // It still has its name there.

	// Another agency keeps its own.
	b := newProjectTeam(t)
	if rows, _ := b.statuses(); len(rows) != 5 || rows[0].Name != "To do" {
		t.Errorf("another agency has %v", rows)
	}
}

// The page of a task changes one field at a time, and says what the person saw in it.
func TestThePageOfATaskKeepsTheChangesOfOthers(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_records")
	a.join("caio", "Team member")
	a.join("davi", "Team member")
	first, caio, davi := a.member("bia"), a.member("caio"), a.member("davi")
	client := idIn(a.newClient(a.owner, "Padaria"))
	task := a.newTask(a.owner, "Banner", url.Values{"people": {first}, "description": {"<p>Um</p>"}, "tags": {"Web"}})
	name := a.open(a.owner, task).Prop[string]("record.panels.4.entries.0.person")
	patch := func(browser *laraveltest.Client, field string, value, seen []string) *webtest.Response {
		t.Helper()
		body, err := json.Marshal(map[string]any{"values": map[string]any{field: value}, "seen": map[string]any{field: seen}})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPatch, a.url(task), bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")

		return browser.From(a.url(task)).Do(request)
	}

	for _, one := range []struct {
		field, before, first, second, says string
	}{
		{"title", "Banner", "Faixa", "Cartaz", name + " has just renamed this task to “Faixa”."},
		{"description", "<p>Um</p>", "<p>Dois</p>", "<p>Três</p>", name + " has just changed “Description” in “Faixa”."},
		{"priority", "normal", "high", "low", name + " has just changed “Priority” in “Faixa”."},
		{"hours", "", "2.5", "4", name + " has just changed “Estimated hours” in “Faixa”."},
		{"everyone", "", "1", "", ""}, // What the person wants is what they saw, so nothing changes.
	} {
		list := func(value string) []string {
			if value == "" {
				return []string{}
			}

			return []string{value}
		}
		patch(a.owner, one.field, list(one.first), list(one.before)).AssertPropMissing("errors.conflict")
		if one.says == "" {
			continue
		}
		patch(bia, one.field, list(one.second), list(one.before)).AssertProp("errors.conflict", one.says)
		patch(bia, one.field, list(one.first), list(one.before)).AssertPropMissing("errors.conflict")
	}
	a.open(a.owner, task).AssertProp("record.title", "Faixa")
	patch(a.owner, "relation", []string{"client:" + client}, []string{""}).AssertPropMissing("errors.conflict")

	// Two people who add someone, or a tag, both succeed.
	patch(a.owner, "people", []string{first, caio}, []string{first}).AssertPropMissing("errors.conflict")
	patch(bia, "people", []string{first, davi}, []string{first}).AssertPropMissing("errors.conflict")
	patch(a.owner, "tags", []string{"Web", "SEO"}, []string{"Web"}).AssertPropMissing("errors.conflict")
	patch(bia, "tags", []string{"Mensal"}, []string{"web"}).AssertPropMissing("errors.conflict")
	got := map[string][]string{}
	for _, field := range a.open(a.owner, task).Prop[[]named]("fields") {
		got[field.Name] = field.Value
	}
	slices.Sort(got["tags"])
	if fmt.Sprint(got["people"], got["tags"]) != fmt.Sprint([]string{first, caio, davi}, []string{"Mensal", "SEO"}) {
		t.Errorf("the task has %v and %v", got["people"], got["tags"])
	}

	// The status of a task and of a project, from their pages and lists.
	site := a.newProject(a.owner, "Site", nil)
	for _, one := range []struct{ page, before, first, second, says string }{
		{task, "todo", "doing", "review", name + " has just changed “Faixa” to “In progress”."},
		{site, "active", "paused", "done", name + " has just changed “Site” to “Paused”."},
	} {
		status := func(value, seen string) *webtest.Response {
			return a.owner.From(a.url(one.page)).Put(a.url(one.page+"/status"), url.Values{"status": {value}, "seen": {seen}})
		}
		status(one.first, one.before).AssertPropMissing("errors.conflict")
		status(one.second, one.before).AssertProp("errors.conflict", one.says)
		a.open(a.owner, one.page).AssertProp("record.status", one.first)
		status(one.second, "").AssertPropMissing("errors.conflict")
		a.open(a.owner, one.page).AssertProp("record.status", one.second)
	}
}
