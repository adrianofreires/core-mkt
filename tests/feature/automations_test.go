package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/automations"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	automationsPath = settingsPath + "/automations"
	ruleDue         = "projects.task.due"
	ruleLate        = "projects.task.late"
	ruleBare        = "projects.task.bare"
	ruleHours       = "projects.task.hours"
	ruleEmpty       = "core.hours.empty"
	ruleTimer       = "core.hours.timer"
)

func (a *agencyTeam) turn(rule string, on bool) {
	a.t.Helper()
	fields, said := url.Values{}, "The rule is off."
	if on {
		fields, said = url.Values{"on": {"1"}}, "The rule is on."
	}
	a.put(a.owner, automationsPath+"/"+rule+"/enabled", fields).AssertProp("status", said)
}

// choose saves the settings of a rule that are not the first ones.
func (a *agencyTeam) choose(rule string, change func(*automations.Settings)) *webtest.Response {
	a.t.Helper()
	s := a.rule(rule).Settings
	change(&s)

	return a.put(a.owner, automationsPath+"/"+rule, url.Values{
		"hour": {strconv.Itoa(s.Hour)}, "days": {strconv.Itoa(s.Days)}, "repeat": {s.Repeat}, "hours": {strconv.Itoa(s.Hours)},
		"checks[]": s.Checks, "to[]": s.To, "people[]": s.People,
	})
}

func (a *agencyTeam) rule(id string) automations.Automation {
	a.t.Helper()

	return a.open(a.owner, automationsPath+"/"+id).AssertInertia("SettingsAutomation").Prop[automations.Automation]("automation")
}

func (a *agencyTeam) runs(id string) []automations.Past {
	a.t.Helper()

	return a.open(a.owner, automationsPath+"/"+id).Prop[[]automations.Past]("runs")
}

// ruled lists what the rules told someone, the latest first, such as "late 2: Arte, Texto".
func (a *agencyTeam) ruled(browser *laraveltest.Client) []string {
	a.t.Helper()
	all := []string{}
	for _, one := range a.received(browser) {
		if one.Rule == nil {
			continue
		}
		titles := []string{}
		for _, item := range one.Rule.Items {
			titles = append(titles, strings.TrimSpace(item.Title+" "+strings.Join(item.Checks, "+")))
		}
		all = append(all, strings.TrimSuffix(fmt.Sprintf("%s %d: %s", one.Rule.Name, one.Rule.Count, strings.Join(titles, ", ")), ": "))
	}

	return all
}

func (a *agencyTeam) assertRuled(browser *laraveltest.Client, want ...string) {
	a.t.Helper()
	if got := a.ruled(browser); !slices.Equal(got, want) {
		a.t.Fatalf("got %q, want %q", got, want)
	}
}

func TestARuleStartsOffUnlessItsSilenceCosts(t *testing.T) {
	a := newProjectTeam(t)
	got := []string{}
	for _, one := range a.open(a.owner, automationsPath).AssertInertia("SettingsAutomations").Prop[[]automations.Automation]("automations") {
		got = append(got, fmt.Sprintf("%s %v", one.ID, one.Enabled))
	}
	want := []string{ruleEnding + " true", ruleNotice + " true", ruleAdjust + " true", ruleOver + " true", ruleIdle + " false", ruleWaiting + " true", ruleNoPDF + " false",
		ruleDue + " false", ruleLate + " false", ruleBare + " false", ruleHours + " false", ruleEmpty + " false", ruleTimer + " true"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}

	a.newTask(a.owner, "Arte", url.Values{"people": {a.member("owner")}, "due": {"2030-01-07"}})
	a.agenda(moment("2030-01-07", "12:00"))
	a.assertRuled(a.owner)
}

