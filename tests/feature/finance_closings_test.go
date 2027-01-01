package feature_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// closes answers the question about closing a month, which monthBack gives.
func (a *agencyTeam) closes(month string) {
	a.t.Helper()
	a.resolve(a.owner, financeReports+"/"+month, "close", url.Values{}).AssertPropCount("errors", 0)
}

func (a *agencyTeam) closePage(browser *laraveltest.Client, month string) sdk.Report {
	a.t.Helper()

	return a.open(browser, financeReports+"?view=close&month="+month[:7]).AssertOK().Prop[sdk.Report]("report")
}

// toSee are the points that wait, and the number of those that are right.
func toSee(report sdk.Report) string {
	all, done := []string{}, 0
	for _, block := range report.Blocks {
		for _, one := range block.Steps {
			if one.Done {
				done++

				continue
			}
			text := strings.TrimPrefix(one.Text.Key, "finance.close.")
			if title, ok := one.Text.Values["title"].(string); ok {
				text += " " + title
			}
			if account, ok := one.Text.Values["account"].(string); ok {
				text += " " + account
			}
			all = append(all, text)
		}
	}

	return strings.Join(all, ", ") + " + " + strings.Repeat("ok", done)
}

func TestWhatToLookAtBeforeClosing(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	last := monthBack(1, 1)
	for back := 3; back >= 2; back-- {
		a.newEntry(a.owner, spent(itau, "Aluguel", "300", "rent", url.Values{"paid_on": {monthBack(back, 5)}}))
		a.newEntry(a.owner, spent(itau, "Internet", "100", "software", url.Values{"paid_on": {monthBack(back, 5)}}))
	}
	a.newEntry(a.owner, spent(itau, "internet", "90", "software", url.Values{"paid_on": {monthBack(1, 5)}}))
	a.newEntry(a.owner, spent(itau, "Arte", "50", "freelancers", url.Values{"paid_on": {monthBack(1, 6)}, "supplier": {"Estúdio Pixel"}}))

	page := a.closePage(a.owner, last)
	assertText(t, "what waits", toSee(page), "account Itaú, usual Aluguel, receipts + ok")
	// The question brings the last day of the month, and the form what the expense was before.
	steps := page.Blocks[1].Steps
	if turn := steps[0].Turns[0]; turn.Other == nil || turn.Other.Address != itau || turn.With["day"] != monthBack(0, 0) {
		t.Errorf("the turn of the account is %+v", turn)
	}
	form := a.open(a.owner, steps[1].Turns[0].Href).AssertOK()
	values := map[string]string{}
	for _, field := range form.Prop[[]sdk.Field]("fields") {
		if len(field.Value) > 0 {
			values[field.Name] = field.Value[0]
		}
	}
	if values["title"] != "Aluguel" || values["amount"] != "300" && values["amount"] != "300.00" || values["category_out"] != "rent" || values["belongs"] != last || values["account"] != idIn(itau) {
		t.Errorf("the form has %v", values)
	}
	a.open(a.owner, steps[2].Go.Href).AssertOK().AssertProp("list.total", 1)

	a.newEntry(a.owner, spent(itau, "Aluguel", "300", "rent", url.Values{"paid_on": {inDays(0)}, "belongs": {last}}))
	a.compareWith(itau, monthBack(0, 0), "60")
	assertText(t, "then", toSee(a.closePage(a.owner, last)), "receipts + okokok")

	// With points left, it closes as well, and the history says how many.
	a.closes(last)
	page = a.closePage(a.owner, last)
	assertText(t, "the closed month", page.Blocks[0].Title.Key, "finance.close.closed_title")
	if story := page.Blocks[1].Lines; len(story) != 1 || story[0].Key != "finance.close.was_closed_loss" || story[0].Values["count"] != float64(1) {
		t.Errorf("the story is %+v", story)
	}
	if rows := page.Blocks[2].Table.Rows; len(rows) != 1 || *rows[0].Cells[0].Amount != -44000 {
		t.Errorf("the closed months are %+v", rows)
	}
	// Nobody closes it twice, nor the one that is not over, nor something else.
	for _, month := range []string{last, monthBack(0, 1), monthBack(-1, 1), monthBack(1, 2), "x"} {
		a.open(a.owner, financeReports+"/"+month+"/asks/close").AssertNotFound()
		a.form(a.owner, http.MethodPost, financeReports+"/"+month+"/asks/close", url.Values{}).AssertNotFound()
	}
	a.finances(a.owner, url.Values{"month": {last[:7]}})
}

