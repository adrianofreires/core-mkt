package feature_test

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// closesWithTheYear checks that the clients, with what has none, bring the revenue of the income statement and leave its gross profit.
func (a *agencyTeam) closesWithTheYear(browser *laraveltest.Client, asked url.Values, table *sdk.ReportTable) {
	a.t.Helper()
	if asked.Get("year") == "" {
		return
	}
	dre := url.Values{"mode": {"accounting"}, "detail": {"short"}, "year": asked["year"], "currency": asked["currency"]}
	whole := tableOf(a.open(browser, financeReports+"?"+dre.Encode()).AssertInertia("RecordReports").Prop[sdk.Report]("report"))
	want := map[string]int64{}
	for _, row := range whole.Rows {
		want[rowName(row)] = *row.Cells[len(row.Cells)-1].Amount
	}
	for name, line := range map[string]string{"revenue": "account_revenue", "gross": "account_revenue", "left": "sum_gross", "margin": "sum_gross"} {
		at := slices.IndexFunc(table.Columns, func(one sdk.ReportColumn) bool { return one.Label.Key == "finance.result.column_"+name })
		if at < 0 {
			continue
		}
		var sum int64
		for _, row := range table.Rows {
			if row.Kind == sdk.RowSum && *row.Cells[at].Amount != want[line] {
				a.t.Errorf("the total of %s is %d, and the year has %d", name, *row.Cells[at].Amount, want[line])
			}
			if row.Kind == sdk.RowPlain {
				sum += *row.Cells[at].Amount
			}
		}
		if sum != want[line] {
			a.t.Errorf("the clients add up to %d in %s, and the year has %d", sum, name, want[line])
		}
	}
}

// customersIn has every cell of the table.
func customersIn(report sdk.Report) string {
	all := []string{}
	short := func(one sdk.Notice) string { return strings.TrimPrefix(one.Key, "finance.result.") }
	for _, row := range tableOf(report).Rows {
		line := rowName(row)
		for _, cell := range row.Cells {
			switch {
			case cell.Amount != nil:
				line += fmt.Sprintf(" %d", *cell.Amount)
			case cell.Permille != nil:
				line += fmt.Sprintf(" %d‰", *cell.Permille)
			case cell.Ratio != nil:
				line += fmt.Sprintf(" %d/100", *cell.Ratio)
			case len(cell.Texts) > 0:
				names := []string{}
				for _, one := range cell.Texts {
					names = append(names, short(one))
				}
				line += " " + strings.Join(names, "+")
			default:
				line += " –"
			}
		}
		if row.Tag != nil {
			line += " (" + short(row.Tag.Text) + ")"
		}
		all = append(all, line)
	}

	return strings.Join(all, ", ")
}

func notesOf(report sdk.Report, name string) string {
	all := []string{}
	for _, row := range tableOf(report).Rows {
		if row.Text == name {
			for _, one := range row.Detail.Notes {
				all = append(all, strings.TrimPrefix(one.Key, "finance.result."))
			}
		}
	}

	return strings.Join(all, ", ")
}

