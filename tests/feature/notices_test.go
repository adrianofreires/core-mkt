package feature_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/announcements"
	"github.com/adrianofreires/core-mkt/internal/core/automations"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/modules/approvals"
	"github.com/adrianofreires/core-mkt/modules/brazil"
	"github.com/adrianofreires/core-mkt/modules/contracts"
	"github.com/adrianofreires/core-mkt/modules/finance"
	"github.com/adrianofreires/core-mkt/modules/projects"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	noticesPath     = "/app/notices"
	preferencesPath = noticesPath + "/preferences"
	remindersPath   = "/app/reminders"
)

// registry is that of the application, for the work that a test does at a moment of its choice.
var registry = sync.OnceValue(func() *modules.Registry {
	found, err := modules.New([]modules.Entry{{ID: "projects", Version: "0.2.0", Module: projects.New(), Fixed: true}, {ID: "approvals", Version: "0.2.0", Module: approvals.New()},
		{ID: "brazil", Version: "0.2.0", Module: brazil.New()}, {ID: "contracts", Version: "0.1.0", Module: contracts.New(), Fixed: true}, {ID: "finance", Version: "0.1.0", Module: finance.New()}},
		append(directory.Resources(), accesses.Resource(func() bool { return true }), announcements.Resource())...)
	if err != nil {
		panic(err)
	}

	return found
})

// relay delivers what the changes left, as the worker does every two seconds.
func (a *agencyTeam) relay() {
	a.t.Helper()
	if err := a.client.Tick(jobs.NoticesTick); err != nil {
		a.t.Fatal(err)
	}
}

func (a *agencyTeam) app() *sql.DB { return openAs(a.t, tests.Shared(a.t).AppURL) }

// agenda is what the worker does when it is now.
func (a *agencyTeam) agenda(now time.Time) {
	a.t.Helper()
	if err := errors.Join(notices.Agenda(a.t.Context(), a.app(), registry(), now), automations.Run(a.t.Context(), a.app(), registry(), now)); err != nil {
		a.t.Fatal(err)
	}
}

func (a *agencyTeam) received(browser *laraveltest.Client) []notices.Notice {
	a.t.Helper()

	return a.open(browser, noticesPath).AssertInertia("Notices").Prop[[]notices.Notice]("notices")
}

// assertNotices compares the kinds and the titles, the latest first.
func (a *agencyTeam) assertNotices(browser *laraveltest.Client, want ...string) []notices.Notice {
	a.t.Helper()
	found, got := a.received(browser), []string{}
	for _, one := range found {
		got = append(got, strings.TrimSpace(one.Kind+" "+one.Title))
	}
	if !slices.Equal(got, want) {
		a.t.Fatalf("got the notices %q, want %q", got, want)
	}

	return found
}

// clear marks everything as read, so that the next change makes a new notice.
func (a *agencyTeam) clear(browser *laraveltest.Client) {
	a.t.Helper()
	browser.From(a.url(noticesPath)).Post(a.url(noticesPath+"/read"), url.Values{"until": {time.Now().UTC().Format(time.RFC3339Nano)}}).
		AssertProp("unread", 0)
}

func (a *agencyTeam) patch(browser *laraveltest.Client, record string, fields url.Values) *webtest.Response {
	a.t.Helper()

	return a.form(browser, http.MethodPatch, record, fields)
}

func (a *agencyTeam) admin() *sql.DB {
	a.t.Helper()
	address, err := url.Parse(os.Getenv("TEST_ADMIN_URL"))
	if err != nil {
		a.t.Fatal("TEST_ADMIN_URL is not a URL")
	}
	app, err := url.Parse(tests.Shared(a.t).AppURL)
	if err != nil {
		a.t.Fatal(err)
	}
	address.Path = app.Path

	return openAs(a.t, address.String())
}

