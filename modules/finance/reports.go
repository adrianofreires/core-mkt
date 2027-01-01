package finance

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The result month by month (EM-142), for who knows accounting and for who does not. Both read the same numbers, which are those of
// the summary: the month of a column has the profit that the summary says of it. What the team costs follows the same rule too.

const (
	easy = "simple"
	pro  = "accounting"

	// lastMonths is how many finished months the simple page starts with, and mostYears how many years a person may choose.
	lastMonths = 6
	mostYears  = 10
	// manyColumns is from how many on the simple page leaves out the cents.
	manyColumns = 7

	byQuarter  = "quarters"
	byYear     = "before"
	shortened  = "short"
	withoutPer = "no"

	partnersMoney = "partners-money"
)

func reports() *sdk.Reports {
	return &sdk.Reports{Need: results, Sees: sees, Asks: closingAsks(), File: filing(), Modes: []sdk.ReportMode{
		{Name: easy, Label: "finance.result.simple", File: "finance.file.sheet", Views: []sdk.ReportView{{Name: "result", Label: "finance.result.by_month", Read: simpleResult}, {Name: "clients", Label: "finance.result.clients", Read: simpleClients}, {Name: "cash", Label: "finance.result.next", Read: simpleCash}, {Name: viewClose, Label: "finance.close.title", Read: closePage}}},
		{Name: pro, Label: "finance.result.accounting", File: "finance.file.title", Views: []sdk.ReportView{{Name: "result", Label: "finance.result.dre", Read: accountingResult}, {Name: "clients", Label: "finance.result.abc", Read: abcClients}, {Name: "risks", Label: "finance.result.risks", Read: riskyClients}, {Name: "cash", Label: "finance.result.cash", Read: accountingCash}, {Name: viewClose, Label: "finance.close.title", Read: closePage}}},
	}}
}

// ledger has what each category changed in the result of each month: what came in is positive, and what was spent negative.
type ledger struct {
	*books
	cash   bool   // Whether it counts by the day of the money.
	first  string // The first month with an entry.
	months []string
	worth  map[string]map[string]int64
	counts map[string]int // In all of the months.
	shut   shutMonths
}

// openLedger reads the accounts and the first month of a currency. The person chooses a company only where choice says so.
func openLedger(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery, companies bool) (l *ledger, report *sdk.Report, company *sdk.SumsChoice, err error) {
	b, all, err := openBooks(ctx, tx, q.Currency)
	if err != nil {
		return nil, nil, nil, err
	}
	report = &sdk.Report{Currency: b.currency, Currencies: b.currencies, Blocks: []sdk.ReportBlock{}}
	if len(all) == 0 {
		report.Start = toStart(tx)

		return nil, report, nil, nil
	}
	wanted := ""
	if companies {
		wanted = q.Values["company"]
	}
	if company, err = b.choose(ctx, all, wanted); err != nil {
		return nil, nil, nil, err
	}
	l = &ledger{books: b, cash: q.Values["by"] == byMoney}
	if l.shut, err = closedOf(ctx, tx); err != nil {
		return nil, nil, nil, err
	}
	now := monthOf(b.today)
	err = tx.QueryRow(ctx, `
		SELECT LEAST(COALESCE(DATE_TRUNC('month', MIN(LEAST(e.belongs_on, e.paid_on)))::date, $2::date), $2::date)::text
		FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.account_id = ANY($1::uuid[])`, b.all, now).Scan(&l.first)

	return l, report, company, err
}

// monthsOf are those from one to another, both of them in it.
func monthsOf(from, to string) []string {
	all := []string{}
	for month := from; month <= to; month = sdk.AddMonths(month, 1, 0) {
		all = append(all, month)
	}

	return all
}

// of are the months of a year that already came, from the first one with an entry on.
func (l *ledger) of(year string) []string {
	return monthsOf(max(year+"-01-01", l.first), min(year+"-12-01", monthOf(l.today)))
}

