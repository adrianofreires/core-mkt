package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/internal/core/gateways"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/sdk"
)

// each are the invoices with a word, the first one first, as "Social, janeiro 2090-01-31 10000 open".
func (a *agencyTeam) each(browser *laraveltest.Client, word string) (paths []string, says string) {
	a.t.Helper()
	all := []string{}
	for _, row := range a.open(browser, invoicesPath+"?tab=all&search="+url.QueryEscape(word)).AssertOK().Prop[[]sdk.Row]("list.rows") {
		all = append([]string{fmt.Sprintf("%s %s %d", row.Title, row.Cells[1].Text, row.Cells[0].Number)}, all...)
		paths = append([]string{invoicesPath + "/" + row.ID}, paths...)
	}

	return paths, strings.Join(all, ", ")
}

// newMonthly is an invoice that repeats, whose work is of the month when it is due. The form has only the months near today.
func (a *agencyTeam) newMonthly(client, account, title, due string, more url.Values) string {
	a.t.Helper()
	fields := billed(client, account, title, "100", url.Values{"due_on": {due}, "belongs": {monthBack(0, 1)}, "repeat": {"month"}})
	for name, value := range more {
		fields[name] = value
	}
	path := a.newInvoice(a.owner, fields)
	for _, query := range []string{
		`UPDATE mod_finance.invoices SET belongs_on = date_trunc('month', due_on) WHERE tenant_id = $1 AND id = $2`,
		`UPDATE mod_finance.entries SET belongs_on = date_trunc('month', due_on) WHERE tenant_id = $1 AND invoice_id = $2`,
		`UPDATE mod_finance.invoice_repeats SET lag = 0 WHERE tenant_id = $1 AND invoice_id = $2`,
	} {
		a.run(query, a.tenant(), idIn(path))
	}

	return path
}

func TestAnInvoiceThatRepeats(t *testing.T) {
	a := newFinanceTeam(t)
	itau, sol := a.newAccount("Itaú", "0 BRL"), a.newClient(a.owner, "Padaria Sol")
	a.form(a.owner, http.MethodPost, invoicesPath, billed(sol, itau, "Two at once", "100", url.Values{"repeat": {"month"}, "parts": {"2"}})).AssertPropCount("errors", 1)
	first := a.newMonthly(sol, itau, "Social, January 2090", "2090-01-31", url.Values{"note": {"Only this one"}})
	if cell := a.fact(a.owner, first, "finance.invoice.repeat_next"); cell.Text != "2090-02-28" {
		t.Errorf("the next one is %+v", cell)
	}

	a.agenda(moment("2090-01-30", "12:00"))
	if _, says := a.each(a.owner, "Social"); says != "Social, January 2090 2090-01-31 10000" {
		t.Errorf("too soon: %s", says)
	}
	a.agenda(moment("2090-01-31", "12:00"))
	a.agenda(moment("2090-01-31", "12:01"))
	paths, says := a.each(a.owner, "Social")
	assertText(t, "after January", says, "Social, January 2090 2090-01-31 10000, Social, February 2090 2090-02-28 10000")
	if page := a.open(a.owner, paths[1]).AssertOK(); strings.Contains(page.Body, "Only this one") {
		t.Error("the note went to the next one")
	}
	assertText(t, "the months of the work", a.ask(`SELECT STRING_AGG(belongs_on::text, ' ' ORDER BY number) FROM mod_finance.invoices`), "2090-01-01 2090-02-01")
	if cell := a.fact(a.owner, first, "finance.invoice.repeat_latest"); cell.Href != paths[1] {
		t.Errorf("the first leads to %+v", cell)
	}
	assertText(t, "what the accounts wait for", a.ask(`SELECT COUNT(*)::text || ' ' || SUM(amount)::text FROM mod_finance.entries WHERE title LIKE 'Social%'`), "2 20000")

	// Another amount is for this one and those after it.
	a.form(a.owner, http.MethodPut, paths[1], billed(sol, itau, "Social, February 2090", "120", url.Values{"belongs": {"2090-02-01"}})).AssertPropCount("errors", 0)
	a.agenda(moment("2090-03-31", "12:00")) // The server was off. The client is not late with what did not exist.
	paths, says = a.each(a.owner, "Social")
	assertText(t, "after March", says, "Social, January 2090 2090-01-31 10000, Social, February 2090 2090-02-28 12000, Social, March 2090 2090-03-31 12000, Social, April 2090 2090-04-30 12000")
	if got := a.invoices(a.owner, "?tab=all&repeat=yes"); strings.Count(got, "Social") == 0 {
		t.Errorf("what repeats is %q", got)
	}
	a.setStatus(a.owner, itau, "closed")
	if state := a.open(a.owner, itau).Prop[string]("record.status"); state != "active" {
		t.Error("an account closed with an invoice that repeats")
	}

	// Cancelling the last one asks about the next ones.
	a.resolve(a.owner, paths[3], "void", url.Values{"reason": {"A month off"}, "next": {"go"}}).AssertPropCount("errors", 0)
	a.agenda(moment("2090-04-30", "12:00"))
	paths, says = a.each(a.owner, "Social")
	if !strings.HasSuffix(says, "Social, May 2090 2090-05-31 12000") {
		t.Errorf("after April: %s", says)
	}
	a.resolve(a.owner, paths[4], "repeat", url.Values{"repeat": {"month"}, "repeat_until": {"2090-06-30"}}).AssertPropCount("errors", 0)
	a.agenda(moment("2090-09-30", "12:00"))
	paths, _ = a.each(a.owner, "Social")
	if len(paths) != 6 {
		t.Errorf("want the last one in June, and got %d", len(paths))
	}
	a.resolve(a.owner, paths[5], "repeat", url.Values{"repeat": {"year"}, "repeat_until": {""}}).AssertPropCount("errors", 0)
	a.resolve(a.owner, paths[5], "void", url.Values{"reason": {"They left"}, "next": {"stop"}}).AssertPropCount("errors", 0)
	a.agenda(moment("2095-01-01", "12:00"))
	if paths, _ = a.each(a.owner, "Social"); len(paths) != 6 || a.ask(`SELECT COUNT(*)::text FROM mod_finance.invoice_repeats`) != "0" {
		t.Errorf("it goes on: %d", len(paths))
	}
}

