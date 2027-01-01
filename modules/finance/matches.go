package finance

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What a client paid, in a statement (EM-128). An invoice has its own entries, so money that came for one is never a new
// entry: the line is a payment that somebody registered, or it registers one. When the amount closes, the system suggests the
// invoice. When it does not, the person says what happened to the rest, as on the page of the invoice.

// The answers about an invoice that waits. Each one also has the difference that the person read, after an @.
const (
	isExact    = "invoice:"  // Everything came, also when the client withheld the tax or used the discount that the invoice expects.
	isEarly    = "early:"    // The client paid on time, which has a discount, and maybe withheld a tax.
	isFee      = "fee:"      // Who carried the money kept the difference.
	isTax      = "tax:"      // The client withheld it for a tax.
	isOwing    = "owing:"    // The client still owes it.
	isForgiven = "forgiven:" // The agency gave it up.
)

// maxDebts is how many invoices a file is compared with, and maxAsked how many a line with another amount asks about.
const (
	maxDebts = 2000
	maxAsked = 4
)

// debt is an invoice that waits for money.
type debt struct {
	invoice
	receipts []receipt
	client   string
	words    []string // That name the client in the text of a bank.
}

// findReceipts reads the payments of this account that no statement has yet.
func (c *comparison) findReceipts(ctx context.Context) error {
	rows, err := c.tx.Query(ctx, `
		SELECT r.id::text, r.invoice_id::text, r.day::text, r.arrived FROM mod_finance.receipts r
		WHERE r.tenant_id = core.rls_tenant_id() AND r.account_id = $1 AND r.day BETWEEN $2::date AND $3::date
			AND NOT EXISTS (SELECT 1 FROM mod_finance.statement_lines l WHERE l.tenant_id = r.tenant_id AND l.receipt_id = r.id)
		ORDER BY r.day, r.id LIMIT 10000`, c.account.ID, sdk.AddDays(c.first, -nearDays), sdk.AddDays(c.last, nearDays))
	c.receipts, err = sdk.Collect(rows, err, func(row sdk.Scanner, r *receipt) error {
		return row.Scan(&r.ID, &r.InvoiceID, &r.Day, &r.Arrived)
	})

	return err
}

// findDebts reads the invoices that wait, from the oldest one.
func (c *comparison) findDebts(ctx context.Context) error {
	if !slices.ContainsFunc(c.file.Lines, func(line sdk.StatementLine) bool { return line.Amount > 0 }) {
		return nil
	}
	rows, err := c.tx.Query(ctx, selectInvoices+` AND `+isDebt+` AND i.currency = $1 AND i.due_on <= $2::date ORDER BY i.due_on, i.id LIMIT $3`,
		c.account.Currency, sdk.AddDays(c.last, dueAhead), maxDebts)
	all, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil {
		return err
	}
	clients, err := c.tx.ClientsByID(ctx, clientsOwing(all)...)
	if err != nil {
		return err
	}
	for _, i := range all {
		one := &debt{invoice: i, client: clients[i.ClientID].Name}
		if one.words = wordsOf(one.client); len(one.words) > 2 {
			one.words = one.words[:2]
		}
		if i.payments > 0 {
			if one.receipts, err = receiptsOf(ctx, c.tx, i.ID); err != nil {
				return err
			}
		}
		c.debts = append(c.debts, one)
	}

	return nil
}

// wordsOf are the words of a text that may name somebody.
func wordsOf(text string) []string {
	words := strings.FieldsFunc(sdk.Plain(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })

	return slices.DeleteFunc(words, func(word string) bool { return len(word) < 3 })
}

// payer says whether a line names the client of an invoice, by its text or by what somebody answered for it before, and
// whether it is of somebody else.
func (c *comparison) payer(d *debt, at int, words []string) (names, other bool) {
	if known := c.lessons[c.lines[at].Alike].client; known != "" {
		return known == d.ClientID, known != d.ClientID
	}

	return len(d.words) > 0 && !slices.ContainsFunc(d.words, func(word string) bool { return !slices.Contains(words, word) }), false
}