// years are those with entries, the last one first.
func (l *ledger) years() []string {
	all := []string{}
	first, _ := strconv.Atoi(l.first[:4])
	last, _ := strconv.Atoi(l.today[:4])
	for year := last; year >= max(first, last-mostYears+1); year-- {
		all = append(all, fmt.Sprintf("%04d", year))
	}

	return all
}

// source is the query of what counts in the months of the page, on the day that decides in which one it does.
func (l *ledger) source() (query string, args []any) {
	if l.cash {
		return `SELECT m.category_id, m.kind, m.amount, m.paid_on AS day, m.id FROM (` + movedEntries + `) m`, []any{l.ids, l.month, l.end, l.cards}
	}

	return `SELECT e.category_id, e.kind, e.amount, e.belongs_on AS day, e.id FROM mod_finance.entries e
		WHERE e.tenant_id = core.rls_tenant_id() AND e.kind <> 'move' AND e.account_id = ANY($1::uuid[]) AND e.belongs_on BETWEEN $2::date AND $3::date`, []any{l.all, l.month, l.end}
}

// read adds up the months of the page, and keeps them as the period of its links.
func (l *ledger) read(ctx context.Context, months []string) error {
	l.months, l.worth, l.counts = months, map[string]map[string]int64{}, map[string]int{}
	l.month, l.end = months[0], lastDay(months[len(months)-1])
	query, args := l.source()
	type sum struct {
		worked
		month string // Empty for all of them.
	}
	rows, err := l.tx.Query(ctx, `
		SELECT s.category_id, s.kind, COALESCE(DATE_TRUNC('month', s.day)::date::text, ''), SUM(s.amount)::bigint, COUNT(DISTINCT s.id)::int
		FROM (`+query+`) s GROUP BY GROUPING SETS ((s.category_id, s.kind, DATE_TRUNC('month', s.day)), (s.category_id, s.kind))`, args...)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, s *sum) error {
		return row.Scan(&s.category, &s.kind, &s.month, &s.amount, &s.count)
	})
	for _, one := range found {
		if one.month == "" {
			l.counts[one.category] += one.count

			continue
		}
		if l.worth[one.category] == nil {
			l.worth[one.category] = map[string]int64{}
		}
		if one.kind == kindOut {
			one.amount = -one.amount
		}
		l.worth[one.category][one.month] += one.amount
	}

	return err
}

// total is what some categories changed in some months.
func (l *ledger) total(months []string, in func(category) bool) (total int64) {
	for id, worth := range l.worth {
		c, known := l.set.find(id)
		if !known {
			c = category{id: id, part: partOutside}
		}
		if !in(c) {
			continue
		}
		for _, month := range months {
			total += worth[month]
		}
	}

	return total
}

func ofParts(parts ...string) func(category) bool {
	return func(c category) bool { return slices.Contains(parts, c.part) }
}

// inResult are the parts of the result, in the order of the page.
var inResult = append([]string{partRevenue}, costs...)

func (l *ledger) gained(months []string) int64 { return l.total(months, ofParts(inResult...)) }

// finished are the months of the page that are over, for an average. The current one counts only when it is alone.
func (l *ledger) finished() []string {
	if last := len(l.months) - 1; last > 0 && l.months[last] == monthOf(l.today) {
		return l.months[:last]
	}

	return l.months
}

// breakEven is how much the agency has to charge in a month to lose nothing. It is nil when each job costs more than it brings.
type breakEven struct {
	need, revenue int64 // In a month.
	stays         int64 // What the agency pays in a month with or without clients.
	goes          int64 // How much of each hundred goes away with taxes and jobs.
}

func (l *ledger) breakEven() (*breakEven, error) {
	months := l.finished()
	revenue, leaves, stays := l.total(months, ofParts(partRevenue)), -l.total(months, ofParts(partTax, partJob)), -l.total(months, ofParts(partTeam, partFixed, partBank))
	if revenue <= 0 || leaves >= revenue {
		return nil, nil
	}
	count := int64(len(months))
	need, err := sdk.Prorate(stays, revenue, (revenue-leaves)*count)
	if err != nil {
		return nil, err
	}
	goes, err := sdk.Prorate(leaves, 100, revenue)

	return &breakEven{need: need, revenue: revenue / count, stays: stays / count, goes: goes}, err
}

