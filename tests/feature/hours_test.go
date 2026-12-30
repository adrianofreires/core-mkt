package feature_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	hoursPath   = "/app/hours"
	timerPath   = hoursPath + "/timer"
	entriesPath = hoursPath + "/entries"
	taskKey     = "projects.task"
)

// send makes a request with JSON, as the dialogs of the hours do, from the page where the person is.
func (a *agencyTeam) send(browser *laraveltest.Client, method, from, path string, body map[string]any) *webtest.Response {
	a.t.Helper()
	sent, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	request := httptest.NewRequest(method, a.url(path), strings.NewReader(string(sent)))
	request.Header.Set("Content-Type", "application/json")

	return browser.From(a.url(from)).Do(request)
}

// draft is time on a task, today and billable unless more says otherwise.
func draft(task string, minutes int, more map[string]any) map[string]any {
	body := map[string]any{"key": taskKey, "id": idIn(task), "person": "", "day": daysFromNow(0), "minutes": minutes, "note": "", "billable": true}
	for name, value := range more {
		body[name] = value
	}

	return body
}

func (a *agencyTeam) spend(browser *laraveltest.Client, task string, minutes int, more map[string]any) *webtest.Response {
	a.t.Helper()

	return a.send(browser, http.MethodPost, task, entriesPath, draft(task, minutes, more))
}

func (a *agencyTeam) start(browser *laraveltest.Client, task string, more map[string]any) *webtest.Response {
	a.t.Helper()

	return a.send(browser, http.MethodPost, tasksPath, timerPath, draft(task, 0, map[string]any{"minutes": more["minutes"]}))
}

func (a *agencyTeam) stop(browser *laraveltest.Client, body map[string]any) *webtest.Response {
	a.t.Helper()

	return a.send(browser, http.MethodPost, tasksPath, timerPath+"/stop", body)
}

func dollars(amount int64) sdk.Money { return sdk.Money{AmountMinor: amount, Currency: "USD"} }

func (a *agencyTeam) value(browser *laraveltest.Client, page, key string, rate int64, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"key": key, "id": idIn(page), "billable": true, "rate": dollars(rate), "past": false}
	for name, value := range more {
		body[name] = value
	}

	return a.send(browser, http.MethodPut, page, hoursPath+"/values", body)
}

func (a *agencyTeam) profile(browser *laraveltest.Client, member string, week int, rate int64, past bool) *webtest.Response {
	a.t.Helper()

	return a.send(browser, http.MethodPut, teamPath+"/"+member, teamPath+"/"+member+"/profile", map[string]any{"week": week, "rate": dollars(rate), "past": past})
}

// card is what the page of a task shows of its hours.
func (a *agencyTeam) card(browser *laraveltest.Client, task string) hours.Card {
	a.t.Helper()

	return a.open(browser, task).AssertInertia("Record").Prop[hours.Card]("hours")
}

// ago moves the start of the timer of the person to the past.
func (a *agencyTeam) ago(member string, passed time.Duration) {
	a.t.Helper()
	asSystem(a.t, a.domain, `UPDATE core.timers SET started_at = NOW() - $1 * INTERVAL '1 second' WHERE membership_id = $2`, passed.Seconds(), member)
}

// forClient is a project whose hours somebody pays.
func (a *agencyTeam) forClient(more url.Values) string {
	a.t.Helper()
	fields := url.Values{"client": {idIn(a.newClient(a.owner, "Padaria"))}}
	for name, values := range more {
		fields[name] = values
	}

	return a.newProject(a.owner, "Site", fields)
}

