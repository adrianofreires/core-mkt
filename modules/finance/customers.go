package finance

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What each client brings, and what happens without them (EM-143). What is left of a client is the revenue, without the taxes on it
// and without the expenses that exist only because of them. Together, the lines are the gross profit of the income statement.

const (
	// The classes of the ABC curve: the first ones bring most of the revenue, and the next ones almost all of the rest.
	firstClass  = 800
	secondClass = 950
	// A client that brings more than this is a risk by itself, and a contract that ends within these days is one too.
	bigShare   = 300
	endsWithin = 90
	// quietMonths is how long a client without a contract may bring nothing before the page treats them as gone.
	quietMonths = 2
	// fewMinutes is how little time says nothing about an hour.
	fewMinutes = 60
)

// customer is a client in the period of the page, or what has none.
type customer struct {
	id, name               string
	revenue, tax, jobs     int64 // The last two without a sign.
	minutes                int64
	class                  int // 0, 1, or 2.
	share, reached         int64
	last                   string // The last month that they brought something.
	gone, loses            bool   // Without who loses, the agency would have a loss.
	reasons                []sdk.Notice
	taxShared              bool
	without, perHour, risk int64
}

func (c customer) left() int64 { return c.revenue - c.tax - c.jobs }

// customers are those of the period, who brings the most first, and what has no client at the end.
type customers struct {
	*ledger
	all        []customer
	none       customer
	profit     int64
	revenue    int64
	spent      int64 // Without a sign.
	knowsHours bool
}

func (c *customers) used() bool { return c.revenue != 0 || len(c.all) > 0 }

// readCustomers adds up each client by the month of the work.
func (l *ledger) readCustomers(ctx context.Context) (*customers, error) {
	found := &customers{ledger: l, profit: l.gained(l.months), revenue: l.total(l.months, ofParts(partRevenue))}
	found.spent = found.revenue - found.profit
	type sum struct {
		client, category, kind string
		amount                 int64
	}
	rows, err := l.tx.Query(ctx, `
		SELECT COALESCE(e.client_id::text, ''), e.category_id, e.kind, SUM(e.amount)::bigint FROM mod_finance.entries e
		WHERE e.tenant_id = core.rls_tenant_id() AND e.kind <> 'move' AND e.account_id = ANY($1::uuid[]) AND e.belongs_on BETWEEN $2::date AND $3::date
		GROUP BY e.client_id, e.category_id, e.kind`, l.all, l.month, l.end)
	sums, err := sdk.Collect(rows, err, func(row sdk.Scanner, s *sum) error { return row.Scan(&s.client, &s.category, &s.kind, &s.amount) })
	if err != nil {
		return nil, err
	}
	by := map[string]*customer{"": {}}
	var shared int64 // Taxes that nobody said of which client they are.
	for _, s := range sums {
		part := l.partOf(s.category)
		if !slices.Contains([]string{partRevenue, partTax, partJob}, part) {
			continue
		}
		c := by[s.client]
		if c == nil {
			c = &customer{id: s.client}
			by[s.client] = c
		}
		if (part == partRevenue) == (s.kind == kindOut) {
			s.amount = -s.amount
		}
		switch {
		case part == partRevenue:
			c.revenue += s.amount
		case part == partJob:
			c.jobs += s.amount
		case s.client == "":
			shared += s.amount
		default:
			c.tax += s.amount
		}
	}
	if err := shareTax(by, shared); err != nil {
		return nil, err
	}
	found.none = *by[""]
	delete(by, "")
	ids := []string{}
	for id := range by {
		ids = append(ids, id)
	}
	if err := found.describe(ctx, by, ids); err != nil {
		return nil, err
	}

	return found, found.classify()
}

// shareTax divides the taxes of the sales by what each client brought, because most agencies pay a single one for all of them.
func shareTax(by map[string]*customer, tax int64) error {
	ids, weights := []string{}, []int64{}
	for id, c := range by {
		if c.revenue > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		by[""].tax += tax

		return nil
	}
	slices.Sort(ids)
	for _, id := range ids {
		weights = append(weights, by[id].revenue)
	}
	parts, err := sdk.Allocate(tax, weights)
	if err != nil {
		return err
	}
	for n, id := range ids {
		by[id].tax += parts[n]
		by[id].taxShared = parts[n] > 0
	}

	return nil
}