// column is one of the table, with the months that it adds up.
type column struct {
	sdk.ReportColumn
	months []string
	bare   bool // Without percentages, where there are too many columns for them.
}

func (l *ledger) byMonths() []column {
	all := []column{}
	for _, month := range l.months {
		one := column{ReportColumn: sdk.ReportColumn{Month: month}, months: []string{month}}
		if month == monthOf(l.today) {
			one.About = &sdk.Notice{Key: "finance.result.going"}
		} else if len(l.shut) > 0 && !l.shut[month] { // An agency that closes none has no use for it.
			one.About = &sdk.Notice{Key: "finance.result.open"}
		}
		all = append(all, one)
	}

	return all
}

func (l *ledger) byQuarters() []column {
	all := []column{}
	last := ""
	for _, month := range l.months {
		number, _ := strconv.Atoi(month[5:7])
		quarter := strconv.Itoa((number + 2) / 3)
		if quarter != last {
			all = append(all, column{ReportColumn: sdk.ReportColumn{Label: &sdk.Notice{Key: "finance.result.quarter", Values: map[string]any{"number": quarter}}}})
			last = quarter
		}
		one := &all[len(all)-1]
		one.months = append(one.months, month)
		if month == monthOf(l.today) {
			one.About = &sdk.Notice{Key: "finance.result.going"}
		}
	}

	return all
}

// withTotal adds the last column, unless there is a single one.
func (l *ledger) withTotal(all []column) []column {
	if len(all) < 2 {
		return all
	}

	return append(all, column{ReportColumn: sdk.ReportColumn{Label: &sdk.Notice{Key: "finance.result.total"}}, months: l.months})
}

// sheet writes the lines of a table.
type sheet struct {
	*ledger
	columns []column
	share   bool // Below each amount, how much of the revenue it is.
	change  bool // The last column says how much the one before it changed since the first.
}

func (s *sheet) cells(amount func(months []string) int64, isSum bool) ([]sdk.ReportCell, error) {
	all := []sdk.ReportCell{}
	for _, one := range s.columns {
		value := amount(one.months)
		cell := sdk.ReportCell{Amount: &value}
		if revenue := s.total(one.months, ofParts(partRevenue)); s.share && !one.bare && revenue > 0 {
			per, err := sdk.Prorate(value, 1000, revenue)
			if err != nil {
				return nil, err
			}
			cell.Permille = &per
		}
		all = append(all, cell)
	}
	if !s.change {
		return all, nil
	}
	// An expense that grew says so with a plus. A result compares with another only when that one was a profit.
	before, now := *all[0].Amount, *all[1].Amount
	if before < 0 && !isSum {
		before, now = -before, -now
	}
	if before <= 0 {
		return append(all, sdk.ReportCell{}), nil
	}
	changed, err := sdk.Prorate(now-before, 1000, before)

	return append(all, sdk.ReportCell{Permille: &changed}), err
}

// place is which category of its part it is, used or not, so that its number is the same in every year.
func (l *ledger) place(c category) (at int) {
	for _, one := range l.set {
		if one.part == c.part {
			at++
		}
		if one.id == c.id {
			break
		}
	}

	return at
}

