package feature_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

// cashCloses checks that each month starts with what the one before it left, and that its lines give its last one.
func (a *agencyTeam) cashCloses(table *sdk.ReportTable) {
	a.t.Helper()
	last := len(table.Rows) - 1
	for at := range table.Columns {
		var operating, sum int64
		for n, row := range table.Rows {
			amount := *row.Cells[at].Amount
			switch {
			case rowName(row) == "cash_operating":
				if amount != operating {
					a.t.Errorf("column %d: the operation is %d, and its lines %d", at, amount, operating)
				}
			case n == last:
				if amount != sum {
					a.t.Errorf("column %d ends with %d, and its lines give %d", at, amount, sum)
				}
			default:
				sum += amount
				if n > 0 {
					operating += amount
				}
			}
		}
		if whole := len(table.Columns) - 1; at > 0 && (at < whole || table.Columns[at].Month != "") {
			if before, now := *table.Rows[last].Cells[at-1].Amount, *table.Rows[0].Cells[at].Amount; before != now {
				a.t.Errorf("column %d starts with %d, after %d", at, now, before)
			}
		}
	}
}

// sameCash checks that a month starts and ends with what the summary says.
func (a *agencyTeam) sameCash(browser *laraveltest.Client, asked url.Values, month string, sums sdk.Sums) {
	a.t.Helper()
	query := url.Values{"mode": {"accounting"}, "view": {"cash"}, "year": asked["year"], "currency": asked["currency"]}
	table := a.cash(browser, query)
	for at, one := range table.Columns {
		if one.Month != month+"-01" {
			continue
		}
		for _, statement := range sums.Statements {
			if statement.Label.Key != "finance.sums.flow_title" {
				continue
			}
			lines := statement.Lines
			start, end := *table.Rows[0].Cells[at].Amount, *table.Rows[len(table.Rows)-1].Cells[at].Amount
			if start != lines[0].Amount || end != lines[len(lines)-1].Amount {
				a.t.Errorf("%s goes from %d to %d in the cash flow, and from %d to %d in the summary", month, start, end, lines[0].Amount, lines[len(lines)-1].Amount)
			}
		}
	}
}

func (a *agencyTeam) cash(browser *laraveltest.Client, query url.Values) *sdk.ReportTable {
	a.t.Helper()
	table := tableOf(a.open(browser, financeReports+"?"+query.Encode()).AssertInertia("RecordReports").Prop[sdk.Report]("report"))
	a.cashCloses(table)

	return table
}

// forecastCloses checks that each month goes on from the one before it, and that its days give what it says.
func (a *agencyTeam) forecastCloses(table *sdk.ReportTable) {
	a.t.Helper()
	now := *table.Rows[0].Cells[3].Amount
	var in, out, least int64
	var month *sdk.ReportRow
	check := func() {
		if month != nil && (*month.Cells[0].Amount != in || *month.Cells[1].Amount != out || *month.Cells[2].Amount != least || *month.Cells[3].Amount != now) {
			a.t.Errorf("%s has %d in, %d out, %d at least, and ends with %d, and says %+v", month.Text, in, out, least, now, month.Cells)
		}
	}
	for n := range table.Rows[1:] {
		row := &table.Rows[n+1]
		if row.Kind != sdk.RowPart {
			check()
			month, in, out, least = row, 0, 0, now

			continue
		}
		if row.Cells[0].Amount != nil {
			in += *row.Cells[0].Amount
			now += *row.Cells[0].Amount
		} else {
			out += *row.Cells[1].Amount
			now += *row.Cells[1].Amount
		}
		if least = min(least, now); *row.Cells[3].Amount != now {
			a.t.Errorf("after %s there is %d, and it says %d", rowName(*row), now, *row.Cells[3].Amount)
		}
	}
	check()
}

// coming adds up the forecast by the name and by what each line says of itself.
func coming(report sdk.Report) map[string]int64 {
	all := map[string]int64{}
	for _, block := range report.Blocks {
		if block.Table == nil || block.Table.Label.Key != "finance.result.next_table" {
			continue
		}
		for _, row := range block.Table.Rows {
			if row.Kind != sdk.RowPart {
				all["end"] = *row.Cells[3].Amount

				continue
			}
			name := rowName(row)
			if row.About != nil {
				name += " " + strings.TrimPrefix(row.About.Key, "finance.result.")
			}
			for _, cell := range row.Cells[:2] {
				if cell.Amount != nil {
					all[name] += *cell.Amount
				}
			}
		}
	}

	return all
}