// Nothing changes the result of a closed month, by any way, until somebody opens it again. What changes no result still does.
func TestNobodyChangesAClosedMonth(t *testing.T) {
	a := newFinanceTeam(t)
	itau, nu := a.newAccount("Itaú", "1000 BRL"), a.newAccount("Nubank", "0 BRL")
	last := monthBack(1, 1)
	day := url.Values{"paid_on": {monthBack(1, 5)}}
	art := spent(itau, "Arte", "50", "freelancers", day)
	paid := a.newEntry(a.owner, art)
	open := a.newEntry(a.owner, unpaid(itau, "Edição", "100", "freelancers", 3, url.Values{"belongs": {last}}))
	more := a.newEntry(a.owner, unpaid(itau, "Roteiro", "100", "freelancers", 3, url.Values{"belongs": {last}, "supplier": {"Ana"}}))
	less := a.newEntry(a.owner, unpaid(itau, "Trilha", "100", "freelancers", 3, url.Values{"belongs": {last}}))
	part := a.newEntry(a.owner, unpaid(itau, "Fotos", "100", "freelancers", 3, url.Values{"belongs": {last}}))
	a.closes(last)
	before := a.profit(last[:7])

	change := func(fields url.Values) url.Values {
		all := url.Values{}
		for key, value := range art {
			all[key] = value
		}
		for key, value := range fields {
			all[key] = value
		}
		all.Del("kind")

		return all
	}
	for name, fields := range map[string]url.Values{
		"another amount": {"amount": {"60"}}, "another category": {"category_out": {"rent"}}, "another month": {"belongs": {monthBack(0, 1)}},
	} {
		if got := a.form(a.owner, http.MethodPut, paid, change(fields)).Prop[map[string]string]("errors"); !strings.Contains(got["form"], "is closed") {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := a.form(a.owner, http.MethodDelete, paid, nil).Prop[map[string]string]("errors"); !strings.Contains(got["form"], "is closed") {
		t.Errorf("deleting it: %v", got)
	}
	if got := a.form(a.owner, http.MethodPost, financePath, spent(itau, "Nova", "10", "rent", day)).Prop[map[string]string]("errors"); !strings.Contains(got["belongs"], "is closed") {
		t.Errorf("a new one: %v", got)
	}
	// What the money of others does changes no result.
	a.newEntry(a.owner, spent(itau, "Retirada", "10", "partners-money", day))
	a.form(a.owner, http.MethodPut, paid, change(url.Values{"title": {"Arte do post"}, "account": {idIn(nu)}})).AssertPropCount("errors", 0)

	// Paying is fine. Another amount counts in the month that is open.
	base := func(amount string, more url.Values) url.Values {
		all := url.Values{"account": {idIn(itau)}, "amount": {amount}}
		for key, value := range more {
			all[key] = value
		}

		return all
	}
	a.pays(a.owner, open, base("100", nil))
	seen, _ := a.looks(a.owner, more+"/asks/settle/look", base("120", url.Values{"paid_on": {inDays(0)}, "more": {"up"}}))
	if !slices.ContainsFunc(seen.Notes, func(note sdk.Note) bool { return note.Key == "finance.entry.look_closed_up" }) {
		t.Errorf("before paying, it says %v", seen.Notes)
	}
	a.pays(a.owner, more, base("120", url.Values{"more": {"up"}}))
	a.pays(a.owner, less, base("90", url.Values{"less": {"off"}}))
	a.pays(a.owner, part, base("60", url.Values{"less": {"part"}, "rest_due": {inDays(20)}}))
	if now := a.profit(last[:7]); now != before || before != -45000 {
		t.Errorf("the profit was %d and is %d", before, now)
	}
	if now := a.profit(monthBack(0, 1)[:7]); now != -1000 {
		t.Errorf("this month has %d", now)
	}
	a.finances(a.owner, nil)

	// Nobody takes back a payment that changed another month, unless it is open.
	a.resolve(a.owner, financeReports+"/"+last, "reopen", url.Values{"reason": {" "}}).AssertProp("errors.reason", "Fill in this field.")
	a.resolve(a.owner, financeReports+"/"+last, "reopen", url.Values{"reason": {"The rent was wrong"}}).AssertPropCount("errors", 0)
	a.form(a.owner, http.MethodDelete, paid, nil).AssertPropCount("errors", 0)
	page := a.closePage(a.owner, last)
	if story := page.Blocks[2].Lines; len(story) != 2 || story[0].Values["reason"] != "The rent was wrong" || story[0].Values["person"] == "" {
		t.Errorf("the story is %+v", story)
	}
	a.open(a.owner, financeReports+"/"+last+"/asks/reopen").AssertNotFound()
}

func TestAnExpenseThatArrivesAfterTheMonthClosed(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	last := monthBack(1, 1)
	a.newEntry(a.owner, spent(itau, "Arte", "50", "freelancers", url.Values{"paid_on": {monthBack(1, 5)}}))
	a.closes(last)
	month := financeReports + "/" + last
	// The next month has it, and it says of which one the work is.
	form := a.resolve(a.owner, month, "late", url.Values{"where": {"next"}}).AssertPropCount("errors", 0).AssertInertia("RecordForm")
	meant := ""
	for _, field := range form.Prop[[]sdk.Field]("fields") {
		if field.Name == "meant" {
			meant = field.Value[0]
		}
		if field.Name == "belongs" {
			for _, option := range field.Options {
				if option.Value == last {
					t.Error("the form offers a closed month")
				}
			}
		}
	}
	assertText(t, "the month of the work", meant, last)
	late := a.newEntry(a.owner, spent(itau, "Energia", "80", "rent", url.Values{"paid_on": {inDays(0)}, "meant": {last}}))
	if fact := a.fact(a.owner, late, "finance.entry.meant"); fact.Text == "" {
		t.Error("the page does not say the month of the work")
	}
	if was, now := a.profit(last[:7]), a.profit(monthBack(0, 1)[:7]); was != -5000 || now != -8000 {
		t.Errorf("the months have %d and %d", was, now)
	}
	// Or the month opens again, and it counts there.
	if got := a.resolve(a.owner, month, "late", url.Values{"where": {"reopen"}}).Prop[map[string]string]("errors"); got["reason"] == "" {
		t.Errorf("it took no reason: %v", got)
	}
	a.resolve(a.owner, month, "late", url.Values{"where": {"reopen"}, "reason": {"It was a lot"}}).AssertPropCount("errors", 0).AssertInertia("RecordForm")
	a.newEntry(a.owner, spent(itau, "Água", "20", "rent", url.Values{"paid_on": {inDays(0)}, "belongs": {last}}))
	if was := a.profit(last[:7]); was != -7000 {
		t.Errorf("the month has %d", was)
	}
}

// The client pays what the agency charged in a closed month, or not all of it.
func TestInvoicesOfAClosedMonth(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	sol := a.newClient(a.owner, "Padaria Sol")
	last := monthBack(1, 1)
	whole := a.newInvoice(a.owner, billed(sol, itau, "Site", "1000", url.Values{"withheld": {"10"}}))
	some := a.newInvoice(a.owner, billed(sol, itau, "Posts", "1000", nil))
	given := a.newInvoice(a.owner, billed(sol, itau, "Vídeo", "1000", nil))
	less := a.newInvoice(a.owner, billed(sol, itau, "Banner", "1000", url.Values{"withheld": {"10"}}))
	more := a.newInvoice(a.owner, billed(sol, itau, "Blog", "1000", nil))
	a.closes(last)
	before, now := a.profit(last[:7]), a.profit(monthBack(0, 1)[:7])
	if before != 480000 || now != 0 {
		t.Fatalf("the months have %d and %d", before, now)
	}
	a.getsPaid(whole, inDays(0), "900", url.Values{"rest": {"kept"}, "who": {"tax"}})
	a.getsPaid(some, inDays(0), "950", url.Values{"rest": {"forgiven"}})
	a.getsPaid(less, inDays(0), "1000", nil)
	a.getsPaid(more, inDays(0), "950", url.Values{"rest": {"kept"}, "who": {"tax"}})
	a.getsPaid(given, inDays(0), "1000", nil)
	a.resolve(a.owner, given, "refund", url.Values{"day": {inDays(0)}, "amount": {"100"}, "reason": {"Less"}}).AssertPropCount("errors", 0)
	if was, now := a.profit(last[:7]), a.profit(monthBack(0, 1)[:7]); was != before || now != -5000-10000+10000-5000 {
		t.Errorf("the months have %d and %d", was, now)
	}
	if balance := a.fact(a.owner, itau, "finance.account.balance"); balance.Number != 100000+90000+95000+90000+100000+95000 {
		t.Errorf("the account has %d", balance.Number)
	}
	a.reported(a.owner, url.Values{"mode": {"accounting"}, "view": {"clients"}})
	// Nobody takes one back.
	open := a.newInvoice(a.owner, billed(sol, itau, "Folder", "1000", url.Values{"belongs": {monthBack(2, 1)}}))
	a.closes(monthBack(2, 1))
	if got := a.resolve(a.owner, open, "void", url.Values{"reason": {"Wrong"}}).Prop[map[string]string]("errors"); !strings.Contains(got["form"], "is closed") {
		t.Errorf("cancelling it: %v", got)
	}
	other := a.newInvoice(a.owner, billed(sol, itau, "Cartaz", "1000", url.Values{"belongs": {monthBack(0, 1)}}))
	a.resolve(a.owner, other, "void", url.Values{"reason": {"Wrong"}}).AssertPropCount("errors", 0)
}

func TestWhoMayCloseAMonth(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	last := monthBack(1, 1)
	for back := 3; back >= 1; back-- {
		a.newEntry(a.owner, spent(itau, "Aluguel", "50", "rent", url.Values{"paid_on": {monthBack(back, 5)}}))
	}
	for back := 3; back >= 2; back-- {
		a.newEntry(a.owner, spent(itau, "Pagamento da Bia", "3000", "salaries", url.Values{"paid_on": {monthBack(back, 5)}}))
	}
	assertText(t, "the owner", toSee(a.closePage(a.owner, last)), "account Itaú, usual Pagamento da Bia + okok")
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.write", "finance.results")
	page := a.closePage(bia, last)
	if page.Blocks[1].Act != nil || strings.Contains(a.open(bia, financeReports+"?view=close&month="+last[:7]).Body, "Pagamento") {
		t.Error("the page says more than she may know")
	}
	ask := financeReports + "/" + last
	a.open(bia, ask+"/asks/close").AssertNotFound()
	a.allow("Team member", "finance.read", "finance.close")
	a.open(bia, ask+"/asks/close").AssertNotFound()
	a.allow("Team member", "finance.read", "finance.results", "finance.close")
	a.resolve(bia, ask, "close", url.Values{}).AssertPropCount("errors", 0)
	// Who sees only a part of the agency still cannot change the month, and learns only that it is closed.
	a.allow("Team member", "finance.read", "finance.write", "finance.delete")
	a.giveAccess(a.owner, a.member("bia"), a.role("Team member"), "assigned_accounts")
	a.open(bia, ask+"/asks/reopen").AssertNotFound()
}

// Nobody is there to ask about what comes alone, so it counts in the month that is open, and says so.
func TestWhatComesAloneAfterTheMonthClosed(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	last := monthBack(1, 1)
	a.closes(last)
	file := moved(itau, monthBack(1, 10)+" -5000 Tarifa", monthBack(1, 11)+" -1000 Anúncios")
	id, _ := a.brought(a.owner, file, map[int]string{0: "category:bank-fees", 1: "category:client-ads"})
	if was, now := a.profit(last[:7]), a.profit(monthBack(0, 1)[:7]); was != 0 || now != -5000 {
		t.Errorf("the months have %d and %d", was, now)
	}
	a.assertBalances("Itaú 94000 BRL")
	a.undone(id)
	a.assertBalances("Itaú 100000 BRL")
}