// categories are the lines of a part. The team has none for who may not see its entries.
func (s *sheet) categories(part, number string) ([]sdk.ReportRow, error) {
	rows := []sdk.ReportRow{}
	for _, c := range s.set {
		if c.part != part || part == partTeam && !s.shows || !s.has(c.id) {
			continue
		}
		cells, err := s.cells(func(months []string) int64 { return s.total(months, func(one category) bool { return one.id == c.id }) }, false)
		if err != nil {
			return nil, err
		}
		row := sdk.ReportRow{Kind: sdk.RowPart, Text: c.name, Cells: cells}
		if count := s.counts[c.id]; count > 0 {
			row.Go = &sdk.Go{Label: sdk.Notice{Key: "finance.sums.see", Values: map[string]any{"count": count}}, Query: s.listedOf([]string{c.id}, s.cash)}
		}
		if c.name == "" {
			row.Label = &sdk.Notice{Key: c.label()}
		}
		if number != "" {
			row.Number = number + "." + strconv.Itoa(s.place(c))
		}
		rows = append(rows, row)
	}

	return rows, nil
}

func (s *sheet) sum(key string, parts ...string) (sdk.ReportRow, error) {
	cells, err := s.cells(func(months []string) int64 { return s.total(months, ofParts(parts...)) }, true)
	for n := range cells {
		if cells[n].Amount != nil && *cells[n].Amount < 0 {
			cells[n].Tone = sdk.ToneDanger
		}
	}

	return sdk.ReportRow{Kind: sdk.RowSum, Label: &sdk.Notice{Key: key}, Cells: cells}, err
}

// partners is the money that they put in or took out, which changes no result. It is nil when there is none.
func (s *sheet) partners(key string) (*sdk.ReportRow, error) {
	if !s.has(partnersMoney) {
		return nil, nil
	}
	share := s.share
	s.share = false
	cells, err := s.cells(func(months []string) int64 {
		return s.total(months, func(c category) bool { return c.id == partnersMoney })
	}, true)
	s.share = share

	return &sdk.ReportRow{Kind: sdk.RowAside, Label: &sdk.Notice{Key: key}, About: &sdk.Notice{Key: key + "_about"}, Cells: cells}, err
}

func (s *sheet) head() (all []sdk.ReportColumn) {
	for _, one := range s.columns {
		all = append(all, one.ReportColumn)
	}
	if s.change {
		all = append(all, sdk.ReportColumn{Label: &sdk.Notice{Key: "finance.result.change"}})
	}

	return all
}

func (l *ledger) ways(label, work, money string) sdk.SumsChoice {
	choice := sdk.SumsChoice{Name: "by", Label: label, Buttons: true, Options: []sdk.Option{{Value: byWork, Label: work}, {Value: byMoney, Label: money}}}
	if l.cash {
		choice.Value = byMoney
	}

	return choice
}

// lastOnes is the choice of the simple pages: the last finished months, or the current one while there is no other, or a year.
func (l *ledger) lastOnes(q sdk.SumsQuery) (period sdk.SumsChoice, months []string) {
	now := monthOf(l.today)
	if months = monthsOf(max(sdk.AddMonths(now, -lastMonths, 0), l.first), sdk.AddMonths(now, -1, 0)); len(months) == 0 {
		months = []string{now}
	}
	period = sdk.SumsChoice{Name: "year", Label: "finance.result.period", Options: []sdk.Option{{Label: "finance.result.last_months"}}}
	for _, year := range l.years() {
		period.Options = append(period.Options, sdk.Option{Value: year, Text: year})
		if year == q.Values["year"] {
			period.Value, months = year, l.of(year)
		}
	}

	return period, months
}