// crashOn ends the connection right after a row enters a table of this agency, as if the server had died in the
// middle of its work. It returns how to make it stop.
func (a *agencyTeam) crashOn(table string) (stop func()) {
	a.t.Helper()
	admin := a.admin()
	run := func(statement string) {
		a.t.Helper()
		if _, err := admin.Exec(statement); err != nil {
			a.t.Fatal(err)
		}
	}
	run(`CREATE OR REPLACE FUNCTION framework.test_crash() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS
		$$ BEGIN PERFORM pg_terminate_backend(pg_backend_pid()); RETURN NEW; END $$`)
	run(`CREATE TRIGGER test_crash AFTER INSERT ON ` + table + ` FOR EACH ROW WHEN (NEW.tenant_id = '` + tenantIn(a.t, tests.Shared(a.t), a.domain) + `')
		EXECUTE FUNCTION framework.test_crash()`)
	stopped := false
	stop = func() {
		if !stopped {
			stopped = true
			run(`DROP TRIGGER test_crash ON ` + table)
		}
	}
	a.t.Cleanup(stop)

	return stop
}

func TestTheNoticesOfATask(t *testing.T) {
	a := newProjectTeam(t)
	bia, caio := a.limited("bia", "assigned_accounts"), a.limited("caio", "assigned_accounts")
	project := idIn(a.newProject(a.owner, "Site", url.Values{"team": {a.member("bia"), a.member("caio")}}))
	a.relay()
	a.assertNotices(bia, "assigned Site")
	a.assertNotices(a.owner) // Nobody hears of what they did.
	a.clear(bia)

	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}, "followers": {a.member("caio")}, "relation": {"project:" + project}})
	a.relay()
	if got := a.assertNotices(bia, "assigned Texto", "assigned Site")[0]; got.Who[0] != "Ana" || got.Place != "Site" || got.Read || got.Path != task {
		t.Errorf("got %+v", got)
	}
	a.assertNotices(caio, "assigned Site") // Following is not work.

	// Changes to one task join until the person reads them.
	a.patch(a.owner, task, url.Values{"due": {"2030-02-10"}})
	a.patch(a.owner, task, url.Values{"due": {"2030-02-12"}})
	a.setStatus(caio, task, "doing")
	a.setStatus(a.owner, task, "doing")
	a.relay()
	joined := a.assertNotices(bia, "status Texto", "assigned Texto", "assigned Site")[0]
	if joined.Changes != 3 || len(joined.Lines) != 3 || joined.Lines[1].From != "2030-02-10" || joined.Lines[1].To != "2030-02-12" {
		t.Errorf("got %+v", joined)
	}
	a.open(bia, noticesPath).AssertProp("unread", 2)
	bia.From(a.url(noticesPath)).Post(a.url(noticesPath+"/"+joined.ID+"/open"), nil).AssertInertia("Record").AssertProp("record.title", "Texto").AssertProp("unread", 1)
	a.patch(a.owner, task, url.Values{"due": {""}})
	a.relay()
	a.assertNotices(bia, "due Texto", "status Texto", "assigned Texto", "assigned Site")

	// Who created a task hears of its end, also without working on it.
	a.setStatus(bia, task, "done")
	a.relay()
	a.assertNotices(a.owner, "done Texto")
	bia.From(a.url(noticesPath)).Post(a.url(noticesPath+"/"+a.received(a.owner)[0].ID+"/read"), url.Values{"read": {"1"}}).AssertNotFound()

	// Many tasks in one change are one notice.
	a.clear(bia)
	pages := []string{}
	for _, title := range []string{"Um", "Dois", "Três", "Quatro"} {
		pages = append(pages, a.newTask(a.owner, title, url.Values{"relation": {"project:" + project}}))
	}
	a.relay()
	before := len(a.received(bia))
	a.change(a.owner, tasksPath, "assign", pages, url.Values{"mode": {"add"}, "people": {a.member("bia")}})
	a.relay()
	if found := a.received(bia); len(found) != before+1 || found[0].Kind != "assigned" || found[0].Records != 4 || found[0].Title != "" {
		t.Errorf("got %d notices, and the first is %+v", len(found), found[0])
	}
}

