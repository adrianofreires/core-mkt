package finance

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The summary (EM-119): whether the agency earned or lost money in a month, and what waits for someone. It exists only for who
// sees the balances. Whoever lacks finance.salaries reads what the whole team cost, because the profit would say it anyway, and
// never an entry of the team, how many there are, or their names.

const (
	// The two ways of saying to which month an entry belongs. The first one is the usual, and has no value in the address.
	byWork  = ""
	byMoney = "money"

	// monthsBack is how far back the page goes, mostWaiting how many entries it lists, mostReasons how many explain the
	// difference between the two ways, mostForgotten how many categories it asks about,
	// and mostDebtors how many clients with late invoices it names.
	monthsBack    = 24
	mostWaiting   = 12
	mostReasons   = 15
	mostForgotten = 3
	mostDebtors   = 8
)

// costs are the parts that leave the revenue, in the order in which the page takes them.
var costs = []string{partTax, partJob, partTeam, partFixed, partBank, partGain}

// monthly are the parts that an agency pays even in a month without clients.
var monthly = []string{partTeam, partFixed}

// books are the accounts and the days that the page adds up.
type books struct {
	tx              sdk.Tx
	set             categorySet
	accounts        accountSet // With money, of the currency and of the company.
	ids             []string
	cards           []string
	all             []string // Accounts and cards. A purchase counts for the profit, but its money leaves with the bill.
	currency        string
	currencies      []string // That the accounts have.
	company         bool     // Whether the person chose one, so that a link needs its accounts.
	today           string
	month, end      string // Of the month that the person looks at.
	name, before    string // Of that month, and of the one before it.
	shows           bool   // Whether the person may see the entries of the team.
	balance         int64
	receive, pay    int64 // What is open, late or not, also of the team.
	lateIn, lateOut int64
	hidden          int64   // What is open and that the person may not know more about.
	waitings        []entry // What is open and that the person may see, with what is due first.
}

func (b *books) current() bool { return b.month == monthOf(b.today) }

func lastDay(month string) string { return sdk.AddDays(sdk.AddMonths(month, 1, 0), -1) }

func (b *books) money(amount int64) string { return b.tx.Amount(amount, b.currency) }

// openBooks reads what every sum needs, for whoever sees the balances. A currency without accounts becomes the first one.
func openBooks(ctx context.Context, tx sdk.Tx, currency string) (*books, accountSet, error) {
	if !sees(tx) {
		return nil, nil, sdk.ErrNotFound
	}
	all, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	terms, err := tx.Terms(ctx)
	if err != nil {
		return nil, nil, err
	}
	b := &books{tx: tx, currency: terms.Currency, currencies: []string{terms.Currency}, shows: tx.Can(salaries)}
	if len(all) == 0 {
		return b, all, nil
	}
	b.currencies = currenciesOf(all, terms.Currency)
	if b.currency = currency; !slices.Contains(b.currencies, currency) {
		b.currency = b.currencies[0]
	}
	if b.set, err = categoriesOf(ctx, tx); err != nil {
		return nil, nil, err
	}
	b.today, err = tx.Today(ctx)

	return b, all, err
}

// toStart is what an agency without accounts reads.
func toStart(tx sdk.Tx) *sdk.Say {
	start := &sdk.Say{Text: sdk.Notice{Key: "finance.sums.start"}}
	if tx.Can(configure) {
		start.Go = &sdk.Go{Label: sdk.Notice{Key: "finance.sums.start_go"}, Kind: accountKind, New: true}
	}

	return start
}

func overview(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.Sums, error) {
	b, all, err := openBooks(ctx, tx, q.Currency)
	if err != nil {
		return nil, err
	}
	sums := &sdk.Sums{Currency: b.currency, Currencies: b.currencies, Totals: []sdk.Total{}, Shares: []sdk.Shares{}, Waiting: []sdk.Waiting{}}
	if len(all) == 0 {
		sums.Start = toStart(tx)

		return sums, nil
	}
	company, err := b.choose(ctx, all, q.Values["company"])
	if err != nil {
		return nil, err
	}
	month, err := b.months(ctx, q.Values["month"])
	if err != nil {
		return nil, err
	}
	sums.Choices = []sdk.SumsChoice{month}
	if company != nil {
		sums.Choices = append(sums.Choices, *company)
	}
	for _, step := range []func(context.Context, *sdk.Sums) error{b.now, b.profit(q.Values["by"] == byMoney), b.areas(q.Values["by"] == byMoney), b.debtors, b.flow, b.waiting, b.sentences} {
		if err := step(ctx, sums); err != nil {
			return nil, err
		}
	}

	return sums, nil
}

// currenciesOf are those of the accounts, with that of the agency first when one of them has it.
func currenciesOf(all accountSet, home string) []string {
	seen := []string{}
	for _, a := range all {
		if !slices.Contains(seen, a.Currency) {
			seen = append(seen, a.Currency)
		}
	}
	slices.SortFunc(seen, func(a, b string) int {
		if (a == home) != (b == home) {
			if a == home {
				return -1
			}

			return 1
		}

		return strings.Compare(a, b)
	})

	return seen
}

