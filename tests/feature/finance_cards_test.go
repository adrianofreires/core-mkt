package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// newCard closes on day 25, and its bill is due on day 5 of the next month.
func (a *agencyTeam) newCard(name, bank string) string {
	a.t.Helper()
	id := a.form(a.owner, http.MethodPost, accountsPath, url.Values{"name": {name}, "kind": {"card"}, "closes_day": {"25"}, "due_day": {"5"}, "pays_from": {idIn(bank)}}).AssertPropCount("errors", 0).AssertInertia("Record").Prop[string]("id")

	return accountsPath + "/" + id
}

func bought(card, title, amount, parts, day, category string) url.Values {
	return url.Values{"kind": {"out"}, "title": {title}, "account": {idIn(card)}, "amount": {amount}, "category_out": {category}, "paid_on": {day}, "parts": {parts}}
}

// bills are those of a card, the first one first, as "2026-04-05 -10000 open".
func (a *agencyTeam) bills(browser *laraveltest.Client, card string) (paths []string, says string) {
	a.t.Helper()
	all := []string{}
	for _, row := range a.open(browser, financePath+"?kind=move&account="+idIn(card)).AssertInertia("RecordList").Prop[[]sdk.Row]("list.rows") {
		situation := strings.TrimPrefix(row.Cells[2].Label, "finance.entry.is_")
		all = append([]string{fmt.Sprintf("%s %d %s", row.Cells[1].Text, row.Cells[0].Number, situation)}, all...)
		paths = append([]string{financePath + "/" + row.ID}, paths...)
	}

	return paths, strings.Join(all, ", ")
}

func (a *agencyTeam) pay(bill, day, amount, category, bank string) string {
	a.t.Helper()

	return a.json(a.owner, bill+"/asks/settle", map[string]any{"values": map[string][]string{"paid_on": {day}, "account": {idIn(bank)}, "charged": {amount}, "difference": {category}}, "run": true}).Body
}

func TestTheBillsOfACard(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	card := a.newCard("Cartão", itau)

	monitor := a.newEntry(a.owner, bought(card, "Monitor", "100", "3", "2026-03-10", "equipment"))
	a.newEntry(a.owner, bought(card, "Fontes", "20", "1", "2026-03-26", "software")) // After the closing day.
	paths, says := a.bills(a.owner, card)
	assertText(t, "the bills", says, "2026-04-05 -3334 open_bill, 2026-05-05 -5333 open_bill, 2026-06-05 -3333 open_bill")
	a.assertBalances("Cartão -12000 BRL, Itaú 100000 BRL")
	if cell := a.fact(a.owner, card, "finance.account.owed"); cell.Number != 12000 {
		t.Errorf("the card owes %d", cell.Number)
	}
	children := func(bill string) string {
		all := []string{}
		for _, row := range a.open(a.owner, bill).AssertInertia("Record").Prop[[]sdk.Row]("children.list.rows") {
			all = append(all, fmt.Sprintf("%s %d", row.Title, row.Cells[0].Number))
		}

		return strings.Join(all, ", ")
	}
	assertText(t, "what the second bill has", children(paths[1]), "Fontes -2000, Monitor -3333")

	// Less than what is there needs a person to fix it, and more needs a reason.
	for amount, key := range map[string]string{"33": "bill_less", "40": "bill_difference"} {
		if body := a.pay(paths[0], "2026-04-05", amount, "", itau); !strings.Contains(body, "errors") {
			t.Errorf("%s: %s was paid: %s", key, amount, body)
		}
	}
	a.pay(paths[0], "2026-04-05", "40", "bank-fees", itau)
	_, says = a.bills(a.owner, card)
	assertText(t, "the bills after the first payment", says, "2026-04-05 -4000 paid_bill, 2026-05-05 -5333 open_bill, 2026-06-05 -3333 open_bill")
	a.assertBalances("Cartão -8666 BRL, Itaú 96000 BRL")
	if got := a.entries(a.owner, financePath+"?category=bank-fees"); !strings.Contains(got, "-666 BRL") {
		t.Errorf("the rest is %q", got)
	}

	// What was paid does not change, until somebody says that it was not.
	change := bought(card, "Monitor", "90", "3", "2026-03-10", "equipment")
	change.Set("bill", "2026-04-01")
	if errors := a.form(a.owner, http.MethodPut, monitor, change).Prop[map[string]string]("errors"); len(errors) == 0 {
		t.Error("a purchase of a paid bill changed")
	}
	if errors := a.form(a.owner, http.MethodPost, financePath, bought(card, "Tarde", "5", "1", "2026-03-11", "software")).Prop[map[string]string]("errors"); len(errors) == 0 {
		t.Error("a paid bill got one more purchase")
	}
	a.remove(a.owner, monitor)
	a.remove(a.owner, paths[1])
	a.open(a.owner, monitor).AssertOK()
	a.open(a.owner, paths[1]).AssertOK()
	// Its name and its category are not about the money.
	named := bought(card, "Monitor novo", "100", "3", "2026-03-10", "other-fixed")
	named.Set("bill", "2026-04-01")
	a.form(a.owner, http.MethodPut, monitor, named).AssertPropCount("errors", 0)

	a.form(a.owner, http.MethodPut, paths[0], url.Values{"title": {"Fatura"}, "account": {idIn(itau)}, "paid": {"no"}}).AssertPropCount("errors", 0)
	change.Set("bill", "2026-05-01") // The bank put it in the next one.
	a.form(a.owner, http.MethodPut, monitor, change).AssertPropCount("errors", 0)
	_, says = a.bills(a.owner, card)
	assertText(t, "the bills after the change", says, "2026-04-05 -666 open_bill, 2026-05-05 -5000 open_bill, 2026-06-05 -3000 open_bill, 2026-07-05 -3000 open_bill")

	// Another due day and another bank move only what waits.
	nubank := a.newAccount("Nubank", "0 BRL")
	a.pay(paths[0], "2026-04-05", "6.66", "", itau)
	a.form(a.owner, http.MethodPut, card, url.Values{"name": {"Cartão"}, "kind": {"card"}, "closes_day": {"1"}, "due_day": {"9"}, "pays_from": {idIn(nubank)}}).AssertPropCount("errors", 0)
	_, says = a.bills(a.owner, card)
	assertText(t, "the bills on another day", says, "2026-04-05 -666 paid_bill, 2026-05-09 -5000 open_bill, 2026-06-09 -3000 open_bill, 2026-07-09 -3000 open_bill")
	if got := a.entries(a.owner, financePath+"?tab=open&account="+idIn(nubank)); strings.Count(got, "BRL") != 3 {
		t.Errorf("Nubank pays %q", got)
	}

	a.remove(a.owner, monitor)
	_, says = a.bills(a.owner, card)
	assertText(t, "the bills without the monitor", says, "2026-04-05 -666 paid_bill, 2026-05-09 -2000 open_bill")
	a.remove(a.owner, nubank) // It pays the bills of a card.
	a.open(a.owner, nubank).AssertOK()
}

