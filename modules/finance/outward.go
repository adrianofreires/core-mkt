package finance

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What a client may read of an invoice (EM-130): the invoice itself, as a PDF, and a message about the late ones. The module sends
// neither. Nothing of the team is in them: no note, no reason, no category of revenue, and no fee that somebody kept.

// writer translates many texts and keeps the first error.
type writer struct {
	tx  sdk.Tx
	err error
}

func (w *writer) text(key string, values map[string]any) string {
	text, err := w.tx.Text("finance."+key, values)
	if w.err == nil {
		w.err = err
	}

	return text
}

func (w *writer) date(day string) string {
	text, err := w.tx.Date(day)
	if w.err == nil {
		w.err = err
	}

	return text
}

// from is the company that charges: that of the account, or the usual one.
func (i invoice) from(ctx context.Context, tx sdk.Tx, accounts accountSet) (from sdk.Company, err error) {
	companies, err := tx.Companies(ctx)
	if err != nil {
		return from, err
	}
	for _, one := range companies {
		if id := accounts.find(i.AccountID).CompanyID; one.ID == id || from.ID == "" && one.Default {
			from = one
		}
	}

	return from, nil
}

// outward is an invoice with what its client may know.
type outward struct {
	invoice
	*writer
	today, client string
	company       sdk.Company
	account       account
	receipts      []receipt
	lines         []sdk.PayLine // From what was charged to what is left.
}

func (i invoice) outward(ctx context.Context, tx sdk.Tx) (o outward, err error) {
	o.invoice, o.writer = i, &writer{tx: tx}
	if o.today, err = tx.Today(ctx); err != nil {
		return o, err
	}
	if o.receipts, err = receiptsOf(ctx, tx, i.ID); err != nil {
		return o, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return o, err
	}
	o.account = accounts.find(i.AccountID)
	if o.company, err = i.from(ctx, tx, accounts); err != nil {
		return o, err
	}
	clients, err := tx.ClientsByID(ctx, i.ClientID)
	if err != nil {
		return o, err
	}
	o.client = clients[i.ClientID].Name
	if i.onlyTheirs() {
		o.line(i.Title, i.Theirs, false)
	} else {
		o.line(i.Title, i.Amount, false)
	}
	if i.Theirs > 0 && i.Amount > 0 {
		set, err := categoriesOf(ctx, tx)
		if err != nil {
			return o, err
		}
		theirs, _ := set.find(i.TheirsCategoryID)
		name, err := theirs.called(tx)
		if err != nil {
			return o, err
		}
		o.line(name, i.Theirs, false)
	}
	off := i.Credit // What the agency forgave is a discount for the client.
	for _, r := range o.receipts {
		off += r.Forgiven
	}
	if off > 0 {
		o.line(o.text("invoice.credited", nil), -off, false)
	}
	total := i.Amount + i.Theirs - off
	o.line(o.text("invoice.total", nil), total, true)
	if paid := total - i.left(); paid > 0 {
		o.line(o.text("invoice.paper_paid", nil), -paid, false)
		o.line(o.text("invoice."+i.leftLabel(), nil), i.left(), true)
	}

	return o, nil
}

func (o *outward) line(name string, amount int64, strong bool) {
	o.lines = append(o.lines, sdk.PayLine{Name: name, Amount: amount, Strong: strong})
}

func (o *outward) number() string {
	return o.text("invoice.number", map[string]any{"number": strconv.Itoa(o.Number)})
}