// choose keeps the accounts of the currency and of a company. One without a company is of the usual company. The agency
// chooses only when it has more than one.
func (b *books) choose(ctx context.Context, all accountSet, wanted string) (*sdk.SumsChoice, error) {
	companies, err := b.tx.Companies(ctx)
	if err != nil {
		return nil, err
	}
	usual := ""
	choice := &sdk.SumsChoice{Name: "company", Label: "finance.sums.company", Options: []sdk.Option{{Label: "finance.sums.companies_all"}}}
	for _, one := range companies {
		if one.Default {
			usual = one.ID
		}
		choice.Options = append(choice.Options, sdk.Option{Value: one.ID, Text: one.Name})
		if one.ID == wanted && len(companies) > 1 {
			choice.Value, b.company = one.ID, true
		}
	}
	mine := slices.DeleteFunc(slices.Clone(all), func(a account) bool {
		return a.Currency != b.currency || b.company && cmp.Or(a.CompanyID, usual) != choice.Value
	})
	b.accounts, b.all = mine.banks(), mine.ids()
	b.ids, b.cards = b.accounts.ids(), mine.cards().ids()
	if len(companies) < 2 {
		return nil, nil
	}

	return choice, nil
}

// months offers those from the first entry on, and the next one, which may already have something to pay.
func (b *books) months(ctx context.Context, wanted string) (choice sdk.SumsChoice, err error) {
	now := monthOf(b.today)
	first, oldest := now, sdk.AddMonths(now, -monthsBack, 0)
	if err := b.tx.QueryRow(ctx, `
		SELECT GREATEST(COALESCE(DATE_TRUNC('month', MIN(LEAST(e.belongs_on, e.paid_on)))::date, $2::date), $3::date)::text
		FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.account_id = ANY($1::uuid[])`, b.all, now, oldest).Scan(&first); err != nil {
		return choice, err
	}
	choice = sdk.SumsChoice{Name: "month", Label: "finance.sums.month", Options: []sdk.Option{{Text: monthName(b.tx, now)}}}
	b.month = now
	for month := sdk.AddMonths(now, 1, 0); month >= min(first, now); month = sdk.AddMonths(month, -1, 0) {
		if month == now {
			continue
		}
		choice.Options = append(choice.Options, sdk.Option{Value: month[:7], Text: monthName(b.tx, month)})
		if wanted == month[:7] {
			b.month, choice.Value = month, wanted
		}
	}
	b.end, b.name, b.before = lastDay(b.month), monthName(b.tx, b.month), monthName(b.tx, sdk.AddMonths(b.month, -1, 0))

	return choice, nil
}

// open are the entries that nobody paid yet, without those that the person may not know about. An invoice is a single one, with
// what should arrive.
func (b *books) open(ctx context.Context) ([]entry, error) {
	where := hiding(b.tx, b.set)
	where.And(`e.paid_on IS NULL AND e.account_id = ANY(?::uuid[])`, b.ids)
	rows, err := b.tx.Query(ctx, selectEntries+where.String()+` ORDER BY e.due_on, e.id`, where.Args...)

	found, err := sdk.Collect(rows, err, scan)
	all, at := []entry{}, map[string]int{}
	for _, e := range found {
		if e.InvoiceID == "" {
			all = append(all, e)

			continue
		}
		place, seen := at[e.InvoiceID]
		if !seen {
			place = len(all)
			at[e.InvoiceID] = place
			all = append(all, entry{ID: e.ID, Kind: kindIn, AccountID: e.AccountID, Currency: e.Currency, ClientID: e.ClientID, Due: e.Due, InvoiceID: e.InvoiceID})
		}
		if e.Kind == kindOut {
			all[place].Amount -= e.Amount
		} else {
			all[place].Amount += e.Amount
		}
		if e.Piece == pieceWork || all[place].Title == "" {
			all[place].Title = e.Title
		}
	}

	return all, err
}

