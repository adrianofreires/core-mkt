package finance

import (
	"cmp"
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The cash flow (EM-144): what came in and went out of the accounts, and what will. The future has only what somebody already agreed on:
// open entries, expenses and invoices that repeat, and the charges of the contracts. The single guess is the tax on those charges, which the page
// calls an estimate, because without it the future would look better than it is.

const (
	// monthsToCome is how many months the forecast has after the current one, and taxMonths how many finished ones say how much tax
	// the agency usually pays.
	monthsToCome = 5
	taxMonths    = 12

	goOn = "on" // The contracts that end go on.
)

// event is money that comes in, or that goes out when it is negative.
type event struct {
	day    string
	amount int64
	text   string
	label  *sdk.Notice
	about  *sdk.Notice
	team   bool // Of the team, for who may only know the total.
}

// forecast is what should happen from today on.
type forecast struct {
	*books
	until    string
	events   []event
	ending   []sdk.Ending
	goesOn   bool
	lateIn   int64 // Nobody knows when it comes, so it is in no month.
	lateOut  int64 // As if it was paid today.
	taxed    bool  // Whether there is an estimate.
	theirs   int64 // What of the balance is of the clients.
	accounts accountSet
	expected map[string]int64 // The revenue of each month of work that is no entry yet.
}

func (b *books) forecast(ctx context.Context, goesOn bool) (*forecast, error) {
	f := &forecast{books: b, goesOn: goesOn, expected: map[string]int64{}}
	f.until = lastDay(sdk.AddMonths(monthOf(b.today), monthsToCome, 0))
	var err error
	if f.accounts, err = accountsOf(ctx, b.tx); err != nil {
		return nil, err
	}
	all, err := balances(ctx, b.tx, b.ids...)
	if err != nil {
		return nil, err
	}
	for _, id := range b.ids {
		f.balance += all[id]
	}
	clients, err := entrustedTo(ctx, b.tx, b.set)
	if err != nil {
		return nil, err
	}
	for _, one := range clients {
		if one.currency == b.currency {
			f.theirs += max(one.held, 0)
		}
	}
	for _, step := range []func(context.Context) error{f.known, f.repeating, f.recurring, f.contracted, f.taxes} {
		if err := step(ctx); err != nil {
			return nil, err
		}
	}
	f.joinTeam()
	// On the same day the agency pays first, which is the worst that may happen.
	slices.SortStableFunc(f.events, func(a, b event) int { return cmp.Or(cmp.Compare(a.day, b.day), cmp.Compare(a.amount, b.amount)) })

	return f, nil
}

func (f *forecast) add(one event) {
	one.day = max(one.day, f.today)
	if one.day <= f.until && one.amount != 0 {
		f.events = append(f.events, one)
	}
}

// known are the entries that nobody paid yet.
func (f *forecast) known(ctx context.Context) error {
	all, err := f.open(ctx)
	if err != nil {
		return err
	}
	for _, e := range all {
		late := e.Due < f.today
		if e.Kind == kindIn {
			if late {
				f.lateIn += e.Amount
			} else {
				f.add(event{day: e.Due, amount: e.Amount, text: e.Title})
			}

			continue
		}
		one := event{day: e.Due, amount: -e.Amount, text: e.Title}
		if e.isBill() {
			one.text, one.label = "", &sdk.Notice{Key: "finance.result.card_bill", Values: map[string]any{"card": f.accounts.find(e.ToAccountID).Name}}
		}
		if late {
			f.lateOut += e.Amount
			one.about = &sdk.Notice{Key: "finance.result.late"}
		}
		f.add(one)
	}
	hidden := f.set.hidden(f.tx)
	if len(hidden) == 0 {
		return nil
	}
	rows, err := f.tx.Query(ctx, `SELECT e.due_on::text, e.amount FROM mod_finance.entries e
		WHERE e.tenant_id = core.rls_tenant_id() AND e.paid_on IS NULL AND e.kind = 'out' AND e.account_id = ANY($1::uuid[]) AND e.category_id = ANY($2::text[])`, f.ids, hidden)
	_, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *event) error {
		if err := row.Scan(&one.day, &one.amount); err != nil {
			return err
		}
		if one.day < f.today {
			f.lateOut += one.amount
		}
		f.add(event{day: one.day, amount: -one.amount, team: true})

		return nil
	})

	return err
}