func TestARuleTellsOfADueDateOnce(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	person := url.Values{"people": {a.member("bia")}, "due": {"2030-01-10"}}
	near := a.newTask(a.owner, "Perto", person)
	a.newTask(a.owner, "Longe", url.Values{"people": {a.member("bia")}, "due": {"2030-01-11"}})
	a.newTask(a.owner, "Passada", url.Values{"people": {a.member("bia")}, "due": {"2030-01-04"}})
	a.turn(ruleDue, true)

	// 2030-01-07 is a Monday, and Thursday is three days with work later.
	a.agenda(moment("2030-01-07", "08:59"))
	a.assertRuled(bia)
	a.agenda(moment("2030-01-07", "09:00"))
	a.agenda(moment("2030-01-07", "09:01"))
	a.agenda(moment("2030-01-07", "17:00"))
	a.assertRuled(bia, "due 1: Perto")
	a.assertRuled(a.owner)
	a.agenda(moment("2030-01-08", "09:00"))
	a.assertRuled(bia, "due 1: Longe", "due 1: Perto")

	// Another date is news.
	a.patch(a.owner, near, url.Values{"due": {"2030-01-09"}})
	a.agenda(moment("2030-01-09", "10:00"))
	a.assertRuled(bia, "due 1: Perto", "due 1: Longe", "due 1: Perto")

	// There is one line for each day, also for those with nothing to tell.
	a.agenda(moment("2030-01-10", "09:00"))
	runs := a.runs(ruleDue)
	if len(runs) != 4 || len(runs[0].Told) != 0 || runs[0].Already != 1 || len(runs[1].Told) != 1 || runs[1].Told[0].Count != 1 || runs[1].By != "" {
		t.Errorf("got the history %+v", runs)
	}
}

func TestARuleRestsWithTheAgency(t *testing.T) {
	a := newProjectTeam(t)
	a.holiday("Recesso", "2030-01-07", "2030-01-08", false)
	a.newTask(a.owner, "Arte", url.Values{"people": {a.member("owner")}, "due": {"2030-01-10"}})
	a.turn(ruleDue, true)
	for _, day := range []string{"2030-01-05", "2030-01-06", "2030-01-07", "2030-01-08"} {
		a.agenda(moment(day, "12:00"))
	}
	a.assertRuled(a.owner)
	a.agenda(moment("2030-01-09", "12:00"))
	a.assertRuled(a.owner, "due 1: Arte")
}

func TestALateTaskIsToldAgainOnlyWhenTheAgencyWants(t *testing.T) {
	a := newProjectTeam(t)
	owner := url.Values{"people": {a.member("owner")}, "due": {"2030-01-04"}}
	a.newTask(a.owner, "Arte", owner)
	a.turn(ruleLate, true)
	a.choose(ruleLate, func(s *automations.Settings) { s.To = []string{"who"} }).AssertProp("status", "The rule was saved.")
	a.agenda(moment("2030-01-07", "09:00"))
	a.agenda(moment("2030-01-11", "09:00"))
	a.assertRuled(a.owner, "late 1: Arte")
	a.agenda(moment("2030-01-14", "09:00"))
	a.assertRuled(a.owner, "late 1: Arte", "late 1: Arte")

	// Every day, the notice of today takes the place of the one that nobody read.
	a.newTask(a.owner, "Texto", owner)
	a.choose(ruleLate, func(s *automations.Settings) { s.Repeat = automations.Daily })
	a.agenda(moment("2030-01-15", "09:00"))
	a.assertRuled(a.owner, "late 2: Arte, Texto")
	a.choose(ruleLate, func(s *automations.Settings) { s.Repeat = automations.Once })
	a.agenda(moment("2030-02-15", "09:00"))
	a.assertRuled(a.owner, "late 2: Arte, Texto")
}

func TestARuleFindsWhatHasNobodyOrNoDate(t *testing.T) {
	a := newProjectTeam(t)
	a.newTask(a.owner, "Sem nada", nil)
	a.newTask(a.owner, "Sem data", url.Values{"people": {a.member("owner")}})
	whole := a.newTask(a.owner, "Completa", url.Values{"people": {a.member("owner")}, "due": {"2030-01-04"}})
	a.act(a.owner, whole, sdk.PartAdd, url.Values{"titles": {"Parte"}}) // It has neither, and its task has both.
	a.setStatus(a.owner, a.newTask(a.owner, "Pronta", nil), "done")
	a.turn(ruleBare, true)
	a.agenda(moment("2030-01-07", "09:00"))
	found := a.ruled(a.owner)
	if len(found) != 1 || !strings.HasPrefix(found[0], "bare 2: ") || !strings.Contains(found[0], "Sem nada person+due") || !strings.Contains(found[0], "Sem data due") {
		t.Fatalf("got %q", found)
	}

	// Who created it today still has time to finish it, and a rule that looks for nothing does not exist.
	a.newTask(a.owner, "Nova", nil)
	if preview := a.preview(ruleBare); len(preview.People) != 0 {
		t.Errorf("got %+v", preview)
	}
	if a.choose(ruleBare, func(s *automations.Settings) { s.Checks = nil }).Prop[string]("errors.checks") == "" {
		t.Error("it takes a rule that looks for nothing")
	}
	if a.choose(ruleBare, func(s *automations.Settings) { s.To = nil }).Prop[string]("errors.to") == "" {
		t.Error("it takes a rule that tells nobody")
	}
}