// now adds up what there is today and what still has to come in and go out. The tax that a client withholds is neither: less comes.
func (b *books) now(ctx context.Context, sums *sdk.Sums) error {
	all, err := balances(ctx, b.tx, b.ids...)
	if err != nil {
		return err
	}
	used := 0
	for _, a := range b.accounts {
		b.balance += all[a.ID]
		if a.State == stateActive || all[a.ID] != 0 {
			used++
		}
	}
	if err := b.tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(w.amount) FILTER (WHERE w.comes), 0)::bigint, COALESCE(SUM(w.amount) FILTER (WHERE NOT w.comes), 0)::bigint,
			COALESCE(SUM(w.amount) FILTER (WHERE w.comes AND w.due_on < $2), 0)::bigint, COALESCE(SUM(w.amount) FILTER (WHERE NOT w.comes AND w.due_on < $2), 0)::bigint,
			COALESCE(SUM(w.amount) FILTER (WHERE w.category_id = ANY($3::text[])), 0)::bigint
		FROM (SELECT e.kind = 'in' OR e.invoice_id IS NOT NULL AS comes, CASE WHEN e.invoice_id IS NOT NULL AND e.kind = 'out' THEN -e.amount ELSE e.amount END AS amount, e.due_on, e.category_id
			FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.paid_on IS NULL AND e.account_id = ANY($1::uuid[])) w`,
		b.ids, b.today, b.set.hidden(b.tx)).Scan(&b.receive, &b.pay, &b.lateIn, &b.lateOut, &b.hidden); err != nil {
		return err
	}
	if b.waitings, err = b.open(ctx); err != nil {
		return err
	}
	late := func(amount int64) (sdk.Notice, sdk.Tone) {
		if amount == 0 {
			return sdk.Notice{Key: "finance.sums.none_late"}, sdk.ToneNeutral
		}

		return sdk.Notice{Key: "finance.sums.some_late", Values: map[string]any{"amount": b.money(amount)}}, sdk.ToneDanger
	}
	aboutIn, toneIn := late(b.lateIn)
	aboutOut, toneOut := late(b.lateOut)
	expected := sdk.Notice{Key: "finance.sums.expected_about"}
	if b.lateIn > 0 { // Money that did not arrive on its day may not arrive at all.
		expected = sdk.Notice{Key: "finance.sums.expected_late", Values: map[string]any{"amount": b.money(b.lateIn)}}
	}
	sums.Totals = []sdk.Total{
		{Label: "finance.sums.today", Amount: b.balance, About: sdk.Notice{Key: "finance.sums.accounts", Values: map[string]any{"count": used}}},
		{Label: "finance.sums.receive", Amount: b.receive, About: aboutIn, Tone: toneIn},
		{Label: "finance.sums.pay", Amount: b.pay, About: aboutOut, Tone: toneOut, Go: &sdk.Go{List: payables}},
		{Label: "finance.sums.expected", Amount: b.balance + b.receive - b.lateIn - b.pay, About: expected},
	}
	if len(sums.Currencies) > 1 {
		sums.Note = &sdk.Notice{Key: "finance.sums.one_currency"}
	}

	return nil
}

// worked is a sum of entries of a category in a month.
type worked struct {
	category string
	kind     string
	amount   int64
	count    int
}

const (
	inWork  = `e.belongs_on = $2::date`
	inMoney = `e.paid_on BETWEEN $2::date AND $3::date`
)

func (b *books) worked(ctx context.Context, ids []string, condition string, args ...any) ([]worked, error) {
	rows, err := b.tx.Query(ctx, `SELECT e.category_id, e.kind, SUM(e.amount)::bigint, COUNT(*)::int FROM mod_finance.entries e
		WHERE e.tenant_id = core.rls_tenant_id() AND e.kind <> 'move' AND e.account_id = ANY($1::uuid[]) AND `+condition+`
		GROUP BY e.category_id, e.kind`, append([]any{ids}, args...)...)

	return sdk.Collect(rows, err, scanWorked)
}

func scanWorked(row sdk.Scanner, w *worked) error {
	return row.Scan(&w.category, &w.kind, &w.amount, &w.count)
}

// movedEntries are the entries whose money came in or went out in the month. That of a purchase with a card goes with each bill.
const movedEntries = `
	SELECT e.id, e.category_id, e.area_id, e.kind, e.amount, e.paid_on FROM mod_finance.entries e
	WHERE e.tenant_id = core.rls_tenant_id() AND e.kind <> 'move' AND e.account_id = ANY($1::uuid[]) AND ` + inMoney + `
	UNION ALL
	SELECT e.id, e.category_id, e.area_id, e.kind, c.amount, b.paid_on FROM mod_finance.charges c
	JOIN mod_finance.entries e ON e.tenant_id = c.tenant_id AND e.id = c.entry_id
	JOIN mod_finance.entries b ON b.tenant_id = c.tenant_id AND b.id = c.bill_id
	WHERE c.tenant_id = core.rls_tenant_id() AND e.account_id = ANY($4::uuid[]) AND b.paid_on BETWEEN $2::date AND $3::date`

// moved adds up that money by category.
func (b *books) moved(ctx context.Context) ([]worked, error) {
	rows, err := b.tx.Query(ctx, `
		SELECT m.category_id, m.kind, SUM(m.amount)::bigint, COUNT(DISTINCT m.id)::int FROM (`+movedEntries+`) m
		GROUP BY m.category_id, m.kind`, b.ids, b.month, b.end, b.cards)

	return sdk.Collect(rows, err, scanWorked)
}

// partOf is where the entries of a category go. One that nobody knows any more stays out of the profit.
func (b *books) partOf(category string) string {
	c, _ := b.set.find(category)

	return cmp.Or(c.part, partOutside)
}

// result adds up each part, and what is left of the revenue.
func (b *books) result(all []worked) (amounts map[string]int64, counts map[string]int, profit int64) {
	amounts, counts = map[string]int64{}, map[string]int{}
	for _, w := range all {
		part := b.partOf(w.category)
		counts[part] += w.count
		if (part == partRevenue) == (w.kind == kindOut) { // What went back to a client, or a tax that turned out to be less.
			amounts[part] -= w.amount

			continue
		}
		amounts[part] += w.amount
	}
	profit = amounts[partRevenue]
	for _, part := range costs {
		profit -= amounts[part]
	}

	return amounts, counts, profit
}

func resultKey(profit int64) string {
	switch {
	case profit > 0:
		return "profit"
	case profit < 0:
		return "loss"
	}

	return "even"
}

// profit is the statement of what the agency earned or lost in the month.
func (b *books) profit(money bool) func(context.Context, *sdk.Sums) error {
	return func(ctx context.Context, sums *sdk.Sums) error {
		ofWork, err := b.worked(ctx, b.all, inWork, b.month)
		if err != nil {
			return err
		}
		ofMoney, err := b.moved(ctx)
		if err != nil {
			return err
		}
		amounts, counts, worth := b.result(ofWork)
		_, _, paid := b.result(ofMoney)
		way, about := byWork, "finance.sums.by_work_about"
		from, to := worth, paid
		if money {
			amounts, counts, worth = b.result(ofMoney)
			way, about = byMoney, "finance.sums.by_money_about"
		}
		month := map[string]any{"month": b.name}
		one := sdk.Statement{
			Label: sdk.Notice{Key: "finance.sums.profit_title"}, About: &sdk.Notice{Key: about, Values: month},
			Ways: &sdk.SumsChoice{Name: "by", Label: "finance.sums.by", Value: way, Options: []sdk.Option{{Value: byWork, Label: "finance.sums.by_work"}, {Value: byMoney, Label: "finance.sums.by_money"}}},
		}
		for _, part := range append([]string{partRevenue}, costs...) {
			if part == partGain && counts[part] == 0 { // Most agencies pay none.
				continue
			}
			line := sdk.SumLine{Label: &sdk.Notice{Key: "finance.part." + part}, About: &sdk.Notice{Key: "finance.part." + part + "_about"}, Amount: amounts[part], Less: part != partRevenue}
			if part == partTeam && !b.shows {
				line.About = &sdk.Notice{Key: "finance.sums.team_total"}
			} else if counts[part] > 0 {
				line.Go = &sdk.Go{Label: sdk.Notice{Key: "finance.sums.see", Values: map[string]any{"count": counts[part]}}, Query: b.listed(part, money)}
			}
			one.Lines = append(one.Lines, line)
		}
		one.Lines = append(one.Lines, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.result_" + resultKey(worth), Values: month}, Amount: worth, Strong: true})
		if one.Why, err = b.reasons(ctx, from, to); err != nil {
			return err
		}
		sums.Statements = append(sums.Statements, one)
		sums.Says = append(sums.Says, b.verdict(ofWork))

		return nil
	}
}

// listed are the filters of the list of entries that has exactly those of a line.
func (b *books) listed(part string, money bool) url.Values {
	ids := []string{}
	for _, c := range b.set {
		if c.part == part {
			ids = append(ids, c.id)
		}
	}

	return b.listedOf(ids, money)
}

// listedOf does the same for some categories.
func (b *books) listedOf(categories []string, money bool) url.Values {
	q := url.Values{"currency": {b.currency}, "category": categories}
	switch days := b.month + ".." + b.end; {
	case !money:
		q.Set("belongs", days)
	case len(b.cards) > 0:
		q.Set("money", days)
	default:
		q.Set("day", days)
		q.Set("tab", tabPaid)
	}

	return b.narrowed(q, b.all)
}

// narrowed keeps the accounts of the company, when the person chose one.
func (b *books) narrowed(q url.Values, ids []string) url.Values {
	if b.company {
		q["account"] = ids
	}

	return q
}

// verdict says in a sentence whether the month of the work left a profit.
func (b *books) verdict(all []worked) sdk.Say {
	_, counts, profit := b.result(all)
	delete(counts, partOutside)
	key, tone := resultKey(profit), sdk.ToneNeutral
	amount := profit
	switch {
	case len(counts) == 0:
		key = "nothing"
	case profit < 0:
		amount, tone = -profit, sdk.ToneDanger
	}
	if b.current() && len(counts) > 0 {
		key += "_so_far"
	} else if b.month > b.today && len(counts) > 0 {
		key += "_ahead"
	}

	return sdk.Say{Text: sdk.Notice{Key: "finance.say." + key, Values: map[string]any{"month": b.name, "amount": b.money(amount)}}, Tone: tone}
}

// reasons walk from the profit by the month of the work to the one by the day of the money, one entry at a time.
func (b *books) reasons(ctx context.Context, from, to int64) (*sdk.Statement, error) {
	type both struct {
		entry
		worth, paid int64 // What the month of the work has of it, and what the days of the money have.
	}
	rows, err := b.tx.Query(ctx, `
		SELECT `+entryColumns+`, w.worth, p.paid FROM mod_finance.entries e
		CROSS JOIN LATERAL (SELECT CASE WHEN e.belongs_on = $2::date THEN e.amount ELSE 0 END AS worth) w
		CROSS JOIN LATERAL (SELECT CASE WHEN e.parts IS NULL THEN CASE WHEN e.paid_on BETWEEN $2::date AND $3::date THEN e.amount ELSE 0 END
			ELSE COALESCE((SELECT SUM(c.amount) FROM mod_finance.charges c JOIN mod_finance.entries b ON b.tenant_id = c.tenant_id AND b.id = c.bill_id
				WHERE c.tenant_id = e.tenant_id AND c.entry_id = e.id AND b.paid_on BETWEEN $2::date AND $3::date), 0)::bigint END AS paid) p
		WHERE e.tenant_id = core.rls_tenant_id() AND e.kind <> 'move' AND e.account_id = ANY($1::uuid[]) AND w.worth <> p.paid
		ORDER BY ABS(w.worth - p.paid) DESC, e.id`, b.all, b.month, b.end)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *both) error {
		return row.Scan(append(one.places(), &one.worth, &one.paid)...)
	})
	if err != nil {
		return nil, err
	}
	month := map[string]any{"month": b.name}
	why := &sdk.Statement{Label: sdk.Notice{Key: "finance.sums.why"}, About: &sdk.Notice{Key: "finance.sums.why_about", Values: month}}
	why.Lines = append(why.Lines, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.by_work"}, Amount: from, Strong: true})
	var team, others int64
	teams, shown, rest := 0, 0, 0
	for _, e := range found {
		part := b.partOf(e.CategoryID)
		if part == partOutside {
			continue
		}
		amount := e.paid - e.worth
		if e.Kind == kindOut {
			amount = -amount
		}
		about := b.why(e.entry, e.paid)
		switch {
		case part == partTeam && !b.shows:
			team += amount
			teams++
		case shown == mostReasons:
			others += amount
			rest++
		default:
			why.Lines = append(why.Lines, sdk.SumLine{Text: e.Title, About: about, Amount: amount, Signed: true})
			shown++
		}
	}
	if shown+teams == 0 {
		return nil, nil
	}
	if rest > 0 {
		why.Lines = append(why.Lines, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.why_others", Values: map[string]any{"count": rest}}, Amount: others, Signed: true})
	}
	if teams > 0 {
		why.Lines = append(why.Lines, sdk.SumLine{Label: &sdk.Notice{Key: "finance.part.team"}, About: &sdk.Notice{Key: "finance.sums.team_total"}, Amount: team, Signed: true})
	}
	why.Lines = append(why.Lines, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.by_money"}, Amount: to, Strong: true})

	return why, nil
}

// why says for what reason the two ways differ about an entry.
func (b *books) why(e entry, paid int64) *sdk.Notice {
	of := map[string]any{"month": monthName(b.tx, e.Belongs)}
	switch ours := e.Belongs == b.month; {
	case ours && e.isPurchase() && paid > 0:
		return &sdk.Notice{Key: "finance.sums.why_card_part"}
	case ours && e.isPurchase():
		return &sdk.Notice{Key: "finance.sums.why_card"}
	case ours && e.Paid == "":
		return &sdk.Notice{Key: "finance.sums.why_unpaid"}
	case ours:
		return &sdk.Notice{Key: "finance.sums.why_other", Values: map[string]any{"month": monthName(b.tx, e.Paid)}}
	case e.isPurchase():
		return &sdk.Notice{Key: "finance.sums.why_card_paid", Values: of}
	}

	return &sdk.Notice{Key: "finance.sums.why_paid", Values: of}
}

// flow is the statement that starts with what the accounts had and ends with what they have. It counts what balances counts.
func (b *books) flow(ctx context.Context, sums *sdk.Sums) error {
	if b.month > b.today {
		return nil
	}
	until := b.end
	if b.current() { // Also an account that starts later, because its balance is already there.
		until = "9999-12-31"
	}
	var start, began int64
	if err := b.tx.QueryRow(ctx, `
		SELECT (COALESCE((SELECT SUM(a.opening) FROM mod_finance.accounts a WHERE a.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) AND a.opened_on < $2::date), 0)
			+ COALESCE((SELECT SUM(CASE WHEN e.kind = 'in' THEN e.amount ELSE -e.amount END) FROM mod_finance.entries e JOIN mod_finance.accounts a ON a.tenant_id = e.tenant_id AND a.id = e.account_id
				WHERE e.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) AND e.paid_on >= a.opened_on AND e.paid_on < $2::date), 0)
			+ COALESCE((SELECT SUM(e.to_amount) FROM mod_finance.entries e JOIN mod_finance.accounts a ON a.tenant_id = e.tenant_id AND a.id = e.to_account_id
				WHERE e.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) AND e.paid_on >= a.opened_on AND e.paid_on < $2::date), 0))::bigint,
			COALESCE((SELECT SUM(a.opening) FROM mod_finance.accounts a WHERE a.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) AND a.opened_on BETWEEN $2::date AND $3::date), 0)::bigint`,
		b.ids, b.month, until).Scan(&start, &began); err != nil {
		return err
	}
	all, err := b.worked(ctx, b.ids, inMoney+` AND e.paid_on >= (SELECT a.opened_on FROM mod_finance.accounts a WHERE a.tenant_id = e.tenant_id AND a.id = e.account_id)`, b.month, b.end)
	if err != nil {
		return err
	}
	kept, err := b.kept(ctx)
	if err != nil {
		return err
	}
	all = append(all, kept...)
	// A transfer between two of these accounts changes nothing, unless one of them had not started yet.
	var movedIn, movedOut, bills int64
	if err := b.tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(m.net) FILTER (WHERE m.net > 0), 0)::bigint, COALESCE(-SUM(m.net) FILTER (WHERE m.net < 0 AND NOT m.bill), 0)::bigint,
			COALESCE(-SUM(m.net) FILTER (WHERE m.net < 0 AND m.bill), 0)::bigint FROM (
			SELECT e.bill_on IS NOT NULL AS bill, CASE WHEN t.id = ANY($1::uuid[]) AND e.paid_on >= t.opened_on THEN e.to_amount ELSE 0 END
				- CASE WHEN f.id = ANY($1::uuid[]) AND e.paid_on >= f.opened_on THEN e.amount ELSE 0 END AS net
			FROM mod_finance.entries e JOIN mod_finance.accounts f ON f.tenant_id = e.tenant_id AND f.id = e.account_id JOIN mod_finance.accounts t ON t.tenant_id = e.tenant_id AND t.id = e.to_account_id
			WHERE e.tenant_id = core.rls_tenant_id() AND e.kind = 'move' AND e.paid_on BETWEEN $2::date AND $3::date) m`, b.ids, b.month, b.end).Scan(&movedIn, &movedOut, &bills); err != nil {
		return err
	}
	month := map[string]any{"month": b.name}
	one := sdk.Statement{Label: sdk.Notice{Key: "finance.sums.flow_title", Values: month}, Aside: true, Lines: []sdk.SumLine{{Label: &sdk.Notice{Key: "finance.sums.flow_start"}, Amount: start}}}
	if began != 0 {
		one.Lines = append(one.Lines, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.flow_began"}, Amount: began, Signed: began < 0})
	}
	total := start + began
	for _, side := range []struct {
		kind         string
		moved, bills int64
	}{{kindIn, movedIn, 0}, {kindOut, movedOut, bills}} {
		lines, sum := b.side(all, side.kind, side.moved, side.bills)
		one.Lines = append(one.Lines, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.flow_" + side.kind}, Amount: sum, Strong: true, Less: side.kind == kindOut})
		one.Lines = append(one.Lines, lines...)
		if side.kind == kindOut {
			sum = -sum
		}
		total += sum
	}
	last := sdk.Notice{Key: "finance.sums.flow_end", Values: month}
	if b.current() {
		last = sdk.Notice{Key: "finance.sums.flow_today"}
	}
	one.Lines = append(one.Lines, sdk.SumLine{Label: &last, Amount: total, Strong: true})
	sums.Statements = append(sums.Statements, one)

	return nil
}

// kept takes from what the clients paid what never came to an account: the taxes that they withheld, and the fees of who brought
// the money. For each one it returns the expense and the revenue without it, so that both sides show what the bank shows.
func (b *books) kept(ctx context.Context) ([]worked, error) {
	rows, err := b.tx.Query(ctx, `
		SELECT v.category, v.kind, SUM(v.worth)::bigint, COUNT(*)::int FROM mod_finance.entries e
		JOIN mod_finance.accounts a ON a.tenant_id = e.tenant_id AND a.id = e.account_id
		JOIN mod_finance.invoices i ON i.tenant_id = e.tenant_id AND i.id = e.invoice_id
		CROSS JOIN LATERAL (VALUES (e.category_id, e.kind, -e.amount), (i.category_id, 'in', CASE WHEN e.kind = 'out' THEN -e.amount ELSE e.amount END)) AS v (category, kind, worth)
		WHERE e.tenant_id = core.rls_tenant_id() AND e.receipt_id IS NOT NULL AND (e.kind = 'out' OR e.piece = 'tax_less') AND e.account_id = ANY($1::uuid[]) AND `+inMoney+` AND e.paid_on >= a.opened_on
		GROUP BY v.category, v.kind`, b.ids, b.month, b.end)

	return sdk.Collect(rows, err, scanWorked)
}

// side details what came in or went out: by part, and by category what is outside of the profit, where each one says more.
func (b *books) side(all []worked, kind string, moved, bills int64) (lines []sdk.SumLine, sum int64) {
	amounts, names := map[string]int64{}, map[string]sdk.SumLine{}
	for _, w := range all {
		if w.kind != kind {
			continue
		}
		part := b.partOf(w.category)
		line := sdk.SumLine{Label: &sdk.Notice{Key: "finance.part." + part}}
		if c, known := b.set.find(w.category); part == partOutside && known {
			part = "category " + c.id
			if line = (sdk.SumLine{Text: c.name}); c.name == "" {
				line.Label = &sdk.Notice{Key: c.label()}
			}
		}
		if part == partRevenue && kind == kindOut {
			line = sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.flow_back"}}
		}
		amounts[part] += w.amount
		names[part] = line
		sum += w.amount
	}
	if moved > 0 {
		amounts["moved"], names["moved"] = moved, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.flow_moved_" + kind}}
		sum += moved
	}
	if bills > 0 {
		amounts["bills"], names["bills"] = bills, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.flow_bills"}}
		sum += bills
	}
	for key, line := range names {
		if amounts[key] == 0 { // All of it was kept on the way.
			delete(names, key)

			continue
		}
		line.Amount, line.Part, line.Signed = amounts[key], true, amounts[key] < 0
		names[key] = line
	}
	keys := make([]string, 0, len(names))
	for key := range names {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b string) int { return cmp.Or(cmp.Compare(amounts[b], amounts[a]), strings.Compare(a, b)) })
	for _, key := range keys {
		lines = append(lines, names[key])
	}

	return lines, sum
}