// gap is what is missing in a payment, and whether that is what the invoice expects. When the tax and the discount are the same
// amount, only a person knows which one it was.
func (d *debt) gap(line sdk.StatementLine) (missing int64, closes bool) {
	missing = d.left() + d.lateOn(line.Day, d.receipts).total() - line.Amount

	if d.discounted(line) {
		return missing, true
	}

	return missing, missing == 0 || missing == d.held() && missing != d.early(line.Day)
}

// discounted says that what is missing is the discount for who pays on time, with the tax that the client withholds or not.
func (d *debt) discounted(line sdk.StatementLine) bool {
	off, held := d.early(line.Day), d.held()
	missing := d.left() - line.Amount // Nothing is late yet when there is a discount.

	return off > 0 && (missing == off+held || missing == off && off != held)
}

// called is an invoice among the choices of a line.
func (d *debt) called(tx sdk.Tx) (string, error) {
	number, err := d.numbered(tx)

	return number + ", " + d.client, err
}

// matchReceipts finds the lines that are payments that somebody registered.
func (c *comparison) matchReceipts(ctx context.Context) error {
	if len(c.receipts) == 0 {
		return nil
	}
	ids := []string{}
	for _, r := range c.receipts {
		ids = append(ids, r.InvoiceID)
	}
	rows, err := c.tx.Query(ctx, selectInvoices+` AND i.id = ANY($1::uuid[])`, ids)
	all, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil {
		return err
	}
	clients, err := c.tx.ClientsByID(ctx, clientsOwing(all)...)
	if err != nil {
		return err
	}
	of := map[string]*debt{}
	for _, i := range all {
		of[i.ID] = &debt{invoice: i, client: clients[i.ClientID].Name}
	}
	at := map[spot][]receipt{}
	for _, r := range c.receipts {
		at[spot{amount: r.Arrived, day: r.Day}] = append(at[spot{amount: r.Arrived, day: r.Day}], r)
	}
	used := map[string]bool{}
	for days := range nearDays + 1 {
		for i, line := range c.file.Lines {
			one := &c.lines[i]
			if one.State == sdk.StatementKnown || one.State == sdk.StatementOut {
				continue
			}
			for _, day := range slices.Compact([]string{sdk.AddDays(line.Day, -days), sdk.AddDays(line.Day, days)}) {
				for _, r := range at[spot{amount: line.Amount, day: day}] {
					value, d := isReceipt+r.ID, of[r.InvoiceID]
					if d == nil {
						continue
					}
					name, err := d.called(c.tx)
					if err != nil {
						return err
					}
					when, err := c.tx.Date(r.Day)
					if err != nil {
						return err
					}
					one.Options = append(one.Options, sdk.Option{Value: value, Text: name + ", " + when, Group: "finance.statement.recorded"})
					one.Counted = append(one.Counted, value)
					if used[r.ID] || one.State != sdk.StatementNew || one.Answer != "" {
						continue
					}
					used[r.ID], one.Answer = true, value
					if days == 0 {
						one.State = sdk.StatementThere
					} else {
						one.Why = &sdk.Notice{Key: "finance.statement.why_near", Values: map[string]any{"days": days}}
					}
				}
			}
		}
	}

	return nil
}

// matchDebts finds the invoices that a line may pay. It suggests one only when the amount closes and nothing says that the
// money is of somebody else.
func (c *comparison) matchDebts() error {
	used := map[string]bool{}
	for at, line := range c.file.Lines {
		one := &c.lines[at]
		if line.Amount <= 0 || one.State == sdk.StatementKnown || one.State == sdk.StatementOut {
			continue
		}
		words := wordsOf(line.Text)
		exact, asked := []*debt{}, []*debt{}
		named := map[*debt]bool{}
		owes := false // The client of the line, with any amount.
		for _, d := range c.debts {
			if d.Due > sdk.AddDays(line.Day, dueAhead) {
				break
			}
			names, other := c.payer(d, at, words)
			named[d], owes = names, owes || names
			missing, closes := d.gap(line)
			switch {
			case closes:
				exact = append(exact, d)
			case missing < 0 || other || one.State == sdk.StatementThere: // What is certainly here asks nothing.
			case names || missing <= share(d.left(), muchKept, 100_00):
				asked = append(asked, d)
			}
		}
		// Whose name is in the text comes first, and then the oldest one.
		first := func(a, b *debt) int {
			switch {
			case named[a] == named[b]:
				return 0
			case named[a]:
				return -1
			}

			return 1
		}
		slices.SortStableFunc(exact, first)
		slices.SortStableFunc(asked, first)
		exact = exact[:min(len(exact), maxChoices)]
		asked = asked[:min(len(asked), maxAsked)]
		if err := c.offerDebts(one, line, exact, asked); err != nil {
			return err
		}
		if one.State != sdk.StatementNew || one.Answer != "" {
			continue
		}
		c.suggestDebt(one, line, exact, named, used, owes)
	}

	return nil
}