func TestWhatEachClientLeaves(t *testing.T) {
	a := newFinanceTeam(t)
	views := []url.Values{{"view": {"clients"}}, {"mode": {"accounting"}, "view": {"clients"}}, {"mode": {"accounting"}, "view": {"risks"}}}
	for _, view := range views {
		if start := a.reported(a.owner, view); start.Start == nil {
			t.Errorf("without accounts %v says %+v", view, start)
		}
	}
	itau := a.newAccount("Itaú", "1000 BRL")
	for _, view := range views {
		assertText(t, "without clients", reportSays(a.reported(a.owner, view)), "nobody")
	}
	sol, lua, mar := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Ótica Lua"), a.newClient(a.owner, "Pousada Mar")
	earned := func(client, amount, day string) {
		fields := url.Values{"kind": {"in"}, "title": {"Mensalidade"}, "account": {idIn(itau)}, "amount": {amount}, "category_in": {"retainers"}, "paid": {"yes"}, "paid_on": {day}}
		if client != "" {
			fields.Set("client", idIn(client))
		}
		a.newEntry(a.owner, fields)
	}
	paid := func(client, amount, category string) {
		fields := spent(itau, "Despesa", amount, category, url.Values{"paid_on": {yearBack(1, 6, 10)}})
		if client != "" {
			fields.Set("client", idIn(client))
		}
		a.newEntry(a.owner, fields)
	}
	earned(sol, "8000", yearBack(1, 5, 5))
	earned(lua, "1500", yearBack(1, 7, 5))
	earned(mar, "300", yearBack(1, 1, 5))
	earned("", "200", yearBack(1, 8, 5))
	earned(sol, "10", monthBack(0, 1)) // Both are still here.
	earned(lua, "10", monthBack(0, 1))
	paid("", "1000", "sales-taxes")
	paid(lua, "50", "sales-taxes")
	paid(sol, "1000", "freelancers")
	paid("", "100", "freelancers")
	paid("", "4000", "rent")
	paid("", "2000", "salaries")
	for client, minutes := range map[string]int{sol: 600, lua: 30} {
		task := a.newTask(a.owner, "Posts "+idIn(client), url.Values{"relation": {"project:" + idIn(a.newProject(a.owner, "Trabalho "+idIn(client), url.Values{"client": {idIn(client)}}))}})
		a.spend(a.owner, task, minutes, map[string]any{"day": yearBack(1, 5, 20)}).AssertPropCount("errors", 0)
		a.spend(a.owner, task, 45, nil).AssertPropCount("errors", 0) // Not of that year.
	}

	year := yearBack(1, 1, 1)[:4]
	of := func(view url.Values) url.Values {
		asked := maps.Clone(view)
		asked.Set("year", year)

		return asked
	}
	simple := a.reported(a.owner, of(views[0]))
	assertText(t, "the clients", customersIn(simple), "class_1, Padaria Sol 800000 800‰ 620000 62000 (why_loss), class_2, Ótica Lua 150000 150‰ 130000 –, class_3, Pousada Mar 30000 30‰ 27000 – (gone), no_client 20000 20‰ 8000 –")
	assertText(t, "what it says", reportSays(simple), "who_loses, top, jobs_of_nobody")
	assertText(t, "about Sol", notesOf(simple, "Padaria Sol"), "hours, why_big")
	assertText(t, "about Lua", notesOf(simple, "Ótica Lua"), "few_hours")
	assertText(t, "about Mar", notesOf(simple, "Pousada Mar"), "no_hours, gone_risk")
	for _, row := range tableOf(simple).Rows {
		if row.Text == "Padaria Sol" {
			assertText(t, "without Sol", sumLines(row.Detail.Statements[1]), "period_profit 185000, left_his 620000, without_loss -435000")
			if got := a.open(a.owner, row.Detail.Go.Href).Prop[int]("list.total"); got != 2 {
				t.Errorf("the entries of Sol are %d", got)
			}
		}
	}
	abc := a.reported(a.owner, of(views[1]))
	assertText(t, "the curve", customersIn(abc), "Padaria Sol letter_1 800000 800‰ 800‰ -180000 620000 775‰, Ótica Lua letter_2 150000 150‰ 950‰ -20000 130000 867‰, Pousada Mar letter_3 30000 30‰ 980‰ -3000 27000 900‰ (gone), no_client – 20000 20‰ – -12000 8000 400‰, total – 1000000 1000‰ – -215000 785000 785‰")
	risks := a.reported(a.owner, of(views[2]))
	assertText(t, "the risks", customersIn(risks), "Padaria Sol 335/100 -435000 620000 982‰ why_loss+why_big, Ótica Lua 70/100 55000 130000 184‰ why_none")

	// In a year with a loss there is no risk to divide by.
	paid("", "3000", "rent")
	assertText(t, "with a loss", reportSays(a.reported(a.owner, of(views[0]))), "already_loss, top, jobs_of_nobody")
	assertText(t, "the risks with a loss", customersIn(a.reported(a.owner, of(views[2]))), "Padaria Sol – -735000 620000 717‰ why_big, Ótica Lua – -245000 130000 135‰ why_none")

	// Who does not see the hours of the team reads the rest, and the salaries only count in the result.
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.results")
	hers := a.reported(bia, of(views[0]))
	if table := tableOf(hers); len(table.Columns) != 3 || strings.Contains(notesOf(hers, "Padaria Sol"), "hours") {
		t.Errorf("without the hours it says %+v", table)
	}
	a.giveAccess(a.owner, a.member("bia"), a.role("Team member"), "assigned_accounts")
	for _, view := range views {
		a.open(bia, financeReports+"?"+view.Encode()).AssertNotFound()
	}
}

// What the contracts and the invoices know of a client is a risk too.
func TestWhyAClientIsARisk(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", url.Values{"paid_on": {monthBack(1, 1)}}))
	lasting, ending, late := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Brisa"), a.newClient(a.owner, "Cume")
	for _, client := range []string{lasting, ending} {
		a.newEntry(a.owner, url.Values{"kind": {"in"}, "title": {"Mensalidade"}, "account": {idIn(itau)}, "amount": {"100"}, "category_in": {"retainers"}, "client": {idIn(client)}, "paid": {"yes"}, "paid_on": {monthBack(5, 5)}, "belongs": {monthBack(5, 1)}})
	}
	a.newInvoice(a.owner, billed(late, itau, "Site", "300", nil))
	view := url.Values{"view": {"clients"}}
	gone := func() (names string) {
		for _, row := range tableOf(a.reported(a.owner, view)).Rows {
			if row.Tag != nil && row.Tag.Text.Key == "finance.result.gone" {
				names += row.Text + " "
			}
		}

		return strings.TrimSpace(names)
	}
	assertText(t, "without contracts", gone(), "Aurora Brisa")
	deal := dealOf(nil, monthlyLine("Posts", 100_00))
	a.signedContract(lasting, "Posts", url.Values{"deal": {deal}})
	a.signedContract(ending, "Posts", url.Values{"deal": {deal}, "end": {daysFromNow(40)}, "at_end": {"warn"}})
	a.newContract(late, "A draft", url.Values{"start": {monthBack(3, 1)}})
	assertText(t, "with contracts", gone(), "")
	simple := a.reported(a.owner, view)
	for name, want := range map[string]string{"Aurora": "no_hours", "Brisa": "no_hours, why_ends", "Cume": "no_hours, why_big, why_owes"} {
		assertText(t, name, notesOf(simple, name), want)
	}
}