func TestLoggingHours(t *testing.T) {
	a := newProjectTeam(t)
	project := a.forClient(nil)
	task := a.newTask(a.owner, "Escrever", url.Values{"relation": {"project:" + idIn(project)}, "hours": {"1"}})
	yesterday := daysFromNow(-1)

	a.spend(a.owner, task, 75, map[string]any{"note": "  Primeira \n versão ", "day": yesterday}).
		AssertInertia("Record").AssertProp("clocked.text", "1h15 logged on “Escrever”.").
		AssertProp("hours.spent", 75).AssertProp("hours.planned", 60).AssertProp("hours.hidden", false).
		AssertProp("hours.entries.0.note", "Primeira versão").AssertProp("hours.entries.0.day", yesterday).AssertProp("hours.entries.0.billable", true)
	entry := entriesPath + "/" + a.card(a.owner, task).Entries[0].ID

	for name, c := range map[string]struct {
		more         map[string]any
		minutes      int
		field, wrong string
	}{
		"without time":      {nil, 0, "minutes", "Write the time, such as 1h30 or 90 min."},
		"longer than a day": {nil, 1441, "minutes", ""},
		"tomorrow":          {map[string]any{"day": daysFromNow(2)}, 10, "day", ""},
		"without a day":     {map[string]any{"day": nil}, 10, "day", ""},
		"with a wrong day":  {map[string]any{"day": "2026-02-30"}, 10, "day", ""},
		"a long note":       {map[string]any{"note": strings.Repeat("á", 201)}, 10, "note", ""},
		"no record":         {map[string]any{"id": ""}, 10, "record", ""},
		"an unknown record": {map[string]any{"id": "0198c2a5-0000-7000-8000-000000000000"}, 10, "record", ""},
		"an unknown kind":   {map[string]any{"key": "projects.project"}, 10, "record", ""},
		"a full day":        {map[string]any{"day": yesterday}, 1370, "minutes", ""},
	} {
		res := a.spend(a.owner, task, c.minutes, c.more).AssertPropMissing("clocked.text")
		if got := res.Prop[string]("errors." + c.field); got == "" || c.wrong != "" && got != c.wrong {
			t.Errorf("%s: got the error %q", name, got)
		}
	}
	a.spend(a.owner, task, 10, map[string]any{"person": "0198c2a5-0000-7000-8000-000000000000"}).AssertNotFound()

	a.send(a.owner, http.MethodPut, task, entry, draft(task, 30, map[string]any{"billable": false})).
		AssertProp("clocked.text", "The time was saved.").AssertProp("hours.spent", 30).AssertProp("hours.entries.0.billable", false).AssertProp("hours.entries.0.note", "")

	// A deleted entry comes back.
	undo := a.send(a.owner, http.MethodDelete, task, entry, nil).AssertProp("hours.spent", 0).Prop[string]("clocked.undo")
	a.send(a.owner, http.MethodDelete, task, entry, nil).AssertNotFound()
	a.send(a.owner, http.MethodPost, task, undo, nil).AssertProp("hours.spent", 30)
	a.send(a.owner, http.MethodPost, task, undo, nil).AssertNotFound()
	a.send(a.owner, http.MethodPut, task, entriesPath+"/wrong", draft(task, 30, nil)).AssertNotFound()

	// The list and the project show it, and the filter finds what took too long.
	a.open(a.owner, tasksPath+"?tab=all").AssertProp("list.rows.0.time.spent", 30).AssertProp("list.rows.0.time.planned", 60)
	a.assertTasks(a.owner, "?tab=all&hours=over")
	a.spend(a.owner, task, 31, nil)
	a.newTask(a.owner, "Revisar", nil)
	a.assertTasks(a.owner, "?tab=all&hours=over", "Escrever")
	a.assertTasks(a.owner, "?tab=all&hours=none", "Revisar")
	a.open(a.owner, project+"?tab=hours").AssertProp("groupHours.spent", 61).AssertPropCount("groupHours.over", 1).
		AssertProp("groupHours.people.0.minutes", 61).AssertProp("groupHours.records.0.name", "Escrever")

	// The hours of a task leave with it.
	a.form(a.owner, http.MethodDelete, task, nil)
	if got := countRows(t, a.domain, `SELECT COUNT(*) FROM core.time_entries WHERE deleted_at IS NULL`); got != 0 {
		t.Errorf("%d entries of a deleted task stayed", got)
	}
}