func (a *agencyTeam) preview(rule string) automations.Preview {
	a.t.Helper()

	return a.owner.Get(a.url(automationsPath + "/" + rule + "/preview")).AssertOK().JSON[automations.Preview]()
}

func TestRunningARuleNowRepeatsNothing(t *testing.T) {
	a := newProjectTeam(t)
	bia := a.limited("bia", "assigned_accounts")
	a.newTask(a.owner, "Arte", url.Values{"people": {a.member("bia")}, "due": {"2020-01-10"}})
	a.newTask(a.owner, "Texto", url.Values{"people": {a.member("bia"), a.member("owner")}, "due": {"2020-01-10"}})
	a.choose(ruleLate, func(s *automations.Settings) { s.To = []string{"who"} })
	if got := a.preview(ruleLate); len(got.People) != 2 || got.People[0].Count+got.People[1].Count != 3 || got.Already != 0 {
		t.Fatalf("got %+v", got)
	}
	a.assertRuled(bia) // Looking tells nobody.

	run := func(want string) {
		t.Helper()
		a.post(a.owner, automationsPath+"/"+ruleLate+"/run", nil).AssertProp("status", want)
	}
	run("2 notices sent.")
	run("Nothing to tell.")
	a.assertRuled(a.owner, "late 1: Texto")
	if got := a.ruled(bia); len(got) != 1 || !strings.HasPrefix(got[0], "late 2: ") {
		t.Errorf("got %q", got)
	}
	if got := a.preview(ruleLate); len(got.People) != 0 || got.Already != 3 {
		t.Errorf("got %+v", got)
	}
	one := a.rule(ruleLate)
	runs := a.runs(ruleLate)
	if one.Enabled || one.Next != nil || len(runs) != 2 || runs[1].By == "" || len(runs[1].Told) != 2 || runs[0].Already != 3 {
		t.Errorf("got %+v and %+v", one, runs)
	}
	a.post(a.owner, automationsPath+"/"+ruleTimer+"/run", nil).AssertNotFound()
	a.post(a.owner, automationsPath+"/projects.task.none/run", nil).AssertNotFound()
}

func TestARuleTellsOnlyWhoSeesTheTask(t *testing.T) {
	a := newProjectTeam(t)
	caio := a.limited("caio", "assigned_accounts")
	a.newTask(a.owner, "Segredo", url.Values{"people": {a.member("owner")}, "due": {"2020-01-10"}})
	seen := a.newTask(a.owner, "Aberta", url.Values{"people": {a.member("caio")}, "due": {"2020-01-10"}})
	a.choose(ruleLate, func(s *automations.Settings) { s.To, s.People = nil, []string{a.member("caio")} }).AssertProp("status", "The rule was saved.")
	a.post(a.owner, automationsPath+"/"+ruleLate+"/run", nil).AssertProp("status", "1 notice sent.")
	a.assertRuled(caio, "late 1: Aberta")

	// The notice of only one task opens it, and silences it.
	notice := a.received(caio)[0]
	if notice.Path != seen || !notice.Mutes {
		t.Errorf("got %+v", notice)
	}
	a.post(caio, noticesPath+"/"+notice.ID+"/mute", nil)
	a.choose(ruleLate, func(s *automations.Settings) { s.Repeat = automations.Daily })
	a.turn(ruleLate, true)
	// Far from now, the first notice would have left with those that are 90 days old.
	tomorrow := time.Now().AddDate(0, 0, 1)
	for !slices.Contains([]time.Weekday{time.Monday, time.Tuesday, time.Wednesday}, tomorrow.Weekday()) {
		tomorrow = tomorrow.AddDate(0, 0, 1)
	}
	a.agenda(moment(tomorrow.Format(time.DateOnly), "18:00"))
	a.assertRuled(caio, "late 1: Aberta")
	if got := a.runs(ruleLate); len(got) != 2 || len(got[0].Told) != 0 {
		t.Errorf("got the history %+v", got)
	}

	// Only who manages the agency reaches the rules, and only those of their own.
	admin := a.joinAndSignIn("bia", "Administrator")
	page := automationsPath + "/" + ruleLate
	a.open(admin, automationsPath).AssertForbidden()
	a.open(admin, page).AssertForbidden()
	admin.Get(a.url(page + "/preview")).AssertForbidden()
	a.post(admin, page+"/run", nil).AssertForbidden()
	a.put(admin, page+"/enabled", url.Values{"on": {"1"}}).AssertForbidden()
	b := newProjectTeam(t)
	if one := b.rule(ruleLate); one.Enabled || one.Last != nil || len(one.Settings.People) != 0 {
		t.Errorf("another agency has %+v", one)
	}
	if b.choose(ruleLate, func(s *automations.Settings) { s.People = []string{a.member("caio")} }).Prop[string]("errors.people") == "" {
		t.Error("it takes someone of another agency")
	}
}

