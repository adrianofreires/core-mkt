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

// times are the entries with a title, the first one first, as "2090-01-31 -10000 open_out".
func (a *agencyTeam) times(browser *laraveltest.Client, title string) (paths []string, says string) {
	a.t.Helper()
	all := []string{}
	for _, row := range a.open(browser, financePath+"?search="+url.QueryEscape(title)).AssertInertia("RecordList").Prop[[]sdk.Row]("list.rows") {
		all = append([]string{fmt.Sprintf("%s %d %s", row.Cells[1].Text, row.Cells[0].Number, strings.TrimPrefix(row.Cells[2].Label, "finance.entry.is_"))}, all...)
		paths = append([]string{financePath + "/" + row.ID}, paths...)
	}

	return paths, strings.Join(all, ", ")
}

func waits(account, title, amount, category, due string, more url.Values) url.Values {
	fields := spent(account, title, amount, category, url.Values{"paid": {"no"}, "due_on": {due}, "repeat": {"month"}})
	fields.Del("paid_on")
	for name, value := range more {
		fields[name] = value
	}

	return fields
}

func TestAnExpenseThatRepeats(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	first := a.newEntry(a.owner, waits(itau, "Aluguel", "100", "rent", "2090-01-31", url.Values{"note": {"<p>Só de janeiro</p>"}}))
	if cell := a.fact(a.owner, first, "finance.entry.repeat_next"); cell.Text != "2090-02-28" {
		t.Errorf("the next one is %+v", cell)
	}

	a.agenda(moment("2090-01-30", "12:00"))
	if _, says := a.times(a.owner, "Aluguel"); says != "2090-01-31 -10000 open_out" {
		t.Errorf("too soon: %s", says)
	}
	a.agenda(moment("2090-01-31", "12:00"))
	a.agenda(moment("2090-01-31", "12:01"))
	paths, says := a.times(a.owner, "Aluguel")
	assertText(t, "after January", says, "2090-01-31 -10000 open_out, 2090-02-28 -10000 open_out")
	if body := a.open(a.owner, paths[1]).Body; strings.Contains(body, "Só de janeiro") {
		t.Error("the note went to the next one")
	}
	if cell := a.fact(a.owner, first, "finance.entry.repeat_latest"); cell.Href != paths[1] {
		t.Errorf("the first leads to %+v", cell)
	}

	// Another amount is for this one and those after it. Another day is only for this one, until somebody says so.
	page := a.form(a.owner, http.MethodPut, paths[1], waits(itau, "Aluguel", "120", "rent", "2090-02-25", nil)).AssertPropCount("errors", 0)
	if offer := page.Prop[map[string]any]("offer"); !strings.Contains(page.Body, "Only this one moved") || offer["address"] != paths[1]+"/actions/repeat_from" {
		t.Errorf("nobody offered to move the next ones: %v", offer)
	}
	a.agenda(moment("2090-04-15", "12:00")) // The server was off, and the agency owes each month.
	paths, says = a.times(a.owner, "Aluguel")
	assertText(t, "after two months", says, "2090-01-31 -10000 open_out, 2090-02-25 -12000 open_out, 2090-03-31 -12000 open_out, 2090-04-30 -12000 open_out")
	a.form(a.owner, http.MethodPut, paths[3], waits(itau, "Aluguel", "120", "rent", "2090-04-10", nil)).AssertPropCount("errors", 0)
	a.act(a.owner, paths[2], "repeat_from", nil).AssertNotFound() // Only the last one says when the next one is.
	a.act(a.owner, paths[3], "repeat_from", nil).AssertProp("status", "The next ones follow the new day.")
	a.agenda(moment("2090-04-10", "12:00"))
	paths, says = a.times(a.owner, "Aluguel")
	if !strings.HasSuffix(says, "2090-04-10 -12000 open_out, 2090-05-10 -12000 open_out") {
		t.Errorf("after the new day: %s", says)
	}
	if got := a.entries(a.owner, financePath+"?repeat=yes"); got != "Aluguel -12000 BRL" {
		t.Errorf("what repeats is %q", got)
	}
	a.setStatus(a.owner, itau, "closed")
	if state := a.open(a.owner, itau).Prop[string]("record.status"); state != "active" {
		t.Error("an account closed with an expense that repeats")
	}

	// An older one goes away alone, and the last one ends it.
	a.remove(a.owner, paths[0])
	if a.fact(a.owner, paths[1], "finance.entry.repeat").Label != "finance.entry.repeat_month" {
		t.Error("deleting an old one ended the repetition")
	}
	stop := waits(itau, "Aluguel", "120", "rent", "2090-02-25", url.Values{"repeat": {""}})
	page = a.form(a.owner, http.MethodPut, paths[1], stop).AssertPropCount("errors", 0)
	if offer := page.Prop[map[string]any]("offer"); !strings.Contains(page.Body, "It does not repeat any more") || offer["opens"] != paths[len(paths)-1] {
		t.Errorf("nobody heard of the one that still waits: %v", offer)
	}
	a.agenda(moment("2091-01-01", "12:00"))
	if got, _ := a.times(a.owner, "Aluguel"); len(got) != 4 {
		t.Errorf("there are %d", len(got))
	}

	// With an end, and every year.
	a.newEntry(a.owner, waits(itau, "Empréstimo", "10", "loans", "2090-01-15", url.Values{"repeat_until": {"2090-03-15"}}))
	domain := a.newEntry(a.owner, waits(itau, "Domínio", "10", "software", "2088-02-29", url.Values{"repeat": {"year"}}))
	a.agenda(moment("2090-12-01", "12:00"))
	_, says = a.times(a.owner, "Empréstimo")
	assertText(t, "the loan", says, "2090-01-15 -1000 open_out, 2090-02-15 -1000 open_out, 2090-03-15 -1000 open_out")
	_, says = a.times(a.owner, "Domínio")
	assertText(t, "the domain", says, "2088-02-29 -1000 open_out, 2089-02-28 -1000 open_out, 2090-02-28 -1000 open_out, 2091-02-28 -1000 open_out")
	last, _ := a.times(a.owner, "Domínio")
	a.remove(a.owner, last[3])
	if cell := a.fact(a.owner, domain, "finance.entry.repeat"); cell.Label != "" {
		t.Errorf("it still repeats: %+v", cell)
	}

	a.refuses(a.form(a.owner, http.MethodPost, financePath, waits(itau, "x", "1", "rent", "2090-01-15", url.Values{"repeat_until": {"2090-01-15"}})), "repeat_until", "after")
}