func TestTheTimer(t *testing.T) {
	a := newProjectTeam(t)
	ana := a.member("owner")
	write, review := a.newTask(a.owner, "Escrever", nil), a.newTask(a.owner, "Revisar", nil)
	a.open(a.owner, tasksPath).AssertProp("timer", nil)

	a.start(a.owner, write, nil).AssertProp("timer.title", "Escrever").AssertProp("timer.path", write)
	a.stop(a.owner, nil).AssertProp("timer", nil).AssertProp("clocked.text", "Less than a minute. Nothing was saved.")
	a.stop(a.owner, nil).AssertPropMissing("clocked.text") // None was running.

	// Another one saves the time of the first.
	a.start(a.owner, write, nil)
	a.ago(ana, 25*time.Minute+50*time.Second)
	if got := a.open(a.owner, tasksPath).Prop[int]("timer.for"); got < 1550 || got > 1700 {
		t.Errorf("the timer runs for %d seconds", got)
	}
	a.start(a.owner, write, nil).AssertPropMissing("clocked.text") // The same one goes on.
	a.start(a.owner, review, nil).AssertProp("timer.title", "Revisar")
	if got := a.card(a.owner, write); got.Spent != 25 || got.Entries[0].Billable {
		t.Errorf("got %+v, want 25 minutes that nobody pays, because the task has no client", got)
	}

	// What it leaves comes back, for the note.
	a.ago(ana, 10*time.Minute)
	a.stop(a.owner, nil).AssertProp("clocked.entry.minutes", 10).AssertProp("clocked.entry.title", "Revisar")

	// A long one is a question.
	a.start(a.owner, write, nil)
	a.ago(ana, 9*time.Hour)
	a.stop(a.owner, nil).AssertProp("timer.title", "Escrever").AssertPropMissing("clocked.text")
	a.start(a.owner, review, nil).AssertProp("timer.title", "Escrever")
	a.stop(a.owner, map[string]any{"minutes": 60 * 24}).AssertProp("clocked.entry.minutes", 540) // Never more than passed.
	a.start(a.owner, write, nil)
	a.ago(ana, 9*time.Hour)
	a.start(a.owner, review, map[string]any{"minutes": 0}).AssertProp("timer.title", "Revisar")
	if got := a.card(a.owner, write).Spent; got != 565 {
		t.Errorf("got %d minutes, want those of the timer that was thrown away to stay out", got)
	}

	// Who finishes the task stops working on it.
	a.ago(ana, 5*time.Minute)
	a.setStatus(a.owner, review, "done")
	a.open(a.owner, tasksPath).AssertProp("timer", nil)
	if got := a.card(a.owner, review).Spent; got != 15 {
		t.Errorf("got %d minutes, want 15", got)
	}

	// Deleting the task drops its timer.
	a.start(a.owner, write, nil)
	a.form(a.owner, http.MethodDelete, write, nil)
	a.open(a.owner, tasksPath).AssertProp("timer", nil)
	a.start(a.owner, write, nil).AssertNotFound()
}

