package finance

import (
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
func (i invoice) from(ctx context.Context, tx sdk.Tx, accounts accountSet) (string, error) {
	companies, err := tx.Companies(ctx)
	if err != nil {
		return "", err
	}
	name := ""
	for _, one := range companies {
		if id := accounts.find(i.AccountID).CompanyID; one.ID == id || name == "" && one.Default {
			name = one.Name
		}
	}

	return name, nil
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
	today, err := tx.Today(ctx)
	if err != nil {
		return "", nil, err
	}
	receipts, err := receiptsOf(ctx, tx, id)
	if err != nil {
		return "", nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return "", nil, err
	}
	company, err := i.from(ctx, tx, accounts)
	if err != nil {
		return "", nil, err
	}
	clients, err := tx.ClientsByID(ctx, i.ClientID)
	if err != nil {
		return "", nil, err
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return "", nil, err
	}

	write := &writer{tx: tx}
	number := write.text("invoice.number", map[string]any{"number": strconv.Itoa(i.Number)})
	about := sdk.DocumentPart{}
	fact := func(key, value string) {
		if value != "" {
			about.Facts = append(about.Facts, sdk.DocumentFact{Name: write.text(key, nil), Value: value})
		}
	}
	fact("invoice.paper_from", company)
	fact("invoice.paper_to", clients[i.ClientID].Name)
	fact("entry.due_on", write.date(i.Due))
	if i.left() > 0 && i.Fine > 0 {
		fact("invoice.fine", tx.Percent(i.Fine))
	}
	if i.left() > 0 && i.Interest > 0 {
		fact("invoice.interest", tx.Percent(i.Interest))
	}
	if back := i.backWork + i.backTheirs; back > 0 {
		fact("invoice.given_back", tx.Amount(back, i.Currency))
	}

	charged := sdk.DocumentPart{Title: write.text("invoice.what", nil)}
	line := func(name string, amount int64, strong bool) {
		charged.Lines = append(charged.Lines, sdk.DocumentLine{Name: name, Value: tx.Amount(amount, i.Currency), Strong: strong})
	}
	less := func(name string, amount int64) { // The sign goes before the currency, as on the pages.
		charged.Lines = append(charged.Lines, sdk.DocumentLine{Name: name, Value: "-" + tx.Amount(amount, i.Currency)})
	}
	if i.onlyTheirs() {
		line(i.Title, i.Theirs, false)
	} else {
		line(i.Title, i.Amount, false)
	}
	if i.Theirs > 0 && i.Amount > 0 {
		theirs, _ := set.find(i.TheirsCategoryID)
		name, err := theirs.called(tx)
		if err != nil {
			return "", nil, err
		}
		line(name, i.Theirs, false)
	}
	off := i.Credit // What the agency forgave is a discount for the client.
	for _, r := range receipts {
		off += r.Forgiven
	}
	if off > 0 {
		less(write.text("invoice.credited", nil), off)
	}
	total := i.Amount + i.Theirs - off
	line(write.text("invoice.total", nil), total, true)
	if paid := total - i.left(); paid > 0 {
		less(write.text("invoice.paper_paid", nil), paid)
		line(write.text("invoice.left", nil), i.left(), true)
	}
	if off := i.early(today); off > 0 {
		line(write.text("invoice.early", map[string]any{"date": write.date(i.Due), "percent": tx.Percent(i.Discount)}), i.left()-off, false)
	}
	if held := i.held(); held > 0 {
		less(write.text("invoice.paper_held", map[string]any{"percent": tx.Percent(i.Withheld)}), held)
		line(write.text("invoice.paper_deposit", nil), i.toCome(), true)
	}

	last := sdk.DocumentPart{}
	if how := accounts.find(i.AccountID).HowToPay; how != "" && i.left() > 0 {
		last.Facts = append(last.Facts, sdk.DocumentFact{Name: write.text("invoice.paper_how", nil), Value: how})
	}
	last.Note = write.text("invoice.paper_no_fiscal", nil)
	name := write.text("invoice.paper_file", map[string]any{"number": strconv.Itoa(i.Number)})

	return name, &sdk.Document{Title: number, Parts: []sdk.DocumentPart{about, charged, last}}, write.err
}

// reminder is a message about every late invoice of the client, for a person to copy. It is nil when none is late.
func (i invoice) reminder(ctx context.Context, tx sdk.Tx, today string, accounts accountSet) (*sdk.Panel, error) {
	if !i.isLate(today) {
		return nil, nil
	}
	rows, err := tx.Query(ctx, selectInvoices+` AND i.client_id = $1::uuid AND `+isOwed+` AND i.due_on < $2::date ORDER BY i.due_on, i.id`, i.ClientID, today)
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
	if company != "" {
		parts = append(parts, write.text("invoice.message_bye", nil)+"\n"+company)
	}

	return &sdk.Panel{Kind: sdk.PanelCopy, Label: "finance.invoice.message", Hint: "finance.invoice.message_help", Text: strings.Join(parts, "\n\n")}, write.err
}