// describe finds the names, the hours, and until when each client stays.
func (f *customers) describe(ctx context.Context, by map[string]*customer, ids []string) error {
	known, err := f.tx.ClientsByID(ctx, ids...)
	if err != nil {
		return err
	}
	hours, err := f.tx.HoursByClient(ctx, f.month, f.end)
	if err != nil {
		return err
	}
	f.knowsHours = hours != nil
	var until map[string]string
	if contracts := f.tx.Bills(contractKey); contracts != nil {
		if until, err = contracts.Running(ctx, f.tx); err != nil {
			return err
		}
	}
	revenues := []string{}
	for _, c := range f.set {
		if c.part == partRevenue {
			revenues = append(revenues, c.id)
		}
	}
	type last struct{ client, month string }
	rows, err := f.tx.Query(ctx, `
		SELECT e.client_id::text, DATE_TRUNC('month', MAX(e.belongs_on))::date::text FROM mod_finance.entries e
		WHERE e.tenant_id = core.rls_tenant_id() AND e.kind = 'in' AND e.client_id = ANY($1::uuid[]) AND e.category_id = ANY($2::text[]) AND e.belongs_on <= $3::date GROUP BY e.client_id`, ids, revenues, f.today)
	lasts, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *last) error { return row.Scan(&l.client, &l.month) })
	if err != nil {
		return err
	}
	for _, one := range lasts {
		by[one.client].last = one.month
	}
	if f.waitings, err = f.open(ctx); err != nil {
		return err
	}
	quiet, soon := sdk.AddMonths(monthOf(f.today), -quietMonths, 0), sdk.AddDays(f.today, endsWithin)
	for id, c := range by {
		end, runs := until[id]
		c.name, c.minutes, c.gone = known[id].Name, hours[id], !runs && c.last < quiet
		if c.gone {
			continue
		}
		if runs && end != "" && end <= soon {
			date, err := f.tx.Date(end)
			if err != nil {
				return err
			}
			c.reasons = append(c.reasons, sdk.Notice{Key: "finance.result.why_ends", Values: map[string]any{"date": date}})
		}
		var owed int64
		since := ""
		for _, e := range f.lateOnes(kindIn) {
			if e.ClientID == id {
				owed += e.Amount
				since = cmp.Or(since, e.Due)
			}
		}
		if owed > 0 {
			date, err := f.tx.Date(since)
			if err != nil {
				return err
			}
			c.reasons = append(c.reasons, sdk.Notice{Key: "finance.result.why_owes", Values: map[string]any{"amount": f.money(owed), "date": date}})
		}
	}
	for _, c := range by {
		f.all = append(f.all, *c)
	}
	slices.SortFunc(f.all, func(a, b customer) int {
		return cmp.Or(cmp.Compare(b.revenue, a.revenue), strings.Compare(a.name, b.name), strings.Compare(a.id, b.id))
	})

	return nil
}

// classify says in which class each client is, and what the agency would be without them.
func (f *customers) classify() error {
	var before int64
	for n := range f.all {
		c := &f.all[n]
		var err error
		c.class = 2
		if f.revenue > 0 {
			if c.share, err = sdk.Prorate(c.revenue, 1000, f.revenue); err != nil {
				return err
			}
			reached, err := sdk.Prorate(before, 1000, f.revenue)
			if err != nil {
				return err
			}
			if c.reached, err = sdk.Prorate(before+c.revenue, 1000, f.revenue); err != nil {
				return err
			}
			switch {
			case c.revenue <= 0:
			case reached < firstClass: // Who crosses the limit stays in the class above it.
				c.class = 0
			case reached < secondClass:
				c.class = 1
			}
		}
		before += c.revenue
		if c.minutes >= fewMinutes {
			if c.perHour, err = sdk.Prorate(c.left(), 60, c.minutes); err != nil {
				return err
			}
		}
		c.without = f.profit - c.left()
		if c.gone {
			continue
		}
		if f.profit > 0 {
			if c.risk, err = sdk.Prorate(c.left(), 100, f.profit); err != nil {
				return err
			}
			c.loses = c.without < 0
		}
		if c.share > bigShare {
			c.reasons = append([]sdk.Notice{{Key: "finance.result.why_big", Values: map[string]any{"percent": (c.share + 5) / 10}}}, c.reasons...)
		}
		if c.loses {
			c.reasons = append([]sdk.Notice{{Key: "finance.result.why_loss"}}, c.reasons...)
		}
	}

	return nil
}