func simpleResult(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.Report, error) {
	l, report, _, err := openLedger(ctx, tx, q, false)
	if err != nil {
		return nil, err
	}
	report.Title, report.About = sdk.Notice{Key: "finance.result.by_month_title"}, &sdk.Notice{Key: "finance.result.by_month_about"}
	if l == nil {
		return report, nil
	}
	period, months := l.lastOnes(q)
	if err := l.read(ctx, months); err != nil {
		return nil, err
	}
	report.Choices = []sdk.SumsChoice{period, l.ways("finance.sums.by", "finance.sums.by_work", "finance.sums.by_money")}
	says, err := l.says(ctx, period.Value)
	if err != nil {
		return nil, err
	}
	s := &sheet{ledger: l, columns: l.withTotal(l.byMonths())}
	table := &sdk.ReportTable{Label: sdk.Notice{Key: "finance.result.by_month"}, About: &sdk.Notice{Key: "finance.result.open_lines"}, Columns: s.head(), Whole: len(s.columns) > manyColumns}
	if table.Whole {
		table.About.Key = "finance.result.open_lines_whole"
	}
	for _, part := range inResult {
		if part == partGain && !l.hasPart(part) {
			continue
		}
		cells, err := s.cells(func(months []string) int64 { return s.total(months, ofParts(part)) }, false)
		if err != nil {
			return nil, err
		}
		lines, err := s.categories(part, "")
		if err != nil {
			return nil, err
		}
		row := sdk.ReportRow{Label: &sdk.Notice{Key: "finance.part." + part}, Cells: cells, Folds: len(lines) > 0}
		if part == partTeam && !l.shows {
			row.About = &sdk.Notice{Key: "finance.sums.team_total"}
		}
		table.Rows = append(append(table.Rows, row), lines...)
	}
	last, err := s.sum("finance.result.ended_"+resultKey(l.gained(months)), inResult...)
	if err != nil {
		return nil, err
	}
	table.Rows = append(table.Rows, last)
	partners, err := s.partners("finance.result.partners")
	if err != nil {
		return nil, err
	}
	if partners != nil {
		table.Rows = append(table.Rows, *partners)
	}
	from := "finance.result.from_work"
	if l.cash {
		from = "finance.result.from_money"
	}
	report.Blocks = []sdk.ReportBlock{{Says: says}, {Explain: &sdk.Explain{Label: sdk.Notice{Key: "finance.result.from"}, Lines: []sdk.Notice{{Key: from}, {Key: "finance.result.from_sum"}}}}, {Table: table}}
	if l.currency != l.currencies[0] { // What the agency pays in its own currency is not here.
		return report, nil
	}
	even, err := l.breakEven()
	if err != nil || even == nil || even.need == 0 {
		return report, err
	}
	above := "finance.result.need_above"
	if even.revenue < even.need {
		above = "finance.result.need_below"
	}
	gap := max(even.revenue-even.need, even.need-even.revenue)
	report.Blocks = append(report.Blocks, sdk.ReportBlock{Measures: []sdk.Measure{{
		Label: "finance.result.need", Amount: &even.need,
		About: sdk.Notice{Key: above, Values: map[string]any{"revenue": l.money(even.revenue), "gap": l.money(gap)}},
		Explain: &sdk.Explain{Label: sdk.Notice{Key: "finance.result.need_how"}, Lines: []sdk.Notice{
			{Key: "finance.result.need_stays", Values: map[string]any{"amount": l.money(even.stays)}},
			{Key: "finance.result.need_goes", Values: map[string]any{"percent": even.goes, "rest": 100 - even.goes}},
			{Key: "finance.result.need_name"},
		}},
	}}})

	return report, nil
}

// has reports whether a category has entries on the page.
func (l *ledger) has(category string) bool { return l.worth[category] != nil }

func (l *ledger) hasPart(parts ...string) bool {
	return slices.ContainsFunc(l.set, func(c category) bool { return slices.Contains(parts, c.part) && l.has(c.id) })
}