func (c *comparison) suggestDebt(one *compared, line sdk.StatementLine, exact []*debt, named map[*debt]bool, used map[string]bool, owes bool) {
	why := func(key string) *sdk.Notice { return &sdk.Notice{Key: "finance.statement." + key} }
	other := c.lessons[one.Alike].client
	likely := []*debt{}
	for _, d := range exact {
		near := d.Due >= sdk.AddDays(line.Day, -dueNear) && d.Due <= sdk.AddDays(line.Day, dueNear)
		if !used[d.ID] && (named[d] || near && other == "") {
			likely = append(likely, d)
		}
	}
	if len(likely) > 0 && named[likely[0]] {
		likely = slices.DeleteFunc(likely, func(d *debt) bool { return !named[d] })
	}
	switch {
	case len(likely) == 0 && owes: // As a new entry, the money of this client could count twice.
		one.Why = why("why_owes")
	case len(likely) == 0:
	case slices.ContainsFunc(likely, func(d *debt) bool { return d.ClientID != likely[0].ClientID }):
		one.Why = why("why_which")
	default:
		used[likely[0].ID] = true
		one.Answer, one.Why = answerOf(isExact, likely[0], 0), why("why_invoice")
		if missing, _ := likely[0].gap(line); missing > 0 {
			one.Answer = answerOf(isExact, likely[0], missing)
			key := "finance.statement.why_invoice_tax"
			if likely[0].discounted(line) {
				key = "finance.statement.why_invoice_early"
			}
			one.Why = &sdk.Notice{Key: key, Values: map[string]any{"amount": c.tx.Amount(missing, c.account.Currency)}}
		}
	}
}

func answerOf(kind string, d *debt, missing int64) string {
	return kind + d.ID + "@" + strconv.FormatInt(missing, 10)
}

// offerDebts adds the choices about invoices to a line.
func (c *comparison) offerDebts(one *compared, line sdk.StatementLine, exact, asked []*debt) error {
	add := func(kind string, d *debt, missing int64) error {
		text, err := d.called(c.tx)
		if err != nil {
			return err
		}
		group := "finance.statement.invoices"
		if kind != isExact {
			group = "finance.statement.invoices_less"
			if text, err = c.tx.Text("finance.statement.less_"+strings.TrimSuffix(kind, ":"), map[string]any{"invoice": text, "amount": c.tx.Amount(missing, d.Currency)}); err != nil {
				return err
			}
		}
		one.Options = append(one.Options, sdk.Option{Value: answerOf(kind, d, missing), Text: text, Group: group})
		if kind == isOwing {
			one.Again = append(one.Again, answerOf(kind, d, missing))
		}

		return nil
	}
	for _, d := range exact {
		missing, _ := d.gap(line)
		if err := add(isExact, d, missing); err != nil {
			return err
		}
	}
	for _, d := range asked {
		missing, _ := d.gap(line)
		for _, kind := range d.rests(c.tx, line) {
			if err := add(kind, d, missing); err != nil {
				return err
			}
		}
	}

	return nil
}