func amountCell(amount int64) sdk.ReportCell  { return sdk.ReportCell{Amount: &amount} }
func percentCell(tenths int64) sdk.ReportCell { return sdk.ReportCell{Permille: &tenths} }

// detail shows where what is left of a client comes from, and the result without them.
func (f *customers) detail(c customer) *sdk.RowDetail {
	tax := sdk.SumLine{Label: &sdk.Notice{Key: "finance.part.tax"}, Amount: c.tax, Less: true}
	if c.taxShared {
		tax.About = &sdk.Notice{Key: "finance.result.tax_shared"}
	}
	detail := &sdk.RowDetail{Notes: []sdk.Notice{}, Statements: []sdk.Statement{{
		Label: sdk.Notice{Key: "finance.result.left_title"},
		Lines: []sdk.SumLine{
			{Label: &sdk.Notice{Key: "finance.part.revenue"}, Amount: c.revenue}, tax,
			{Label: &sdk.Notice{Key: "finance.part.job"}, About: &sdk.Notice{Key: "finance.result.jobs_his"}, Amount: c.jobs, Less: true},
			{Label: &sdk.Notice{Key: "finance.result.left"}, Amount: c.left(), Strong: true},
		},
	}}, Go: &sdk.Go{Label: sdk.Notice{Key: "finance.result.see_client"}, Query: url.Values{"currency": {f.currency}, "client": {c.id}, "belongs": {f.month + ".." + f.end}}}}
	switch {
	case !f.knowsHours:
	case c.minutes == 0:
		detail.Notes = append(detail.Notes, sdk.Notice{Key: "finance.result.no_hours"})
	case c.minutes < fewMinutes:
		detail.Notes = append(detail.Notes, sdk.Notice{Key: "finance.result.few_hours", Values: map[string]any{"time": sdk.Clock(c.minutes)}})
	default:
		detail.Notes = append(detail.Notes, sdk.Notice{Key: "finance.result.hours", Values: map[string]any{"time": sdk.Clock(c.minutes), "amount": f.money(c.perHour)}})
	}
	if c.gone {
		detail.Notes = append(detail.Notes, sdk.Notice{Key: "finance.result.gone_risk"})

		return detail
	}
	detail.Statements = append(detail.Statements, sdk.Statement{
		Label: sdk.Notice{Key: "finance.result.without_title"}, About: &sdk.Notice{Key: "finance.result.without_about"},
		Lines: []sdk.SumLine{
			{Label: &sdk.Notice{Key: "finance.result.period_" + resultKey(f.profit)}, Amount: f.profit},
			{Label: &sdk.Notice{Key: "finance.result.left_his"}, Amount: c.left(), Less: true},
			{Label: &sdk.Notice{Key: "finance.result.without_" + resultKey(c.without)}, Amount: c.without, Strong: true},
		},
	})
	for _, reason := range c.reasons {
		if reason.Key != "finance.result.why_loss" {
			detail.Notes = append(detail.Notes, reason)
		}
	}

	return detail
}

// goneTag says since when a client brings nothing.
func (f *customers) goneTag(c customer) *sdk.Say {
	if !c.gone || c.last == "" {
		return nil
	}

	return &sdk.Say{Text: sdk.Notice{Key: "finance.result.gone", Values: map[string]any{"month": monthName(f.tx, c.last)}}}
}