// The timer of the top bar starts before the person says what it is about.
func TestATimerWithoutARecord(t *testing.T) {
	a := newProjectTeam(t)
	ana := a.member("owner")
	write, review := a.newTask(a.owner, "Escrever", nil), a.newTask(a.owner, "Revisar", nil)
	post := func(path string, body map[string]any) *webtest.Response {
		return a.send(a.owner, http.MethodPost, tasksPath, timerPath+path, body)
	}
	place := func(task, note string) map[string]any {
		return map[string]any{"key": taskKey, "id": idIn(task), "note": note}
	}
	began := func(ago time.Duration) {
		t.Helper()
		post("/begin", nil).AssertProp("timer.key", "").AssertProp("timer.title", "")
		a.ago(ana, ago)
	}

	// By mistake: nobody has to say anything.
	began(20 * time.Second)
	post("/stop", nil).AssertProp("timer", nil).AssertProp("clocked.text", "Less than a minute. Nothing was saved.")

	// Stopping asks where the time goes, and it goes on until the person says it.
	began(25 * time.Minute)
	post("/begin", nil)
	if got := a.open(a.owner, tasksPath).Prop[int]("timer.for"); got < 1500 {
		t.Errorf("a second click started it again: %d seconds", got)
	}
	post("/stop", nil).AssertProp("errors.record", "Choose the task.").AssertProp("timer.key", "")
	post("/stop", map[string]any{"minutes": 20, "place": place(write, strings.Repeat("x", 201))}).AssertProp("timer.key", "").AssertPropMissing("clocked.text")
	post("/stop", map[string]any{"minutes": 600, "place": place(write, "  Primeira \n versão ")}).AssertProp("timer", nil).
		AssertProp("clocked.entry.minutes", 25).AssertProp("clocked.entry.note", "Primeira versão").AssertProp("clocked.entry.title", "Escrever")

	// Saying it while it runs keeps the time.
	began(10 * time.Minute)
	post("/record", map[string]any{"key": taskKey, "id": ""}).AssertProp("errors.record", "Choose the task.")
	post("/record", place(review, "")).AssertProp("timer.title", "Revisar").AssertProp("clocked.text", "The timer counts on “Revisar”.")
	post("/record", place(write, "")).AssertProp("timer.title", "Revisar") // Only once.
	post("/stop", nil).AssertProp("clocked.entry.minutes", 10)

	// Another task asks first where the time goes, or throws it away.
	began(5 * time.Minute)
	a.start(a.owner, review, nil).AssertProp("timer.key", "")
	with := draft(review, 0, map[string]any{"place": place(write, "")})
	delete(with, "minutes")
	post("", with).AssertProp("timer.title", "Revisar").AssertProp("clocked.text", "The timer went to “Revisar”. 0h05 saved on “Escrever”.")
	post("/stop", nil)
	began(5 * time.Minute)
	a.start(a.owner, review, map[string]any{"minutes": 0}).AssertProp("timer.title", "Revisar").
		AssertProp("clocked.text", "The timer went to “Revisar”. The time before was discarded.")
	post("/stop", nil)

	// What somebody throws away comes back, unless another one runs.
	began(30 * time.Minute)
	undo := post("/stop", map[string]any{"minutes": 0}).AssertProp("timer", nil).Prop[string]("clocked.undo")
	if got := a.send(a.owner, http.MethodPost, tasksPath, undo, nil).AssertProp("timer.key", "").Prop[int]("timer.for"); got < 1800 {
		t.Errorf("it came back with %d seconds", got)
	}
	for _, wrong := range []string{"x", "99999999999", "1000"} {
		post("/resume/"+wrong, nil).AssertNotFound()
	}

	// After too many hours the time has to be written, and the notice comes once.
	a.ago(ana, 9*time.Hour)
	a.agenda(time.Now())
	a.agenda(time.Now())
	a.assertNotices(a.owner, "timer")
	post("/stop", map[string]any{"place": place(write, "")}).AssertProp("timer.key", "")
	post("/stop", map[string]any{"minutes": 60, "place": place(write, "")}).AssertProp("clocked.entry.minutes", 60)
	if got := a.card(a.owner, write).Spent; got != 90 {
		t.Errorf("got %d minutes, want 90", got)
	}

	// Nobody logs time where they could not by hand.
	bia := a.limited("bia", "assigned_accounts")
	a.send(bia, http.MethodPost, tasksPath, timerPath+"/begin", nil).AssertProp("timer.key", "")
	a.send(bia, http.MethodPost, tasksPath, timerPath+"/record", place(write, "")).AssertProp("errors.record", "Choose the task.").AssertDontSee("Escrever")
	a.ago(a.member("bia"), 5*time.Minute)
	a.send(bia, http.MethodPost, tasksPath, timerPath+"/stop", map[string]any{"place": place(write, "")}).AssertProp("errors.record", "Choose the task.")
}

// The button that creates offers only what the person may create.
func TestWhatEachPersonMayCreate(t *testing.T) {
	a := newProjectTeam(t)
	labels := func(browser *laraveltest.Client) string {
		all := []string{}
		for _, one := range a.open(browser, "/app").Prop[[]records.Make]("makes") {
			all = append(all, one.Label)
		}

		return strings.Join(all, " ")
	}
	if got := labels(a.owner); got != "contracts.contract.one projects.task.one projects.project.one" {
		t.Errorf("the owner creates %q", got)
	}
	a.open(a.owner, "/app").AssertProp("user.editsClients", true).AssertProp("user.announces", true)
	reads := a.limited("caio", "all_accounts")
	asSystem(t, a.domain, `DELETE FROM core.role_permissions WHERE role_id = $1 AND permission_key IN ('projects.write', 'core.parties.write')`, a.role("Team member"))
	if got := labels(reads); got != "" {
		t.Errorf("who only reads creates %q", got)
	}
	a.open(reads, "/app").AssertProp("user.editsClients", false).AssertProp("user.announces", false)
}