// forClient is the invoice as the client reads it.
func forClient(ctx context.Context, tx sdk.Tx, id string) (string, *sdk.Document, error) {
	i, err := findInvoice(ctx, tx, id)
	if err != nil {
		return "", nil, err
	}
	if i.Void != "" {
		return "", nil, sdk.ErrNotFound
	}
	o, err := i.outward(ctx, tx)
	if err != nil {
		return "", nil, err
	}

	about := sdk.DocumentPart{}
	fact := func(key, value string) {
		if value != "" {
			about.Facts = append(about.Facts, sdk.DocumentFact{Name: o.text(key, nil), Value: value})
		}
	}
	fact("invoice.paper_from", o.company.Name)
	fact("invoice.paper_to", o.client)
	fact("entry.due_on", o.date(i.Due))
	if i.left() > 0 && i.Fine > 0 {
		fact("invoice.fine", tx.Percent(i.Fine))
	}
	if i.left() > 0 && i.Interest > 0 {
		fact("invoice.interest", tx.Percent(i.Interest))
	}
	if back := i.backWork + i.backTheirs; back > 0 {
		fact("invoice.given_back", tx.Amount(back, i.Currency))
	}

	if off := i.early(o.today); off > 0 {
		o.line(o.text("invoice.early", map[string]any{"date": o.date(i.Due), "percent": tx.Percent(i.Discount)}), i.left()-off, false)
	}
	if held := i.held(); held > 0 {
		o.line(o.text("invoice.paper_held", map[string]any{"percent": tx.Percent(i.Withheld)}), -held, false)
		o.line(o.text("invoice.paper_deposit", nil), i.toCome(), true)
	}
	charged := sdk.DocumentPart{Title: o.text("invoice.what", nil)}
	for _, one := range o.lines {
		amount := tx.Amount(max(one.Amount, -one.Amount), i.Currency)
		if one.Amount < 0 { // The sign goes before the currency, as on the pages.
			amount = "-" + amount
		}
		charged.Lines = append(charged.Lines, sdk.DocumentLine{Name: one.Name, Value: amount, Strong: one.Strong})
	}

	last := sdk.DocumentPart{}
	if how := o.account.HowToPay; how != "" && i.owes() {
		last.Facts = append(last.Facts, sdk.DocumentFact{Name: o.text("invoice.paper_how", nil), Value: how})
	}
	last.Note = o.text("invoice.paper_no_fiscal", nil)
	name := o.text("invoice.paper_file", map[string]any{"number": strconv.Itoa(i.Number)})

	return name, &sdk.Document{Title: o.number(), Parts: []sdk.DocumentPart{about, charged, last}}, o.err
}

// payState is the situation of an invoice for its client.
func (i invoice) payState(today string) sdk.PayState {
	switch i.situation(today) {
	case "returned":
		return sdk.PayReturned
	case "returned_partly":
		return sdk.PayReturnedPartly
	case "void":
		return sdk.PayVoid
	case "paid":
		return sdk.PayPaid
	case "coming":
		return sdk.PayComing
	case "disputed":
		return sdk.PayDisputed
	case "late":
		return sdk.PayLate
	case "partly":
		return sdk.PayPartly
	}

	return sdk.PayOpen
}