// openCustomers reads the page of a period. Without accounts, found is nil and the report only says how to start.
func openCustomers(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery, simple bool) (found *customers, report *sdk.Report, year string, err error) {
	q.Values = map[string]string{"year": q.Values["year"]}
	l, report, _, err := openLedger(ctx, tx, q, false)
	if err != nil || l == nil {
		return nil, report, "", err
	}
	var choice sdk.SumsChoice
	var months []string
	if simple {
		choice, months = l.lastOnes(q)
	} else {
		choice, year = l.oneYear(q)
		months = l.of(year)
	}
	report.Choices = []sdk.SumsChoice{choice}
	if err := l.read(ctx, months); err != nil {
		return nil, nil, "", err
	}
	found, err = l.readCustomers(ctx)

	return found, report, year, err
}

func simpleClients(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.Report, error) {
	f, report, _, err := openCustomers(ctx, tx, q, true)
	if err != nil {
		return nil, err
	}
	report.Title, report.About = sdk.Notice{Key: "finance.result.clients"}, &sdk.Notice{Key: "finance.result.clients_about"}
	if f == nil {
		return report, nil
	}
	report.Blocks = []sdk.ReportBlock{{Says: f.says()}}
	if !f.used() {
		return report, nil
	}
	report.Blocks = append(report.Blocks, sdk.ReportBlock{Explain: &sdk.Explain{Label: sdk.Notice{Key: "finance.result.left_what"}, Lines: []sdk.Notice{{Key: "finance.result.left_is"}, {Key: "finance.result.left_not"}}}})
	table := &sdk.ReportTable{Label: sdk.Notice{Key: "finance.result.clients"}, About: &sdk.Notice{Key: "finance.result.clients_open"}}
	columns := []string{"revenue", "share_of", "left"}
	hours := slices.ContainsFunc(f.all, func(c customer) bool { return c.minutes >= fewMinutes })
	if hours {
		columns = append(columns, "per_hour")
	}
	table.Columns = columnsOf(columns...)
	row := func(c customer, of sdk.ReportRow) sdk.ReportRow {
		of.Cells = []sdk.ReportCell{amountCell(c.revenue), percentCell(c.share), amountCell(c.left())}
		if hours {
			cell := sdk.ReportCell{}
			if c.minutes >= fewMinutes {
				cell = amountCell(c.perHour)
			}
			of.Cells = append(of.Cells, cell)
		}

		return of
	}
	for class := range 3 {
		mine := slices.DeleteFunc(slices.Clone(f.all), func(c customer) bool { return c.class != class })
		if len(mine) == 0 {
			continue
		}
		name := "finance.result.class_" + strconv.Itoa(class+1)
		table.Rows = append(table.Rows, sdk.ReportRow{Kind: sdk.RowGroup, Label: &sdk.Notice{Key: name, Values: map[string]any{"count": len(mine)}}, About: &sdk.Notice{Key: name + "_about"}})
		for _, c := range mine {
			one := sdk.ReportRow{Text: c.name, Tag: f.goneTag(c), Detail: f.detail(c)}
			if c.loses {
				one.Tag = &sdk.Say{Text: sdk.Notice{Key: "finance.result.why_loss"}, Tone: sdk.ToneWarning}
			}
			table.Rows = append(table.Rows, row(c, one))
		}
	}
	if none, err := f.withoutClient(); err != nil {
		return nil, err
	} else if none != nil {
		table.Rows = append(table.Rows, row(*none, sdk.ReportRow{Label: &sdk.Notice{Key: "finance.result.no_client"}, About: &sdk.Notice{Key: "finance.result.no_client_about"}}))
	}
	report.Blocks = append(report.Blocks, sdk.ReportBlock{Table: table})

	return report, nil
}

// withoutClient is the line of what nobody said of which client it is, or nil.
func (f *customers) withoutClient() (*customer, error) {
	none := f.none
	if none.revenue == 0 && none.tax == 0 && none.jobs == 0 {
		return nil, nil
	}
	var err error
	if f.revenue > 0 {
		none.share, err = sdk.Prorate(none.revenue, 1000, f.revenue)
	}

	return &none, err
}

