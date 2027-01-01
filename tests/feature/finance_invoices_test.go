package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const invoicesPath = "/app/finance-invoices"

// billed is an invoice of last month, which is due on day 10 of it, unless more says something else.
func billed(client, account, title, amount string, more url.Values) url.Values {
	fields := url.Values{
		"client": {idIn(client)}, "title": {title}, "account": {idIn(account)}, "amount": {amount}, "category": {"retainers"}, "belongs": {monthBack(1, 1)},
		"charges": {"work"}, "theirs_category": {"client-ads"}, "due_on": {monthBack(1, 10)}, "parts": {"1"},
	}
	for name, value := range more {
		fields[name] = value
	}

	return fields
}

func (a *agencyTeam) newInvoice(browser *laraveltest.Client, fields url.Values) string {
	a.t.Helper()
	id := a.form(browser, http.MethodPost, invoicesPath, fields).AssertPropCount("errors", 0).AssertInertia("Record").Prop[string]("id")

	return invoicesPath + "/" + id
}

// invoices are the rows of a list, such as "Site 95000 is_open".
func (a *agencyTeam) invoices(browser *laraveltest.Client, query string) string {
	a.t.Helper()
	all := []string{}
	for _, row := range a.open(browser, invoicesPath+query).AssertOK().Prop[[]sdk.Row]("list.rows") {
		all = append(all, fmt.Sprintf("%s %d %s", row.Title, row.Cells[0].Number, strings.TrimPrefix(row.Cells[2].Label, "finance.invoice.")))
	}

	return strings.Join(all, ", ")
}

// getsPaid registers a payment that has to be right.
func (a *agencyTeam) getsPaid(invoice, day, amount string, more url.Values) {
	a.t.Helper()
	fields := url.Values{"day": {day}, "amount": {amount}, "rest": {""}, "who": {""}}
	for name, value := range more {
		fields[name] = value
	}
	a.resolve(a.owner, invoice, "receive", fields).AssertPropCount("errors", 0)
}

// foot is the account of an invoice, from its total on.
func (a *agencyTeam) foot(invoice string) string {
	a.t.Helper()
	all := []string{}
	for _, one := range a.open(a.owner, invoice).AssertOK().Prop[[]sdk.Fact]("record.panels.0.table.foot") {
		all = append(all, fmt.Sprintf("%s %d", strings.TrimPrefix(one.Label, "finance.invoice."), one.Cell.Number))
	}

	return strings.Join(all, ", ")
}

func (a *agencyTeam) profit(month string) int64 {
	a.t.Helper()
	lines := a.finances(a.owner, url.Values{"month": {month}}).Statements[0].Lines

	return lines[len(lines)-1].Amount
}

func TestAnInvoiceFromTheStartToTheMoney(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	sol := a.newClient(a.owner, "Padaria Sol")
	month := monthBack(1, 1)[:7]

	// It counts for the profit of its month, and as money to receive, which is late and so not in what the agency expects to have.
	site := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", nil))
	assertText(t, "to receive", totalsOf(a.finances(a.owner, nil)), "100000 100000 0 100000")
	if got := a.profit(month); got != 100000 {
		t.Errorf("the profit is %d", got)
	}
	assertText(t, "late", a.invoices(a.owner, "?tab=late"), "Site 100000 is_late")
	assertText(t, "the first number", a.open(a.owner, site).Prop[string]("record.code"), "Invoice 1")

	// The bank kept 50: nobody pays that again, and it is an expense of the month of the work.
	missing := a.resolve(a.owner, site, "receive", url.Values{"day": {monthBack(1, 15)}, "amount": {"950"}})
	a.refuses(missing, "rest", "did not arrive")
	seen, _ := a.looks(a.owner, site+"/asks/receive/look", url.Values{"day": {monthBack(1, 15)}, "account": {idIn(itau)}, "amount": {"950"}, "rest": {"kept"}, "who": {"fee"}})
	if seen.Blocked || len(seen.Notes) != 2 {
		t.Errorf("before the payment it says %+v", seen)
	}
	a.getsPaid(site, monthBack(1, 15), "950", url.Values{"rest": {"kept"}, "who": {"fee"}})
	a.assertBalances("Itaú 195000 BRL")
	assertText(t, "after the fee", totalsOf(a.finances(a.owner, nil)), "195000 0 0 195000")
	if got := a.profit(month); got != 95000 {
		t.Errorf("after the fee the profit is %d", got)
	}
	assertText(t, "paid", a.invoices(a.owner, "?tab=paid"), "Site 100000 is_paid")
	assertText(t, "the account of the invoice", a.foot(site), "total 100000, received 95000, fee_kept 5000")
	a.open(a.owner, site+"/asks/receive").AssertNotFound()
	a.open(a.owner, site+"/asks/void").AssertNotFound()

	// A mistake goes back to what there was.
	a.resolve(a.owner, site, "unreceive", nil).AssertPropCount("errors", 0)
	a.assertBalances("Itaú 100000 BRL")
	assertText(t, "after the mistake", totalsOf(a.finances(a.owner, nil)), "100000 100000 0 100000")

	// A client that pays more is a question for the person.
	a.refuses(a.resolve(a.owner, site, "receive", url.Values{"day": {monthBack(1, 9)}, "amount": {"1000.01"}, "rest": {""}}), "amount", "more than what the client owed")

	// Two clicks are one payment.
	twice := url.Values{}
	for _, field := range a.asked(a.owner, site, "receive").Fields {
		twice[field.Name] = field.Value
	}
	twice.Set("day", monthBack(1, 9))
	twice.Set("amount", "400")
	twice.Set("rest", "open")
	a.form(a.owner, http.MethodPost, site+"/asks/receive", twice).AssertPropCount("errors", 0)
	a.refuses(a.form(a.owner, http.MethodPost, site+"/asks/receive", twice), "seen", "changed this invoice")
	a.assertBalances("Itaú 140000 BRL")
	assertText(t, "the rest", a.foot(site), "total 100000, received 40000, left 60000")
}