func TestWhatACardRefuses(t *testing.T) {
	a := newFinanceTeam(t)
	itau, wise := a.newAccount("Itaú", "0 BRL"), a.newAccount("Wise", "0 USD")
	card := a.newCard("Cartão", itau)
	for name, fields := range map[string]url.Values{
		"revenue":           {"kind": {"in"}, "title": {"x"}, "account": {idIn(card)}, "amount": {"1"}, "category_in": {"retainers"}, "paid_on": {"2026-01-01"}, "parts": {"1"}},
		"a transfer to it":  {"kind": {"move"}, "title": {"x"}, "account": {idIn(itau)}, "to": {idIn(card)}, "amount": {"1"}, "paid": {"yes"}, "paid_on": {"2026-01-01"}},
		"a transfer of it":  {"kind": {"move"}, "title": {"x"}, "account": {idIn(card)}, "to": {idIn(itau)}, "amount": {"1"}, "paid_on": {"2026-01-01"}, "parts": {"1"}},
		"in the future":     bought(card, "x", "1", "1", monthBack(-1, 1), "rent"),
		"parts of nothing":  bought(card, "x", "0.02", "3", "2026-01-01", "rent"),
		"too many parts":    bought(card, "x", "100", "99", "2026-01-01", "rent"),
		"without the parts": bought(card, "x", "100", "", "2026-01-01", "rent"),
	} {
		if errors := a.form(a.owner, http.MethodPost, financePath, fields).Prop[map[string]string]("errors"); len(errors) == 0 {
			t.Errorf("%s: it was saved", name)
		}
	}
	entry := a.newEntry(a.owner, bought(card, "Fontes", "20", "1", "2026-03-10", "software"))
	for name, fields := range map[string]url.Values{
		"a bank":           {"name": {"Cartão"}, "kind": {"checking"}, "opened_on": {"2020-01-01"}, "opening": {"0 BRL"}},
		"in dollars":       {"name": {"Cartão"}, "kind": {"card"}, "closes_day": {"25"}, "due_day": {"5"}, "pays_from": {idIn(wise)}},
		"paid by itself":   {"name": {"Cartão"}, "kind": {"card"}, "closes_day": {"25"}, "due_day": {"5"}, "pays_from": {idIn(card)}},
		"due as it closes": {"name": {"Cartão"}, "kind": {"card"}, "closes_day": {"5"}, "due_day": {"5"}, "pays_from": {idIn(itau)}},
	} {
		if errors := a.form(a.owner, http.MethodPut, card, fields).Prop[map[string]string]("errors"); len(errors) == 0 {
			t.Errorf("%s: the card changed", name)
		}
	}
	if errors := a.form(a.owner, http.MethodPut, entry, spent(itau, "Fontes", "20", "software", nil)).Prop[map[string]string]("errors"); len(errors) == 0 {
		t.Error("a purchase left its card")
	}
	if got := a.entries(a.owner, financePath+"?kind=out"); got != "Fontes -2000 BRL" {
		t.Errorf("there are %q", got)
	}
}