func columnsOf(names ...string) (all []sdk.ReportColumn) {
	for _, name := range names {
		all = append(all, sdk.ReportColumn{Label: &sdk.Notice{Key: "finance.result.column_" + name}, Words: name == "class" || name == "reasons"})
	}

	return all
}

// says tells first what the agency risks.
func (f *customers) says() []sdk.Say {
	says := []sdk.Say{}
	say := func(key string, tone sdk.Tone, values map[string]any) {
		says = append(says, sdk.Say{Text: sdk.Notice{Key: "finance.result." + key, Values: values}, Tone: tone})
	}
	if !f.used() {
		say("nobody", "", nil)

		return says
	}
	names := []string{}
	for _, c := range f.all {
		if c.loses {
			names = append(names, c.name)
		}
	}
	switch {
	case f.profit <= 0:
		say("already_loss", sdk.ToneDanger, nil)
	case len(names) > 0:
		say("who_loses", sdk.ToneWarning, map[string]any{"count": len(names), "names": strings.Join(names, ", ")})
	case len(f.all) > 0:
		say("nobody_loses", "", nil)
	}
	if len(f.all) > 0 && f.all[0].share > 0 {
		say("top", "", map[string]any{"name": f.all[0].name, "percent": (f.all[0].share + 5) / 10})
	}
	timed := slices.DeleteFunc(slices.Clone(f.all), func(c customer) bool { return c.gone || c.minutes < fewMinutes })
	if len(timed) > 1 {
		least := slices.MinFunc(timed, func(a, b customer) int { return cmp.Compare(a.perHour, b.perHour) })
		say("least_hour", "", map[string]any{"name": least.name, "amount": f.money(least.perHour)})
	}
	if f.none.jobs > 0 {
		say("jobs_of_nobody", "", map[string]any{"amount": f.money(f.none.jobs)})
	}
	if len(f.currencies) > 1 {
		key := "other_currencies"
		if f.currency != f.currencies[0] {
			key = "this_currency"
		}
		say(key, "", nil)
	}

	return says
}

func abcClients(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.Report, error) {
	f, report, year, err := openCustomers(ctx, tx, q, false)
	if err != nil {
		return nil, err
	}
	report.Title, report.About = sdk.Notice{Key: "finance.result.abc_title"}, &sdk.Notice{Key: "finance.result.abc_about", Values: map[string]any{"count": len(report.Currencies)}}
	if f == nil {
		return report, nil
	}
	report.Title = sdk.Notice{Key: "finance.result.abc_of", Values: map[string]any{"year": year}}
	if !f.used() {
		report.Blocks = []sdk.ReportBlock{{Says: f.says()}}

		return report, nil
	}
	table := &sdk.ReportTable{Label: report.Title, About: &sdk.Notice{Key: "finance.result.abc_rule"}, First: &sdk.Notice{Key: "finance.file.col_client"}, Columns: columnsOf("class", "gross", "percent", "reached", "direct", "margin", "margin_percent")}
	cells := func(c customer) ([]sdk.ReportCell, error) {
		margin := sdk.ReportCell{}
		if c.revenue > 0 {
			percent, err := sdk.Prorate(c.left(), 1000, c.revenue)
			if err != nil {
				return nil, err
			}
			margin = percentCell(percent)
		}

		return []sdk.ReportCell{{Texts: []sdk.Notice{}}, amountCell(c.revenue), percentCell(c.share), {Texts: []sdk.Notice{}}, amountCell(-c.tax - c.jobs), amountCell(c.left()), margin}, nil
	}
	whole := customer{share: 1000}
	add := func(c customer, row sdk.ReportRow, classed bool) error {
		if row.Cells, err = cells(c); err != nil {
			return err
		}
		if classed {
			row.Cells[0].Texts = []sdk.Notice{{Key: "finance.result.letter_" + strconv.Itoa(c.class+1)}}
			row.Cells[3] = percentCell(c.reached)
		}
		whole.revenue, whole.tax, whole.jobs = whole.revenue+c.revenue, whole.tax+c.tax, whole.jobs+c.jobs
		table.Rows = append(table.Rows, row)

		return nil
	}
	for n, c := range f.all {
		if err := add(c, sdk.ReportRow{Number: strconv.Itoa(n + 1), Text: c.name, Tag: f.goneTag(c), Detail: f.detail(c)}, true); err != nil {
			return nil, err
		}
	}
	none, err := f.withoutClient()
	if err != nil {
		return nil, err
	}
	if none != nil {
		if err := add(*none, sdk.ReportRow{Label: &sdk.Notice{Key: "finance.result.no_client"}, About: &sdk.Notice{Key: "finance.result.no_client_about"}}, false); err != nil {
			return nil, err
		}
	}
	total := sdk.ReportRow{Kind: sdk.RowSum, Label: &sdk.Notice{Key: "finance.result.total"}}
	if total.Cells, err = cells(whole); err != nil {
		return nil, err
	}
	table.Rows = append(table.Rows, total)
	report.Blocks = []sdk.ReportBlock{{Table: table}, {Explain: &sdk.Explain{Label: sdk.Notice{Key: "finance.result.margin_what"}, Lines: []sdk.Notice{{Key: "finance.result.margin_is"}, {Key: "finance.result.margin_tax"}}}}}

	return report, nil
}

