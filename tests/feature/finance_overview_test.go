package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const financeSums = financePath + "/overview"

// monthBack is a day of a month before the current one.
func monthBack(months, day int) string {
	now := time.Now().UTC()

	return time.Date(now.Year(), now.Month()-time.Month(months), day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

// finances opens the summary, and checks that everything on it adds up and that each link leads to as many entries as it says.
// The agency of the tests works in dollars, so it asks for reais.
func (a *agencyTeam) finances(browser *laraveltest.Client, query url.Values) sdk.Sums {
	a.t.Helper()
	asked := url.Values{"currency": {"BRL"}}
	for name, value := range query {
		asked[name] = value
	}
	sums := a.open(browser, financeSums+"?"+asked.Encode()).AssertInertia("RecordOverview").Prop[sdk.Sums]("sums")
	for _, one := range sums.Statements {
		a.adds(one)
		for _, line := range one.Lines {
			if line.Go == nil {
				continue
			}
			want := int(line.Go.Label.Values["count"].(float64))
			if got := a.open(browser, line.Go.Href).AssertInertia("RecordList").Prop[int]("list.total"); got != want {
				a.t.Errorf("%s of %v has %d entries, and says %d", line.Label.Key, query, got, want)
			}
		}
	}
	a.divides(sums)
	a.sameInTheResults(browser, asked, sums)

	return sums
}

// divides checks that the areas have together what the agency spent, or that part of it without the team.
func (a *agencyTeam) divides(sums sdk.Sums) {
	a.t.Helper()
	for _, shares := range sums.Shares {
		var spent, divided int64
		for _, line := range sums.Statements[0].Lines {
			if line.Less && (line.About.Key != "finance.sums.team_total" || shares.Note.Key != "finance.sums.areas_team") {
				spent += line.Amount
			}
		}
		for _, part := range shares.Parts {
			divided += part.Amount
		}
		if divided != spent {
			a.t.Errorf("the areas have %d, and the agency spent %d", divided, spent)
		}
	}
}

// adds checks that the lines of a statement give its last one, and that the parts give the line that they detail.
func (a *agencyTeam) adds(one sdk.Statement) {
	a.t.Helper()
	var total, parts int64
	var whole *sdk.SumLine
	check := func() {
		if whole != nil && parts != whole.Amount {
			a.t.Errorf("%s: %s is %d, and its parts are %d", one.Label.Key, whole.Label.Key, whole.Amount, parts)
		}
	}
	last := one.Lines[len(one.Lines)-1]
	for i := range one.Lines[:len(one.Lines)-1] {
		line := &one.Lines[i]
		if line.Part {
			parts += line.Amount
			continue
		}
		check()
		if whole, parts = nil, 0; line.Strong && i > 0 {
			whole = line
		}
		if line.Less {
			total -= line.Amount
		} else {
			total += line.Amount
		}
	}
	check()
	if total != last.Amount {
		a.t.Errorf("%s adds up to %d, and says %d", one.Label.Key, total, last.Amount)
	}
	if one.Why != nil {
		a.adds(*one.Why)
	}
}

func sumLines(one sdk.Statement) string {
	all := []string{}
	for _, line := range one.Lines {
		name := line.Text
		if line.Label != nil {
			name = line.Label.Key[strings.LastIndex(line.Label.Key, ".")+1:]
		}
		all = append(all, fmt.Sprintf("%s %d", name, line.Amount))
	}

	return strings.Join(all, ", ")
}

func saysOf(sums sdk.Sums) string {
	all := []string{}
	for _, say := range sums.Says {
		all = append(all, strings.TrimPrefix(say.Text.Key, "finance.say."))
	}

	return strings.Join(all, ", ")
}

func totalsOf(sums sdk.Sums) string {
	all := []string{}
	for _, one := range sums.Totals {
		all = append(all, fmt.Sprint(one.Amount))
	}

	return strings.Join(all, " ")
}

func assertText(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got  %q\nwant %q", what, got, want)
	}
}

func TestTheSummaryOfTheFinances(t *testing.T) {
	a := newFinanceTeam(t)
	start := a.finances(a.owner, nil)
	if start.Start == nil || start.Start.Go == nil || start.Start.Go.Href != accountsPath+"/new" || len(start.Statements) != 0 {
		t.Errorf("without accounts it says %+v", start)
	}
	itau, nubank, wise := a.newAccount("Itaú", "1000 BRL"), a.newAccount("Nubank", "0 BRL"), a.newAccount("Wise", "10 USD")
	if empty := a.finances(a.owner, nil); empty.Start != nil || saysOf(empty) != "nothing" || totalsOf(empty) != "100000 0 0 100000" || len(empty.Currencies) != 2 || empty.Note == nil {
		t.Errorf("without entries it says %+v", empty)
	}

	client := a.newClient(a.owner, "Padaria Sol")
	in := func(account, title, amount, category string, more url.Values) url.Values {
		fields := url.Values{"kind": {"in"}, "title": {title}, "account": {idIn(account)}, "amount": {amount}, "category_in": {category}, "client": {idIn(client)}, "paid": {"yes"}, "paid_on": {monthBack(1, 5)}}
		for name, value := range more {
			fields[name] = value
		}

		return fields
	}
	paid := func(months, day int) url.Values { return url.Values{"paid_on": {monthBack(months, day)}} }
	open := func(day string) url.Values { return url.Values{"paid": {"no"}, "due_on": {day}} }
	of := func(more url.Values, months int) url.Values {
		more.Set("belongs", monthBack(months, 1))

		return more
	}
	soon := time.Now().UTC().AddDate(0, 0, 40).Format(time.DateOnly)

	// Two months ago.
	a.newEntry(a.owner, spent(itau, "Contador", "50", "accountant", paid(2, 10)))
	a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", paid(2, 10)))
	// Last month.
	a.newEntry(a.owner, in(itau, "Mensalidade", "900", "retainers", nil))
	a.newEntry(a.owner, in(itau, "Atrasada", "200", "projects", of(open(monthBack(1, 20)), 1)))
	a.newEntry(a.owner, in(itau, "Do mês anterior", "70", "retainers", of(paid(1, 6), 2)))
	a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", paid(1, 10)))
	a.newEntry(a.owner, spent(nubank, "Salário da Bia", "300", "salaries", paid(1, 28)))
	a.newEntry(a.owner, spent(itau, "Imposto", "60", "sales-taxes", of(open(soon), 1)))
	a.newEntry(a.owner, in(itau, "Anúncios do cliente", "500", "client-ads", paid(1, 7)))
	a.newEntry(a.owner, spent(itau, "Anúncios pagos", "450", "client-ads", paid(1, 8)))
	a.newEntry(a.owner, url.Values{"kind": {"move"}, "title": {"Reserva"}, "account": {idIn(itau)}, "to": {idIn(nubank)}, "amount": {"400"}, "paid": {"yes"}, "paid_on": {monthBack(1, 9)}})
	a.newEntry(a.owner, url.Values{"kind": {"move"}, "title": {"Câmbio"}, "account": {idIn(wise)}, "to": {idIn(itau)}, "amount": {"5"}, "to_amount": {"27"}, "paid": {"yes"}, "paid_on": {monthBack(1, 12)}})
	a.newEntry(a.owner, in(wise, "Monthly fee", "3", "retainers", nil))
	a.newEntry(a.owner, spent(itau, "Antes da conta", "99", "rent", url.Values{"paid_on": {"2019-12-31"}}))

	last := url.Values{"month": {monthBack(1, 1)[:7]}}
	sums := a.finances(a.owner, last)
	assertText(t, "the totals", totalsOf(sums), "149700 20000 6000 143700")
	assertText(t, "the profit", sumLines(sums.Statements[0]), "revenue 110000, tax 6000, job 0, team 30000, fixed 10000, bank 0, result_profit 64000")
	assertText(t, "why", sumLines(*sums.Statements[0].Why), "by_work 64000, Atrasada -20000, Do mês anterior 7000, Imposto 6000, by_money 57000")
	assertText(t, "the flow", sumLines(sums.Statements[1]), "flow_start 85000, flow_in 149700, revenue 97000, client-ads 50000, flow_moved_in 2700, flow_out 85000, client-ads 45000, team 30000, fixed 10000, flow_end 149700")
	assertText(t, "what it says", saysOf(sums), "profit, late_client, covers_next, lasts, forgotten")
	if say := sums.Says[1]; say.Text.Values["client"] != "Padaria Sol" || a.open(a.owner, say.Go.Href).Prop[int]("list.total") != 1 {
		t.Errorf("it says %+v", say)
	}
	if n := sums.Says[3].Text.Values["count"]; n != float64(3) {
		t.Errorf("the money pays %v months", n)
	}
	if len(sums.Waiting) != 2 || sums.Waiting[0].Title != "Atrasada" || sums.Waiting[0].Tone != sdk.ToneDanger || *sums.Waiting[1].Amount != -6000 || sums.WaitingNote != nil {
		t.Errorf("what waits: %+v", sums.Waiting)
	}

	byMoney := url.Values{"month": last["month"], "by": {"money"}}
	assertText(t, "by the money", sumLines(a.finances(a.owner, byMoney).Statements[0]), "revenue 97000, tax 0, job 0, team 30000, fixed 10000, bank 0, result_profit 57000")
	dollars := a.finances(a.owner, url.Values{"month": last["month"], "currency": {"USD"}})
	assertText(t, "in dollars", sumLines(dollars.Statements[1]), "flow_start 1000, flow_in 300, revenue 300, flow_out 500, flow_moved_out 500, flow_end 800")
	now := a.finances(a.owner, nil)
	if flow := now.Statements[1].Lines; flow[0].Amount != 149700 || flow[len(flow)-1].Amount != now.Totals[0].Amount {
		t.Errorf("this month: %s", sumLines(now.Statements[1]))
	}
	if ahead := a.finances(a.owner, url.Values{"month": {monthBack(-1, 1)[:7]}}); len(ahead.Statements) != 1 {
		t.Errorf("the next month has %+v", ahead.Statements)
	}
	a.finances(a.owner, url.Values{"month": {"2019-13"}, "company": {"x"}, "currency": {"EUR"}, "by": {"'"}})

	// An account without a company is of the usual one.
	a.newCompany("Aurora Ltda", nil)
	other := a.newCompany("Outra Ltda", nil)
	if all := a.finances(a.owner, last); len(all.Choices) != 2 || totalsOf(all) != totalsOf(sums) {
		t.Errorf("with two companies: %+v", all)
	}
	assertText(t, "of the other company", totalsOf(a.finances(a.owner, url.Values{"month": last["month"], "company": {idIn(other)}})), "0 0 0 0")
	for _, one := range a.finances(a.owner, last).Choices[1].Options {
		if one.Value != "" && one.Value != idIn(other) {
			assertText(t, "of the usual company", totalsOf(a.finances(a.owner, url.Values{"month": last["month"], "company": {one.Value}})), totalsOf(sums))
		}
	}

	// It is the first page of the finances.
	res := a.open(a.owner, financeSums)
	if pages := res.Prop[[]map[string]any]("pages"); len(pages) != 7 || pages[0]["path"] != financeSums {
		t.Errorf("the pages are %v", pages)
	}
	if !strings.Contains(res.Body, `"path":"`+financeSums+`","label":"finance.module.name"`) {
		t.Error("the menu does not open the summary")
	}
}

// Of the team, who sees the profit and not the salaries reads the total, and nothing else.
func TestTheSummaryHidesTheTeam(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	a.newEntry(a.owner, spent(itau, "Pagamento da Bia", "300", "salaries", url.Values{"paid_on": {monthBack(1, 5)}, "belongs": {monthBack(2, 1)}}))
	a.newEntry(a.owner, spent(itau, "Pagamento do Caio", "123", "partners-pay", url.Values{"paid": {"no"}, "due_on": {monthBack(1, 6)}}))
	a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", url.Values{"paid": {"no"}, "due_on": {monthBack(1, 7)}}))
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.write", "finance.results")

	for months := range 3 {
		for _, by := range []string{"", "money"} {
			query := url.Values{"month": {monthBack(months, 1)[:7]}, "by": {by}}
			sums := a.finances(bia, query)
			body := a.open(bia, financeSums+"?"+query.Encode()).Body
			for _, secret := range []string{"Pagamento", "salaries", "partners-pay", "Partners", "Salaries"} {
				if strings.Contains(body, secret) {
					t.Errorf("month -%d by %q says %q", months, by, secret)
				}
			}
			mine := a.finances(a.owner, query)
			assertText(t, "the totals", totalsOf(sums), totalsOf(mine))
			assertText(t, "the profit", sumLines(sums.Statements[0]), sumLines(mine.Statements[0]))
			if team := sums.Statements[0].Lines[3]; team.Go != nil || team.About.Key != "finance.sums.team_total" {
				t.Errorf("the line of the team is %+v", team)
			}
			if len(sums.Waiting) != 1 || sums.WaitingNote == nil || len(mine.Waiting) != 2 {
				t.Errorf("what waits: %+v", sums.Waiting)
			}
		}
	}

	// Without the results, or with a part of the clients, the page does not exist.
	a.allow("Team member", "finance.read", "finance.salaries")
	a.open(bia, financeSums).AssertNotFound()
	// Whoever reads the entries reads the invoices too, and nothing else.
	if body := a.open(bia, financePath).AssertPropCount("pages", 3).Body; strings.Contains(body, financeSums) {
		t.Error("something leads to the summary")
	}
	a.allow("Team member", "finance.read", "finance.results")
	a.giveAccess(a.owner, a.member("bia"), a.role("Team member"), "assigned_accounts")
	a.open(bia, financeSums).AssertNotFound()
	if body := a.open(bia, financePath).Body; strings.Contains(body, financeSums) {
		t.Error("something leads to the summary")
	}
}