func TestAForgottenTimerTellsItsPersonOnce(t *testing.T) {
	a := newProjectTeam(t)
	a.start(a.owner, a.newTask(a.owner, "Escrever", nil), nil)
	a.agenda(time.Now())
	a.assertNotices(a.owner)
	a.ago(a.member("owner"), 8*time.Hour+time.Minute)
	a.agenda(time.Now())
	a.agenda(time.Now())
	a.assertNotices(a.owner, "timer Escrever")
}

func TestWhoSeesTheHours(t *testing.T) {
	a := newProjectTeam(t)
	bia, caio := a.limited("bia", "assigned_accounts"), a.limited("caio", "assigned_accounts")
	project := a.forClient(url.Values{"team": {a.member("bia"), a.member("caio")}})
	task := a.newTask(a.owner, "Escrever", url.Values{"relation": {"project:" + idIn(project)}})
	hidden := a.newTask(a.owner, "Segredo", nil)
	a.profile(a.owner, a.member("bia"), 1800, 10000, false).AssertProp("profile.rate.amount", 10000).AssertProp("profile.week", 1800)

	a.spend(bia, task, 30, nil)
	a.spend(caio, task, 60, nil)

	// The team member sees the total and their own, and no money.
	got := a.card(bia, task)
	if got.Spent != 90 || len(got.Entries) != 1 || !got.Hidden || got.Money != nil {
		t.Errorf("got %+v, want only the total and what is theirs", got)
	}
	mine := a.card(caio, task).Entries[0].ID
	a.send(bia, http.MethodPut, task, entriesPath+"/"+mine, draft(task, 1, nil)).AssertNotFound()
	a.send(bia, http.MethodDelete, task, entriesPath+"/"+mine, nil).AssertNotFound()
	a.spend(bia, task, 10, map[string]any{"person": a.member("caio")}).AssertNotFound()
	a.value(bia, task, taskKey, 100, nil).AssertNotFound()
	a.open(bia, hoursPath+"/team").AssertNotFound()
	a.open(bia, hoursPath+"/mine").AssertInertia("RecordList").AssertPropCount("list.rows", 1).AssertPropCount("list.columns", 1)
	a.open(bia, project+"?tab=hours").AssertProp("groupHours.spent", 90).AssertPropMissing("groupHours.people").AssertPropMissing("groupHours.money")
	a.open(bia, hoursPath).AssertProp("load.team", false).AssertPropCount("load.rows", 1).AssertProp("load.rows.0.week", 1800)
	if body := a.open(bia, hoursPath+"/offer?key="+taskKey+"&id="+idIn(task)).AssertOK().Body; strings.Contains(body, "rate") || strings.Contains(body, "caio") {
		t.Errorf("the offer tells too much: %s", body)
	}

	// What they do not see does not exist.
	a.spend(bia, hidden, 10, nil).AssertPropMissing("clocked.text")
	a.start(bia, hidden, nil).AssertNotFound()
	a.open(bia, hoursPath+"/offer?key="+taskKey+"&id="+idIn(hidden)).AssertNotFound()
	if body := a.open(bia, hoursPath+"/records?search=segredo").AssertOK().Body; strings.Contains(body, "Segredo") {
		t.Errorf("the search tells of a hidden task: %s", body)
	}

	// Their own hours stay theirs when the task goes out of reach, without its name.
	a.form(a.owner, http.MethodPut, project, url.Values{"name": {"Site"}, "status": {"active"}, "lead": {a.member("owner")}})
	a.open(bia, task).AssertNotFound()
	a.open(bia, hoursPath+"/mine").AssertPropCount("list.rows", 1).AssertPropMissing("list.rows.0.href").
		AssertProp("list.rows.0.title", "Work that you do not see")

	// The owner logs for others, and the history of the task says so.
	a.spend(a.owner, hidden, 10, map[string]any{"person": a.member("caio")}).AssertPropMissing("clocked.text") // Caio does not see it.
	open := a.newTask(a.owner, "Revisar", url.Values{"people": {a.member("caio")}})
	a.spend(a.owner, open, 45, map[string]any{"person": a.member("caio")}).AssertProp("clocked.text", "0h45 of caio logged on “Revisar”.")
	a.open(caio, hoursPath+"/mine").AssertPropCount("list.rows", 2)
	assertAudited(t, a.domain, "core.hours.added")
	a.open(a.owner, hoursPath+"/team").AssertProp("summary.minutes", 135).AssertPropCount("summary.people", 2)
}