// TestACrashInARuleNeitherLosesNorRepeats is the proof that the scope of this delivery asks for: the server falls in
// the middle of a run, at each of the places where it writes.
func TestACrashInARuleNeitherLosesNorRepeats(t *testing.T) {
	for _, table := range []string{"core.notifications", "core.automation_marks", "core.automation_runs"} {
		t.Run(table, func(t *testing.T) {
			a := newProjectTeam(t)
			bia, caio := a.limited("bia", "assigned_accounts"), a.limited("caio", "assigned_accounts")
			team := []string{a.member("owner"), a.member("bia"), a.member("caio")}
			a.newTask(a.owner, "Arte", url.Values{"people": team, "due": {"2030-01-08"}})
			a.newTask(a.owner, "Texto", url.Values{"people": team, "due": {"2030-01-09"}})
			a.turn(ruleDue, true)
			when := moment("2030-01-07", "09:00")

			stop := a.crashOn(table)
			if err := automations.Run(t.Context(), a.app(), registry(), when); err == nil {
				t.Fatal("the server did not die")
			}
			stop()
			for _, person := range []*laraveltest.Client{a.owner, bia, caio} {
				a.assertRuled(person) // Half of a run does not exist.
			}

			// A server that only lost the database said when it tries again, and one that died says nothing.
			if one := a.rule(ruleDue); table == "core.automation_runs" {
				if one.Last != nil {
					t.Errorf("got the run %+v", one.Last)
				}
			} else if one.Last == nil || !one.Last.Failed {
				t.Errorf("the failure is not in the history: %+v", one.Last)
			} else {
				a.agenda(when.Add(time.Minute))
				a.assertRuled(bia)
			}

			// Then several servers come back at once.
			app, done := a.app(), make(chan error)
			for range 6 {
				go func() { done <- automations.Run(t.Context(), app, registry(), when.Add(6*time.Minute)) }()
			}
			for range 6 {
				if err := <-done; err != nil {
					t.Error(err)
				}
			}
			for _, person := range []*laraveltest.Client{a.owner, bia, caio} {
				a.assertRuled(person, "due 2: Arte, Texto")
			}
			if runs := a.runs(ruleDue); len(runs) != 1 || runs[0].Failed || len(runs[0].Told) != 3 {
				t.Errorf("got the history %+v", runs)
			}
			a.agenda(moment("2030-01-08", "09:00"))
			a.assertRuled(caio, "due 2: Arte, Texto")
		})
	}
}

func TestADayWithoutHours(t *testing.T) {
	a := newProjectTeam(t)
	bia, caio := a.limited("bia", "assigned_accounts"), a.limited("caio", "assigned_accounts")
	duda := a.joinAndSignIn("duda", "Administrator")
	task := a.newTask(a.owner, "Arte", nil)
	friday := moment("2030-01-11", "12:00")
	a.spend(a.owner, task, 60, nil)
	a.profile(a.owner, a.member("caio"), 0, 0, false)
	if _, err := a.admin().Exec(`UPDATE core.time_entries SET day = $1 WHERE tenant_id = $2`, friday, tenantIn(t, tests.Shared(t), a.domain)); err != nil {
		t.Fatal(err)
	}
	a.turn(ruleEmpty, true)
	a.agenda(moment("2030-01-14", "09:00")) // A Monday looks at the Friday before.
	a.assertRuled(a.owner)
	a.assertRuled(caio) // Who has no week of work owes no hours.
	a.assertRuled(duda) // Nor does who has no module where to put them.
	a.assertRuled(bia, "empty 1")
	notice := a.received(bia)[0]
	if notice.Rule.On != "2030-01-11" {
		t.Errorf("got the day %q", notice.Rule.On)
	}
	if got := bia.From(a.url(noticesPath)).Post(a.url(noticesPath+"/"+notice.ID+"/open"), nil); !strings.HasSuffix(got.Request.URL.Path, hoursPath) {
		t.Errorf("the notice opens %s", got.Request.URL.Path)
	}
	a.agenda(moment("2030-01-14", "15:00"))
	a.assertRuled(bia, "empty 1")
}