func (a *agencyTeam) assertComing(report sdk.Report, want map[string]int64) {
	a.t.Helper()
	got := coming(report)
	for name, amount := range want {
		if got[name] != amount {
			a.t.Errorf("%s is %d, want %d; everything is %v", name, got[name], amount, got)
		}
	}
}

func TestTheNextMonths(t *testing.T) {
	a := newFinanceTeam(t)
	next, cash := url.Values{"view": {"cash"}}, url.Values{"mode": {"accounting"}, "view": {"cash"}}
	if start := a.reported(a.owner, next); start.Start == nil {
		t.Errorf("without accounts it says %+v", start)
	}
	itau := a.newAccount("Itaú", "10000 BRL")
	assertText(t, "without anything", reportSays(a.reported(a.owner, next)), "next_nothing")
	a.reported(a.owner, cash)

	today := daysFromNow(0)
	sol := a.newClient(a.owner, "Padaria Sol")
	a.newInvoice(a.owner, billed(sol, itau, "Site", "300", url.Values{"due_on": {daysFromNow(10)}}))
	a.newInvoice(a.owner, billed(sol, itau, "Logo", "200", nil))
	a.newEntry(a.owner, spent(itau, "Gráfica", "150", "freelancers", url.Values{"paid": {"no"}, "due_on": {daysFromNow(5)}}))
	a.newEntry(a.owner, spent(itau, "Conserto", "80", "equipment", url.Values{"paid": {"no"}, "due_on": {monthBack(1, 3)}}))
	a.newEntry(a.owner, spent(itau, "Aluguel", "1000", "rent", url.Values{"paid_on": {today}, "repeat": {"month"}}))
	a.newEntry(a.owner, spent(itau, "Seguro", "70", "rent", url.Values{"paid_on": {today}, "repeat": {"month"}, "repeat_until": {sdk.AddMonths(today, 2, 0)}}))
	report := a.reported(a.owner, next)
	// The rest of this month and the next five: the rent comes back five times, and the insurance twice.
	a.assertComing(report, map[string]int64{"Site": 300_00, "Logo": 0, "Gráfica": -150_00, "Conserto late": -80_00, "Seguro": -70_00, "Seguro repeats": -70_00, "Aluguel": -1000_00, "Aluguel repeats": -4000_00, "end": 10000_00 - 1070_00 + 300_00 - 150_00 - 80_00 - 5000_00 - 140_00})
	assertText(t, "what it says", reportSays(report), "next_enough, next_late_in, next_late_out")

	// On a card, each one leaves with its bill.
	card := a.newCard("Visa", itau)
	purchase := bought(card, "Editor", "50", "1", today, "software")
	purchase.Set("repeat", "month")
	a.newEntry(a.owner, purchase)
	until := sdk.AddDays(sdk.AddMonths(today[:8]+"01", 6, 0), -1)
	due := func(months int) int64 {
		day := sdk.AddMonths(today, months, time.Now().UTC().Day())
		after := 1
		if day[8:] > "25" {
			after = 2
		}
		if sdk.AddMonths(day[:8]+"01", after, 5) > until {
			return 0
		}

		return -50_00
	}
	var later int64
	for n := 1; n <= 6; n++ {
		later += due(n)
	}
	a.assertComing(a.reported(a.owner, next), map[string]int64{"card_bill": due(0), "Editor on_card": later})

	// The taxes follow what the agency usually pays, until somebody enters one.
	a.newEntry(a.owner, url.Values{"kind": {"in"}, "title": {"Mensalidade"}, "account": {idIn(itau)}, "amount": {"1500"}, "category_in": {"retainers"}, "client": {idIn(sol)}, "paid": {"yes"}, "paid_on": {monthBack(1, 5)}})
	a.newEntry(a.owner, spent(itau, "Imposto", "100", "sales-taxes", url.Values{"paid_on": {monthBack(1, 20)}}))
	a.assertComing(a.reported(a.owner, next), map[string]int64{"tax estimate": -100_00}) // All of the revenue was in one month.
	tax := spent(itau, "Imposto do mês", "90", "sales-taxes", url.Values{"paid": {"no"}, "due_on": {sdk.AddDays(sdk.AddMonths(today[:8]+"01", 1, 0), -1)}})
	a.newEntry(a.owner, tax)
	a.assertComing(a.reported(a.owner, next), map[string]int64{"tax estimate": 0, "Imposto do mês": -90_00})

	// Money that will be missing, and money of a client.
	a.newEntry(a.owner, url.Values{"kind": {"in"}, "title": {"Anúncios"}, "account": {idIn(itau)}, "amount": {"500"}, "category_in": {"client-ads"}, "client": {idIn(sol)}, "paid": {"yes"}, "paid_on": {today}})
	a.newEntry(a.owner, spent(itau, "Câmera", "20000", "equipment", url.Values{"paid": {"no"}, "due_on": {daysFromNow(3)}}))
	assertText(t, "without enough", reportSays(a.reported(a.owner, next)), "next_short, next_late_in, next_late_out, next_theirs")

	// Who does not see the team reads one line of it in each month, and the same balances.
	a.newEntry(a.owner, spent(itau, "Pagamento da Bia", "3000", "salaries", url.Values{"paid": {"no"}, "due_on": {daysFromNow(4)}, "repeat": {"month"}}))
	a.newEntry(a.owner, spent(itau, "Pagamento do Rui", "2000", "salaries", url.Values{"paid": {"no"}, "due_on": {daysFromNow(6)}}))
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.results")
	for _, view := range []url.Values{next, cash} {
		mine, hers := coming(a.reported(a.owner, view)), coming(a.reported(bia, view))
		if mine["end"] != hers["end"] || hers["team finance.sums.team_total"] != mine["Pagamento da Bia"]+mine["Pagamento da Bia repeats"]+mine["Pagamento do Rui"] {
			t.Errorf("%v is %v for the owner, and %v for the other", view, mine, hers)
		}
		if body := a.open(bia, financeReports+"?"+view.Encode()).Body; strings.Contains(body, "Pagamento") {
			t.Errorf("%v names who receives", view)
		}
	}
	a.finances(a.owner, nil)
	a.finances(a.owner, url.Values{"month": {monthBack(1, 1)[:7]}})
	a.reported(a.owner, url.Values{"mode": {"accounting"}, "view": {"cash"}, "per": {"quarters"}, "contracts": {"x"}})
}