func TestWhoeverStopsSeeingARecordHearsNothingOfIt(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	task := a.newTask(a.owner, "Segredo", url.Values{"people": {a.member("bia")}})
	a.relay()
	a.assertNotices(bia, "assigned Segredo")

	// She heard of it, but leaves before the next notice arrives.
	a.patch(a.owner, task, url.Values{"due": {"2030-02-10"}})
	a.patch(a.owner, task, url.Values{"people": {}})
	a.relay()
	got := a.assertNotices(bia, "assigned")[0] // The old notice has no name any more.
	if got.Path != "" || got.Place != "" || got.Mutes {
		t.Errorf("got %+v", got)
	}
	bia.From(a.url(noticesPath)).Post(a.url(noticesPath+"/"+got.ID+"/open"), nil).AssertInertia("Notices")

	// A record that is gone takes its notices with it.
	a.patch(a.owner, task, url.Values{"people": {a.member("bia")}})
	a.relay()
	a.form(a.owner, http.MethodDelete, task, nil)
	a.assertNotices(bia)
}

func TestWhatEachPersonWantsToHear(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}})
	a.relay()
	a.clear(bia)

	chosen := a.open(bia, preferencesPath).AssertInertia("NoticePreferences").Prop[notices.Preferences]("chosen")
	if !chosen.Status || !chosen.Morning || chosen.Hour != 8 || chosen.Days != 7 {
		t.Errorf("starts with %+v", chosen)
	}
	bia.From(a.url(noticesPath)).Post(a.url(noticesPath+"/off"), url.Values{"kind": {"status"}}).
		AssertProp("status", "You will not receive these notices any more. You can turn them on again in the preferences.")
	bia.From(a.url(noticesPath)).Post(a.url(noticesPath+"/off"), url.Values{"kind": {"assigned"}}).AssertNotFound()
	a.setStatus(a.owner, task, "doing")
	a.relay()
	a.assertNotices(bia, "assigned Texto")
	a.patch(a.owner, task, url.Values{"due": {"2030-02-10"}})
	a.relay()
	due := a.assertNotices(bia, "due Texto", "assigned Texto")[0]

	// Silencing one record leaves the others.
	bia.From(a.url(noticesPath)).Post(a.url(noticesPath+"/"+due.ID+"/mute"), nil).AssertProp("status", "Notices about it are silenced for you.")
	a.open(bia, task).AssertProp("about.muted", true).AssertProp("record.following.takes", true)
	a.patch(a.owner, task, url.Values{"due": {"2030-02-11"}})
	a.relay()
	a.assertNotices(bia, "due Texto", "assigned Texto")
	bia.From(a.url(task)).Put(a.url(noticesPath+"/mutes"), url.Values{"key": {"projects.task"}, "id": {idIn(task)}, "muted": {"0"}}).AssertProp("about.muted", false)
	hidden := a.newTask(a.owner, "Só minha", nil)
	bia.From(a.url(task)).Put(a.url(noticesPath+"/mutes"), url.Values{"key": {"projects.task"}, "id": {idIn(hidden)}, "muted": {"1"}}).AssertNotFound()
}

func TestFollowingATask(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	project := idIn(a.newProject(a.owner, "Site", url.Values{"team": {a.member("bia")}}))
	task := a.newTask(a.owner, "Texto", url.Values{"relation": {"project:" + project}})
	a.open(bia, task).AssertProp("record.following.can", true)
	a.act(bia, task, "follow", nil).AssertProp("status", "You follow this task now.")
	a.open(bia, task).AssertProp("record.following.follows", true)
	a.relay()
	a.clear(bia)
	a.setStatus(a.owner, task, "doing")
	a.relay()
	if got := a.received(bia)[0]; got.Kind != "status" {
		t.Errorf("got %+v", got)
	}
	a.act(bia, task, "unfollow", nil)
	a.open(bia, task).AssertProp("record.following.follows", false)

	// Following was all that showed this one to her.
	alone := a.newTask(a.owner, "Contrato", url.Values{"followers": {a.member("bia")}})
	a.act(bia, alone, "unfollow", nil).AssertInertia("RecordList").AssertProp("status", "You stopped following this task.")
	a.open(bia, alone).AssertNotFound()
	a.act(bia, alone, "follow", nil).AssertNotFound()
}