func TestATaxThatTheClientWithholds(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol := a.newClient(a.owner, "Padaria Sol")
	month := monthBack(1, 1)[:7]
	today := time.Now().UTC().Format(time.DateOnly)
	first := a.newInvoice(a.owner, billed(sol, itau, "Janeiro", "1000", url.Values{"due_on": {today}}))
	second := a.newInvoice(a.owner, billed(sol, itau, "Fevereiro", "2000", url.Values{"due_on": {today}, "theirs": {"500"}}))

	// Nobody knew, until less arrived. The others of the client learn it.
	a.getsPaid(first, monthBack(1, 9), "953.50", url.Values{"rest": {"kept"}, "who": {"tax"}, "keep": {"1"}})
	assertText(t, "to receive", a.invoices(a.owner, ""), "Fevereiro 240700 is_open")
	assertText(t, "the second", a.foot(second), "total 250000, left 250000, will_hold -9300, to_come 240700")
	assertText(t, "the finances", totalsOf(a.finances(a.owner, nil)), "95350 240700 0 336050")
	if got := a.profit(month); got != 300000-4650-9300 {
		t.Errorf("the profit is %d", got)
	}
	for _, field := range a.open(a.owner, invoicesPath+"/new?client="+idIn(sol)).AssertInertia("RecordForm").Prop[[]sdk.Field]("fields") {
		if field.Name == "withheld" && field.Value[0] != "4.65" {
			t.Errorf("the next one expects %v", field.Value)
		}
	}

	// What was expected arrives, and the profit stays. The money of the client is no revenue.
	a.resolve(a.owner, second, "receive", nil).AssertPropCount("errors", 0)
	a.assertBalances("Itaú 336050 BRL")
	assertText(t, "at the end", totalsOf(a.finances(a.owner, nil)), "336050 0 0 336050")
	if got := a.profit(month); got != 300000-4650-9300 {
		t.Errorf("at the end the profit is %d", got)
	}

	// Both at once.
	third := a.newInvoice(a.owner, billed(sol, itau, "Março", "100", nil))
	kept := url.Values{"day": {monthBack(1, 9)}, "amount": {"90"}, "rest": {"kept"}, "who": {"both"}, "tax": {"10"}}
	a.refuses(a.resolve(a.owner, third, "receive", kept), "tax", "how much of the")
	kept.Set("tax", "4.65")
	a.resolve(a.owner, third, "receive", kept).AssertPropCount("errors", 0)
	assertText(t, "both", a.foot(third), "total 10000, received 9000, tax_held 465, fee_kept 535")
}