// An old invoice that starts to repeat brings no debts of the past, and a client for whom the agency does not work gets no other one.
func TestAnInvoiceThatStartsToRepeat(t *testing.T) {
	a := newFinanceTeam(t)
	itau, sol := a.newAccount("Itaú", "0 BRL"), a.newClient(a.owner, "Padaria Sol")
	old := a.newInvoice(a.owner, billed(sol, itau, "Site", "100", url.Values{"due_on": {monthBack(5, 10)}}))
	a.resolve(a.owner, old, "repeat", url.Values{"repeat": {"month"}}).AssertPropCount("errors", 0)
	a.agenda(time.Now())
	if paths, says := a.each(a.owner, "Site"); len(paths) > 2 {
		t.Errorf("got %s", says)
	}
	// The next months already count it. Without the portal, nothing may go on its own.
	day := daysFromNow(10)
	a.newInvoice(a.owner, billed(sol, itau, "Care", "100", url.Values{"due_on": {day}, "repeat": {"month"}, "repeat_until": {sdk.AddMonths(day, 2, 0)}}))
	a.assertComing(a.reported(a.owner, url.Values{"view": {"cash"}}), map[string]int64{"Care": 100_00, "Care repeats": 200_00})
	a.sendFrom(a.owner, paymentsPath, http.MethodPost, paymentsPath+"/sending/turn", map[string]any{"on": true}).AssertNotFound()
	a.run(`UPDATE core.parties SET status = 'inactive' WHERE tenant_id = $1 AND id = $2`, a.tenant(), idIn(sol))
	before, _ := a.each(a.owner, "")
	a.agenda(moment("2090-01-31", "12:00"))
	if after, _ := a.each(a.owner, ""); len(after) != len(before) || a.ask(`SELECT COUNT(*)::text FROM mod_finance.invoice_repeats`) != "0" {
		t.Errorf("want %d, and got %d", len(before), len(after))
	}
}

