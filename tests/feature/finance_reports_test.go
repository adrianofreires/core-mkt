package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const financeReports = financePath + "/reports"

// reported opens the results, and checks that every column adds up and that each link leads to as many entries as it says.
func (a *agencyTeam) reported(browser *laraveltest.Client, query url.Values) sdk.Report {
	a.t.Helper()
	asked := url.Values{"currency": {"BRL"}}
	for name, value := range query {
		asked[name] = value
	}
	report := a.open(browser, financeReports+"?"+asked.Encode()).AssertInertia("RecordReports").Prop[sdk.Report]("report")
	table := tableOf(report)
	if table == nil {
		return report
	}
	switch query.Get("view") {
	case "clients":
		a.closesWithTheYear(browser, asked, table)
	case "risks":
	case "cash":
		for _, block := range report.Blocks {
			if block.Table != nil && block.Table.Label.Key == "finance.result.next_table" {
				a.forecastCloses(block.Table)
			} else if block.Table != nil {
				a.cashCloses(block.Table)
			}
		}
	default:
		a.foots(table)
	}
	for _, row := range table.Rows {
		if row.Detail != nil {
			for _, one := range row.Detail.Statements {
				a.adds(one)
			}
			a.open(browser, row.Detail.Go.Href).AssertInertia("RecordList")
		}
		if row.Go == nil {
			continue
		}
		want := int(row.Go.Label.Values["count"].(float64))
		if got := a.open(browser, row.Go.Href).AssertInertia("RecordList").Prop[int]("list.total"); got != want {
			a.t.Errorf("%s of %v has %d entries, and says %d", rowName(row), query, got, want)
		}
	}

	return report
}

func tableOf(report sdk.Report) *sdk.ReportTable {
	for _, block := range report.Blocks {
		if block.Table != nil {
			return block.Table
		}
	}

	return nil
}

func rowName(row sdk.ReportRow) string {
	if row.Label != nil {
		return row.Label.Key[strings.LastIndex(row.Label.Key, ".")+1:]
	}

	return row.Text
}

// foots checks that each sum has what is above it, that the parts give their line, and that the last column has the others.
func (a *agencyTeam) foots(table *sdk.ReportTable) {
	a.t.Helper()
	last := len(table.Columns) - 1
	compares := table.Columns[last].Label != nil && table.Columns[last].Label.Key == "finance.result.change"
	for at := range table.Columns {
		if compares && at == last {
			continue
		}
		var total, parts int64
		var whole *sdk.ReportRow
		check := func() {
			if whole != nil && *whole.Cells[at].Amount != parts {
				a.t.Errorf("column %d: %s is %d, and its parts are %d", at, rowName(*whole), *whole.Cells[at].Amount, parts)
			}
			whole, parts = nil, 0
		}
		for i := range table.Rows {
			row := &table.Rows[i]
			amount := *row.Cells[at].Amount
			switch row.Kind {
			case sdk.RowPart:
				if whole == nil && table.Rows[i-1].Kind == sdk.RowPlain {
					whole = &table.Rows[i-1]
				}
				parts += amount

				continue
			case sdk.RowSum:
				if amount != total {
					a.t.Errorf("column %d: %s is %d, and what is above it %d", at, rowName(*row), amount, total)
				}
			case sdk.RowPlain:
				total += amount
			}
			check()
		}
	}
	if compares || last == 0 {
		return
	}
	for _, row := range table.Rows {
		var sum int64
		for _, cell := range row.Cells[:last] {
			sum += *cell.Amount
		}
		if sum != *row.Cells[last].Amount {
			a.t.Errorf("%s adds up to %d, and says %d", rowName(row), sum, *row.Cells[last].Amount)
		}
	}
}