func TestAClientThatPaysLateOrLess(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol := a.newClient(a.owner, "Padaria Sol")
	month := monthBack(2, 1)[:7]
	due := monthBack(2, 5)
	after := func(days int) string {
		day, _ := time.Parse(time.DateOnly, due)

		return day.AddDate(0, 0, days).Format(time.DateOnly)
	}
	late := url.Values{"due_on": {due}, "belongs": {monthBack(2, 1)}, "fine": {"2"}, "interest": {"1"}}
	one := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", late))

	// 2% once, and 1% a month for 15 days.
	_, shifts := a.looks(a.owner, one+"/asks/receive/look", url.Values{"day": {after(15)}, "account": {idIn(itau)}, "amount": {"1025"}})
	assertText(t, "what it would do", strings.Join(shifts, ", "), "finance.invoice.left - 100000, finance.invoice.extra_fine - 2000, finance.invoice.extra_interest - 500, finance.invoice.owed_then - 102500")
	a.getsPaid(one, after(15), "525", url.Values{"rest": {"open"}})
	assertText(t, "a part", a.foot(one), "total 100000, received 52500, received_late -2500, left 50000")
	// The fine does not come again, and the interest counts from the last payment, on what is left.
	a.getsPaid(one, after(21), "501", nil)
	assertText(t, "the rest", a.foot(one), "total 100000, received 102600, received_late -2600")
	if got := a.profit(month) + a.profit(monthBack(1, 1)[:7]); got != 102600 {
		t.Errorf("the profit of the two months is %d", got)
	}

	// Forgiving is only about the work, and it lowers the revenue.
	two := a.newInvoice(a.owner, billed(sol, itau, "Anúncios", "100", url.Values{"theirs": {"300"}}))
	a.refuses(a.resolve(a.owner, two, "receive", url.Values{"day": {monthBack(1, 9)}, "amount": {"290"}, "rest": {"forgiven"}}), "rest", "client's money")
	before := a.profit(monthBack(1, 1)[:7])
	a.getsPaid(two, monthBack(1, 9), "380", url.Values{"rest": {"forgiven"}})
	assertText(t, "forgiven", a.foot(two), "total 40000, received 38000, forgiven 2000")
	if got := before - a.profit(monthBack(1, 1)[:7]); got != 2000 {
		t.Errorf("forgiving took %d from the profit", got)
	}

	// A discount, a new date, and the number of the tax invoice.
	three := a.newInvoice(a.owner, billed(sol, itau, "Blog", "100", late))
	a.refuses(a.resolve(a.owner, three, "credit", url.Values{"amount": {"100"}, "reason": {"x"}}), "amount", "Cancel the invoice")
	a.refuses(a.resolve(a.owner, three, "credit", url.Values{"amount": {"101"}, "reason": {"x"}}), "amount", "at most")
	a.resolve(a.owner, three, "credit", url.Values{"amount": {"30"}, "reason": {"Atrasamos a entrega"}}).AssertPropCount("errors", 0)
	a.resolve(a.owner, three, "due", url.Values{"due_on": {"2099-01-05"}}).AssertPropCount("errors", 0)
	a.resolve(a.owner, three, "fiscal", url.Values{"fiscal": {"NF 77"}}).AssertPropCount("errors", 0)
	assertText(t, "to receive", a.invoices(a.owner, ""), "Blog 7000 is_open")
	if body := a.open(a.owner, three+"?tab=activity").Body; !strings.Contains(body, "Atrasamos a entrega") || !strings.Contains(body, "NF 77") {
		t.Error("the history does not say why")
	}
	a.finances(a.owner, url.Values{"month": {month}})

	// Cancelled, it keeps its number and counts for nothing.
	a.resolve(a.owner, three, "void", url.Values{"reason": {"O cliente desistiu"}}).AssertPropCount("errors", 0)
	assertText(t, "all of them", a.invoices(a.owner, "?tab=all&search=Blog"), "Blog 7000 is_void")
	assertText(t, "the money", totalsOf(a.finances(a.owner, nil)), "140600 0 0 140600")
	a.open(a.owner, three+"/edit").AssertNotFound()
	for _, name := range []string{"receive", "credit", "fiscal", "due", "void"} {
		a.open(a.owner, three+"/asks/"+name).AssertNotFound()
	}
}