// repeating are the next times of the expenses that come back. That of a card leaves the account with the bill.
func (f *forecast) repeating(ctx context.Context) error {
	rows, err := f.tx.Query(ctx, selectSeries)
	all, err := sdk.Collect(rows, err, scanSeries)
	if err != nil || len(all) == 0 {
		return err
	}
	ids := []string{}
	for _, s := range all {
		ids = append(ids, s.EntryID)
	}
	rows, err = f.tx.Query(ctx, selectEntries+` AND e.id = ANY($1::uuid[])`, ids)
	entries, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return err
	}
	type rest struct {
		of     string
		amount int64
	}
	rows, err = f.tx.Query(ctx, `SELECT e.rest_of::text, SUM(e.amount)::bigint FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.rest_of = ANY($1::uuid[]) GROUP BY e.rest_of`, ids)
	rests, err := sdk.Collect(rows, err, func(row sdk.Scanner, r *rest) error { return row.Scan(&r.of, &r.amount) })
	if err != nil {
		return err
	}
	for _, s := range all {
		at := slices.IndexFunc(entries, func(e entry) bool { return e.ID == s.EntryID })
		if at < 0 {
			continue
		}
		e := entries[at]
		amount := e.Amount
		for _, r := range rests {
			if r.of == e.ID {
				amount += r.amount
			}
		}
		one := event{amount: -amount, text: e.Title, about: &sdk.Notice{Key: "finance.result.repeats"}, team: slices.Contains(f.set.hidden(f.tx), e.CategoryID)}
		account := f.accounts.find(e.AccountID)
		if e.isPurchase() {
			one.about = &sdk.Notice{Key: "finance.result.on_card", Values: map[string]any{"card": account.Name}}
			if account.PaysFrom == "" || !slices.Contains(f.ids, account.PaysFrom) {
				continue
			}
		} else if !slices.Contains(f.ids, e.AccountID) {
			continue
		}
		for day := s.next(); day != "" && day <= f.until; day = s.next() {
			one.day = day
			if e.isPurchase() {
				one.day = account.dueIn(account.billOf(day))
			}
			f.add(one)
			s.Base = day
		}
	}

	return nil
}

// recurring are the next invoices of those that come back, as [forecast.contracted] counts those of a contract.
func (f *forecast) recurring(ctx context.Context) error {
	rows, err := f.tx.Query(ctx, selectInvoiceSeries)
	all, err := sdk.Collect(rows, err, scanSeries)
	if err != nil || len(all) == 0 {
		return err
	}
	ids := []string{}
	for _, s := range all {
		ids = append(ids, s.EntryID)
	}
	rows, err = f.tx.Query(ctx, selectInvoices+` AND i.id = ANY($1::uuid[])`, ids)
	invoices, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil {
		return err
	}
	for _, s := range all {
		at := slices.IndexFunc(invoices, func(i invoice) bool { return i.ID == s.EntryID })
		if at < 0 || !slices.Contains(f.ids, invoices[at].AccountID) || invoices[at].Amount == 0 {
			continue
		}
		i := invoices[at]
		for day := s.next(); day != "" && day <= f.until; day = s.next() {
			f.add(event{day: day, amount: i.Amount - share(i.Amount, i.Withheld, 100_00), text: i.Title, about: &sdk.Notice{Key: "finance.result.repeats"}})
			f.expected[sdk.AddMonths(monthOf(day), s.Lag, 1)] += i.Amount
			s.Base = day
		}
	}

	return nil
}