// sameInTheResults checks that the results of a year say of a month what the summary says of it.
func (a *agencyTeam) sameInTheResults(browser *laraveltest.Client, query url.Values, sums sdk.Sums) {
	a.t.Helper()
	month := query.Get("month")
	if now := time.Now().UTC().Format("2006-01"); month == "" {
		month = now
	} else if month > now {
		return
	}
	if len(sums.Statements) == 0 || sums.Currency != query.Get("currency") {
		return
	}
	if _, err := time.Parse("2006-01", month); err != nil {
		return
	}
	asked := url.Values{"mode": {"accounting"}, "year": {month[:4]}, "currency": query["currency"], "company": query["company"], "by": query["by"]}
	report := a.open(browser, financeReports+"?"+asked.Encode()).AssertInertia("RecordReports").Prop[sdk.Report]("report")
	table := tableOf(report)
	a.foots(table)
	at := slices.IndexFunc(table.Columns, func(one sdk.ReportColumn) bool { return one.Month == month+"-01" })
	if at < 0 {
		return // Before the first entry.
	}
	if query.Get("company") == "" {
		a.sameCash(browser, asked, month, sums)
	}
	amounts := map[string]int64{}
	for _, row := range table.Rows {
		if row.Kind == sdk.RowPlain || rowName(row) == "sum_final" {
			amounts[strings.TrimPrefix(rowName(row), "account_")] = *row.Cells[at].Amount
		}
	}
	for _, line := range sums.Statements[0].Lines {
		name := line.Label.Key[strings.LastIndex(line.Label.Key, ".")+1:]
		if strings.HasPrefix(name, "result_") {
			name = "sum_final"
		}
		want := line.Amount
		if line.Less {
			want = -want
		}
		if amounts[name] != want {
			a.t.Errorf("%s of %s is %d in the results, and %d in the summary", name, month, amounts[name], want)
		}
	}
}

// column has the name and the amount of each line in a column.
func columnOf(report sdk.Report, at int) string {
	all := []string{}
	table := tableOf(report)
	for _, row := range table.Rows {
		cell := row.Cells[(at+len(row.Cells))%len(row.Cells)]
		switch {
		case cell.Amount != nil:
			all = append(all, fmt.Sprintf("%s %d", rowName(row), *cell.Amount))
		case cell.Permille != nil:
			all = append(all, fmt.Sprintf("%s %d‰", rowName(row), *cell.Permille))
		default:
			all = append(all, rowName(row)+" –")
		}
	}

	return strings.Join(all, ", ")
}

func reportSays(report sdk.Report) string {
	all := []string{}
	for _, block := range report.Blocks {
		for _, say := range block.Says {
			all = append(all, strings.TrimPrefix(say.Text.Key, "finance.result."))
		}
	}

	return strings.Join(all, ", ")
}

func measuresOf(report sdk.Report) string {
	all := []string{}
	for _, block := range report.Blocks {
		for _, one := range block.Measures {
			name := strings.TrimPrefix(one.Label, "finance.result.")
			switch {
			case one.Amount != nil:
				all = append(all, fmt.Sprintf("%s %d", name, *one.Amount))
			case one.Permille != nil:
				all = append(all, fmt.Sprintf("%s %d‰", name, *one.Permille))
			default:
				all = append(all, name+" –")
			}
		}
	}

	return strings.Join(all, ", ")
}