// The proof that ADR-02 asks of the outbox: the server dies after it wrote the notice and before it said so.
func TestACrashNeitherLosesNorRepeatsANotice(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}})
	stop := a.crashOn("core.notifications")
	if err := notices.Relay(t.Context(), a.app(), registry()); err == nil {
		t.Fatal("the server did not die")
	}
	a.assertNotices(bia)
	stop()
	if _, err := a.admin().Exec(`UPDATE core.outbox_events SET available_at = NOW()`); err != nil { // Instead of waiting for the next try.
		t.Fatal(err)
	}

	// The servers that come back all look for it at the same time.
	var all sync.WaitGroup
	failed := make([]error, 6)
	app := a.app()
	for i := range failed {
		all.Go(func() { failed[i] = notices.Relay(context.WithoutCancel(t.Context()), app, registry()) })
	}
	all.Wait()
	if err := errors.Join(failed...); err != nil {
		t.Fatal(err)
	}
	a.assertNotices(bia, "assigned Texto")
	a.relay()
	a.assertNotices(bia, "assigned Texto")
}

func TestAChangeThatFailsTellsNobody(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}})
	a.relay()
	a.clear(bia)
	a.patch(a.owner, task, url.Values{"due": {"2030-02-10"}, "start": {"2031-01-01"}}).AssertPropMissing("record.x")
	a.patch(a.owner, task, url.Values{"title": {strings.Repeat("x", 200)}, "due": {"2030-02-11"}})
	var waiting int
	if err := a.admin().QueryRow(`SELECT count(*) FROM core.outbox_events WHERE status = 'pending' AND tenant_id = $1`, tenantIn(t, tests.Shared(t), a.domain)).Scan(&waiting); err != nil || waiting != 0 {
		t.Errorf("%d events wait, %v", waiting, err)
	}
}

func (a *agencyTeam) remind(browser *laraveltest.Client, fields url.Values) *webtest.Response {
	a.t.Helper()
	sent := url.Values{"text": {"Ligar"}, "clock": {"09:00"}, "by_mail": {"0"}}
	for name, values := range fields {
		sent[name] = values
	}

	return browser.From(a.url(remindersPath)).Post(a.url(remindersPath), sent)
}

func moment(day, clock string) time.Time {
	found, err := time.Parse(time.DateOnly+" 15:04", day+" "+clock)
	if err != nil {
		panic(err)
	}

	return found
}

