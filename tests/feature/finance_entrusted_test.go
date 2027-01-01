package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const moneyPath = "/app/finance-clients"

// entrusted are the clients of the page, such as "ours Sol 10000BRL 25000BRL -15000BRL".
func (a *agencyTeam) entrusted(browser *laraveltest.Client) string {
	a.t.Helper()
	all := []string{}
	for _, row := range a.open(browser, moneyPath).AssertOK().Prop[[]sdk.Row]("list.rows") {
		one := row.Group + " " + row.Title
		for _, cell := range row.Cells {
			parts := []string{}
			for _, part := range cell.Worth {
				parts = append(parts, fmt.Sprint(part.Amount, part.Currency))
			}
			one += " " + strings.ReplaceAll(strings.Join(parts, "+"), " ", "")
		}
		all = append(all, one)
	}

	return strings.Join(all, ", ")
}

// has reports that the finances have a tab for the money of the clients.
func (a *agencyTeam) hasMoneyOfClients(browser *laraveltest.Client, path string) bool {
	a.t.Helper()

	return slices.ContainsFunc(a.open(browser, path).AssertOK().Prop[[]struct {
		Path string `json:"path"`
	}]("pages"), func(page struct {
		Path string `json:"path"`
	}) bool {
		return page.Path == moneyPath
	})
}

func (a *agencyTeam) turnsOf(browser *laraveltest.Client, page string) string {
	a.t.Helper()
	names := []string{}
	for _, turn := range a.open(browser, page).Prop[[]sdk.Turn]("record.turns") {
		names = append(names, turn.Ask)
	}

	return strings.TrimSpace(strings.Join(names, " "))
}

func (a *agencyTeam) bannersOf(browser *laraveltest.Client, page string) string {
	a.t.Helper()
	keys := []string{}
	for _, banner := range a.open(browser, page).Prop[[]sdk.Banner]("record.banners") {
		keys = append(keys, strings.TrimPrefix(banner.Key, "finance."))
	}

	return strings.Join(keys, " ")
}

func (a *agencyTeam) reportOf(page string) string {
	a.t.Helper()
	for _, panel := range a.open(a.owner, page).Prop[[]sdk.Panel]("record.panels") {
		if panel.Kind == sdk.PanelCopy {
			return strings.ReplaceAll(panel.Text, "\u00a0", " ")
		}
	}

	return ""
}

// sentBy is money that a client sent for the agency to spend.
func sentBy(client, account, amount string) url.Values {
	return spent(account, "Verba", amount, "", url.Values{"kind": {"in"}, "category_in": {"client-ads"}, "client": {idIn(client)}})
}