// A day of a month of the year before the current one, so that the whole year is over on any day of the test.
func yearBack(years, month, day int) string {
	return time.Date(time.Now().UTC().Year()-years, time.Month(month), day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

func TestTheResultsOfAYear(t *testing.T) {
	a := newFinanceTeam(t)
	if start := a.reported(a.owner, nil); start.Start == nil || start.Start.Go == nil || start.Start.Go.Href != accountsPath+"/new" {
		t.Errorf("without accounts it says %+v", start)
	}
	itau := a.newAccount("Itaú", "1000 BRL")
	assertText(t, "without entries", reportSays(a.reported(a.owner, nil)), "nothing")
	client := a.newClient(a.owner, "Padaria Sol")
	earned := func(account, title, amount, category, day string, more url.Values) {
		fields := url.Values{"kind": {"in"}, "title": {title}, "account": {idIn(account)}, "amount": {amount}, "category_in": {category}, "client": {idIn(client)}, "paid": {"yes"}, "paid_on": {day}}
		for name, value := range more {
			fields[name] = value
		}
		a.newEntry(a.owner, fields)
	}
	paid := func(title, amount, category, day string) {
		a.newEntry(a.owner, spent(itau, title, amount, category, url.Values{"paid_on": {day}}))
	}
	// Two years ago, from October on. Last year, three quarters with entries.
	earned(itau, "Mensalidade", "800", "retainers", yearBack(2, 10, 5), nil)
	paid("Aluguel", "200", "rent", yearBack(2, 11, 10))
	for month := 1; month <= 3; month++ {
		earned(itau, "Mensalidade", "1000", "retainers", yearBack(1, month, 5), nil)
		paid("Aluguel", "200", "rent", yearBack(1, month, 10))
		paid("Salário da Bia", "300", "salaries", yearBack(1, month, 28))
	}
	earned(itau, "Site", "500", "projects", yearBack(1, 4, 5), url.Values{"belongs": {yearBack(1, 3, 1)}})
	paid("Conserto", "900", "equipment", yearBack(1, 2, 12))
	paid("Impostos", "150", "sales-taxes", yearBack(1, 5, 20))
	paid("Freela", "300", "freelancers", yearBack(1, 3, 20))
	paid("Tarifas", "50", "bank-fees", yearBack(1, 12, 20))
	earned(itau, "Aporte", "700", "partners-money", yearBack(1, 6, 1), nil)
	paid("Retirada", "100", "partners-money", yearBack(1, 7, 1))
	earned(itau, "Anúncios", "400", "client-ads", yearBack(1, 7, 2), nil)

	year := yearBack(1, 1, 1)[:4]
	simple := a.reported(a.owner, url.Values{"year": {year}})
	assertText(t, "the year", columnOf(simple, -1), "revenue 350000, retainers 300000, projects 50000, tax -15000, sales-taxes -15000, job -30000, freelancers -30000, team -90000, salaries -90000, fixed -150000, rent -60000, equipment -90000, bank -5000, bank-fees -5000, ended_profit 60000, partners 60000")
	assertText(t, "February", columnOf(simple, 1), "revenue 100000, retainers 100000, projects 0, tax 0, sales-taxes 0, job 0, freelancers 0, team -30000, salaries -30000, fixed -110000, rent -20000, equipment -90000, bank 0, bank-fees 0, ended_profit -40000, partners 0")
	assertText(t, "what the year says", reportSays(simple), "total_profit, mean_profit, losses, because_more")
	if table := tableOf(simple); len(table.Columns) != 13 || !table.Whole {
		t.Errorf("the year has the columns %+v", table.Columns)
	}
	for _, block := range simple.Blocks {
		for _, say := range block.Says {
			switch strings.TrimPrefix(say.Text.Key, "finance.result.") {
			case "because_more":
				if amount := say.Text.Values["amount"].(string); !strings.Contains(amount, "900") {
					t.Errorf("February lost money because of %v", say.Text.Values)
				}
			case "losses": // February, May with its taxes, and December with the fee of the bank.
				if say.Text.Values["count"] != float64(3) {
					t.Errorf("the months with a loss are %v", say.Text.Values)
				}
			}
		}
	}
	// 245,000 stay, and 45,000 of 350,000 go away with the sales: 245,000 / (1 - 45/350) in twelve months.
	assertText(t, "what it needs to charge", measuresOf(simple), "need 23429")

	accounting := url.Values{"mode": {"accounting"}, "year": {year}}
	dre := a.reported(a.owner, accounting)
	assertText(t, "the statement", columnOf(dre, -1), "account_revenue 350000, retainers 300000, projects 50000, account_tax -15000, sales-taxes -15000, sum_net 335000, account_job -30000, freelancers -30000, sum_gross 305000, account_team -90000, salaries -90000, account_fixed -150000, rent -60000, equipment -90000, sum_operating 65000, account_bank -5000, bank-fees -5000, sum_final 60000, outside 60000")
	assertText(t, "the margins", measuresOf(dre), "margin_gross 871‰, margin_operating 186‰, margin_final 171‰, break_even 23429")
	if rows := tableOf(dre).Rows; *rows[3].Cells[12].Permille != -43 || rows[1].Number != "1.1" || rows[4].Number != "2.1" || rows[len(rows)-1].Cells[12].Permille != nil || rows[3].Cells[5].Permille != nil {
		t.Errorf("the percentages are %+v", rows)
	}

	with := func(more url.Values) url.Values {
		for name, value := range accounting {
			more[name] = value
		}

		return more
	}
	quarters := a.reported(a.owner, with(url.Values{"per": {"quarters"}, "detail": {"short"}, "share": {"no"}}))
	assertText(t, "the first quarter", columnOf(quarters, 0), "account_revenue 350000, account_tax 0, sum_net 350000, account_job -30000, sum_gross 320000, account_team -90000, account_fixed -150000, sum_operating 80000, account_bank 0, sum_final 80000, outside 0")
	if table := tableOf(quarters); len(table.Columns) != 5 || table.Rows[0].Cells[0].Permille != nil {
		t.Errorf("the quarters are %+v", table.Columns)
	}
	cash := a.reported(a.owner, with(url.Values{"per": {"quarters"}, "detail": {"short"}, "by": {"money"}}))
	assertText(t, "the money of the second quarter", columnOf(cash, 1), "account_revenue 50000, account_tax -15000, sum_net 35000, account_job 0, sum_gross 35000, account_team 0, account_fixed 0, sum_operating 35000, account_bank 0, sum_final 35000, outside 70000")

	// The year before only has some of the months, and both years compare those of this one.
	before := a.reported(a.owner, with(url.Values{"per": {"before"}, "detail": {"short"}}))
	assertText(t, "the year before", columnOf(before, 0), "account_revenue 80000, account_tax 0, sum_net 80000, account_job 0, sum_gross 80000, account_team 0, account_fixed -20000, sum_operating 60000, account_bank 0, sum_final 60000, outside 0")
	assertText(t, "the change", columnOf(before, 2), "account_revenue 3375‰, account_tax –, sum_net 3188‰, account_job –, sum_gross 2813‰, account_team –, account_fixed 6500‰, sum_operating 83‰, account_bank –, sum_final 0‰, outside –")
	if first := a.reported(a.owner, url.Values{"mode": {"accounting"}, "year": {yearBack(2, 1, 1)[:4]}, "per": {"before"}}); len(tableOf(first).Columns) != 4 || len(first.More[0].Options) != 2 {
		t.Errorf("the first year has the columns %+v", tableOf(first).Columns)
	}

	// Taxes on the profit have a line of their own, for who has such a category.
	categories := a.open(a.owner, categoriesPath).Prop[[]sdk.ListItem]("list")
	a.sendFrom(a.owner, categoriesPath, http.MethodPut, categoriesPath, map[string]any{"seen": categories, "items": append(slices.Clone(categories), sdk.ListItem{Name: "IRPJ", Group: "gain"})}).AssertPropCount("errors", 0)
	id := ""
	for _, one := range a.open(a.owner, categoriesPath).Prop[[]sdk.ListItem]("list") {
		if one.Name == "IRPJ" {
			id = one.Value
		}
	}
	paid("IRPJ do ano", "100", id, yearBack(1, 12, 28))
	assertText(t, "with taxes on the profit", columnOf(a.reported(a.owner, with(url.Values{"detail": {"short"}})), -1), "account_revenue 350000, account_tax -15000, sum_net 335000, account_job -30000, sum_gross 305000, account_team -90000, account_fixed -150000, sum_operating 65000, account_bank -5000, before_gain 60000, account_gain -10000, sum_final 50000, outside 60000")
	a.finances(a.owner, url.Values{"month": {yearBack(1, 12, 1)[:7]}})

	// The agency works in dollars, so what is in reais is only a part of it.
	earned(a.newAccount("Wise", "10 USD"), "Monthly fee", "3", "retainers", yearBack(1, 7, 2), nil)
	reais := a.reported(a.owner, url.Values{"year": {year}})
	if says := reportSays(reais); !strings.Contains(says, "this_currency") || measuresOf(reais) != "" {
		t.Errorf("in reais it says %s and %s", says, measuresOf(reais))
	}
	dollars := a.reported(a.owner, url.Values{"currency": {"USD"}, "year": {year}})
	assertText(t, "in dollars", reportSays(dollars)+" "+columnOf(dollars, -1), "total_profit, mean_profit, no_loss, other_currencies revenue 300, retainers 300, tax 0, job 0, team 0, fixed 0, bank 0, ended_profit 300")

	// What comes in an address and does not exist is as if nobody had chosen it.
	a.reported(a.owner, url.Values{"mode": {"x"}, "view": {"'"}, "year": {"20x6"}, "per": {"x"}, "by": {"x"}, "company": {"x"}, "currency": {"EUR"}})
	a.reported(a.owner, url.Values{"mode": {"accounting"}, "year": {"1900"}, "per": {"x"}, "company": {"x"}})
}

// The results follow the same rules of the summary about what the team costs, and about who sees them.
func TestTheResultsHideTheTeam(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	for month := 1; month <= 4; month++ {
		a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", url.Values{"paid_on": {yearBack(1, month, 5)}}))
	}
	a.newEntry(a.owner, spent(itau, "Pagamento da Bia", "3000", "salaries", url.Values{"paid_on": {yearBack(1, 3, 5)}}))
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.results")
	year := yearBack(1, 1, 1)[:4]
	for _, query := range []url.Values{{"year": {year}}, {"year": {year}, "mode": {"accounting"}}, {"year": {year}, "mode": {"accounting"}, "by": {"money"}}} {
		report := a.reported(bia, query)
		body := a.open(bia, financeReports+"?"+query.Encode()).Body
		for _, secret := range []string{"Pagamento", "salaries", "partners-pay", "Partners", "Salaries"} {
			if strings.Contains(body, secret) {
				t.Errorf("%v says %q", query, secret)
			}
		}
		at := slices.IndexFunc(tableOf(report).Rows, func(row sdk.ReportRow) bool { return strings.HasSuffix(rowName(row), "team") })
		if row := tableOf(report).Rows[at]; row.Go != nil || row.Folds || row.About == nil || *row.Cells[12].Amount != -300000 {
			t.Errorf("the line of the team is %+v", row)
		}
		if strings.Contains(reportSays(report), "because") {
			t.Error("it says what the team cost in a month")
		}
	}
	a.allow("Team member", "finance.read", "finance.salaries")
	a.open(bia, financeReports).AssertNotFound()
	if body := a.open(bia, financePath).AssertOK().Body; strings.Contains(body, financeReports) {
		t.Error("something leads to the results")
	}
	a.allow("Team member", "finance.read", "finance.results")
	a.giveAccess(a.owner, a.member("bia"), a.role("Team member"), "assigned_accounts")
	a.open(bia, financeReports).AssertNotFound()
	if body := a.open(bia, financePath).AssertOK().Body; strings.Contains(body, financeReports) {
		t.Error("something leads to the results")
	}
}

// The last months start with the first entry of the agency, and leave the current month out.
func TestTheResultsOfTheLastMonths(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", url.Values{"paid_on": {monthBack(0, 1)}}))
	if only := a.reported(a.owner, nil); reportSays(only) != "only_loss" || len(tableOf(only).Columns) != 1 {
		t.Errorf("with a single month it says %s", reportSays(only))
	}
	a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", url.Values{"paid_on": {monthBack(2, 1)}}))
	if two := a.reported(a.owner, nil); len(tableOf(two).Columns) != 3 || tableOf(two).Columns[0].Month != monthBack(2, 1) {
		t.Errorf("with two months it has %+v", tableOf(two).Columns)
	}
	a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", url.Values{"paid_on": {monthBack(9, 1)}}))
	if six := tableOf(a.reported(a.owner, nil)); len(six.Columns) != 7 || six.Whole {
		t.Errorf("with many months it has %+v", six.Columns)
	}
}