func TestWhatAnHourIsWorth(t *testing.T) {
	a := newProjectTeam(t)
	ana := a.member("owner")
	project := a.forClient(nil)
	task := a.newTask(a.owner, "Escrever", url.Values{"relation": {"project:" + idIn(project)}})
	a.act(a.owner, task, "part_add", url.Values{"titles": {"Título"}})
	part := a.part(a.owner, task, "Título")
	worth := func(want int64) hours.Card {
		t.Helper()
		got := a.card(a.owner, task)
		if got.Money == nil || sdk.In(got.Money.Worth, "USD") != want {
			t.Errorf("the hours are worth %+v, want %d", got.Money, want)
		}

		return got
	}

	// Time can come before the value.
	a.spend(a.owner, task, 60, nil)
	if got := worth(0); got.Money.Blank != 60 {
		t.Errorf("got %d minutes without a value, want 60", got.Money.Blank)
	}
	a.open(a.owner, teamPath+"/"+ana).AssertInertia("Member").AssertProp("profile.logged", 60).AssertProp("profile.blank", 60)
	a.profile(a.owner, ana, 2400, 10000, true)
	worth(10000)
	// A new value of the person changes only what comes next.
	a.profile(a.owner, ana, 2400, 20000, false)
	worth(10000)
	a.spend(a.owner, part, 30, nil)
	worth(20000)

	// The project has another one, and the task one of its own, which its subtasks follow.
	a.value(a.owner, project+"?tab=hours", "projects.project", 30000, nil).AssertNotFound() // The ID is not of a project.
	a.value(a.owner, project, "projects.project", 30000, nil).AssertProp("clocked.text", "The value was saved. The time that was there keeps its own.")
	worth(20000)
	a.value(a.owner, project, "projects.project", 30000, map[string]any{"past": true})
	worth(45000)
	a.value(a.owner, task, taskKey, 40000, map[string]any{"past": true})
	if got := worth(60000); got.From != "record" || got.Money.Above != dollars(30000) {
		t.Errorf("got the value of %q, want that of the task", got.From)
	}
	a.value(a.owner, project, "projects.project", 1000, map[string]any{"past": true}) // Not of a task with its own.
	worth(60000)
	a.value(a.owner, task, taskKey, 0, map[string]any{"billable": false, "past": true})
	if got := worth(0); got.Billable {
		t.Error("the task is still billable")
	}
	a.spend(a.owner, part, 30, nil) // As its whole, whatever the request says.
	worth(0)

	a.value(a.owner, task, taskKey, -1, nil).AssertPropMissing("clocked.text")
	a.profile(a.owner, ana, 4801, 1, false).AssertProp("status", nil).AssertProp("errors.week", "Write from 0 to 80.")
	a.profile(a.owner, "0198c2a5-0000-7000-8000-000000000000", 2400, 1, false).AssertNotFound()
	assertAudited(t, a.domain, "core.hours.terms_changed")
}