// contracted are the charges of the contracts that are no invoice yet, without the tax that each client usually keeps. What is of
// the client comes in and goes out, so it is not here, and neither is a commission, which has no amount.
func (f *forecast) contracted(ctx context.Context) error {
	contracts := f.tx.Bills(contractKey)
	if contracts == nil {
		return nil
	}
	due, err := contracts.Due(ctx, f.tx, f.today, f.until)
	if err != nil {
		return err
	}
	waiting, _, err := unbilled(ctx, f.tx, due)
	if err != nil {
		return err
	}
	ending, err := contracts.Ending(ctx, f.tx, f.until)
	if err != nil {
		return err
	}
	renewed := map[string]bool{}
	for _, one := range ending {
		if one.Currency != f.currency {
			continue
		}
		f.ending = append(f.ending, one)
		if !f.goesOn {
			continue
		}
		for _, bill := range one.Bills {
			waiting = append(waiting, bill)
			renewed[bill.Key] = true
		}
	}
	waiting = slices.DeleteFunc(waiting, func(one sdk.Bill) bool { return one.Currency != f.currency || one.Amount == 0 })
	p, err := prepare(ctx, f.tx, waiting)
	if err != nil {
		return err
	}
	usual := map[string]int64{}
	for _, bill := range waiting {
		withheld := p.last[lastKey(bill.Record, bill.Once())].withheld
		if _, known := p.last[lastKey(bill.Record, bill.Once())]; !known {
			rate, asked := usual[bill.ClientID]
			if !asked {
				if rate, err = usuallyWithheld(ctx, f.tx, bill.ClientID); err != nil {
					return err
				}
				usual[bill.ClientID] = rate
			}
			withheld = rate
		}
		about := &sdk.Notice{Key: "finance.result.of_contract", Values: map[string]any{"title": bill.Title}}
		if renewed[bill.Key] {
			about.Key = "finance.result.if_renewed"
		}
		f.add(event{day: bill.Due, amount: bill.Amount - share(bill.Amount, withheld, 100_00), text: p.clients[bill.ClientID].Name, about: about})
		f.expected[belongs(bill)] += bill.Amount
	}

	return nil
}