func TestReminders(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}, "due": {"2030-02-10"}})
	a.relay()
	about := url.Values{"key": {"projects.task"}, "id": {idIn(task)}}
	with := func(more url.Values) url.Values {
		for name, values := range about {
			more[name] = values
		}

		return more
	}

	a.remind(a.owner, url.Values{"text": {""}, "day": {"2030-01-01"}}).AssertProp("errors.text", "Write the reminder.")
	a.remind(a.owner, nil).AssertProp("errors.day", "Choose the date.")
	a.remind(a.owner, url.Values{"day": {"2020-01-01"}}).AssertProp("errors.day", "This time has passed.")
	a.remind(a.owner, with(url.Values{"before": {"2"}, "to": {a.member("bia")}, "by_mail": {"1"}, "text": {"Revisar"}})).AssertPropMissing("errors.day")
	a.remind(a.owner, url.Values{"day": {"2030-02-08"}}).AssertProp("status", "Reminder created for 2030-02-08, 09:00.")
	secret := a.newTask(a.owner, "Só minha", nil)
	a.remind(a.owner, url.Values{"key": {"projects.task"}, "id": {idIn(secret)}, "day": {"2030-01-01"}, "to": {a.member("bia")}}).
		AssertProp("errors.to", "This person does not see this record.")
	a.remind(bia, url.Values{"key": {"projects.task"}, "id": {idIn(secret)}, "day": {"2030-01-01"}}).AssertNotFound()
	a.open(bia, remindersPath+"/people?key=projects.task&id="+idIn(secret)).AssertNotFound()

	// The one about the due date moves with it.
	a.patch(a.owner, task, url.Values{"due": {"2030-02-12"}})
	a.relay()
	a.clear(bia)
	waits := a.open(bia, remindersPath).AssertInertia("Reminders").Prop[[]notices.Pending]("reminders")
	if len(waits) != 1 || waits[0].Day != "2030-02-10" || waits[0].Title != "Texto" || waits[0].From != "Ana" || *waits[0].Before != 2 {
		t.Fatalf("got %+v", waits)
	}

	a.agenda(moment("2030-02-08", "08:59"))
	a.assertNotices(a.owner)
	a.agenda(moment("2030-02-08", "09:01"))
	a.agenda(moment("2030-02-08", "09:02"))
	mine := a.assertNotices(a.owner, "reminder")[0]
	if mine.Text != "Ligar" || len(mine.Who) != 0 {
		t.Errorf("got %+v", mine)
	}
	a.owner.From(a.url(noticesPath)).Post(a.url(noticesPath+"/"+mine.ID+"/later"), url.Values{"until": {"tomorrow"}}).
		AssertProp("status", "The reminder comes back on "+daysFromNow(1)+", 09:00.")
	if again := a.open(a.owner, remindersPath).Prop[[]notices.Pending]("reminders"); len(again) != 2 {
		t.Errorf("got %+v", again)
	}

	a.agenda(moment("2030-02-10", "09:01"))
	var got notices.Notice
	for _, one := range a.received(bia) {
		if one.Kind == "reminder" {
			got = one
		}
	}
	if got.Text != "Revisar" || got.Title != "Texto" || !slices.Equal(got.Who, []string{"Ana"}) {
		t.Errorf("got %+v", got)
	}

	// The e-mail goes once, and tries again when the server of e-mail refuses it.
	mail := func(now time.Time, answer error) (sent []notices.Mail) {
		err := notices.Mails(t.Context(), a.app(), registry(), now, func(_ context.Context, one notices.Mail) error {
			sent = append(sent, one)

			return answer
		})
		if (err != nil) != (answer != nil && len(sent) > 0) {
			t.Errorf("got %v", err)
		}

		return sent
	}
	refused := errors.New("no")
	if sent := mail(moment("2030-02-10", "09:02"), refused); len(sent) != 1 || sent[0].Email != a.email("bia") || sent[0].From != "Ana" || sent[0].Path != task {
		t.Errorf("sent %+v", sent)
	}
	if sent := mail(moment("2030-02-10", "09:03"), nil); len(sent) != 0 {
		t.Errorf("tried again too soon: %+v", sent)
	}
	if sent := mail(moment("2030-02-10", "09:10"), nil); len(sent) != 1 {
		t.Errorf("sent %+v", sent)
	}
	if sent := mail(moment("2030-02-11", "09:10"), nil); len(sent) != 0 {
		t.Errorf("sent again: %+v", sent)
	}

	// Only who wrote or receives a reminder deletes it.
	a.remind(a.owner, url.Values{"day": {"2031-02-08"}, "text": {"Outro"}})
	id := ""
	for _, one := range a.open(a.owner, remindersPath).Prop[[]notices.Pending]("reminders") {
		if one.Text == "Outro" {
			id = one.ID
		}
	}
	bia.From(a.url(remindersPath)).Delete(a.url(remindersPath + "/" + id)).AssertNotFound()
	a.owner.From(a.url(remindersPath)).Delete(a.url(remindersPath+"/"+id)).AssertProp("status", "Reminder deleted.")
}

func TestAReminderOfAClient(t *testing.T) {
	a := newProjectTeam(t)
	client := a.newClient(a.owner, "Padaria")
	key := a.open(a.owner, client+"/notes").AssertInertia("Client").Prop[string]("about.key")
	a.remind(a.owner, url.Values{"key": {key}, "id": {idIn(client)}, "day": {"2030-03-01"}}).AssertPropMissing("errors.day")
	a.open(a.owner, client+"/notes").AssertProp("about.reminders.0.text", "Ligar")
	a.agenda(moment("2030-03-01", "09:30"))
	if got := a.assertNotices(a.owner, "reminder Padaria")[0]; got.Path != client {
		t.Errorf("got %+v", got)
	}
}