// debtors says which clients have late invoices, with who owes the most first.
func (b *books) debtors(ctx context.Context, sums *sdk.Sums) error {
	type debtor struct {
		client      string
		owed        int64
		count, days int
	}
	all, at, total := []debtor{}, map[string]int{}, int64(0)
	for _, e := range b.lateOnes(kindIn) {
		if e.InvoiceID == "" {
			continue
		}
		place, seen := at[e.ClientID]
		if !seen { // What is due first comes first.
			place = len(all)
			at[e.ClientID] = place
			all = append(all, debtor{client: e.ClientID, days: daysBetween(e.Due, b.today)})
		}
		all[place].owed += e.Amount
		all[place].count++
		total += e.Amount
	}
	if len(all) < 2 { // The sentence of [books.owed] already says who the only one is.
		return nil
	}
	slices.SortStableFunc(all, func(a, c debtor) int { return cmp.Compare(c.owed, a.owed) })
	some := all[:min(len(all), mostDebtors)]
	ids := []string{}
	for _, one := range some {
		ids = append(ids, one.client)
	}
	clients, err := b.tx.ClientsByID(ctx, ids...)
	if err != nil {
		return err
	}
	where := func(client string) url.Values {
		q := b.narrowed(url.Values{"tab": {tabLate}, "currency": {b.currency}}, b.ids)
		if client != "" {
			q.Set("client", client)
		}

		return q
	}
	late := sdk.Statement{Label: sdk.Notice{Key: "finance.sums.debtors"}, About: &sdk.Notice{Key: "finance.sums.debtors_about"}, Aside: true}
	rest := total
	for _, one := range some {
		late.Lines = append(late.Lines, sdk.SumLine{
			Text: clients[one.client].Name, About: &sdk.Notice{Key: "finance.sums.debtor", Values: map[string]any{"days": one.days}}, Amount: one.owed,
			Go: &sdk.Go{Label: sdk.Notice{Key: "finance.sums.see_invoices", Values: map[string]any{"count": one.count}}, Kind: invoiceKind, Query: where(one.client)},
		})
		rest -= one.owed
	}
	if left := len(all) - len(some); left > 0 {
		late.Lines = append(late.Lines, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.debtors_more", Values: map[string]any{"count": left}}, Amount: rest})
	}
	late.Lines = append(late.Lines, sdk.SumLine{Label: &sdk.Notice{Key: "finance.sums.debtors_total"}, Amount: total, Strong: true})
	sums.Statements = append(sums.Statements, late)

	return nil
}

func daysBetween(from, to string) int {
	a, _ := time.Parse(time.DateOnly, from)
	z, _ := time.Parse(time.DateOnly, to) // PostgreSQL wrote both.

	return int(z.Sub(a).Hours() / 24)
}

// waiting lists what to pay and to receive, starting with what is late.
func (b *books) waiting(ctx context.Context, sums *sdk.Sums) error {
	sums.WaitingLabel = "finance.sums.waiting"
	some := b.waitings[:min(len(b.waitings), mostWaiting)]
	clients, err := b.tx.ClientsByID(ctx, clientsIn(some)...)
	if err != nil {
		return err
	}
	for _, e := range some {
		day, err := b.tx.Date(e.Due)
		if err != nil {
			return err
		}
		amount := e.Amount
		if e.side() == kindOut {
			amount = -amount
		}
		one := sdk.Waiting{ID: e.ID, Title: e.Title, Of: clients[e.ClientID].Name, Amount: &amount, To: "finance.sums.settle_" + e.side(), Why: sdk.Notice{Key: "finance.sums.due_" + e.side(), Values: map[string]any{"date": day}}}
		if e.InvoiceID != "" {
			one.Kind, one.ID = invoiceKind, e.InvoiceID
		}
		if e.Due < b.today {
			one.Tone = sdk.ToneDanger
			one.Why = sdk.Notice{Key: "finance.sums.late", Values: map[string]any{"date": day, "days": daysBetween(e.Due, b.today)}}
		}
		sums.Waiting = append(sums.Waiting, one)
	}
	switch rest := len(b.waitings) - len(some); {
	case rest > 0 && b.hidden > 0:
		sums.WaitingNote = &sdk.Notice{Key: "finance.sums.waiting_both", Values: map[string]any{"count": rest}}
	case rest > 0:
		sums.WaitingNote = &sdk.Notice{Key: "finance.sums.waiting_more", Values: map[string]any{"count": rest}}
	case b.hidden > 0:
		sums.WaitingNote = &sdk.Notice{Key: "finance.sums.waiting_team"}
	}

	return nil
}

// sentences say what matters now. The one about the profit is already there.
func (b *books) sentences(ctx context.Context, sums *sdk.Sums) error {
	for _, step := range []func(context.Context) ([]sdk.Say, error){b.owed, b.owes, b.covers, b.lasts, b.forgotten} {
		more, err := step(ctx)
		if err != nil {
			return err
		}
		sums.Says = append(sums.Says, more...)
	}

	return nil
}

func (b *books) lateOnes(kind string) (all []entry) {
	for _, e := range b.waitings {
		if e.side() == kind && e.Due < b.today {
			all = append(all, e)
		}
	}

	return all
}

func (b *books) toLate(kind string) *sdk.Go {
	kinds := []string{kind}
	if kind == kindOut && len(b.cards) > 0 { // A bill is the only transfer that waits.
		kinds = append(kinds, kindMove)
	}

	return &sdk.Go{Label: sdk.Notice{Key: "finance.say.see_late"}, Query: b.narrowed(url.Values{"tab": {tabOpen}, "kind": kinds, "day": {sdk.DayLate}, "currency": {b.currency}}, b.ids)}
}

// owed is about the clients that did not pay on the day. When it is a single one, it says who.
func (b *books) owed(ctx context.Context) ([]sdk.Say, error) {
	late := b.lateOnes(kindIn)
	if len(late) == 0 {
		return nil, nil
	}
	values := map[string]any{"amount": b.money(b.lateIn), "count": len(late), "days": daysBetween(late[0].Due, b.today)}
	key, client := "finance.say.late_in", late[0].ClientID
	if client != "" && !slices.ContainsFunc(late, func(e entry) bool { return e.ClientID != client }) {
		known, err := b.tx.ClientsByID(ctx, client)
		if err != nil {
			return nil, err
		}
		key, values["client"] = "finance.say.late_client", known[client].Name
	}

	where := b.toLate(kindIn)
	if !slices.ContainsFunc(late, func(e entry) bool { return e.InvoiceID == "" }) {
		where.Kind, where.Query = invoiceKind, b.narrowed(url.Values{"tab": {tabLate}, "currency": {b.currency}}, b.ids)
	}

	return []sdk.Say{{Text: sdk.Notice{Key: key, Values: values}, Tone: sdk.ToneDanger, Go: where}}, nil
}

// owes is about what the agency did not pay on the day.
func (b *books) owes(context.Context) ([]sdk.Say, error) {
	if b.lateOut == 0 {
		return nil, nil
	}
	say := sdk.Say{Text: sdk.Notice{Key: "finance.say.late_out", Values: map[string]any{"amount": b.money(b.lateOut)}}, Tone: sdk.ToneDanger}
	if len(b.lateOnes(kindOut)) > 0 {
		say.Go = b.toLate(kindOut)
	}

	return []sdk.Say{say}, nil
}

// covers says whether the money of today pays everything that is still open.
func (b *books) covers(context.Context) ([]sdk.Say, error) {
	if b.pay == 0 {
		return nil, nil
	}
	if b.balance < b.pay {
		key := "finance.say.missing"
		if b.receive > 0 {
			key = "finance.say.missing_but"
		}

		return []sdk.Say{{Text: sdk.Notice{Key: key, Values: map[string]any{"amount": b.money(b.pay - b.balance), "receive": b.money(b.receive)}}, Tone: sdk.ToneWarning}}, nil
	}
	say := sdk.Say{Text: sdk.Notice{Key: "finance.say.covers"}}
	at := slices.IndexFunc(b.waitings, func(e entry) bool { return e.side() == kindOut && e.Due >= b.today })
	if at >= 0 {
		next := b.waitings[at]
		day, err := b.tx.Date(next.Due)
		if err != nil {
			return nil, err
		}
		say.Text = sdk.Notice{Key: "finance.say.covers_next", Values: map[string]any{"title": next.Title, "amount": b.money(next.Amount), "date": day}}
	}

	return []sdk.Say{say}, nil
}

// lasts says for how long the money of today pays the team and the monthly expenses, as in the last whole month.
func (b *books) lasts(ctx context.Context) ([]sdk.Say, error) {
	last := sdk.AddMonths(monthOf(b.today), -1, 0)
	all, err := b.worked(ctx, b.all, inWork, last)
	if err != nil {
		return nil, err
	}
	amounts, _, _ := b.result(all)
	var cost int64
	for _, part := range monthly {
		cost += amounts[part]
	}
	if cost == 0 || b.balance <= 0 {
		return nil, nil
	}
	months := b.balance / cost
	say := sdk.Say{Text: sdk.Notice{Key: "finance.say.lasts", Values: map[string]any{"count": months, "month": monthName(b.tx, last)}}}
	if months == 0 {
		say.Tone = sdk.ToneWarning
	}

	return []sdk.Say{say}, nil
}

// forgotten asks about what the agency pays every month and that this one does not have, because a forgotten expense makes the
// profit look better than it is. In the current month it waits for the day on which each one came before.
func (b *books) forgotten(ctx context.Context) ([]sdk.Say, error) {
	if b.month > b.today {
		return nil, nil
	}
	where := hiding(b.tx, b.set)
	where.And(`e.kind = 'out' AND e.account_id = ANY(?::uuid[]) AND e.belongs_on = ?::date`, b.all, sdk.AddMonths(b.month, -1, 0))
	day := 31
	if b.current() {
		at, _ := time.Parse(time.DateOnly, b.today) // PostgreSQL wrote it.
		day = at.Day()
	}
	rows, err := b.tx.Query(ctx, `
		SELECT e.category_id FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+where.String()+`
		GROUP BY e.category_id
		HAVING MIN(EXTRACT(DAY FROM e.day)) <= `+where.Arg(day)+` AND NOT EXISTS (
			SELECT 1 FROM mod_finance.entries n WHERE n.tenant_id = core.rls_tenant_id() AND n.category_id = e.category_id AND n.account_id = ANY(`+where.Arg(b.all)+`::uuid[]) AND n.belongs_on = `+where.Arg(b.month)+`::date)
		ORDER BY SUM(e.amount) DESC, e.category_id`, where.Args...)
	found, err := sdk.Collect(rows, err, scanID)
	if err != nil {
		return nil, err
	}
	says := []sdk.Say{}
	for _, id := range found {
		c, _ := b.set.find(id)
		if len(says) == mostForgotten || c.off || !slices.Contains(monthly, c.part) {
			continue
		}
		name, err := c.called(b.tx)
		if err != nil {
			return nil, err
		}
		say := sdk.Say{Text: sdk.Notice{Key: "finance.say.forgotten", Values: map[string]any{"category": name, "before": b.before, "month": b.name}}}
		if b.tx.Can(write) {
			say.Go = &sdk.Go{Label: sdk.Notice{Key: "finance.say.enter"}, New: true}
		}
		says = append(says, say)
	}

	return says, nil
}