// Time keeps the currency in which somebody logged it, whatever the agency does later (EM-107).
func TestHoursInManyCurrencies(t *testing.T) {
	a := newProjectTeam(t)
	ana := a.member("owner")
	reais := func(amount int64) sdk.Money { return sdk.Money{AmountMinor: amount, Currency: "BRL"} }
	charge := func(page, key string, rate sdk.Money, more map[string]any) *webtest.Response {
		body := map[string]any{"rate": rate}
		for name, value := range more {
			body[name] = value
		}

		return a.value(a.owner, page, key, 0, body)
	}
	project := a.forClient(nil)
	relation := url.Values{"relation": {"project:" + idIn(project)}}
	task, other := a.newTask(a.owner, "Escrever", relation), a.newTask(a.owner, "Revisar", relation)
	worth := func(page string, want ...sdk.Money) hours.Card {
		t.Helper()
		got := a.card(a.owner, page)
		if got.Money == nil || !slices.Equal(got.Money.Worth, want) {
			t.Errorf("the hours of %s are worth %+v, want %+v", page, got.Money, want)
		}

		return got
	}

	// A currency that the agency does not have is refused.
	charge(other, taskKey, reais(30000), nil).AssertProp("errors.rate", "Choose one of the options.")
	a.charges("USD", "BRL")
	a.profile(a.owner, ana, 2400, 10000, false)
	charge(other, taskKey, reais(30000), nil)
	a.spend(a.owner, task, 60, nil)
	a.spend(a.owner, other, 60, nil)
	entry := worth(task, dollars(10000)).Entries[0].ID
	worth(other, reais(30000))

	// Each currency has its own total, and nothing adds up the two.
	list := hoursPath + "/team"
	a.open(a.owner, list).AssertPropCount("summary.worth", 2).AssertProp("summary.worth.0.amount", 10000).AssertProp("summary.worth.0.currency", "USD").
		AssertProp("summary.worth.1.amount", 30000).AssertProp("summary.worth.1.currency", "BRL")
	file := a.owner.Post(a.url(list+"/bulk-export"), url.Values{"ids": {strings.Join(a.ids(a.owner, list+"/ids"), ",")}, "format": {"csv"}}).AssertOK().Body
	if !strings.Contains(file, "100.00") || !strings.Contains(file, "300.00") || !strings.Contains(file, "BRL") || !strings.Contains(file, "USD") {
		t.Errorf("the file has %q", file)
	}

	// Another main currency, without the first one: what exists stays as it is, and so does whatever is saved again.
	a.charges("EUR")
	worth(task, dollars(10000))
	a.send(a.owner, http.MethodPut, task, entriesPath+"/"+entry, draft(task, 120, map[string]any{"note": "Rascunho"}))
	worth(task, dollars(20000))
	a.profile(a.owner, ana, 1800, 10000, false).AssertProp("profile.week", 1800).AssertProp("profile.rate.currency", "USD")
	charge(other, taskKey, reais(40000), map[string]any{"past": true})
	worth(other, reais(40000))
	charge(task, taskKey, reais(1), nil).AssertProp("errors.rate", "Choose one of the options.")
	charge(task, taskKey, sdk.Money{AmountMinor: 9000, Currency: "EUR"}, map[string]any{"past": true})
	worth(task, sdk.Money{AmountMinor: 18000, Currency: "EUR"})
}

func TestTheLoadOfTheTeam(t *testing.T) {
	a := newProjectTeam(t)
	a.limited("bia", "all")
	bia := a.member("bia")
	due := daysFromNow(-3) // Late, so that all of it falls on the first day.
	late := a.newTask(a.owner, "Atrasada", url.Values{"people": {bia}, "hours": {"3"}, "due": {due}})
	a.newTask(a.owner, "De ninguém", url.Values{"hours": {"1"}, "due": {due}})
	a.newTask(a.owner, "Sem horas", url.Values{"people": {bia}, "due": {due}})
	a.spend(a.owner, late, 60, nil)

	total := func(name string) (minutes int64) {
		t.Helper()
		// A day of this week may already be over, so weeks are what never changes with the calendar.
		load := a.open(a.owner, hoursPath+"?by=week").AssertInertia("Hours").Prop[hours.Load]("load")
		for _, row := range load.Rows {
			if row.Name == name {
				for _, cell := range row.Cells {
					minutes += cell.Minutes
				}
			}
		}
		if len(load.Out) != 1 || load.Out[0].Title != "Sem horas" || load.Out[0].Why != "hours" {
			t.Errorf("got %+v left out", load.Out)
		}

		return minutes
	}
	if got := total("bia"); got != 120 {
		t.Errorf("bia has %d minutes, want 120", got)
	}
	if got := total(""); got != 60 {
		t.Errorf("nobody has %d minutes, want 60", got)
	}
	// The work of whoever is away waits for somebody else.
	a.owner.From(a.url(teamPath+"/"+bia)).Post(a.url(teamPath+"/"+bia+"/suspension"), nil)
	if got := total(""); got != 180 {
		t.Errorf("nobody has %d minutes, want 180", got)
	}
	a.open(a.owner, hoursPath+"?at=wrong").AssertOK()
}