func TestTheAgencyChoosesWhenATimerIsForgotten(t *testing.T) {
	a := newProjectTeam(t)
	task := a.newTask(a.owner, "Arte", nil)
	a.start(a.owner, task, nil)
	a.ago(a.member("owner"), 5*time.Hour)
	a.agenda(time.Now())
	a.assertNotices(a.owner)
	a.turn(ruleTimer, false)
	a.choose(ruleTimer, func(s *automations.Settings) { s.Hours = 4 }).AssertProp("status", "The rule was saved.")
	a.agenda(time.Now())
	a.assertNotices(a.owner)
	a.turn(ruleTimer, true)
	a.agenda(time.Now())
	a.agenda(time.Now())
	if got := a.assertNotices(a.owner, "timer Arte"); got[0].Hours != 4 {
		t.Errorf("got %d hours", got[0].Hours)
	}
	if runs := a.runs(ruleTimer); len(runs) != 1 || len(runs[0].Told) != 1 {
		t.Errorf("got the history %+v", runs)
	}
	if a.choose(ruleTimer, func(s *automations.Settings) { s.Hours = 3 }).Prop[string]("errors.form") == "" {
		t.Error("it takes hours that nobody can choose")
	}
}

func TestRecordsPublishWhatHappens(t *testing.T) {
	a := newProjectTeam(t)
	published := func(record string) (names []string) {
		t.Helper()
		rows, err := a.admin().Query(`SELECT event_name || COALESCE(' ' || (payload->'details'->'fields')::text, '') FROM core.outbox_events
			WHERE aggregate_id = $1 AND event_name <> 'core.notices' ORDER BY created_at, id`, idIn(record))
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}

		return names
	}
	assert := func(record string, want ...string) {
		t.Helper()
		if got := published(record); !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}

	task := a.newTask(a.owner, "Arte", nil)
	a.patch(a.owner, task, url.Values{"due": {"2030-01-10"}})
	a.patch(a.owner, task, url.Values{"due": {"2030-01-10"}}) // Nothing changed.
	a.setStatus(a.owner, task, "done")
	a.setStatus(a.owner, task, "todo")
	a.form(a.owner, http.MethodDelete, task, nil)
	assert(task, "projects.task.created.v1", `projects.task.changed.v1 ["due"]`, `projects.task.changed.v1 ["task_status"]`, "projects.task.finished.v1",
		`projects.task.changed.v1 ["task_status"]`, "projects.task.reopened.v1", "projects.task.deleted.v1")

	project := a.newProject(a.owner, "Site", nil)
	assert(project, "projects.project.created.v1")
	client := a.newClient(a.owner, "Padaria")
	a.change(a.owner, "/app/clients", "archive", []string{client}, nil)
	a.change(a.owner, "/app/clients", "restore", []string{client}, nil)
	assert(client, "core.client.created.v1", "core.client.archived.v1", "core.client.restored.v1")

	// Nothing that somebody wrote is there.
	var texts int
	if err := a.admin().QueryRow(`SELECT COUNT(*) FROM core.outbox_events WHERE tenant_id = $1 AND payload::text ~ 'Arte|Site|Padaria'`,
		tenantIn(t, tests.Shared(t), a.domain)).Scan(&texts); err != nil || texts != 0 {
		t.Errorf("%d events have a name, %v", texts, err)
	}
	a.agenda(moment("2030-01-07", "09:00"))
	assert(client) // They leave after a week, on the next morning with work.
	for _, topic := range registry().Topics() {
		if strings.Count(topic, ".") != 3 {
			t.Errorf("the topic %q has another shape", topic)
		}
	}
	actions := []string{}
	for _, action := range registry().Actions() {
		actions = append(actions, action.String())
	}
	for _, want := range []string{"projects.task.status.v1", "projects.task.assign.v1", "projects.project.due.v1", "core.client.archive.v1"} {
		if !slices.Contains(actions, want) {
			t.Errorf("%q is not an action: %q", want, actions)
		}
	}
	if slices.ContainsFunc(actions, func(name string) bool { return strings.Contains(name, "delete") }) {
		t.Errorf("an automation could delete: %q", actions)
	}
}
