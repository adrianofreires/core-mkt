package feature_test

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/workdays"
	"github.com/adrianofreires/core-mkt/sdk"
)

const chooseHolidayPath = holidaysPath + "/country/brazil"

func (a *agencyTeam) choosesHoliday(browser *laraveltest.Client, key string, year int, rests bool) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(browser, holidaysPath, http.MethodPut, chooseHolidayPath, map[string]any{"key": key, "year": year, "rests": rests})
}

func TestTheHolidaysOfACountry(t *testing.T) {
	a := newProjectTeam(t)
	task := a.newTask(a.owner, "Texto", nil)
	next := time.Now().UTC().Year() + 1
	date := func(day string) string { return strconv.Itoa(next) + "-" + day }
	// nameOn is the holiday of a date in what every count of days uses.
	nameOn := func(date string) string {
		t.Helper()
		if one := a.open(a.owner, task).Prop[sdk.WorkCalendar]("workdays").HolidayOn(date); one != nil {
			return one.Name
		}

		return ""
	}
	expect := func(why, date, want string) {
		t.Helper()
		if got := nameOn(date); got != want {
			t.Errorf("%s: %s is %q, want %q", why, date, got, want)
		}
	}
	packs := func() []modules.PackHolidays {
		t.Helper()

		return a.open(a.owner, holidaysPath).Prop[[]modules.PackHolidays]("packs")
	}

	a.holiday("Nosso Natal", date("12-25"), "", false)
	expect("without the module", date("04-21"), "")
	if got := packs(); len(got) != 0 {
		t.Errorf("without the module there is %+v", got)
	}
	a.choosesHoliday(a.owner, "tiradentes", 0, false).AssertNotFound()

	activation(a.owner, a.domain, "brazil", true)
	expect("with the module", date("04-21"), "Tiradentes")
	expect("the name that somebody typed", date("12-25"), "Nosso Natal")
	expect("an optional one starts off", date("12-24"), "")
	got := packs()
	if len(got) != 1 || got[0].Module != "brazil" || len(got[0].Optional) != 6 || len(got[0].Working) != 0 {
		t.Fatalf("got %+v", got)
	}
	if !slices.Contains(got[0].Days, modules.PackDay{Key: "tiradentes", From: date("04-21"), To: date("04-21")}) {
		t.Errorf("the page has %+v", got[0].Days)
	}
	// Nothing is copied, so there is nothing to clean or to repeat.
	if kept := a.open(a.owner, holidaysPath).Prop[[]workdays.Holiday]("holidays"); len(kept) != 1 {
		t.Errorf("the list of the agency has %+v", kept)
	}

	const saved = "The holidays were saved."
	a.choosesHoliday(a.owner, "christmas_eve", 0, true).AssertProp("status", saved)
	a.choosesHoliday(a.owner, "tiradentes", next, false).AssertProp("status", saved)
	a.choosesHoliday(a.owner, "independence", 0, false).AssertProp("status", saved)
	expect("turned on", date("12-24"), "Christmas Eve")
	expect("off in one year", date("04-21"), "")
	expect("on in the other", strconv.Itoa(next+1)+"-04-21", "Tiradentes")
	expect("off in every year", date("09-07"), "")
	if got := packs()[0].Working; !slices.Equal(got, []modules.WorkingDay{{Key: "tiradentes", Year: next}, {Key: "independence"}}) {
		t.Errorf("the agency works on %+v", got)
	}

	// Turning an optional one off and on again forgets the year in which the agency worked.
	a.choosesHoliday(a.owner, "christmas_eve", next, false).AssertProp("status", saved)
	expect("an optional one off in one year", date("12-24"), "")
	a.choosesHoliday(a.owner, "christmas_eve", 0, false).AssertProp("status", saved)
	a.choosesHoliday(a.owner, "christmas_eve", 0, true).AssertProp("status", saved)
	expect("turned on again", date("12-24"), "Christmas Eve")

	a.choosesHoliday(a.owner, "nothing", 0, false).AssertNotFound()
	a.choosesHoliday(a.owner, "tiradentes", 1500, false).AssertNotFound()
	a.sendFrom(a.owner, holidaysPath, http.MethodPut, holidaysPath+"/country/projects", map[string]any{"key": "tiradentes"}).AssertNotFound()
	a.choosesHoliday(a.joinAndSignIn("bia", "Administrator"), "tiradentes", 0, false).AssertForbidden()

	// The module takes its holidays with it, and brings them back as the agency left them.
	activation(a.owner, a.domain, "brazil", false)
	expect("the module is off", date("11-02"), "")
	expect("what somebody typed stays", date("12-25"), "Nosso Natal")
	activation(a.owner, a.domain, "brazil", true)
	expect("the module is back", date("11-02"), "All Souls' Day")
	expect("and what the agency chose", date("04-21"), "")
	a.choosesHoliday(a.owner, "tiradentes", next, true).AssertProp("status", saved)
	expect("a day off again", date("04-21"), "Tiradentes")
}

func TestTheSummaryRestsOnAHolidayOfTheCountry(t *testing.T) {
	a := newProjectTeam(t)
	activation(a.owner, a.domain, "brazil", true)
	bia := a.limited("bia", "assigned_accounts")
	a.newTask(a.owner, "Atrasada", url.Values{"people": {a.member("bia")}, "due": {"2030-12-20"}})
	a.relay()
	a.clear(bia)
	mornings := func() (count int) {
		for _, one := range a.received(bia) {
			if one.Kind == notices.Morning {
				count++
			}
		}

		return count
	}
	// 25 December 2030 is a Wednesday.
	a.agenda(moment("2030-12-25", "08:01"))
	if got := mornings(); got != 0 {
		t.Fatalf("on Christmas there were %d summaries", got)
	}
	a.agenda(moment("2030-12-26", "08:01"))
	if got := mornings(); got != 1 {
		t.Errorf("after it there were %d", got)
	}
}