// says tells in sentences what the table says. A year is empty for the last months.
func (l *ledger) says(ctx context.Context, year string) ([]sdk.Say, error) {
	says := []sdk.Say{}
	say := func(key string, values map[string]any) {
		says = append(says, sdk.Say{Text: sdk.Notice{Key: "finance.result." + key, Values: values}})
	}
	if !l.hasPart(inResult...) {
		say("nothing", nil)

		return says, nil
	}
	all, finished := l.gained(l.months), l.finished()
	period := "year"
	if year == "" {
		period = "months"
	}
	values := map[string]any{"period": period, "year": year, "count": len(l.months), "amount": l.money(max(all, -all))}
	key := "total_" + resultKey(all)
	if len(l.months) == 1 {
		values["month"] = monthName(l.tx, l.months[0])
		key = "only_" + resultKey(all)
	}
	say(key, values)
	if len(finished) > 1 {
		mean := l.gained(finished) / int64(len(finished))
		values := map[string]any{"amount": l.money(max(mean, -mean)), "count": len(finished)}
		if len(finished) < len(l.months) {
			values["going"] = monthName(l.tx, l.months[len(l.months)-1])
			say("mean_going_"+resultKey(mean), values)
		} else {
			say("mean_"+resultKey(mean), values)
		}
		if err := l.badMonths(finished, say); err != nil {
			return nil, err
		}
	}
	if err := l.yearBefore(ctx, year, say); err != nil {
		return nil, err
	}
	if len(l.currencies) > 1 {
		key := "other_currencies"
		if l.currency != l.currencies[0] {
			key = "this_currency"
		}
		say(key, nil)
	}

	return says, nil
}

// badMonths names those that lost money, and what weighed the most in the worst of them.
func (l *ledger) badMonths(months []string, say func(string, map[string]any)) error {
	names, worst := []string{}, ""
	for _, month := range months {
		gained := l.gained([]string{month})
		if gained >= 0 {
			continue
		}
		name, err := l.tx.Text("finance.month."+month[5:7], nil)
		if err != nil {
			return err
		}
		names = append(names, name)
		if worst == "" || gained < l.gained([]string{worst}) {
			worst = month
		}
	}
	if worst == "" {
		say("no_loss", nil)

		return nil
	}
	say("losses", map[string]any{"count": len(names), "months": strings.Join(names, ", ")})
	if len(months) < 3 { // Too few to say what is usual.
		return nil
	}
	var most int64
	var why category
	for _, c := range l.set {
		if !slices.Contains(inResult, c.part) || c.part == partTeam && !l.shows {
			continue
		}
		own := func(one category) bool { return one.id == c.id }
		mine := l.total([]string{worst}, own)
		if off := (l.total(months, own)-mine)/int64(len(months)-1) - mine; off > most {
			most, why = off, c
		}
	}
	if most < -l.gained([]string{worst})/2 { // Nothing alone explains it.
		return nil
	}
	name, err := why.called(l.tx)
	if err != nil {
		return err
	}
	key := "because_more"
	if why.part == partRevenue {
		key = "because_less"
	}
	month, err := l.tx.Text("finance.month."+worst[5:7], nil)
	say(key, map[string]any{"month": month, "category": name, "amount": l.money(most)})

	return err
}

// yearBefore compares a year with the same months of the one before it, when the agency already had entries in all of them.
func (l *ledger) yearBefore(ctx context.Context, year string, say func(string, map[string]any)) error {
	if year == "" {
		return nil
	}
	months := back(l.months)
	if months[0] < l.first {
		return nil
	}
	before := &ledger{books: &books{}, cash: l.cash}
	*before.books = *l.books
	if err := before.read(ctx, months); err != nil {
		return err
	}
	worth := before.gained(months)
	key := "before_" + resultKey(worth)
	say(key, map[string]any{"year": months[0][:4], "amount": l.money(max(worth, -worth)), "count": len(months)})

	return nil
}

// back are the same months, one year before.
func back(months []string) []string {
	all := []string{}
	for _, month := range months {
		all = append(all, sdk.AddMonths(month, -12, 0))
	}

	return all
}

// lines are the accounts of the statement for an accountant, with the sum that comes after some of them.
var lines = []struct {
	part, sum string
}{{partRevenue, ""}, {partTax, "net"}, {partJob, "gross"}, {partTeam, ""}, {partFixed, "operating"}, {partBank, ""}, {partGain, ""}}