func TestTheReportOfHours(t *testing.T) {
	a := newProjectTeam(t)
	project := a.forClient(nil)
	paid := a.newTask(a.owner, "Reunião de pauta", url.Values{"relation": {"project:" + idIn(project)}})
	inside := a.newTask(a.owner, "Limpeza", nil)
	a.profile(a.owner, a.member("owner"), 2400, 12000, false)
	a.spend(a.owner, paid, 90, map[string]any{"note": "=1+1"})
	a.spend(a.owner, inside, 30, nil)
	list := hoursPath + "/team"

	a.open(a.owner, list).AssertPropCount("list.rows", 2).AssertProp("summary.minutes", 120).AssertProp("summary.billable", 90).AssertProp("summary.worth.0.amount", 18000)
	a.open(a.owner, list+"?search=REUNIAO").AssertPropCount("list.rows", 1)
	a.open(a.owner, list+"?client=none").AssertPropCount("list.rows", 1).AssertProp("list.rows.0.title", "Limpeza")
	a.open(a.owner, list+"?project="+idIn(project)).AssertPropCount("list.rows", 1)
	a.open(a.owner, hoursPath+"/mine").AssertPropCount("list.rows", 2).AssertProp("summary.week.goal", 2400)
	a.open(a.owner, hoursPath+"/mine?tab="+daysFromNow(-14)).AssertPropCount("list.rows", 0)

	pages := []string{}
	for _, id := range a.ids(a.owner, list+"/ids") {
		pages = append(pages, list+"/"+id)
	}
	if len(pages) != 2 {
		t.Fatalf("got %d entries, want 2", len(pages))
	}
	export := func(browser *laraveltest.Client, list, format string) *webtest.Response {
		return browser.Post(a.url(list+"/bulk-export"), url.Values{"ids": {idIn(pages[0]) + "," + idIn(pages[1])}, "format": {format}})
	}
	file := export(a.owner, list, "csv").AssertOK().Body
	if !strings.Contains(file, "180.00") || !strings.Contains(file, "Padaria") || strings.Contains(file, ",=1+1") {
		t.Errorf("the file has %q", file)
	}
	if file := export(a.owner, list, "pdf").AssertOK().Body; !strings.HasPrefix(file, "%PDF") {
		t.Error("the PDF is not one")
	}
	export(a.limited("bia", "all"), hoursPath+"/mine", "csv").AssertNotFound()

	// Nobody pays for the work inside the agency.
	assertChanged(t, a.change(a.owner, list, "billable", pages, url.Values{"mode": {"yes"}}), 0, "Already like that: Reunião de pauta; The task is not billable: Limpeza")
	assertChanged(t, a.change(a.owner, list, "billable", pages, url.Values{"mode": {"no"}}), 1, "Already like that: Limpeza")
	a.open(a.owner, list).AssertPropCount("summary.worth", 0)
	assertChanged(t, answerOf(t, a.bulk(a.owner, list, "delete", pages, nil, map[string]any{"confirm": 2})), 2, "")
	a.open(a.owner, list).AssertPropCount("list.rows", 0)
}

// A copy charges as the original, without its hours.
func TestACopyKeepsTheValue(t *testing.T) {
	a := newProjectTeam(t)
	project := a.forClient(nil)
	task := a.newTask(a.owner, "Escrever", url.Values{"relation": {"project:" + idIn(project)}})
	a.value(a.owner, task, taskKey, 5000, nil)
	a.spend(a.owner, task, 60, nil)
	a.form(a.owner, http.MethodPost, task+"/copy", nil)
	pages := a.titled(a.owner, "Copy of Escrever")
	if len(pages) != 1 {
		t.Fatalf("got the copies %q", pages)
	}
	if got := a.card(a.owner, pages[0]); got.Spent != 0 || got.Money.Rate != dollars(5000) {
		t.Errorf("got %+v, want the value of the original and no hours", got)
	}
}