func riskyClients(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.Report, error) {
	f, report, year, err := openCustomers(ctx, tx, q, false)
	if err != nil {
		return nil, err
	}
	report.Title, report.About = sdk.Notice{Key: "finance.result.risks_title"}, &sdk.Notice{Key: "finance.result.risks_about", Values: map[string]any{"count": len(report.Currencies)}}
	if f == nil {
		return report, nil
	}
	report.Title = sdk.Notice{Key: "finance.result.risks_of", Values: map[string]any{"year": year}}
	staying := slices.DeleteFunc(slices.Clone(f.all), func(c customer) bool { return c.gone })
	if len(staying) == 0 {
		report.Blocks = []sdk.ReportBlock{{Says: []sdk.Say{{Text: sdk.Notice{Key: "finance.result.nobody"}}}}}

		return report, nil
	}
	slices.SortStableFunc(staying, func(a, b customer) int { return cmp.Compare(b.left(), a.left()) })
	table := &sdk.ReportTable{
		Label: report.Title, First: &sdk.Notice{Key: "finance.file.col_client"}, Columns: columnsOf("risk", "without", "margin", "covers", "reasons"),
		About: &sdk.Notice{Key: "finance.result.risks_base", Values: map[string]any{"result": resultKey(f.profit), "amount": f.money(max(f.profit, -f.profit)), "spent": f.money(f.spent)}},
	}
	for _, c := range staying {
		risk, covers, why := sdk.ReportCell{}, sdk.ReportCell{}, sdk.ReportCell{Texts: c.reasons}
		if f.profit > 0 {
			risk.Ratio = &c.risk
			if c.loses {
				risk.Tone = sdk.ToneDanger
			}
		}
		if f.spent > 0 {
			percent, err := sdk.Prorate(c.revenue, 1000, f.spent)
			if err != nil {
				return nil, err
			}
			covers = percentCell(percent)
		}
		if len(c.reasons) == 0 {
			why.Texts = []sdk.Notice{{Key: "finance.result.why_none"}}
		}
		without := amountCell(c.without)
		if c.without < 0 {
			without.Tone = sdk.ToneDanger
		}
		table.Rows = append(table.Rows, sdk.ReportRow{Text: c.name, Detail: f.detail(c), Cells: []sdk.ReportCell{risk, without, amountCell(c.left()), covers, why}})
	}
	report.Blocks = []sdk.ReportBlock{{Table: table}, {Explain: &sdk.Explain{Label: sdk.Notice{Key: "finance.result.risk_how"}, Lines: []sdk.Notice{{Key: "finance.result.risk_index"}, {Key: "finance.result.risk_margin"}, {Key: "finance.result.risk_gone"}}}}}

	return report, nil
}