// oneYear is the choice of the accounting pages.
func (l *ledger) oneYear(q sdk.SumsQuery) (sdk.SumsChoice, string) {
	years := l.years()
	// In January, the year that just ended says more than a single month.
	usual := years[0]
	if l.today[5:7] == "01" && len(years) > 1 {
		usual = years[1]
	}
	year, choice := usual, sdk.SumsChoice{Name: "year", Label: "finance.result.year"}
	for _, one := range years {
		option := sdk.Option{Value: one, Text: one}
		if one == q.Values["year"] {
			year = one
		}
		if one == usual {
			option.Value = ""
		}
		choice.Options = append(choice.Options, option)
	}
	if year != usual {
		choice.Value = year
	}

	return choice, year
}

func accountingResult(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.Report, error) {
	l, report, company, err := openLedger(ctx, tx, q, true)
	if err != nil {
		return nil, err
	}
	report.Title, report.About = sdk.Notice{Key: "finance.result.dre_title"}, &sdk.Notice{Key: "finance.result.dre_about", Values: map[string]any{"count": len(report.Currencies)}}
	if l == nil {
		return report, nil
	}
	choice, year := l.oneYear(q)
	report.Title = sdk.Notice{Key: "finance.result.dre_of", Values: map[string]any{"year": year}}
	report.Choices = []sdk.SumsChoice{choice}
	if company != nil {
		report.Choices = append(report.Choices, *company)
	}
	months := l.of(year)
	before := back(months)
	compares := slices.Contains(l.years(), before[0][:4])
	per := sdk.SumsChoice{Name: "per", Label: "finance.result.columns", Buttons: true, Options: []sdk.Option{{Label: "finance.result.months"}, {Value: byQuarter, Label: "finance.result.quarters"}}}
	if compares {
		per.Options = append(per.Options, sdk.Option{Value: byYear, Label: "finance.result.year_before"})
	}
	if wanted := q.Values["per"]; slices.ContainsFunc(per.Options, func(one sdk.Option) bool { return one.Value == wanted }) {
		per.Value = wanted
	}
	s := &sheet{ledger: l, share: q.Values["share"] != withoutPer, change: per.Value == byYear}
	detail, share := chosen("detail", "finance.result.detail", shortened, q, "finance.result.detailed", "finance.result.short"), chosen("share", "finance.result.share", withoutPer, q, "finance.result.share_on", "finance.result.share_off")
	report.More = []sdk.SumsChoice{per, l.ways("finance.result.regime", "finance.result.accrual", "finance.result.cash"), detail, share}
	if s.change { // The links of the lines are of the year of the page, and the year before is only to compare.
		old := &ledger{books: &books{}, cash: l.cash}
		*old.books = *l.books
		if err := old.read(ctx, before); err != nil {
			return nil, err
		}
		if err := l.read(ctx, months); err != nil {
			return nil, err
		}
		l.join(old)
		s.columns = []column{{ReportColumn: sdk.ReportColumn{Text: before[0][:4]}, months: before}, {ReportColumn: sdk.ReportColumn{Text: year}, months: months}}
		if before[0] < l.first { // The agency did not have entries in all of them yet.
			s.columns[0].About = &sdk.Notice{Key: "finance.result.since", Values: map[string]any{"month": monthName(l.tx, l.first)}}
		}
	} else {
		if err := l.read(ctx, months); err != nil {
			return nil, err
		}
		if s.columns = l.byMonths(); per.Value == byQuarter {
			s.columns = l.byQuarters()
		}
		s.columns = l.withTotal(s.columns)
	}
	measures, err := l.margins()
	if err != nil {
		return nil, err
	}
	table, err := s.statement(detail.Value == "")
	if err != nil {
		return nil, err
	}
	table.Label = report.Title
	if len(measures) > 0 {
		report.Blocks = append(report.Blocks, sdk.ReportBlock{Measures: measures})
	}
	official := []sdk.Notice{{Key: "finance.result.official_no"}, {Key: "finance.result.official_gain"}, {Key: "finance.result.official_percent"}}
	report.Blocks = append(report.Blocks, sdk.ReportBlock{Table: table}, sdk.ReportBlock{Explain: &sdk.Explain{Label: sdk.Notice{Key: "finance.result.official"}, Lines: official}})

	return report, nil
}