func TestTheSummaryOfTheMorning(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	// 11 February 2030 is a Monday.
	me := url.Values{"people": {a.member("bia")}}
	task := func(title, due string) string {
		return a.newTask(a.owner, title, url.Values{"people": me["people"], "due": {due}})
	}
	task("Atrasada", "2030-02-07")
	task("De hoje", "2030-02-11")
	task("De amanhã", "2030-02-12")
	over := task("Pronta", "2030-02-11")
	a.setStatus(a.owner, over, "done")
	a.newProject(a.owner, "Site", url.Values{"lead": {a.member("bia")}, "start": {"2030-02-01"}, "due": {"2030-02-18"}})
	a.relay()
	a.clear(bia)
	morning := func() []notices.Notice {
		return slices.DeleteFunc(a.received(bia), func(one notices.Notice) bool { return one.Kind != "morning" && one.Kind != "deadline" })
	}

	a.agenda(moment("2030-02-10", "08:30")) // A Sunday.
	a.agenda(moment("2030-02-11", "07:59"))
	if got := morning(); len(got) != 0 {
		t.Fatalf("too soon: %+v", got)
	}
	a.agenda(moment("2030-02-11", "08:01"))
	a.agenda(moment("2030-02-11", "08:02"))
	got := morning()
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	slices.SortFunc(got, func(x, y notices.Notice) int { return strings.Compare(x.Kind, y.Kind) })
	if got[0].Kind != "deadline" || got[0].Title != "Site" || got[0].Days != 7 {
		t.Errorf("got %+v", got[0])
	}
	if work := got[1].Work; got[1].Kind != "morning" || len(work) != 1 || work[0].Late != 1 || work[0].Today != 1 || work[0].Tomorrow != 0 || work[0].Items[0].Title != "Atrasada" {
		t.Errorf("got %+v", got[1])
	}

	// That of the next day takes the place of this one.
	a.agenda(moment("2030-02-12", "08:01"))
	if again := morning(); len(again) != 2 || again[0].Kind != "morning" || again[0].Work[0].Late != 2 {
		t.Errorf("got %+v", again)
	}
}

// hears waits until an open page is told of something.
func hears(t *testing.T, l *live.Listener, want string) {
	t.Helper()
	select {
	case <-l.Wake():
		if got := l.Fresh(); !slices.Contains(got, want) {
			t.Errorf("heard %q, want %q", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("did not hear of %s", want)
	}
}

// listening waits for the connection of the hub, which opens on its own time.
func (a *agencyTeam) listening() {
	a.t.Helper()
	for ready := false; !ready; {
		var n int
		if err := a.admin().QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE query = 'LISTEN core_live' AND datname = current_database()`).Scan(&n); err != nil {
			a.t.Fatal(err)
		}
		ready = n > 0
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAnEmptyMorningTellsTheBell(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	task := a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia")}, "due": {"2030-02-11"}})
	a.agenda(moment("2030-02-11", "08:01"))
	a.setStatus(a.owner, task, "done")
	a.relay()
	hub := &live.Hub{}
	person := hub.Listen(db.From(a.client.Context()).Pool(), tenantIn(t, tests.Shared(t), a.domain), live.ToMember(a.member("bia")))
	defer person.Close()
	a.listening()
	person.Fresh()
	a.agenda(moment("2030-02-12", "08:01"))
	hears(t, person, live.ToMember(a.member("bia")))
	if slices.ContainsFunc(a.received(bia), func(one notices.Notice) bool { return one.Kind == "morning" }) {
		t.Error("the summary of yesterday is still there")
	}
}

func TestTheOpenPagesHearOfAChange(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	// The pool of the framework, which wraps its connections.
	hub, app, tenant := &live.Hub{}, db.From(a.client.Context()).Pool(), tenantIn(t, tests.Shared(t), a.domain)
	member := a.member("bia")
	team, person := hub.Listen(app, tenant, "projects"), hub.Listen(app, tenant, live.ToMember(member))
	defer team.Close()
	defer person.Close()
	stranger := hub.Listen(app, "00000000-0000-7000-8000-000000000000", "projects")
	defer stranger.Close()
	a.listening()
	a.newTask(a.owner, "Texto", url.Values{"people": {member}})
	hears(t, team, "projects")
	a.relay()
	hears(t, person, live.ToMember(member))
	select {
	case <-stranger.Wake():
		t.Error("another agency heard of it")
	default:
	}
	a.assertNotices(bia, "assigned Texto")
}