func TestTheMoneyOfTheClients(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	sol, lua := a.newClient(a.owner, "Sol"), a.newClient(a.owner, "Lua")
	page := moneyPath + "/" + idIn(sol)

	// An agency that never had this hears of nothing.
	a.newEntry(a.owner, spent(itau, "Empréstimo", "10", "loans", url.Values{"client": {idIn(sol)}}))
	if a.hasMoneyOfClients(a.owner, financePath) || a.hasMoneyOfClients(a.owner, financePath+"/overview") {
		t.Error("the page is there before the first money of a client")
	}
	a.open(a.owner, page).AssertNotFound()

	a.newEntry(a.owner, sentBy(sol, itau, "500"))
	a.newEntry(a.owner, sentBy(lua, itau, "100"))
	a.newEntry(a.owner, spent(itau, "Anúncios da Lua", "250", "client-ads", url.Values{"client": {idIn(lua)}, "supplier": {"Rede"}, "supplier_receipt": {"12"}, "receipt_on": {"agency"}}))
	if !a.hasMoneyOfClients(a.owner, financePath) || !a.hasMoneyOfClients(a.owner, financePath+"/overview") || !a.hasMoneyOfClients(a.owner, moneyPath) {
		t.Error("the page is not in the tabs")
	}
	assertText(t, "the clients", a.entrusted(a.owner), "ours Lua 10000BRL 25000BRL -15000BRL, theirs Sol 50000BRL 0BRL 50000BRL")
	assertText(t, "the one who owes", a.bannersOf(a.owner, moneyPath+"/"+idIn(lua)), "client_money.is_ours client_money.on_agency")

	// What there is to pay starts with whose it is, and nothing else makes it an expense of the agency.
	form := a.open(a.owner, financePath+"/new?list=payables&client="+idIn(sol)).AssertOK().Prop[[]sdk.Field]("fields")
	if form[0].Name != "whose" || form[0].Value[0] != "client" {
		t.Errorf("the form starts with %+v", form[0])
	}
	ads := a.newEntry(a.owner, url.Values{"list": {"payables"}, "whose": {"client"}, "client_theirs": {idIn(sol)}, "category_theirs": {"client-ads"}, "title": {"Anúncios do Sol"}, "account": {idIn(itau)},
		"amount": {"300"}, "paid": {"no"}, "due_on": {inDays(3)}, "receipt_on": {"client"}})
	assertText(t, "the expense", a.bannersOf(a.owner, ads), "entry.waits_out client_money.enough")
	if cell := a.fact(a.owner, ads, "finance.entry.receipt_on"); cell.Label != "finance.entry.receipt_on_client" {
		t.Errorf("the tax invoice is in the name of %+v", cell)
	}
	assertText(t, "what waits", a.bannersOf(a.owner, page), "client_money.is_theirs_planned")
	more := a.newEntry(a.owner, unpaid(itau, "Gráfica", "600", "client-costs", 5, url.Values{"client": {idIn(sol)}}))
	assertText(t, "one that is too much", a.bannersOf(a.owner, more), "entry.waits_out client_money.not_enough")
	a.remove(a.owner, more)
	a.pays(a.owner, ads, url.Values{"account": {idIn(itau)}, "amount": {"300"}})

	// What is left goes back, and only as much as there is.
	assertText(t, "what Sol allows", a.turnsOf(a.owner, page), "give_back keep")
	a.refuses(a.resolve(a.owner, page, "give_back", url.Values{"amount": {"200.01"}}), "amount", "200.00")
	a.resolve(a.owner, page, "give_back", url.Values{"amount": {"50"}}).AssertPropCount("errors", 0)
	profit := func(want string) {
		t.Helper()
		if says := sumLines(a.finances(a.owner, nil).Statements[0]); !strings.HasSuffix(says, " "+want) {
			t.Errorf("the profit is in %q, want %s", says, want)
		}
	}

	// The rest stays with the agency: no account changes, and the profit does.
	a.resolve(a.owner, page, "keep", url.Values{"category": {"other-revenue"}, "why": {"Cláusula 4 <b>"}}).AssertPropCount("errors", 0)
	a.assertBalances("Itaú 99000 BRL")
	assertText(t, "the clients", a.entrusted(a.owner), "ours Lua 10000BRL 25000BRL -15000BRL, even Sol 50000BRL 50000BRL 0BRL")
	profit("15000")
	a.open(a.owner, page).AssertOK()
	a.open(a.owner, page+"/asks/give_back").AssertNotFound()

	// The agency takes on what Lua did not send.
	a.resolve(a.owner, moneyPath+"/"+idIn(lua), "absorb", url.Values{"category": {"production"}, "why": {"Erro nosso"}}).AssertPropCount("errors", 0)
	profit("0")
	a.assertBalances("Itaú 99000 BRL")

	// Both halves go together, and nobody changes one.
	half, _ := a.times(a.owner, "Taken on by the agency")
	if len(half) != 2 {
		t.Fatalf("there are %d halves", len(half))
	}
	a.open(a.owner, half[0]+"/edit").AssertNotFound()
	a.remove(a.owner, half[0])
	a.open(a.owner, half[1]).AssertNotFound()
	profit("15000")
	assertText(t, "the clients", a.entrusted(a.owner), "ours Lua 10000BRL 25000BRL -15000BRL, even Sol 50000BRL 50000BRL 0BRL")
}

