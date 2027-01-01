package finance

import (
	"context"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// A movement of the bank that is many records, such as a client who pays three invoices at once, and many movements that are one
// invoice (EM-139). Each part has an amount, and together they are worth what the bank says: when they are not, the person says
// one reason. Only a sum that closes in a single way is suggested, and never an expense that nobody paid yet.

// Why less money moved than what the parts are worth. One reason is for all of them.
const (
	gapLate  = "late"  // The clients paid without fine and interest.
	gapEarly = "early" // They used the discount for who pays on time.
	gapFee   = "fee"   // Who carried the money kept it.
	gapTax   = "tax"   // The clients withheld it for a tax.
	gapOpen  = "open"  // It is still to pay, of one part.
)

const (
	maxTogether = 100 // Of one answer.
	maxPool     = 200 // That a person may choose from.
	maxSubset   = 12  // From which the system looks for a sum that closes.
	maxHalves   = 4   // Movements that together pay one invoice.
)

// part is a record that a line may be together with others. One of d and e is set, or neither for a payment that somebody registered.
type part struct {
	sdk.StatementPart
	id  string
	day string // Of the money, or of the due date.
	d   *debt
	e   *entry
}

// findLoose reads the entries that a line may be a sum of, with any amount.
func (c *comparison) findLoose(ctx context.Context) error {
	if c.loose != nil {
		return nil
	}
	where := hiding(c.tx, c.categories)
	where.And(`e.receipt_id IS NULL AND e.swap_id IS NULL AND e.paid_on BETWEEN ?::date AND ?::date AND (e.account_id = ?::uuid OR e.to_account_id = ?::uuid)
			AND NOT EXISTS (SELECT 1 FROM mod_finance.statement_lines l WHERE l.tenant_id = e.tenant_id AND l.entry_id = e.id AND l.account_id = ?::uuid)
		OR e.paid_on IS NULL AND e.invoice_id IS NULL AND e.currency = ? AND e.due_on BETWEEN ?::date AND ?::date`,
		sdk.AddDays(c.first, -nearDays), sdk.AddDays(c.last, nearDays), c.account.ID, c.account.ID, c.account.ID,
		c.account.Currency, sdk.AddDays(c.first, -duePast), sdk.AddDays(c.last, dueAhead))
	rows, err := c.tx.Query(ctx, selectEntries+where.String()+` ORDER BY e.day, e.id LIMIT 10000`, where.Args...)
	if c.loose, err = sdk.Collect(rows, err, scan); err != nil {
		return err
	}
	ids := []string{}
	for _, e := range c.loose {
		if e.ClientID != "" {
			ids = append(ids, e.ClientID)
		}
	}
	invoices := []string{}
	for _, r := range c.receipts {
		invoices = append(invoices, r.InvoiceID)
	}
	rows, err = c.tx.Query(ctx, selectInvoices+` AND i.id = ANY($1::uuid[])`, invoices)
	paid, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil {
		return err
	}
	c.clients, err = c.tx.ClientsByID(ctx, append(ids, clientsOwing(paid)...)...)
	c.paid = map[string]*debt{}
	for _, i := range paid {
		c.paid[i.ID] = &debt{invoice: i, client: c.clients[i.ClientID].Name}
	}

	return err
}

// parts are the records that a line may be together with others, from the oldest one. Wants leaves out the others before anything
// is written about them.
func (c *comparison) parts(ctx context.Context, line sdk.StatementLine, wants func(part) bool) ([]part, error) {
	if err := c.findLoose(ctx); err != nil {
		return nil, err
	}
	all := []part{}
	add := func(one part, kind, id string) {
		one.id, one.Value = id, kind+id+"@"+strconv.FormatInt(one.Amount, 10)
		all = append(all, one)
	}
	last, near := sdk.AddDays(line.Day, dueAhead), func(day string) bool {
		return day >= sdk.AddDays(line.Day, -nearDays) && day <= sdk.AddDays(line.Day, nearDays)
	}
	if line.Amount > 0 {
		for _, d := range c.debts {
			if d.Due > last {
				break
			}
			if !wants(part{id: d.ID, d: d, day: d.Due}) {
				continue
			}
			one, err := c.owed(d, line.Day)
			if err != nil {
				return nil, err
			}
			if one.Amount > 0 {
				add(one, isExact, d.ID)
			}
		}
		for _, r := range c.receipts {
			d := c.paid[r.InvoiceID]
			if d == nil || !near(r.Day) || r.Arrived <= 0 {
				continue
			}
			one := part{id: r.ID, day: r.Day, StatementPart: sdk.StatementPart{Group: d.client, Amount: r.Arrived, Counted: true}}
			if !wants(one) {
				continue
			}
			var err error
			if one.Text, err = d.called(c.tx); err != nil {
				return nil, err
			}
			if one.Detail, err = c.dated("finance.statement.part_recorded", r.Day); err != nil {
				return nil, err
			}
			add(one, isReceipt, r.ID)
		}
	}
	for i := range c.loose {
		e := &c.loose[i]
		moved := c.moves(*e)
		if (moved > 0) != (line.Amount > 0) {
			continue
		}
		one := part{id: e.ID, day: e.day(), e: e, StatementPart: sdk.StatementPart{Text: e.Title, Group: e.Supplier, Amount: max(moved, -moved), Counted: e.Paid != ""}}
		if !wants(one) {
			continue
		}
		if one.Group == "" {
			one.Group = c.clients[e.ClientID].Name
		}
		kind, key := isOpen, "finance.statement.part_due"
		switch {
		case e.Paid != "" && !near(e.Paid), e.Paid == "" && (e.Due > last || e.Due < sdk.AddDays(line.Day, -duePast)):
			continue
		case e.Paid != "":
			kind, key = isPaid, "finance.statement.part_recorded"
		case e.Kind == kindMove && !e.isBill() && e.AccountID != c.account.ID && e.ToAccountID != c.account.ID:
			continue
		case e.differs():
			one.Gaps = map[string]int64{gapOpen: 0}
		}
		var err error
		if one.Detail, err = c.dated(key, e.day()); err != nil {
			return nil, err
		}
		add(one, kind, e.ID)
	}

	return all, nil
}

func (c *comparison) dated(key, day string) (string, error) {
	when, err := c.tx.Date(day)
	if err != nil {
		return "", err
	}

	return c.tx.Text(key, map[string]any{"day": when})
}

// owed is an invoice as a part: what should arrive on a day, with the fine and the interest, and without the tax.
func (c *comparison) owed(d *debt, day string) (part, error) {
	late, held, early := d.lateOn(day, d.receipts).total(), d.held(), d.early(day)
	one := part{day: d.Due, d: d, StatementPart: sdk.StatementPart{Group: d.client, Amount: d.toCome() + late, Gaps: map[string]int64{gapFee: 0, gapTax: 0, gapOpen: 0}}}
	if late > 0 && held == 0 {
		one.Gaps[gapLate] = late
	}
	if early > 0 {
		one.Gaps[gapEarly] = early
	}
	var err error
	if one.Text, err = d.called(c.tx); err != nil {
		return one, err
	}
	if one.Detail, err = c.dated("finance.statement.part_due", d.Due); err != nil {
		return one, err
	}
	if d.Title != "" {
		one.Detail = d.Title + ", " + one.Detail
	}
	for _, more := range []struct {
		key    string
		amount int64
	}{{"finance.statement.part_late", late}, {"finance.statement.part_held", held}} {
		if more.amount == 0 {
			continue
		}
		text, err := c.tx.Text(more.key, map[string]any{"amount": c.tx.Amount(more.amount, d.Currency)})
		if err != nil {
			return one, err
		}
		one.Detail += ", " + text
	}

	return one, nil
}

// pool is what the person chooses from, for one line.
func (c *comparison) pool(ctx context.Context, line sdk.StatementLine) (*sdk.StatementPool, error) {
	all, err := c.parts(ctx, line, func(part) bool { return true })
	if err != nil {
		return nil, err
	}
	pool := &sdk.StatementPool{Parts: []sdk.StatementPart{}, More: c.news(line.Amount)}
	for _, one := range all[:min(len(all), maxPool)] {
		pool.Parts = append(pool.Parts, one.StatementPart)
	}
	for _, gap := range []string{gapLate, gapEarly, gapFee, gapTax, gapOpen} {
		label := "finance.statement.gap_" + gap
		if gap == gapOpen && line.Amount < 0 {
			label = "finance.statement.gap_open_out"
		}
		pool.Gaps = append(pool.Gaps, sdk.StatementGap{Value: gap, Label: label, Hint: label + "_help", Which: gap == gapOpen})
	}

	return pool, nil
}

// news are the answers that create an entry with what moved besides the parts. A transfer never comes inside of another movement.
func (c *comparison) news(amount int64) []sdk.Option {
	return slices.DeleteFunc(slices.Clone(c.options(amount)), func(option sdk.Option) bool { return !strings.HasPrefix(option.Value, isCategory) })
}

// takeMany does what somebody answered for a line that is many records.
func (c *comparison) takeMany(ctx context.Context, statement string, at int, s sdk.StatementSeveral) error {
	line := c.file.Lines[at]
	if len(s.Parts) > maxTogether {
		return errPaidNow
	}
	named := map[string]bool{}
	for _, value := range s.Parts {
		_, id := recordIn(value)
		named[id] = true
	}
	all, err := c.parts(ctx, line, func(one part) bool { return named[one.id] })
	if err != nil {
		return err
	}
	chosen, total := []part{}, int64(0)
	for _, value := range s.Parts {
		i := slices.IndexFunc(all, func(one part) bool { return one.Value == value })
		if i < 0 {
			return errPaidNow
		}
		chosen, total = append(chosen, all[i]), total+all[i].Amount
	}
	missing := total - max(line.Amount, -line.Amount)
	off, ok := offEach(chosen, missing, s)
	if !ok {
		return errPaidNow
	}
	bonds := []bond{}
	for i, one := range chosen {
		b, err := c.takePart(ctx, line, one, s.Less, off[i])
		if err != nil {
			return err
		}
		bonds = append(bonds, b)
	}
	if missing < 0 {
		category, ok := strings.CutPrefix(s.More, isCategory)
		if !ok || !slices.ContainsFunc(c.news(line.Amount), func(option sdk.Option) bool { return option.Value == s.More }) {
			return errPaidNow
		}
		e, err := c.entryOf(at, isCategory, category)
		if err != nil {
			return err
		}
		e.Amount = -missing
		if err := e.insert(ctx, c.tx); err != nil {
			return err
		}
		bonds = append(bonds, bond{how: "made", entry: e.ID})
	}

	return c.keep(ctx, statement, at, bonds, true)
}

// offEach is how much less than its amount each part moved. It fails when the reason does not explain what is missing.
func offEach(chosen []part, missing int64, s sdk.StatementSeveral) (off []int64, ok bool) {
	off = make([]int64, len(chosen))
	if missing <= 0 {
		return off, s.Less == "" && (missing == 0) == (s.More == "")
	}
	if s.More != "" {
		return off, false
	}
	weights, sum := make([]int64, len(chosen)), int64(0)
	for i, one := range chosen {
		exactly, may := one.Gaps[s.Less]
		switch {
		case !may:
		case s.Less == gapOpen:
			if one.Value == s.Which && missing < one.Amount {
				off[i] = missing

				return off, true
			}
		case exactly > 0:
			off[i], sum = exactly, sum+exactly
		default:
			weights[i], sum = one.Amount, sum+one.Amount
		}
	}
	if s.Less == gapLate || s.Less == gapEarly {
		return off, sum == missing
	}
	if s.Less != gapFee && s.Less != gapTax || sum <= missing {
		return off, false
	}
	off, err := sdk.Allocate(missing, weights)

	return off, err == nil
}

// takePart does what one part of a line is, with what it moved less. The record may have changed while this waited for it.
func (c *comparison) takePart(ctx context.Context, line sdk.StatementLine, one part, less string, off int64) (b bond, err error) {
	switch {
	case one.d != nil:
		i, err := lockInvoice(ctx, c.tx, one.id)
		if err != nil {
			return b, err
		}
		d := &debt{invoice: i, client: one.d.client}
		if d.receipts, err = receiptsOf(ctx, c.tx, one.id); err != nil {
			return b, err
		}
		if d.toCome()+d.lateOn(line.Day, d.receipts).total() != one.Amount || off >= one.Amount {
			return b, errPaidNow
		}
		a := answer{day: line.Day, arrived: one.Amount - off, rest: restKept, who: whoTax}
		if off > 0 {
			switch less {
			case gapLate: // Nothing of the invoice itself is forgiven.
				a.rest = restForgiven
			case gapEarly:
				a.rest = restEarly
			case gapOpen:
				a.rest = restOpen
			case gapFee:
				if a.who = whoFee; d.held() > 0 {
					a.who, a.tax = whoBoth, d.held()
				}
			}
		}
		r, _, wrong := d.reckon(c.tx, a, d.receipts)
		if wrong != nil {
			return b, errPaidNow
		}
		r.ID, r.AccountID = sdk.NewID(), c.account.ID
		_, err = i.settle(ctx, c.tx, r, "received")

		return bond{how: "paid", receipt: r.ID}, err
	case one.e == nil:
		return bond{how: "linked", receipt: one.id}, nil
	case one.Counted:
		return bond{how: "linked", entry: one.id}, nil
	}
	before, err := lock(ctx, c.tx, one.id)
	if err != nil {
		return b, err
	}
	if before.Paid != "" || before.Amount != one.e.Amount || c.moves(before) != c.moves(*one.e) {
		return b, errPaidNow
	}
	values := sdk.Values{"paid_on": {line.Day}, "account": {c.account.ID}}
	if off > 0 {
		values["amount"], values["less"], values["rest_due"] = []string{sdk.AmountText(one.Amount-off, before.Currency)}, []string{lessPart}, []string{before.Due}
	}
	shut, err := closedOf(ctx, c.tx)
	if err != nil {
		return b, err
	}
	p, err := before.pays(c.tx, c.categories, shut, values)
	if err != nil {
		return b, err
	}
	if err := p.now.update(ctx, c.tx, before); err != nil {
		return b, err
	}
	b = bond{how: "paid", entry: one.id, was: before.AccountID}
	if p.rest != nil {
		b.rest = p.rest.ID
		err = p.rest.insert(ctx, c.tx)
	}

	return b, err
}

// joinRest puts what a payment left to pay back in its expense.
func (e *entry) joinRest(ctx context.Context, tx sdk.Tx, rest string) error {
	if rest == "" {
		return nil
	}
	r, err := lock(ctx, tx, rest)
	if err != nil {
		return err
	}
	e.Amount += r.Amount
	_, _, err = remove(ctx, tx, rest)

	return err
}

// matchMany suggests the records that are together worth a line, when they are so in a single way: what somebody registered on the
// same day, or the invoices of the client that the text names.
func (c *comparison) matchMany(ctx context.Context) error {
	used := c.answered()
	for at, line := range c.file.Lines {
		one := &c.lines[at]
		if one.State != sdk.StatementNew || one.Answer != "" || one.Why != nil && one.Why.Key != "finance.statement.why_owes" {
			continue
		}
		words := wordsOf(line.Text)
		all, err := c.parts(ctx, line, func(p part) bool {
			if p.d == nil || used[p.id] {
				return !used[p.id] && p.Counted && p.day == line.Day
			}
			names, _ := c.payer(p.d, at, words)

			return names
		})
		if err != nil {
			return err
		}
		recorded, owed := []part{}, []part{}
		for _, p := range all {
			if p.Counted {
				recorded = append(recorded, p)
			} else {
				owed = append(owed, p)
			}
		}
		why := "finance.statement.why_many_recorded"
		found := closing(recorded, max(line.Amount, -line.Amount))
		if found == nil {
			found, why = closing(owed, line.Amount), "finance.statement.why_many"
		}
		if found == nil {
			continue
		}
		answer := sdk.StatementSeveral{}
		for _, p := range found {
			used[p.id] = true
			answer.Parts, one.Parts = append(answer.Parts, p.Value), append(one.Parts, p.StatementPart)
		}
		one.Answer, one.Why = answer.Answer(), &sdk.Notice{Key: why}
	}

	return nil
}

// answered are the records that are already the answer of a line.
func (c *comparison) answered() map[string]bool {
	used := map[string]bool{}
	for _, line := range c.lines {
		_, id := recordIn(line.Answer)
		used[id] = true
	}

	return used
}

// closing are the parts, two or more, that add up to an amount, or nil when there is none or more than one way.
func closing(all []part, amount int64) (found []part) {
	if len(all) > maxSubset {
		return nil
	}
	for which := range uint(1) << len(all) {
		if bits.OnesCount(which) < 2 {
			continue
		}
		sum, some := int64(0), []part{}
		for i, one := range all {
			if which>>i&1 == 1 {
				sum, some = sum+one.Amount, append(some, one)
			}
		}
		if sum != amount {
			continue
		}
		if found != nil {
			return nil
		}
		found = some
	}

	return found
}

// matchHalves suggests an invoice for all the movements of its client, when together they pay all of it.
func (c *comparison) matchHalves() {
	used, words := c.answered(), map[int][]string{}
	for at, line := range c.file.Lines {
		if one := c.lines[at]; line.Amount > 0 && one.State == sdk.StatementNew && one.Answer == "" {
			words[at] = wordsOf(line.Text)
		}
	}
	for _, d := range c.debts {
		lines, sum, last := []int{}, int64(0), ""
		for at, line := range c.file.Lines {
			if words[at] == nil || c.lines[at].Answer != "" {
				continue
			}
			if names, _ := c.payer(d, at, words[at]); names {
				lines, sum, last = append(lines, at), sum+line.Amount, max(last, line.Day)
			}
		}
		// A tax or a fine would close in more than one way.
		if used[d.ID] || len(lines) < 2 || len(lines) > maxHalves || sum != d.left() || d.held() > 0 || d.lateOn(last, d.receipts).total() > 0 {
			continue
		}
		answers := []string{}
		for _, at := range lines {
			missing, _ := d.gap(c.file.Lines[at])
			if answer := answerOf(isOwing, d, missing); slices.Contains(c.lines[at].Again, answer) {
				answers = append(answers, answer)
			}
		}
		if len(answers) < len(lines) {
			continue
		}
		for i, at := range lines {
			c.lines[at].Answer, c.lines[at].Why = answers[i], &sdk.Notice{Key: "finance.statement.why_halves"}
		}
	}
}