func TestTheInstallmentsAndTheEntriesOfAnInvoice(t *testing.T) {
	a := newFinanceTeam(t)
	itau, wise := a.newAccount("Itaú", "0 BRL"), a.newAccount("Wise", "0 USD")
	sol := a.newClient(a.owner, "Padaria Sol")
	first := a.newInvoice(a.owner, billed(sol, itau, "Campanha", "100", url.Values{"parts": {"3"}, "due_on": {"2099-01-31"}, "withheld": {"10"}}))
	days := []string{}
	for _, row := range a.open(a.owner, invoicesPath).Prop[[]sdk.Row]("list.rows") {
		days = append(days, fmt.Sprintf("%s: %s %d %s", row.Within, row.Title, row.Cells[0].Number, row.Cells[1].Text))
	}
	assertText(t, "the installments", strings.Join(days, "; "), "Invoice 1: Campanha, 1 of 3 3001 2099-01-31; Invoice 2: Campanha, 2 of 3 3000 2099-02-28; Invoice 3: Campanha, 3 of 3 3000 2099-03-31")

	// Its entries change only with it.
	var ids []string
	for _, row := range a.open(a.owner, financePath+"?search=Campanha%2C+1").Prop[[]sdk.Row]("list.rows") {
		ids = append(ids, financePath+"/"+row.ID)
	}
	if len(ids) != 2 {
		t.Fatalf("the invoice has %d entries", len(ids))
	}
	for _, entry := range ids {
		a.open(a.owner, entry).AssertOK().AssertProp("record.banners.0.turns.0.href", first)
		a.open(a.owner, entry+"/edit").AssertNotFound()
		a.open(a.owner, entry+"/asks/settle").AssertNotFound()
		a.form(a.owner, http.MethodPut, entry, spent(itau, "x", "1", "rent", nil)).AssertNotFound()
		a.remove(a.owner, entry)
	}
	a.bulk(a.owner, financePath, "settle", ids, url.Values{"paid_on": {monthBack(1, 1)}}, nil)
	a.bulk(a.owner, financePath, "delete", ids, nil, map[string]any{"confirm": 2})
	assertText(t, "after all of that", totalsOf(a.finances(a.owner, nil)), "0 9001 0 9001")

	// The form changes everything until money arrives, and then what does not change what was paid.
	fields := billed(sol, itau, "Outro nome", "200", url.Values{"withheld": {""}})
	a.form(a.owner, http.MethodPut, first, fields).AssertPropCount("errors", 0)
	assertText(t, "edited", a.foot(first), "total 20000, left 20000")
	if errors := a.form(a.owner, http.MethodPut, first, billed(sol, wise, "Outro nome", "200", nil)).Prop[map[string]string]("errors"); len(errors) == 0 {
		t.Error("the invoice changed its currency")
	}
	a.getsPaid(first, monthBack(1, 9), "50", url.Values{"rest": {"open"}})
	a.form(a.owner, http.MethodPut, first, billed(sol, itau, "Mais um nome", "999", nil)).AssertPropCount("errors", 0)
	assertText(t, "edited after a payment", a.foot(first), "total 20000, received 5000, left 15000")
	if got := a.entries(a.owner, financePath+"?search=Mais+um"); got != "Mais um nome 15000 BRL, Mais um nome 5000 BRL" {
		t.Errorf("its entries are %q", got)
	}

	// An account with invoices stays.
	if a.remove(a.owner, itau); a.open(a.owner, itau).AssertOK().Prop[string]("id") != idIn(itau) {
		t.Error("the account went away")
	}
	for name, wrong := range map[string]url.Values{
		"without a client": {"client": {""}}, "without an amount": {"amount": {"0"}}, "with too much tax": {"withheld": {"100"}}, "with too many installments": {"amount": {"0.02"}, "parts": {"3"}},
		"with a part that is not revenue": {"category": {"rent"}},
	} {
		if errors := a.form(a.owner, http.MethodPost, invoicesPath, billed(sol, itau, "x", "10", wrong)).Prop[map[string]string]("errors"); len(errors) == 0 {
			t.Errorf("%s, it was saved", name)
		}
	}
}