// payPage is the page where a client reads the invoice and how to pay it (EM-148). What it asks for is what the client owes today,
// with the fine and the interest, and without what they withhold or save: the same that [invoice.reckon] expects.
func payPage(ctx context.Context, tx sdk.Tx, id string) (*sdk.PayPage, error) {
	i, err := findInvoice(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	o, err := i.outward(ctx, tx)
	if err != nil {
		return nil, err
	}
	page := &sdk.PayPage{
		ClientID: i.ClientID, CompanyID: o.company.ID, Number: o.number(), Title: i.Title, To: o.client, From: cmp.Or(o.company.LegalName, o.company.Name), Document: o.company.Document, Ways: i.Ways,
		State: i.payState(o.today), Due: i.Due, Currency: i.Currency, Lines: []sdk.PayLine{}, Receipts: []sdk.PayReceipt{},
	}
	if i.Void != "" {
		return page, o.err
	}
	if i.owes() {
		page.How, page.Pay = o.account.HowToPay, i.toCome()
		before := len(o.lines)
		if late := i.lateOn(o.today, o.receipts).total(); late > 0 {
			page.Pay += late
			o.line(o.text("invoice.pay_late", nil), late, false)
		}
		if off := i.early(o.today); off > 0 {
			page.Pay -= off
			o.line(o.text("invoice.pay_early", map[string]any{"date": o.date(i.Due), "percent": tx.Percent(i.Discount)}), -off, false)
		}
		if held := i.held(); held > 0 {
			o.line(o.text("invoice.paper_held", map[string]any{"percent": tx.Percent(i.Withheld)}), -held, false)
		}
		if len(o.lines) > before {
			o.line(o.text("invoice.pay_today", nil), page.Pay, true)
		}
	}
	page.Lines = o.lines
	if page.Again, err = i.again(ctx, tx); err != nil {
		return nil, err
	}
	if page.Asks() {
		page.Terms = i.terms(o.today, page.Pay)
	}
	for _, r := range o.receipts { // Nothing says what a bank or a tax kept.
		page.Receipts = append(page.Receipts, sdk.PayReceipt{Day: r.Day, Amount: r.Arrived + r.Tax + r.Fee})
	}

	return page, o.err
}

// reminder is a message about every late invoice of the client, for a person to copy. It is nil when none is late.
func (i invoice) reminder(ctx context.Context, tx sdk.Tx, today string, accounts accountSet) (*sdk.Panel, error) {
	if !i.isLate(today) {
		return nil, nil
	}
	rows, err := tx.Query(ctx, selectInvoices+` AND i.client_id = $1::uuid AND `+isDebt+` AND i.due_on < $2::date ORDER BY i.due_on, i.id`, i.ClientID, today)
	late, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil {
		return nil, err
	}
	company, err := i.from(ctx, tx, accounts)
	if err != nil {
		return nil, err
	}
	write, hows := &writer{tx: tx}, []string{}
	for _, one := range late {
		if how := accounts.find(one.AccountID).HowToPay; !slices.Contains(hows, how) {
			hows = append(hows, how)
		}
	}
	lines := []string{}
	for _, one := range late {
		receipts, err := receiptsOf(ctx, tx, one.ID)
		if err != nil {
			return nil, err
		}
		extra := one.lateOn(today, receipts).total()
		lines = append(lines, write.text("invoice.message_one", map[string]any{
			"title": one.Title, "number": strconv.Itoa(one.Number), "date": write.date(one.Due),
			"amount": tx.Amount(one.toCome()+extra, one.Currency), "late": min(extra, 1), "held": min(one.held(), 1),
		}))
		if how := accounts.find(one.AccountID).HowToPay; how != "" && len(hows) > 1 {
			lines = append(lines, write.text("invoice.message_how", map[string]any{"how": how}))
		}
	}
	parts := []string{write.text("invoice.message_start", map[string]any{"count": len(late)}), strings.Join(lines, "\n")}
	if len(hows) == 1 && hows[0] != "" {
		parts = append(parts, write.text("invoice.message_how", map[string]any{"how": hows[0]}))
	}
	parts = append(parts, write.text("invoice.message_end", nil))
	if company.Name != "" {
		parts = append(parts, write.text("invoice.message_bye", nil)+"\n"+company.Name)
	}

	return &sdk.Panel{Kind: sdk.PanelCopy, Label: "finance.invoice.message", Hint: "finance.invoice.message_help", Text: strings.Join(parts, "\n\n")}, write.err
}

// sendInvoices sends each client the page of an invoice by e-mail. The Core knows the address, and refuses what nobody owes.
func sendInvoices() sdk.Bulk {
	return sdk.Bulk{
		Name: "send", Label: "finance.invoice.send", Title: "finance.invoice.send_many", Help: "finance.invoice.send_many_help", Button: "finance.invoice.send_button",
		Icon: sdk.IconMail, Permission: write, Outward: true,
		Each: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
			i, err := findInvoice(ctx, tx, id)
			if err != nil {
				return "", err
			}

			return i.Title, tx.SendPage(ctx, invoiceKind, id)
		},
		Done: func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
			return sdk.Notice{Key: "finance.invoice.sent_many"}, nil
		},
	}
}