// chosen is a choice between two options, the usual one first.
func chosen(name, label, other string, q sdk.SumsQuery, usual, second string) sdk.SumsChoice {
	choice := sdk.SumsChoice{Name: name, Label: label, Buttons: true, Options: []sdk.Option{{Label: usual}, {Value: other, Label: second}}}
	if q.Values[name] == other {
		choice.Value = other
	}

	return choice
}

// join brings the amounts of other months. A category that only they have gets a line, whose link has nothing to open.
func (l *ledger) join(other *ledger) {
	for id, months := range other.worth {
		if l.worth[id] == nil {
			l.worth[id] = map[string]int64{}
		}
		for month, amount := range months {
			l.worth[id][month] += amount
		}
	}
}

// statement has the accounts with their numbers, and the sums between them.
func (s *sheet) statement(detailed bool) (*sdk.ReportTable, error) {
	table := &sdk.ReportTable{Columns: s.head()}
	about := "finance.result.dre_lines"
	if s.change {
		about = "finance.result.dre_compared"
	}
	table.About = &sdk.Notice{Key: about, Values: map[string]any{"regime": map[bool]string{true: "cash", false: "accrual"}[s.cash], "detailed": strconv.FormatBool(detailed)}}
	done := []string{}
	for at, line := range lines {
		if line.part == partGain {
			if !s.hasPart(partGain) {
				continue
			}
			row, err := s.sum("finance.result.before_gain", done...)
			if err != nil {
				return nil, err
			}
			table.Rows = append(table.Rows, row)
		}
		number := strconv.Itoa(at + 1)
		cells, err := s.cells(func(months []string) int64 { return s.total(months, ofParts(line.part)) }, false)
		if err != nil {
			return nil, err
		}
		row := sdk.ReportRow{Number: number, Label: &sdk.Notice{Key: "finance.result.account_" + line.part}, Cells: cells}
		if line.part == partTeam && !s.shows {
			row.About = &sdk.Notice{Key: "finance.sums.team_total"}
		}
		table.Rows = append(table.Rows, row)
		if detailed {
			parts, err := s.categories(line.part, number)
			if err != nil {
				return nil, err
			}
			table.Rows = append(table.Rows, parts...)
		}
		done = append(done, line.part)
		if line.sum != "" {
			row, err := s.sum("finance.result.sum_"+line.sum, done...)
			if err != nil {
				return nil, err
			}
			table.Rows = append(table.Rows, row)
		}
	}
	last, err := s.sum("finance.result.sum_final", done...)
	if err != nil {
		return nil, err
	}
	table.Rows = append(table.Rows, last)
	partners, err := s.partners("finance.result.outside")
	if partners != nil {
		table.Rows = append(table.Rows, *partners)
	}

	return table, err
}

// margins are how much of the revenue is left at each step, and how much the agency has to charge to lose nothing.
func (l *ledger) margins() ([]sdk.Measure, error) {
	revenue := l.total(l.months, ofParts(partRevenue))
	if revenue <= 0 {
		return nil, nil
	}
	all := []sdk.Measure{}
	for _, one := range []struct {
		name  string
		parts []string
	}{{"gross", inResult[:3]}, {"operating", inResult[:5]}, {"final", inResult}} {
		per, err := sdk.Prorate(l.total(l.months, ofParts(one.parts...)), 1000, revenue)
		if err != nil {
			return nil, err
		}
		all = append(all, sdk.Measure{Label: "finance.result.margin_" + one.name, Permille: &per, About: sdk.Notice{Key: "finance.result.margin_" + one.name + "_about"}})
	}
	even, err := l.breakEven()
	if err != nil {
		return nil, err
	}
	need := sdk.Measure{Label: "finance.result.break_even", About: sdk.Notice{Key: "finance.result.break_even_none"}}
	if even != nil {
		need.Amount, need.About.Key = &even.need, "finance.result.break_even_about"
	}

	return append(all, need), nil
}
