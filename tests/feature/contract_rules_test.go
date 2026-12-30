package feature_test

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/internal/core/automations"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	ruleEnding = "contracts.contract.ending"
	ruleNotice = "contracts.contract.notice"
	ruleAdjust = "contracts.contract.adjust"
	ruleOver   = "contracts.contract.over"
	ruleIdle   = "contracts.contract.idle"
	ruleNoPDF  = "contracts.contract.no_pdf"
)

// lasting is a signed contract with these days.
func (a *agencyTeam) lasting(client, title, start, end string, more url.Values) string {
	a.t.Helper()
	fields := url.Values{"start": {start}, "lasts": {"date"}, "end": {end}}
	for name, value := range more {
		fields[name] = value
	}
	contract := a.newContract(client, title, fields)
	a.resolve(a.owner, contract, "sign", url.Values{"names": {"Ana"}}).AssertProp("status", "Signature registered.")

	return contract
}

// workday is 9 in the morning of a day of work, some days after today or a little later.
func workday(t *testing.T, days int) time.Time {
	t.Helper()
	day := time.Now().UTC().AddDate(0, 0, days)
	for day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		day = day.AddDate(0, 0, 1)
	}

	return moment(day.Format(time.DateOnly), "12:00")
}

func TestTheRulesOfContractsStartOnTheirOwn(t *testing.T) {
	a := newContractTeam(t)
	a.allow("Team member", "core.parties.read", "contracts.read")
	bia := a.limited("bia", "all")
	client := a.newClient(a.owner, "Aurora")
	now := workday(t, 0)
	in := func(days int) string { return now.AddDate(0, 0, days).Format(time.DateOnly) }
	owner := url.Values{"owner": {a.member("bia")}}
	with := func(more url.Values) url.Values {
		all := url.Values{"owner": owner["owner"]}
		for name, value := range more {
			all[name] = value
		}

		return all
	}
	a.lasting(client, "Ending", in(-200), in(50), owner)
	a.lasting(client, "Far", in(-200), in(200), owner)
	a.lasting(client, "Renews", in(-200), in(40), with(url.Values{"at_end": {"renew"}, "notice_days": {"30"}}))
	a.lasting(client, "Over", in(-200), in(-3), owner)
	rising := a.lasting(client, "Rises", in(-350), in(400), with(url.Values{"adjust": {"index"}, "adjust_name": {"IPCA"}, "adjust_months": {"12"}}))
	a.newContract(client, "Draft", owner)

	// Nobody touched a rule, and the four about dates that cost money already run, once.
	a.agenda(now)
	a.agenda(now.Add(time.Hour))
	want := []string{"adjust 1: Rises", "ending 1: Ending", "notice 1: Renews", "over 1: Over"}
	assert := func(browser *laraveltest.Client, want ...string) {
		t.Helper()
		got := a.ruled(browser)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	assert(bia, want...)
	assert(a.owner) // Only who answers for the contract, until the agency says otherwise.
	if one := a.rule(ruleAdjust); !one.Enabled || one.Settings.Days != 30 || one.Settings.Repeat != automations.Weekly || a.rule(ruleNotice).Settings.Repeat != automations.Once {
		t.Errorf("the rule is %+v", one)
	}

	// A week later it says the same again, except the one that tells once. An adjustment that somebody dismissed is over.
	a.resolve(a.owner, rising, "skip", url.Values{"why": {"client"}})
	a.agenda(workday(t, 9))
	assert(bia, "adjust 1: Rises", "ending 1: Ending", "ending 1: Ending", "notice 1: Renews", "over 1: Over", "over 1: Over")

	// The owners hear when the agency wants, and a rule that somebody turned off stays off.
	a.turn(ruleEnding, false)
	a.choose(ruleOver, func(s *automations.Settings) { s.To = []string{sdk.RuleOwners} })
	a.agenda(workday(t, 18))
	assert(a.owner, "over 1: Over")
	assert(bia, "adjust 1: Rises", "ending 1: Ending", "ending 1: Ending", "notice 1: Renews", "over 1: Over", "over 1: Over")

	// Those that start off find what stopped.
	a.turn(ruleIdle, true)
	a.turn(ruleNoPDF, true)
	a.agenda(workday(t, 20))
	got := a.ruled(bia)
	if !slices.Contains(got, "idle 1: Draft") || !slices.Contains(got, "no_pdf 5: Ending, Far, Renews, Over, Rises") && !slices.ContainsFunc(got, func(one string) bool { return one[:8] == "no_pdf 5" }) {
		t.Errorf("got %q", got)
	}
}

// The server dies in the middle of the first run of a rule that nobody turned on. Nothing is lost, and nothing goes twice.
func TestACrashInARuleOfContractsNeitherLosesNorRepeats(t *testing.T) {
	for _, table := range []string{"core.automations", "core.notifications", "core.automation_marks", "core.automation_runs"} {
		t.Run(table, func(t *testing.T) {
			a := newContractTeam(t)
			client := a.newClient(a.owner, "Aurora")
			when := workday(t, 0)
			in := func(days int) string { return when.AddDate(0, 0, days).Format(time.DateOnly) }
			a.lasting(client, "One", in(-200), in(20), nil)
			a.lasting(client, "Two", in(-200), in(30), nil)

			stop := a.crashOn(table)
			if err := automations.Run(t.Context(), a.app(), registry(), when); err == nil {
				t.Fatal("the server did not die")
			}
			stop()
			a.assertRuled(a.owner) // Half of a run does not exist.

			app, done := a.app(), make(chan error)
			for range 6 {
				go func() { done <- automations.Run(t.Context(), app, registry(), when.Add(6*time.Minute)) }()
			}
			for range 6 {
				if err := <-done; err != nil {
					t.Error(err)
				}
			}
			a.assertRuled(a.owner, "ending 2: One, Two")
			if runs := a.runs(ruleEnding); len(runs) != 1 || runs[0].Failed || len(runs[0].Told) != 1 {
				t.Errorf("got the history %+v", runs)
			}
			a.agenda(when.Add(time.Hour))
			a.assertRuled(a.owner, "ending 2: One, Two")
		})
	}
}