func TestInvoicesThatGoOnTheirOwn(t *testing.T) {
	a := newFinanceTeam(t, portalIn("on"))
	// An e-mail only goes by day, and this test may run at any time.
	hour := time.Now().UTC().Hour()
	a.run(`UPDATE core.tenants SET default_timezone = $2 WHERE id = $1`, a.tenant(), fmt.Sprintf("Etc/GMT%+d", hour-min(max(hour, 9), 18)))
	itau := a.newAccount("Itaú", "0 BRL")
	sol, lua := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Lua")
	a.run(`UPDATE core.parties SET primary_email = 'sol@example.com' WHERE tenant_id = $1 AND id = $2`, a.tenant(), idIn(sol))
	agenda := func(day string) {
		t.Helper()
		if err := notices.Agenda(a.t.Context(), a.app(), registry().Behind(openDoor), moment(day, "12:00")); err != nil {
			t.Fatal(err)
		}
	}
	count := func(day string) int {
		t.Helper()
		agenda(day)

		return len(a.toPayers(openDoor, time.Now(), nil))
	}
	a.newMonthly(sol, itau, "Social", "2090-01-31", nil)
	a.newMonthly(lua, itau, "Ads", "2090-01-31", nil)
	agenda("2090-01-31")
	if got := count("2090-02-20"); got != 0 {
		t.Fatalf("%d e-mails went before anybody turned it on", got)
	}

	desk := func(browser *laraveltest.Client) gateways.Desk {
		t.Helper()

		return a.open(browser, paymentsPath).AssertOK().Prop[gateways.Desk]("desk")
	}
	turn := func(on bool) {
		a.sendFrom(a.owner, paymentsPath, http.MethodPost, paymentsPath+"/sending/turn", map[string]any{"on": on}).AssertPropCount("errors", 0)
	}
	if auto := desk(a.owner).Auto; auto == nil || auto.On {
		t.Errorf("it starts as %+v", auto)
	}
	turn(true)
	if auto := desk(a.owner).Auto; auto == nil || !auto.On || auto.By == "" {
		t.Errorf("got %+v", auto)
	}
	if got := count("2090-02-20"); got != 0 {
		t.Errorf("%d e-mails went about what existed before", got)
	}
	agenda("2090-02-28") // Those of March exist now.
	if got := count("2090-03-20"); got != 0 {
		t.Errorf("%d e-mails went more than ten days before", got)
	}
	agenda("2090-03-21")
	sent := a.toPayers(openDoor, time.Now(), nil)
	if len(sent) != 1 || sent[0].Email != "sol@example.com" || sent[0].Title != "Social" {
		t.Fatalf("got %+v", sent)
	}
	if got := count("2090-03-22"); got != 0 {
		t.Errorf("%d went again", got)
	}
	a.relay()
	if heard := a.received(a.owner); len(heard) != 1 || !strings.Contains(fmt.Sprintf("%+v", heard[0]), "finance.invoice.not_mailed") {
		t.Errorf("want one notice about the client without an e-mail, and got %+v", heard)
	}

	// Somebody sent the next one before.
	agenda("2090-03-31")
	paths, _ := a.each(a.owner, "Social")
	a.paymail(paths[len(paths)-1], "ana@example.com", "")
	if got := count("2090-04-25"); got != 0 {
		t.Errorf("%d went after somebody sent it", got)
	}
	turn(false)
	agenda("2090-04-30")
	if got := count("2090-05-25"); got != 0 {
		t.Errorf("%d went after somebody turned it off", got)
	}

	// The worker itself knows whether the page of an invoice may open.
	turn(true)
	soon := a.newInvoice(a.owner, billed(sol, itau, "Soon", "100", url.Values{"due_on": {time.Now().AddDate(0, 0, 5).Format(time.DateOnly)}}))
	a.run(`UPDATE mod_finance.invoices SET alone = TRUE WHERE tenant_id = $1 AND id = $2`, a.tenant(), idIn(soon))
	if err := a.client.Tick(jobs.AgendaTick); err != nil {
		t.Fatal(err)
	}
	if sent := a.toPayers(openDoor, time.Now(), nil); len(sent) != 1 || sent[0].Title != "Soon" {
		t.Errorf("the worker sent %+v", sent)
	}
}