// rests are what may have happened to the rest of a payment.
func (d *debt) rests(tx sdk.Tx, line sdk.StatementLine) []string {
	kinds := []string{isOwing, isEarly}
	// Whoever pays a late invoice without fine and interest had nothing taken on the way.
	if line.Amount != d.toCome() || d.early(line.Day) > 0 {
		kinds = append(kinds, isFee, isTax)
	}
	if d.held() == 0 { // What the client withholds is not forgiven.
		kinds = append(kinds, isForgiven)
	}

	return slices.DeleteFunc(kinds, func(kind string) bool {
		_, _, wrong := d.reckon(tx, d.answers(kind, line), d.receipts)

		return wrong != nil
	})
}

// answers are what the page of the invoice would ask, for a line.
func (d *debt) answers(kind string, line sdk.StatementLine) answer {
	a := answer{day: line.Day, arrived: line.Amount, rest: restKept, who: whoTax}
	if kind == isExact && d.discounted(line) {
		kind = isEarly
	}
	switch kind {
	case isEarly:
		a.rest = restEarly
	case isFee:
		a.who = whoFee
	case isOwing:
		a.rest = restOpen
	case isForgiven:
		a.rest = restForgiven
	}

	return a
}

// receive registers the payment of an invoice that a line is, and returns its ID.
func (c *comparison) receive(ctx context.Context, line sdk.StatementLine, kind, value string, again bool) (string, error) {
	id, seen, _ := strings.Cut(value, "@")
	i, err := lockInvoice(ctx, c.tx, id)
	if err != nil {
		return "", err
	}
	d := &debt{invoice: i}
	if d.receipts, err = receiptsOf(ctx, c.tx, id); err != nil {
		return "", err
	}
	// Somebody may have changed the invoice while this waited for it.
	missing, closes := d.gap(line)
	if d.left() <= 0 || !again && strconv.FormatInt(missing, 10) != seen || kind == isExact && !closes {
		return "", errPaidNow
	}
	if again && closes { // With the earlier lines, this one pays everything.
		kind = isExact
	}
	r, _, wrong := d.reckon(c.tx, d.answers(kind, line), d.receipts)
	if wrong != nil {
		return "", errPaidNow
	}
	r.ID, r.AccountID = sdk.NewID(), c.account.ID
	_, err = i.settle(ctx, c.tx, r, "received")

	return r.ID, err
}

// takeBackReceipts undoes the payments that a statement registered, except those of the movements that stay.
func takeBackReceipts(ctx context.Context, tx sdk.Tx, statement string, stay []string) error {
	type back struct{ invoice, receipt string }
	rows, err := tx.Query(ctx, `
		SELECT r.invoice_id::text, r.id::text FROM mod_finance.statement_lines l JOIN mod_finance.receipts r ON r.tenant_id = l.tenant_id AND r.id = l.receipt_id
		WHERE l.tenant_id = core.rls_tenant_id() AND l.statement_id = $1 AND l.how = 'paid' AND (l.whole_id IS NULL OR NOT l.whole_id = ANY($2::uuid[])) ORDER BY r.invoice_id, r.id`, statement, stay)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, b *back) error { return row.Scan(&b.invoice, &b.receipt) })
	if err != nil {
		return err
	}
	for _, one := range all {
		i, err := lockInvoice(ctx, tx, one.invoice)
		if err != nil {
			return err
		}
		receipts, err := receiptsOf(ctx, tx, one.invoice)
		if err != nil {
			return err
		}
		for _, r := range receipts {
			if r.ID == one.receipt {
				if err := i.takeBack(ctx, tx, r); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

// warnOfDebts tells whoever wrote by hand that money came from a client with invoices that wait: it may be one of them.
func (e entry) warnOfDebts(ctx context.Context, tx sdk.Tx) error {
	if e.Kind != kindIn || e.Paid == "" || e.ClientID == "" {
		return nil
	}
	rows, err := tx.Query(ctx, selectInvoices+` AND `+isDebt+` AND i.client_id = $1::uuid AND i.currency = $2 ORDER BY i.due_on, i.id LIMIT 1`, e.ClientID, e.Currency)
	all, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil || len(all) == 0 {
		return err
	}
	number, err := all[0].numbered(tx)
	if err != nil {
		return err
	}
	tx.Say("finance.entry.client_owes", map[string]any{"invoice": number})

	return nil
}