func TestWhoSeesTheInvoices(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	mine, other := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Oficina Lua")
	a.newInvoice(a.owner, billed(mine, itau, "Site do Sol", "100", nil))
	hidden := a.newInvoice(a.owner, billed(other, itau, "Site da Lua", "9876", nil))
	a.join("bia", "Team member")
	bia := a.client.NewBrowser()
	signIn(bia, a.domain, a.email("bia"), newPassword).AssertInertia("Home")
	a.open(bia, invoicesPath).AssertNotFound()

	a.allowMembers("core.parties.read", "finance.read")
	a.put(a.owner, mine+"/team", url.Values{"team[]": {a.member("bia")}})
	for _, path := range []string{invoicesPath + "?tab=all", invoicesPath + "?tab=all&search=Lua", "/app/search?q=Site", financePath, invoicesPath + "/ids?tab=all"} {
		if body := a.open(bia, path).AssertOK().Body; strings.Contains(body, "Oficina Lua") || strings.Contains(body, "Site da Lua") || strings.Contains(body, "9876") || strings.Contains(body, idIn(hidden)) {
			t.Errorf("%s says something of another client", path)
		}
	}
	assertText(t, "the list of a member", a.invoices(bia, "?tab=all"), "Site do Sol 10000 is_late")
	a.open(bia, hidden).AssertNotFound()
	a.open(bia, invoicesPath+"/new").AssertNotFound()
	a.open(bia, hidden+"/asks/receive").AssertNotFound()

	// Who writes them has the next number, also without seeing the others.
	a.allowMembers("core.parties.read", "finance.read", "finance.write")
	third := a.newInvoice(bia, billed(mine, itau, "Blog do Sol", "50", nil))
	assertText(t, "the number", a.open(bia, third).Prop[string]("record.code"), "Invoice 3")
	a.open(bia, third+"/asks/void").AssertNotFound() // It asks for another permission.
	a.open(bia, hidden+"/asks/receive").AssertNotFound()
	for _, form := range []string{invoicesPath, financePath} {
		if body := a.open(bia, form+"/new?client="+idIn(other)).AssertOK().Body; strings.Contains(body, "Oficina Lua") {
			t.Errorf("the form of %s says the name of another client", form)
		}
	}
	if errors := a.form(bia, http.MethodPost, invoicesPath, billed(other, itau, "x", "1", nil)).Prop[map[string]string]("errors"); len(errors) == 0 {
		t.Error("someone wrote an invoice of a client that they do not see")
	}
}

func TestTheDiscountForWhoPaysOnTime(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	client := a.newClient(a.owner, "Padaria Sol")
	due, month := monthBack(1, 10), monthBack(1, 1)[:7]
	bill := func(title string, more url.Values) string {
		more["discount"] = []string{"5"}

		return a.newInvoice(a.owner, billed(client, itau, title, "1000", more))
	}
	early := url.Values{"rest": {"early"}}

	// The discount is over the work only, and the profit has what the agency receives for it.
	site := bill("Site", url.Values{"theirs": {"200"}})
	profit := a.profit(month)
	a.getsPaid(site, due, "1150", early)
	assertText(t, "paid on time", a.foot(site), "total 120000, received 115000, discounted 5000")
	if got := a.profit(month); got != profit-5000 {
		t.Errorf("the profit went from %d to %d", profit, got)
	}

	// With the tax that the client withholds.
	held := bill("Social", url.Values{"withheld": {"3"}})
	a.getsPaid(held, due, "920", early)
	assertText(t, "with a tax", a.foot(held), "total 100000, received 92000, tax_held 3000, discounted 5000")

	// Not after the due date, nor for another amount.
	late := bill("Logo", url.Values{})
	for day, amount := range map[string]string{monthBack(1, 11): "950", due: "960", monthBack(1, 9): "940"} {
		a.resolve(a.owner, late, "receive", url.Values{"day": {day}, "amount": {amount}, "rest": {"early"}, "who": {""}}).AssertPropCount("errors", 1)
	}
	assertText(t, "what is still owed", a.invoices(a.owner, "?tab=late"), "Logo 100000 is_late")
}

func TestTheStatementKnowsTheDiscount(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	due := monthBack(1, 10)
	for name, withheld := range map[string]string{"Padaria Sol": "", "Oficina Lua": "3", "Clinica Mar": "5"} {
		a.newInvoice(a.owner, billed(a.newClient(a.owner, name), itau, "Social", "1000", url.Values{"discount": {"5"}, "withheld": {withheld}}))
	}
	// For the last one, 50 may be the discount or the tax, and only a person knows.
	file := moved(itau, due+" 95000 PIX PADARIA SOL", due+" 92000 PIX OFICINA LUA", due+" 95000 PIX CLINICA MAR")
	reading, _ := a.compared(a.owner, file)
	for n, want := range []string{"finance.statement.why_invoice_early", "finance.statement.why_invoice_early", "finance.statement.why_owes"} {
		if why := reading.Lines[n].Why; why == nil || why.Key != want {
			t.Errorf("line %d says %+v, want %s", n, why, want)
		}
	}
	assertText(t, "the choices of the last one", choicesOf(reading.Lines[2]), "invoice 5000, invoice 5000, owing 5000, early 5000, fee 5000, tax 5000")
	_, said := a.brought(a.owner, file, map[int]string{0: reading.Lines[0].Answer, 1: reading.Lines[1].Answer, 2: reading.Lines[2].Options[3].Value})
	assertText(t, "what it did", said, "paid 3")
	a.assertBalances("Itaú 282000 BRL")
	assertText(t, "nobody owes", a.invoices(a.owner, "?tab=late"), "")
}
