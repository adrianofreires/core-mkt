package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/sdk"
)

// worksByDay puts the agency where it is day, and working every day, because this test may run at any time.
func (a *agencyTeam) worksByDay() {
	a.t.Helper()
	hour := time.Now().UTC().Hour()
	a.run(`UPDATE core.tenants SET default_timezone = $2, work_days = '{0,1,2,3,4,5,6}' WHERE id = $1`, a.tenant(), fmt.Sprintf("Etc/GMT%+d", hour-min(max(hour, 9), 18)))
}

func (a *agencyTeam) remindsOn(days ...int) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(a.owner, choicesPath, http.MethodPost, choicesPath+"/reminding", map[string]any{"days": append([]int{}, days...)})
}

// today is that of the agency, a number of days from now.
func (a *agencyTeam) dayFrom(days int) string {
	a.t.Helper()

	return a.ask(fmt.Sprintf(`SELECT ((NOW() AT TIME ZONE default_timezone)::date + %d)::text FROM core.tenants LIMIT 1`, days))
}

// daysLater moves everything about the reminders to the past.
func (a *agencyTeam) daysLater(n int) {
	a.t.Helper()
	a.run(`UPDATE mod_finance.entries SET due_on = due_on - $2::int WHERE tenant_id = $1 AND invoice_id IS NOT NULL`, a.tenant(), n)
	a.run(`UPDATE mod_finance.invoices SET due_on = due_on - $2::int, reminded_due = reminded_due - $2::int WHERE tenant_id = $1`, a.tenant(), n)
	a.run(`UPDATE mod_finance.auto_reminders SET set_at = set_at - MAKE_INTERVAL(days => $2), ran_on = ran_on - $2::int WHERE tenant_id = $1`, a.tenant(), n)
	a.run(`UPDATE core.pay_mails SET mailed_at = mailed_at - MAKE_INTERVAL(days => $2) WHERE tenant_id = $1`, a.tenant(), n)
}

// reminds is the round of a day, with the e-mails that leave.
func (a *agencyTeam) reminds() []paylinks.Letter {
	a.t.Helper()
	if err := notices.Agenda(a.t.Context(), a.app(), registry().Behind(openDoor), moment(a.dayFrom(0), "12:00")); err != nil {
		a.t.Fatal(err)
	}

	return a.toPayers(openDoor, time.Now(), nil)
}

const nextReminder = "finance.invoice.remind_next"

func TestRemindersOfInvoices(t *testing.T) {
	a := newFinanceTeam(t, portalIn("on"))
	a.worksByDay()
	itau, sol := a.newAccount("Itaú", "0 BRL"), a.newClient(a.owner, "Padaria Sol")
	due := func(title string, days int) string {
		return a.newInvoice(a.owner, billed(sol, itau, title, "100", url.Values{"due_on": {a.dayFrom(days)}, "fine": {"2"}}))
	}
	nobody := func(why string) {
		t.Helper()
		if sent := a.reminds(); len(sent) != 0 {
			t.Errorf("%s: %+v", why, sent)
		}
	}
	site, blog, old := due("Site", 5), due("Blog", 5), due("Old", -4) // The third day after it was over before anybody turned it on.
	a.paymail(site, "sol@example.com", "")
	a.paymail(old, "sol@example.com", "")
	nobody("it is off")
	if got := a.fact(a.owner, site, nextReminder); got.Kind != "" {
		t.Errorf("the page shows %+v", got)
	}

	// It starts off, with days that only are a suggestion, and takes no others.
	choice := func() sdk.PayReminders {
		t.Helper()

		return a.open(a.owner, choicesPath).AssertOK().Prop[sdk.PayReminders]("reminding")
	}
	if got := choice(); got.On || fmt.Sprint(got.Days) != "[-3 3 7]" {
		t.Errorf("it starts as %+v", got)
	}
	a.remindsOn(-3, 4).AssertStatus(http.StatusNotFound)
	a.remindsOn(3, -3, 3, 0).AssertPropCount("errors", 0)
	if got := choice(); !got.On || fmt.Sprint(got.Days) != "[-3 0 3]" || got.By == "" {
		t.Errorf("got %+v", got)
	}
	assertText(t, "the next one", a.fact(a.owner, site, nextReminder).Text, a.dayFrom(2))
	assertText(t, "of one that nobody sent", a.fact(a.owner, blog, nextReminder).Label, "finance.invoice.remind_unsent")

	// Three days before, and only once.
	nobody("too early")
	a.daysLater(2)
	sent := a.reminds()
	if len(sent) != 1 || sent[0].Title != "Site" || sent[0].Email != "sol@example.com" || sent[0].Template() != messages.InvoiceSoon {
		t.Fatalf("got %+v", sent)
	}
	mail := mails.ToPayer{Letter: sent[0], URL: "https://client.example.com"}.Build(a.client.Context())
	if !strings.Contains(mail.Subject, "is due on") {
		t.Errorf("the subject is %q", mail.Subject)
	}
	a.open(a.payer(sent[0].Path), paylinks.Path).AssertInertia("GuestInvoice").AssertProp("step", "")
	a.open(a.owner, site+"?tab=activity").AssertSee("finance.activity.reminded")
	assertText(t, "the next one", a.fact(a.owner, site, nextReminder).Text, a.dayFrom(3))
	a.run(`UPDATE mod_finance.auto_reminders SET ran_on = NULL WHERE tenant_id = $1`, a.tenant())
	nobody("once")

	// On the day, and after it with the fine.
	a.daysLater(3)
	if sent = a.reminds(); len(sent) != 1 || sent[0].Template() != messages.InvoiceSoon {
		t.Errorf("on the day: %+v", sent)
	}
	a.daysLater(3)
	if sent = a.reminds(); len(sent) != 1 || sent[0].Template() != messages.InvoiceLate || !strings.Contains(sent[0].Amount, "102") {
		t.Errorf("when it is late: %+v", sent)
	}
	assertText(t, "after the last one", a.fact(a.owner, site, nextReminder).Label, "finance.invoice.remind_over")

	// Another due date starts again, unless a person wrote about it just now.
	a.resolve(a.owner, site, "due", url.Values{"due_on": {a.dayFrom(3)}}).AssertPropCount("errors", 0)
	a.paymail(site, "ana@example.com", "")
	a.run(`UPDATE mod_finance.auto_reminders SET ran_on = NULL WHERE tenant_id = $1`, a.tenant())
	nobody("somebody wrote today")
	a.daysLater(3)
	if sent = a.reminds(); len(sent) != 1 || sent[0].Email != "ana@example.com" {
		t.Errorf("the last address: %+v", sent)
	}

	// One that nobody should remind, and back.
	quiet := func(as string) {
		t.Helper()
		a.resolve(a.owner, site, "quiet", url.Values{"as": {as}}).AssertPropCount("errors", 0)
	}
	if got := a.turnsOf(a.owner, site); !strings.Contains(got, "quiet") {
		t.Errorf("the page offers %q", got)
	}
	quiet("on")
	assertText(t, "a quiet one", a.fact(a.owner, site, nextReminder).Label, "finance.invoice.remind_quiet")
	a.daysLater(3)
	nobody("it is quiet")
	quiet("off")
	a.run(`UPDATE mod_finance.auto_reminders SET ran_on = NULL WHERE tenant_id = $1`, a.tenant())

	// The client pays between the round and the e-mail.
	if err := notices.Agenda(t.Context(), a.app(), registry().Behind(openDoor), moment(a.dayFrom(0), "12:00")); err != nil {
		t.Fatal(err)
	}
	a.resolve(a.owner, site, "receive", url.Values{"amount": {"100"}, "rest": {"forgiven"}}).AssertPropCount("errors", 0)
	if sent := a.toPayers(openDoor, time.Now(), nil); len(sent) != 0 {
		t.Errorf("it charges who paid: %+v", sent)
	}

	// A link that somebody stopped, and the day when the agency turns it off.
	a.daysLater(1)
	news := due("News", 3)
	a.paymail(news, "sol@example.com", "")
	a.daysLater(3)
	a.run(`UPDATE core.pay_links SET stopped_at = NOW() WHERE tenant_id = $1 AND record_id = $2`, a.tenant(), idIn(news))
	nobody("the link stopped")
	a.run(`UPDATE core.pay_links SET stopped_at = NULL WHERE tenant_id = $1 AND record_id = $2`, a.tenant(), idIn(news))
	a.remindsOn().AssertPropCount("errors", 0)
	nobody("it is off again")
	if choice().On {
		t.Error("it is still on")
	}

	// What was late before is never sent at once.
	a.remindsOn(3, 7).AssertPropCount("errors", 0)
	nobody("turned on today")
}