// Whoever works with some clients buys with the card without learning of its bills, and nobody finds a salary through one.
func TestWhoSeesTheBillsOfACard(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	card := a.newCard("Cartão", itau)
	mine := a.newClient(a.owner, "Padaria Sol")
	rent := a.newEntry(a.owner, bought(card, "Fontes", "20", "1", "2026-03-10", "software"))
	paths, _ := a.bills(a.owner, card)

	a.join("bia", "Team member")
	bia := a.client.NewBrowser()
	signIn(bia, a.domain, a.email("bia"), newPassword).AssertInertia("Home")
	a.allowMembers("core.parties.read", "finance.read", "finance.write", "finance.delete", "finance.results")
	a.put(a.owner, mine+"/team", url.Values{"team[]": {a.member("bia")}})
	fields := bought(card, "Fotos", "30", "2", "2026-03-10", "production")
	fields.Set("client", idIn(mine))
	photos := a.newEntry(bia, fields)
	if got := a.entries(bia, financePath); got != "Fotos -3000 BRL" {
		t.Errorf("a member sees %q", got)
	}
	a.open(bia, photos).AssertOK()
	a.open(bia, photos+"/edit").AssertOK()
	for _, path := range []string{rent, paths[0], paths[0] + "/edit", paths[0] + "/asks/settle"} {
		a.open(bia, path).AssertNotFound()
	}
	_, says := a.bills(a.owner, card)
	assertText(t, "the bills with both", says, "2026-04-05 -3500 open_bill, 2026-05-05 -1500 open_bill")
	a.remove(bia, photos)
	_, says = a.bills(a.owner, card)
	assertText(t, "the bills without the photos", says, "2026-04-05 -2000 open_bill")

	a.newEntry(a.owner, bought(card, "Vale da Bia", "77", "1", "2026-03-10", "salaries"))
	a.allow("Team member", "finance.read", "finance.write", "finance.delete")
	a.giveAccess(a.owner, a.member("bia"), a.role("Team member"), "all")
	if got := a.entries(bia, financePath); got != "Fontes -2000 BRL" {
		t.Errorf("without salaries, a member sees %q", got)
	}
	a.open(bia, paths[0]).AssertNotFound()
	a.allow("Team member", "finance.read", "finance.write", "finance.results")
	res := a.open(bia, paths[0]).AssertOK().AssertProp("record.hint", "finance.entry.bill_team")
	if strings.Contains(res.Body, "Vale da Bia") {
		t.Error("the bill says a salary")
	}
}

// The two ways of counting the profit differ by the purchases whose bill was not paid in the month, and everything adds up.
func TestTheSummaryWithACard(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	card := a.newCard("Cartão", itau)
	a.newEntry(a.owner, bought(card, "Monitor", "90", "3", monthBack(3, 10), "equipment"))
	a.newEntry(a.owner, bought(card, "Fontes", "20", "1", monthBack(2, 10), "software"))
	a.newEntry(a.owner, bought(card, "Salário", "7", "1", monthBack(2, 11), "salaries"))
	a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", url.Values{"paid_on": {monthBack(1, 10)}}))
	paths, _ := a.bills(a.owner, card)
	a.pay(paths[0], monthBack(2, 5), "30", "", itau)
	a.pay(paths[1], monthBack(1, 5), "57", "", itau)

	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.results")
	for months := range 5 {
		for _, by := range []string{"", "money"} {
			query := url.Values{"month": {monthBack(months, 1)[:7]}, "by": {by}}
			mine, theirs := a.finances(a.owner, query), a.finances(bia, query)
			assertText(t, "the totals", totalsOf(theirs), totalsOf(mine))
			assertText(t, "the profit", sumLines(theirs.Statements[0]), sumLines(mine.Statements[0]))
			if body := a.open(bia, financeSums+"?currency=BRL&"+query.Encode()).Body; strings.Contains(body, "Salário") {
				t.Errorf("month -%d by %q says a salary", months, by)
			}
		}
	}
	last := a.finances(a.owner, url.Values{"month": {monthBack(1, 1)[:7]}, "by": {"money"}})
	assertText(t, "the totals", totalsOf(last), "81300 0 3000 78300")
	assertText(t, "by the money", sumLines(last.Statements[0]), "revenue 0, tax 0, job 0, team 700, fixed 15000, bank 0, result_loss -15700")
	assertText(t, "why", sumLines(*last.Statements[0].Why), "by_work -10000, Monitor -3000, Fontes -2000, Salário -700, by_money -15700")
	assertText(t, "the flow", sumLines(last.Statements[1]), "flow_start 97000, flow_in 0, flow_out 15700, fixed 10000, flow_bills 5700, flow_end 81300")
	if len(last.Waiting) != 1 || *last.Waiting[0].Amount != -3000 {
		t.Errorf("what waits: %+v", last.Waiting)
	}
}