// taxes guesses those of the sales, by what the agency paid in the last finished months. A month that already has one needs no guess.
func (f *forecast) taxes(ctx context.Context) error {
	now := monthOf(f.today)
	ids := func(part string) (all []string) {
		all = []string{}
		for _, c := range f.set {
			if c.part == part {
				all = append(all, c.id)
			}
		}

		return all
	}
	var sold, paid, day int64
	if err := f.tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(CASE WHEN e.kind = 'in' THEN e.amount ELSE -e.amount END) FILTER (WHERE e.category_id = ANY($4::text[])), 0)::bigint,
			COALESCE(SUM(e.amount) FILTER (WHERE e.category_id = ANY($5::text[]) AND e.invoice_id IS NULL), 0)::bigint,
			COALESCE(EXTRACT(DAY FROM MAX(COALESCE(e.due_on, e.paid_on)) FILTER (WHERE e.category_id = ANY($5::text[]) AND e.invoice_id IS NULL)), 0)::bigint
		FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.kind <> 'move' AND e.account_id = ANY($1::uuid[]) AND e.belongs_on >= $2::date AND e.belongs_on < $3::date`,
		f.all, sdk.AddMonths(now, -taxMonths, 0), now, ids(partRevenue), ids(partTax)).Scan(&sold, &paid, &day); err != nil {
		return err
	}
	if sold <= 0 || paid <= 0 {
		return nil
	}
	type month struct {
		first  string
		sold   int64
		hasTax bool
	}
	rows, err := f.tx.Query(ctx, `
		SELECT m.first::date::text,
			COALESCE((SELECT SUM(CASE WHEN e.kind = 'in' THEN e.amount ELSE -e.amount END) FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.account_id = ANY($1::uuid[])
				AND e.category_id = ANY($4::text[]) AND e.belongs_on = (m.first - INTERVAL '1 month')::date), 0)::bigint,
			EXISTS (SELECT 1 FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.account_id = ANY($1::uuid[]) AND e.category_id = ANY($5::text[]) AND e.invoice_id IS NULL
				AND (e.series_id IS NOT NULL AND EXISTS (SELECT 1 FROM mod_finance.repeats r WHERE r.tenant_id = e.tenant_id AND r.id = e.series_id)
					OR COALESCE(e.due_on, e.paid_on) BETWEEN m.first::date AND (m.first + INTERVAL '1 month - 1 day')::date))
		FROM GENERATE_SERIES($2::date, $3::date, INTERVAL '1 month') AS m (first) ORDER BY 1`, f.all, now, f.until, ids(partRevenue), ids(partTax))
	months, err := sdk.Collect(rows, err, func(row sdk.Scanner, m *month) error { return row.Scan(&m.first, &m.sold, &m.hasTax) })
	if err != nil {
		return err
	}
	for _, m := range months {
		base := m.sold + f.expected[sdk.AddMonths(m.first, -1, 0)]
		if m.hasTax || base <= 0 {
			continue
		}
		amount, err := sdk.Prorate(base, paid, sold)
		if err != nil {
			return err
		}
		f.taxed = true
		f.add(event{day: sdk.AddMonths(m.first, 0, int(day)), amount: -amount, label: &sdk.Notice{Key: "finance.part.tax"}, about: &sdk.Notice{Key: "finance.result.estimate"}})
	}

	return nil
}

// joinTeam leaves a single line in each month for what the team costs, when the person may not know more.
func (f *forecast) joinTeam() {
	at := map[string]int{}
	all := []event{}
	slices.SortStableFunc(f.events, func(a, b event) int { return cmp.Compare(a.day, b.day) })
	for _, one := range f.events {
		if !one.team {
			all = append(all, one)

			continue
		}
		place, seen := at[monthOf(one.day)]
		if seen {
			all[place].amount += one.amount

			continue
		}
		at[monthOf(one.day)] = len(all)
		all = append(all, event{day: one.day, amount: one.amount, label: &sdk.Notice{Key: "finance.part.team"}, about: &sdk.Notice{Key: "finance.sums.team_total"}, team: true})
	}
	f.events = all
}

// blocks are what both modes show of the future.
func (f *forecast) blocks() ([]sdk.ReportBlock, error) {
	date := func(day string) map[string]any {
		text, err := f.tx.Date(day)
		if err != nil {
			text = day
		}

		return map[string]any{"date": text}
	}
	table := &sdk.ReportTable{Label: sdk.Notice{Key: "finance.result.next_table"}, About: &sdk.Notice{Key: "finance.result.next_open"}, Columns: columnsOf("comes", "goes", "tightest", "ends")}
	balance := amountCell(f.balance)
	table.Rows = append(table.Rows, sdk.ReportRow{Kind: sdk.RowSum, Label: &sdk.Notice{Key: "finance.result.today", Values: date(f.today)}, Cells: []sdk.ReportCell{{Empty: true}, {Empty: true}, {Empty: true}, toned(balance)}})
	now, low, lowOn, short, shortOn := f.balance, f.balance, f.today, int64(0), ""
	for _, month := range monthsOf(monthOf(f.today), monthOf(f.until)) {
		var in, out int64
		least, leastOn := now, max(month, f.today)
		rows := []sdk.ReportRow{}
		for _, one := range f.events {
			if monthOf(one.day) != month {
				continue
			}
			now += one.amount
			cells := []sdk.ReportCell{{Empty: true}, {Empty: true}, {Texts: []sdk.Notice{{Key: "finance.result.on_day", Values: date(one.day)}}}, toned(amountCell(now))}
			if one.amount > 0 {
				in += one.amount
				cells[0] = amountCell(one.amount)
			} else {
				out += one.amount
				cells[1] = amountCell(one.amount)
			}
			if now < least {
				least, leastOn = now, one.day
			}
			rows = append(rows, sdk.ReportRow{Kind: sdk.RowPart, Text: one.text, Label: one.label, About: one.about, Cells: cells})
		}
		if least < low {
			low, lowOn = least, leastOn
		}
		if least < 0 && shortOn == "" {
			short, shortOn = least, leastOn
		}
		tight := toned(amountCell(least))
		tight.Texts = []sdk.Notice{{Key: "finance.result.on_day", Values: date(leastOn)}}
		table.Rows = append(append(table.Rows, sdk.ReportRow{Text: monthName(f.tx, month), Folds: len(rows) > 0, Cells: []sdk.ReportCell{amountCell(in), amountCell(out), tight, toned(amountCell(now))}}), rows...)
	}

	says := []sdk.Say{}
	say := func(key string, tone sdk.Tone, values map[string]any) {
		says = append(says, sdk.Say{Text: sdk.Notice{Key: "finance.result." + key, Values: values}, Tone: tone})
	}
	until := monthName(f.tx, monthOf(f.until))
	switch {
	case len(f.events) == 0:
		say("next_nothing", "", map[string]any{"month": until})
	case f.balance < 0:
		say("next_owes", sdk.ToneDanger, map[string]any{"amount": f.money(-f.balance)})
	case shortOn != "":
		values := date(shortOn)
		values["amount"] = f.money(-short)
		say("next_short", sdk.ToneDanger, values)
	default:
		values := date(lowOn)
		values["amount"], values["month"] = f.money(low), until
		say("next_enough", "", values)
	}
	if err := f.sayEnding(say, until); err != nil {
		return nil, err
	}
	if f.lateIn > 0 {
		say("next_late_in", "", map[string]any{"amount": f.money(f.lateIn)})
	}
	if f.lateOut > 0 {
		say("next_late_out", "", map[string]any{"amount": f.money(f.lateOut)})
	}
	if f.theirs > 0 {
		say("next_theirs", "", map[string]any{"amount": f.money(f.theirs)})
	}
	if len(f.currencies) > 1 {
		key := "other_currencies"
		if f.currency != f.currencies[0] {
			key = "this_currency"
		}
		say(key, "", nil)
	}
	why := &sdk.Explain{Label: sdk.Notice{Key: "finance.result.next_what"}, Lines: []sdk.Notice{{Key: "finance.result.next_has"}, {Key: "finance.result.next_lacks"}}}
	if f.taxed {
		why.Lines = append(why.Lines, sdk.Notice{Key: "finance.result.next_taxes"})
	}
	why.Lines = append(why.Lines, sdk.Notice{Key: "finance.result.next_name"})

	return []sdk.ReportBlock{{Says: says}, {Explain: why}, {Table: table}}, nil
}

func toned(cell sdk.ReportCell) sdk.ReportCell {
	if cell.Amount != nil && *cell.Amount < 0 {
		cell.Tone = sdk.ToneDanger
	}

	return cell
}

// sayEnding says how much depends on contracts that end.
func (f *forecast) sayEnding(say func(string, sdk.Tone, map[string]any), until string) error {
	if len(f.ending) == 0 {
		return nil
	}
	if f.goesOn {
		say("next_renewed", sdk.ToneWarning, map[string]any{"count": len(f.ending)})

		return nil
	}
	date, err := f.tx.Date(f.ending[0].Last)
	if err != nil {
		return err
	}
	var less int64
	for _, one := range f.ending {
		for _, bill := range one.Bills {
			less += bill.Amount
		}
	}
	key := "next_ending"
	if less == 0 {
		key = "next_ending_last"
	}
	say(key, "", map[string]any{"count": len(f.ending), "date": date, "amount": f.money(less), "month": until})

	return nil
}

// endings is the choice about the contracts that end, when there are any.
func (f *forecast) endings() []sdk.SumsChoice {
	if len(f.ending) == 0 {
		return nil
	}
	choice := sdk.SumsChoice{Name: "contracts", Label: "finance.result.endings", Buttons: true, Options: []sdk.Option{{Label: "finance.result.endings_stop"}, {Value: goOn, Label: "finance.result.endings_on"}}}
	if f.goesOn {
		choice.Value = goOn
	}

	return []sdk.SumsChoice{choice}
}

func simpleCash(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.Report, error) {
	l, report, _, err := openLedger(ctx, tx, q, false)
	if err != nil {
		return nil, err
	}
	report.Title, report.About = sdk.Notice{Key: "finance.result.next"}, &sdk.Notice{Key: "finance.result.next_about"}
	if l == nil {
		return report, nil
	}
	f, err := l.forecast(ctx, q.Values["contracts"] == goOn)
	if err != nil {
		return nil, err
	}
	report.Choices = f.endings()
	report.Blocks, err = f.blocks()

	return report, err
}

func accountingCash(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.Report, error) {
	l, report, _, err := openLedger(ctx, tx, q, false)
	if err != nil {
		return nil, err
	}
	report.Title, report.About = sdk.Notice{Key: "finance.result.cash"}, &sdk.Notice{Key: "finance.result.cash_about"}
	if l == nil {
		return report, nil
	}
	choice, year := l.oneYear(q)
	l.months = l.of(year)
	l.month, l.end = l.months[0], lastDay(l.months[len(l.months)-1])
	per := sdk.SumsChoice{Name: "per", Label: "finance.result.columns", Buttons: true, Options: []sdk.Option{{Label: "finance.result.months"}, {Value: byQuarter, Label: "finance.result.quarters"}}}
	columns := l.byMonths()
	if q.Values["per"] == byQuarter {
		per.Value, columns = byQuarter, l.byQuarters()
	}
	table, err := l.realized(ctx, l.withTotal(columns))
	if err != nil {
		return nil, err
	}
	f, err := l.forecast(ctx, q.Values["contracts"] == goOn)
	if err != nil {
		return nil, err
	}
	future, err := f.blocks()
	if err != nil {
		return nil, err
	}
	future[0].Title = &sdk.Notice{Key: "finance.result.cash_next", Values: map[string]any{"month": monthName(tx, monthOf(f.until))}}
	report.Choices = append([]sdk.SumsChoice{choice, per}, f.endings()...)
	report.Blocks = append([]sdk.ReportBlock{{Title: &sdk.Notice{Key: "finance.result.cash_done", Values: map[string]any{"year": year}}, Table: table}}, future...)

	return report, nil
}

// realized is what came in and went out in each month, from what the accounts had to what they have. It counts what balances counts, so
// that the last line is the balance of each account on that day.
func (l *ledger) realized(ctx context.Context, columns []column) (*sdk.ReportTable, error) {
	var start int64
	if err := l.tx.QueryRow(ctx, `
		SELECT (COALESCE((SELECT SUM(a.opening) FROM mod_finance.accounts a WHERE a.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) AND LEAST(a.opened_on, $3::date) < $2::date), 0)
			+ COALESCE((SELECT SUM(CASE WHEN e.kind = 'in' THEN e.amount ELSE -e.amount END) FROM mod_finance.entries e JOIN mod_finance.accounts a ON a.tenant_id = e.tenant_id AND a.id = e.account_id
				WHERE e.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) AND e.paid_on >= a.opened_on AND e.paid_on < $2::date), 0)
			+ COALESCE((SELECT SUM(e.to_amount) FROM mod_finance.entries e JOIN mod_finance.accounts a ON a.tenant_id = e.tenant_id AND a.id = e.to_account_id
				WHERE e.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) AND e.paid_on >= a.opened_on AND e.paid_on < $2::date), 0))::bigint`, l.ids, l.month, l.today).Scan(&start); err != nil {
		return nil, err
	}
	type sum struct {
		what, month string
		amount      int64
	}
	// A bill is a transfer to the card, so what it paid for comes back to the transfers and goes to the category of each purchase.
	rows, err := l.tx.Query(ctx, `
		SELECT s.what, DATE_TRUNC('month', s.day)::date::text, SUM(s.amount)::bigint FROM (
			SELECT e.category_id AS what, e.paid_on AS day, CASE WHEN e.kind = 'in' THEN e.amount ELSE -e.amount END AS amount
			FROM mod_finance.entries e JOIN mod_finance.accounts a ON a.tenant_id = e.tenant_id AND a.id = e.account_id
			WHERE e.tenant_id = core.rls_tenant_id() AND e.kind <> 'move' AND a.id = ANY($1::uuid[]) AND e.paid_on >= a.opened_on AND e.paid_on BETWEEN $2::date AND $3::date
			UNION ALL
			SELECT v.what, b.paid_on, v.amount FROM mod_finance.charges c
			JOIN mod_finance.entries e ON e.tenant_id = c.tenant_id AND e.id = c.entry_id
			JOIN mod_finance.entries b ON b.tenant_id = c.tenant_id AND b.id = c.bill_id
			JOIN mod_finance.accounts a ON a.tenant_id = b.tenant_id AND a.id = b.account_id
			CROSS JOIN LATERAL (VALUES (e.category_id, -c.amount), (':moved', c.amount)) AS v (what, amount)
			WHERE c.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) AND b.paid_on >= a.opened_on AND b.paid_on BETWEEN $2::date AND $3::date
			UNION ALL
			SELECT ':moved', e.paid_on, CASE WHEN t.id = ANY($1::uuid[]) AND e.paid_on >= t.opened_on THEN e.to_amount ELSE 0 END - CASE WHEN f.id = ANY($1::uuid[]) AND e.paid_on >= f.opened_on THEN e.amount ELSE 0 END
			FROM mod_finance.entries e JOIN mod_finance.accounts f ON f.tenant_id = e.tenant_id AND f.id = e.account_id JOIN mod_finance.accounts t ON t.tenant_id = e.tenant_id AND t.id = e.to_account_id
			WHERE e.tenant_id = core.rls_tenant_id() AND e.kind = 'move' AND e.paid_on BETWEEN $2::date AND $3::date
			UNION ALL
			SELECT ':began', LEAST(a.opened_on, $4::date), a.opening FROM mod_finance.accounts a
			WHERE a.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) AND LEAST(a.opened_on, $4::date) BETWEEN $2::date AND $3::date) s
		GROUP BY 1, 2`, l.ids, l.month, l.end, l.today)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, s *sum) error { return row.Scan(&s.what, &s.month, &s.amount) })
	if err != nil {
		return nil, err
	}
	l.worth = map[string]map[string]int64{}
	special := map[string]map[string]int64{":moved": {}, ":began": {}}
	change := map[string]int64{}
	for _, one := range found {
		into := special[one.what]
		if into == nil {
			if into = l.worth[one.what]; into == nil {
				into = map[string]int64{}
				l.worth[one.what] = into
			}
		}
		into[one.month] += one.amount
		change[one.month] += one.amount
	}
	has := func(until string) int64 { // What the accounts had before a month.
		amount := start
		for _, month := range l.months {
			if month < until {
				amount += change[month]
			}
		}

		return amount
	}

	s := &sheet{ledger: l, columns: columns}
	table := &sdk.ReportTable{Label: sdk.Notice{Key: "finance.result.cash_done_title"}, About: &sdk.Notice{Key: "finance.result.cash_days"}, Columns: s.head(), Whole: len(columns) > manyColumns}
	add := func(kind, key string, amount func(months []string) int64) error {
		cells, err := s.cells(amount, true)
		if err != nil {
			return err
		}
		if kind == sdk.RowSum {
			for n := range cells {
				cells[n] = toned(cells[n])
			}
		}
		row := sdk.ReportRow{Kind: kind, Label: &sdk.Notice{Key: key}, Cells: cells}
		if key == "finance.result.account_team" && !l.shows {
			row.About = &sdk.Notice{Key: "finance.sums.team_total"}
		}
		table.Rows = append(table.Rows, row)

		return nil
	}
	if err := add(sdk.RowSum, "finance.result.cash_start", func(months []string) int64 { return has(months[0]) }); err != nil {
		return nil, err
	}
	for _, part := range inResult {
		if part == partGain && !l.hasPart(part) {
			continue
		}
		key := "finance.result.account_" + part
		if part == partRevenue {
			key = "finance.result.cash_revenue"
		}
		if err := add(sdk.RowPlain, key, func(months []string) int64 { return l.total(months, ofParts(part)) }); err != nil {
			return nil, err
		}
	}
	if err := add(sdk.RowSum, "finance.result.cash_operating", l.gained); err != nil {
		return nil, err
	}
	partners := func(c category) bool { return c.id == partnersMoney }
	if l.has(partnersMoney) {
		if err := add(sdk.RowPlain, "finance.result.partners", func(months []string) int64 { return l.total(months, partners) }); err != nil {
			return nil, err
		}
	}
	for _, one := range []struct {
		key    string
		amount func(months []string) int64
	}{
		{"finance.result.cash_others", func(months []string) int64 {
			return l.total(months, func(c category) bool { return c.part == partOutside && !partners(c) })
		}},
		{"finance.result.cash_moved", func(months []string) int64 { return added(special[":moved"], months) }},
		{"finance.result.cash_began", func(months []string) int64 { return added(special[":began"], months) }},
	} {
		if !slices.ContainsFunc(l.months, func(month string) bool { return one.amount([]string{month}) != 0 }) {
			continue
		}
		if err := add(sdk.RowPlain, one.key, one.amount); err != nil {
			return nil, err
		}
	}

	return table, add(sdk.RowSum, "finance.result.cash_end", func(months []string) int64 { return has(sdk.AddMonths(months[len(months)-1], 1, 0)) })
}

func added(all map[string]int64, months []string) (sum int64) {
	for _, month := range months {
		sum += all[month]
	}

	return sum
}