// What the client reads starts where everything was last settled, and never has a note of the team.
func TestTheAccountToTheClient(t *testing.T) {
	a := newFinanceTeam(t)
	itau, abroad := a.newAccount("Itaú", "1000 BRL"), a.newAccount("Abroad", "1000 USD")
	sol := a.newClient(a.owner, "Sol")
	day := func(n int) url.Values { return url.Values{"paid_on": {monthBack(1, n)}, "client": {idIn(sol)}} }
	with := func(fields url.Values, n int) url.Values {
		fields.Set("paid_on", monthBack(1, n))

		return fields
	}
	a.newEntry(a.owner, with(sentBy(sol, itau, "100"), 1))
	a.newEntry(a.owner, spent(itau, "Antigo", "100", "client-ads", day(2)))
	a.newEntry(a.owner, with(sentBy(sol, itau, "70"), 3))
	late := day(4)
	late.Set("note", "<p>Segredo</p>")
	a.newEntry(a.owner, spent(itau, "Novo", "50", "client-ads", late))
	a.newEntry(a.owner, spent(abroad, "Ads abroad", "8", "client-ads", day(5)))

	page := moneyPath + "/" + idIn(sol)
	report := a.reportOf(page)
	for _, want := range []string{"Novo: R$ 50.00", "Verba: R$ 70.00", "We still have R$ 20.00 of yours.", "We paid $ 8.00 more than we received."} {
		if !strings.Contains(report, want) {
			t.Errorf("the report lacks %q: %s", want, report)
		}
	}
	for _, never := range []string{"Antigo", "Segredo", "Itaú"} {
		if strings.Contains(report, never) {
			t.Errorf("the report says %q: %s", never, report)
		}
	}
	assertText(t, "two currencies", a.entrusted(a.owner), "ours Sol 17000BRL 15000BRL+800USD 2000BRL+-800USD")
	assertText(t, "what it allows", a.turnsOf(a.owner, page), "give_back keep absorb")
	a.resolve(a.owner, page, "give_back", url.Values{"account": {idIn(itau)}, "amount": {"20"}}).AssertPropCount("errors", 0)
	a.assertBalances("Abroad 99200 USD, Itaú 100000 BRL")
}

// Whoever does not see every balance finds no page, and no word about this money.
func TestWhoSeesTheMoneyOfTheClients(t *testing.T) {
	a := newFinanceTeam(t)
	itau, sol := a.newAccount("Itaú", "1000 BRL"), a.newClient(a.owner, "Sol")
	a.newEntry(a.owner, sentBy(sol, itau, "500"))
	ads := a.newEntry(a.owner, unpaid(itau, "Anúncios", "80", "client-ads", 3, url.Values{"client": {idIn(sol)}}))

	a.allow("Team member", "finance.read", "finance.write")
	bia := a.limited("bia", "all")
	a.open(bia, moneyPath).AssertNotFound()
	a.open(bia, moneyPath+"/"+idIn(sol)).AssertNotFound()
	if a.hasMoneyOfClients(bia, financePath) {
		t.Error("the tab is there")
	}
	assertText(t, "the expense", a.bannersOf(bia, ads), "entry.waits_out")

	a.allow("Team member", "finance.read", "finance.results")
	a.open(bia, moneyPath).AssertOK()
	a.open(bia, moneyPath+"/"+idIn(sol)).AssertPropMissing("record.turns")
	a.form(bia, http.MethodPost, moneyPath+"/"+idIn(sol)+"/asks/keep", url.Values{"amount": {"1"}, "category": {"other-revenue"}, "why": {"x"}}).AssertNotFound()
}