// An old expense does not turn the months since then into debts that nobody told of.
func TestAnOldExpenseThatRepeats(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	a.newEntry(a.owner, spent(itau, "Contador", "50", "accountant", url.Values{"paid_on": {monthBack(5, 1)}, "belongs": {monthBack(6, 1)}, "repeat": {"month"}}))
	paths, says := a.times(a.owner, "Contador")
	assertText(t, "the accountant", says, monthBack(5, 1)+" -5000 paid_out, "+monthBack(-1, 1)+" -5000 open_out")
	if got := a.entries(a.owner, financePath+"?tab=open&belongs="+monthBack(0, 1)+".."+monthBack(0, 28)); got != "Contador -5000 BRL" {
		t.Errorf("the work of the next one, %s, is not of the month before: %q", paths[1], got)
	}
	a.assertBalances("Itaú 95000 BRL")
	a.finances(a.owner, nil)
}

func TestASubscriptionOnACard(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	card := a.newCard("Cartão", itau)
	parts := bought(card, "Monitor", "90", "3", monthBack(1, 1), "equipment")
	parts.Set("repeat", "month")
	if cell := a.fact(a.owner, a.newEntry(a.owner, parts), "finance.entry.repeat"); cell.Label != "" { // The parts are the next months.
		t.Error("a purchase in parts repeats")
	}

	fields := bought(card, "Agendador", "30", "1", monthBack(1, 1), "software")
	fields.Set("repeat", "month")
	first := a.newEntry(a.owner, fields)
	if paths, _ := a.times(a.owner, "Agendador"); len(paths) != 1 {
		t.Fatalf("a purchase of the future exists: %d", len(paths))
	}
	next := monthBack(-1, 1)
	if cell := a.fact(a.owner, first, "finance.entry.repeat_next"); cell.Text != next {
		t.Errorf("the next one is %+v, want %s", cell, next)
	}
	// Somebody paid the bill of that day before the purchase came.
	a.newEntry(a.owner, bought(card, "Fontes", "5", "1", monthBack(0, 1), "software"))
	a.agenda(moment(next, "12:00"))
	a.agenda(moment(next, "12:01"))
	paths, says := a.times(a.owner, "Agendador")
	assertText(t, "the subscription", says, monthBack(1, 1)+" -3000 on_card, "+next+" -3000 on_card")
	a.assertBalances("Cartão -15500 BRL, Itaú 0 BRL")
	a.finances(a.owner, nil)

	a.remove(a.owner, paths[1])
	a.assertBalances("Cartão -12500 BRL, Itaú 0 BRL")
	a.agenda(moment(monthBack(-3, 1), "12:00"))
	if paths, _ := a.times(a.owner, "Agendador"); len(paths) != 1 {
		t.Error("it went on after the last one was deleted")
	}
}

func TestWhoSeesWhatRepeats(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	client := idIn(a.newClient(a.owner, "Padaria"))
	bia, caio := a.limited("bia", "assigned_accounts"), a.limited("caio", "all")
	a.allow("Team member", "finance.read", "finance.write", "finance.delete")
	salary := a.newEntry(a.owner, waits(itau, "Pagamento", "4321", "salaries", "2090-01-05", nil))
	a.newEntry(a.owner, waits(itau, "Anúncios", "70", "client-tools", "2090-01-05", url.Values{"client": {client}}))
	a.agenda(moment("2090-01-05", "12:00"))
	paths, _ := a.times(a.owner, "Pagamento")
	if len(paths) != 2 {
		t.Fatalf("there are %d salaries", len(paths))
	}
	for name, browser := range map[string]*laraveltest.Client{"caio": caio, "bia": bia} {
		for _, path := range append(paths, salary+"/edit") {
			a.open(browser, path).AssertNotFound()
		}
		if got := a.entries(browser, financePath+"?repeat=yes"); strings.Contains(got, "Pagamento") {
			t.Errorf("%s sees %q", name, got)
		}
	}
	a.act(caio, paths[1], "repeat_from", nil).AssertNotFound()
	a.form(caio, http.MethodPut, salary, waits(itau, "x", "1", "rent", "2090-01-05", url.Values{"repeat": {""}})).AssertNotFound()
	a.agenda(moment("2090-02-05", "12:00"))
	if paths, _ := a.times(a.owner, "Pagamento"); len(paths) != 3 {
		t.Errorf("there are %d salaries", len(paths))
	}
	if got, _ := a.times(caio, "Anúncios"); len(got) != 3 {
		t.Errorf("Caio sees %d", len(got))
	}
	if got := a.entries(bia, financePath); got != "" {
		t.Errorf("Bia sees %q of a client that is not hers", got)
	}
}