// Whoever may not change it finds nothing, and a server without the portal turns nothing on.
func TestWhoChoosesTheReminders(t *testing.T) {
	a := newFinanceTeam(t)
	a.open(a.owner, choicesPath).AssertOK().AssertProp("maySend", false)
	a.remindsOn(3).AssertStatus(http.StatusNotFound)
}

func TestNobodyRemindsWhoPaysAlone(t *testing.T) {
	m := newAutomatic(t)
	m.run(`UPDATE core.tenants SET work_days = '{0,1,2,3,4,5,6}' WHERE id = $1`, m.tenant())
	next := m.next()
	m.due(next, 6)
	if sent := m.works(); len(sent) != 1 || sent[0].Auto != paylinks.AutoTakes {
		t.Fatalf("got %+v", sent)
	}
	m.remindsOn(-3).AssertPropCount("errors", 0)
	m.daysLater(3)
	if sent := m.reminds(); len(sent) != 0 {
		t.Errorf("got %+v", sent)
	}
	assertText(t, "the page", m.fact(m.owner, next, nextReminder).Label, "finance.invoice.remind_automatic")

	// A payment that waits for a person.
	m.run(`UPDATE core.gateway_agreements SET amount = 1 WHERE tenant_id = $1`, m.tenant())
	m.run(`UPDATE core.gateway_payments SET state = 'check', why = 'finance.errors.pay_more' WHERE tenant_id = $1`, m.tenant())
	m.run(`UPDATE core.gateway_charges SET record_id = $2 WHERE tenant_id = $1`, m.tenant(), idIn(next))
	m.run(`UPDATE mod_finance.auto_reminders SET ran_on = NULL WHERE tenant_id = $1`, m.tenant())
	if sent := m.reminds(); len(sent) != 0 {
		t.Errorf("got %+v", sent)
	}
	assertText(t, "the page", m.fact(m.owner, next, nextReminder).Label, "finance.invoice.remind_waits")
}

// Who asked for silence once does not ask every month.
func TestTheNextInvoiceIsQuietToo(t *testing.T) {
	a := newFinanceTeam(t, portalIn("on"))
	a.worksByDay()
	a.remindsOn(3).AssertPropCount("errors", 0)
	a.newMonthly(a.newClient(a.owner, "Padaria Sol"), a.newAccount("Itaú", "0 BRL"), "Social", a.dayFrom(0), nil)
	paths, _ := a.each(a.owner, "Social")
	a.resolve(a.owner, paths[0], "quiet", url.Values{"as": {"on"}}).AssertPropCount("errors", 0)
	a.reminds()
	assertText(t, "the invoices", a.ask(`SELECT COUNT(*) || ' ' || BOOL_AND(quiet) FROM mod_finance.invoices`), "2 true")
}