// The contracts say what will come in, once each, and what would if the ones that end went on.
func TestTheContractsInTheNextMonths(t *testing.T) {
	a := newFinanceTeam(t)
	a.newAccount("Itaú", "1000 BRL")
	sol, lua := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Ótica Lua")
	ads := monthlyLine("Ads budget", 700_00)
	ads.Money = sdk.MoneyOthers
	a.signedContract(sol, "Posts", url.Values{"deal": {dealOf(nil, monthlyLine("Posts", 1000_00), ads)}})
	a.signedContract(lua, "Vídeos", url.Values{"deal": {dealOf(nil, monthlyLine("Videos", 400_00))}, "end": {daysFromNow(40)}, "at_end": {"warn"}})
	a.newContract(lua, "Rascunho", nil)

	next := url.Values{"view": {"cash"}}
	stops := a.reported(a.owner, next)
	on := a.reported(a.owner, url.Values{"view": {"cash"}, "contracts": {"on"}})
	assertText(t, "when it stops", reportSays(stops), "next_enough, next_ending")
	assertText(t, "when it goes on", reportSays(on), "next_enough, next_renewed")
	before, after := coming(stops), coming(on)
	if before["Padaria Sol of_contract"]%1000_00 != 0 || before["Padaria Sol of_contract"] < 5000_00 || before["Ótica Lua of_contract"] <= 0 {
		t.Errorf("the contracts bring %v", before)
	}
	if more := after["Ótica Lua if_renewed"]; more < 3*400_00 || after["end"]-before["end"] != more {
		t.Errorf("going on brings %v, and %v without it", after, before)
	}
	if got := len(stops.Choices); got != 1 || len(a.reported(a.owner, url.Values{"mode": {"accounting"}, "view": {"cash"}}).Choices) != 3 {
		t.Errorf("there are %d choices", got)
	}

	// An invoice takes the place of its charge. What is of the client comes in with it.
	month := sdk.AddMonths(daysFromNow(0)[:8]+"01", 1, 0)
	items := a.prepared(month).Items
	a.confirm(a.owner, month, sdk.ReadyMake, items, nil).AssertOK()
	made := coming(a.reported(a.owner, next))
	if made["end"] != before["end"]+700_00 || made["Padaria Sol of_contract"] != before["Padaria Sol of_contract"]-1000_00 {
		t.Errorf("with the invoices it is %v, and was %v", made, before)
	}

	// Without the values of the contracts, they are not here.
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.results")
	if hers := coming(a.reported(bia, next)); hers["Padaria Sol of_contract"] != 0 {
		t.Errorf("who does not see the contracts reads %v", hers)
	}
}
