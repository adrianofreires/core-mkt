package finance

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The payments of an invoice. Whoever registers one writes what arrived in the account, as the bank shows it. When it is less
// than what the client owed, the module asks what happened to the rest, in words that need no accountant.

// What happened to what did not arrive.
const (
	restOpen     = "open"     // The client still owes it.
	restKept     = "kept"     // Somebody on the way kept it, and the invoice is paid.
	restForgiven = "forgiven" // The agency gave up, and has less revenue.
	restEarly    = "early"    // The client paid on time, and the invoice has a discount for that.
)

// Who kept it.
const (
	whoFee  = "fee"
	whoTax  = "tax"
	whoBoth = "both"
)

// A bank or a tax that kept more than this, in hundredths of a percent, is worth a second look.
const muchKept = 15_00

type receipt struct {
	ID, InvoiceID, AccountID, Currency string
	Day                                string
	Arrived                            int64
	Late, LateLeft                     int64 // Fine and interest that came, and that the client still owes.
	Tax, Fee                           int64
	Work, Theirs                       int64 // What it paid of each part, before what somebody kept.
	Forgiven                           int64
	OnTime                             bool // Forgiven is the discount for who pays on time.
}

func receiptsOf(ctx context.Context, tx sdk.Tx, invoice string) ([]receipt, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, invoice_id::text, account_id::text, currency, day::text, arrived, late, late_left, tax, fee, work, theirs, forgiven, on_time
		FROM mod_finance.receipts WHERE tenant_id = core.rls_tenant_id() AND invoice_id = $1::uuid ORDER BY day, id`, invoice)

	return sdk.Collect(rows, err, func(row sdk.Scanner, r *receipt) error {
		return row.Scan(&r.ID, &r.InvoiceID, &r.AccountID, &r.Currency, &r.Day, &r.Arrived, &r.Late, &r.LateLeft, &r.Tax, &r.Fee, &r.Work, &r.Theirs, &r.Forgiven, &r.OnTime)
	})
}

// extra is what a client owes because of the delay.
type extra struct {
	days           int
	fine, interest int64
	carried        int64 // Of the last payment, which was not enough for it.
}

func (e extra) total() int64 { return e.fine + e.interest + e.carried }

// lateOn calculates the fine, once, and the interest of each day since the due date or the last payment after it.
func (i invoice) lateOn(day string, all []receipt) (e extra) {
	left := i.left()
	if day <= i.Due || left <= 0 {
		return e
	}
	e.days = daysBetween(i.Due, day)
	since, fine := i.Due, share(left, i.Fine, 100_00)
	for _, r := range all { // From the oldest one.
		if r.Day > i.Due {
			since, fine, e.carried = r.Day, 0, r.LateLeft
		}
	}
	e.fine = fine
	if days := daysBetween(since, day); days > 0 {
		e.interest = share(left, i.Interest*int64(days), 100_00*30)
	}

	return e
}

// answer is what somebody says of a payment.
type answer struct {
	day, rest, who string
	arrived, tax   int64
}

// reckon says what a payment had. The error is about the first answer that is missing or wrong.
func (i invoice) reckon(tx sdk.Tx, a answer, all []receipt) (r receipt, gap int64, err *sdk.FieldError) {
	refuse := func(field, key string, amount int64) (receipt, int64, *sdk.FieldError) {
		return receipt{}, gap, &sdk.FieldError{Field: field, Key: "finance.errors." + key, Values: map[string]any{"amount": tx.Amount(amount, i.Currency)}}
	}
	left, late := i.left(), i.lateOn(a.day, all).total()
	r = receipt{InvoiceID: i.ID, Currency: i.Currency, Day: a.day, Arrived: a.arrived, Late: late}
	paid := left // Of what the invoice charges.
	gap = left + late - a.arrived
	switch {
	case gap < 0:
		return refuse("amount", "receipt_more", -gap)
	case gap == 0:
	case a.rest == restOpen:
		r.Late = min(late, a.arrived)
		r.LateLeft, paid = late-r.Late, a.arrived-r.Late
	case a.rest == restForgiven:
		paid = min(a.arrived, left)
		r.Late, r.Forgiven = a.arrived-paid, left-paid
		if r.Forgiven > i.leftWork() { // The money of the client is not for the agency to forgive.
			return refuse("rest", "receipt_theirs", i.leftTheirs())
		}
	case a.rest == restEarly:
		off := i.early(a.day)
		if gap < off || off == 0 || gap > off && i.held() == 0 {
			return refuse("rest", "receipt_early", off)
		}
		r.Forgiven, r.Tax, r.OnTime = off, gap-off, true
		paid = left - off
	case a.rest == restKept && a.who == whoFee:
		r.Fee = gap
	case a.rest == restKept && a.who == whoTax:
		r.Tax = gap
	case a.rest == restKept && a.who == whoBoth:
		if a.tax <= 0 || a.tax >= gap {
			return refuse("tax", "receipt_tax", gap)
		}
		r.Tax, r.Fee = a.tax, gap-a.tax
	case a.rest == restKept:
		return refuse("who", "receipt_who", gap)
	default:
		return refuse("rest", "receipt_rest", gap)
	}
	switch {
	case r.Forgiven > 0 || paid == left:
		r.Theirs = i.leftTheirs()
	default:
		r.Theirs = share(paid, i.leftTheirs(), left)
	}
	r.Work = paid - r.Theirs

	return r, gap, nil
}

// post saves a payment with its entries. The invoice does not know it yet.
func (r receipt) post(ctx context.Context, tx sdk.Tx, i invoice) error {
	who := tx.Person()
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_finance.receipts (id, tenant_id, invoice_id, account_id, currency, day, arrived, late, late_left, tax, fee, work, theirs, forgiven, on_time, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`,
		r.ID, who.TenantID, i.ID, r.AccountID, r.Currency, r.Day, r.Arrived, r.Late, r.LateLeft, r.Tax, r.Fee, r.Work, r.Theirs, r.Forgiven, r.OnTime, who.UserID); err != nil {
		return err
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return err
	}
	// A closed month keeps what it expected of the invoice, and what came out different counts in an open one.
	later := shut[i.Belongs] && !i.onlyTheirs()
	all := []struct {
		piece  string
		amount int64
	}{{pieceWork, r.Work}, {pieceTheirs, r.Theirs}, {pieceLate, r.Late}, {pieceTax, r.Tax}, {pieceFee, r.Fee}, {pieceOff, 0}, {pieceTaxMore, 0}, {pieceTaxLess, 0}}
	if later {
		tax := i.taxOf(r)
		all[0].amount, all[3].amount, all[5].amount = r.Work+r.Forgiven, tax, r.Forgiven
		all[6].amount, all[7].amount = max(r.Tax-tax, 0), max(tax-r.Tax, 0)
	}
	for _, one := range all {
		if one.amount == 0 {
			continue
		}
		e, err := i.piece(tx, one.piece, one.amount)
		if err != nil {
			return err
		}
		e.AccountID, e.Paid, e.ReceiptID = r.AccountID, r.Day, r.ID
		switch one.piece {
		case pieceLate: // The delay is of the month in which the client paid for it.
			e.Belongs = shut.open(monthOf(r.Day))
		case pieceFee, pieceOff, pieceTaxMore, pieceTaxLess:
			if later {
				e.Belongs = shut.open(max(monthOf(r.Day), i.Belongs))
			}
		}
		if err := e.postPiece(ctx, tx, ""); err != nil {
			return err
		}
	}

	return nil
}

// taxOf is how much of the tax that the invoice expected is not expected anymore after a payment.
func (i invoice) taxOf(r receipt) int64 {
	before := i.held()
	i.paidWork += r.Work + r.Forgiven
	i.paidTheirs += r.Theirs
	i.paidTax += r.Tax

	return before - i.held()
}

// invoiceAsk is a change to an invoice. Every one of them locks it and refuses answers about an invoice that changed since the
// person opened the questions, so that two clicks never register a payment twice.
type invoiceAsk struct {
	name       string
	permission string
	danger     bool
	allowed    func(invoice) bool
	form       func(context.Context, sdk.Tx, invoice, []receipt) (*sdk.AskForm, error)
	look       func(context.Context, sdk.Tx, invoice, []receipt, sdk.Values) (*sdk.Outlook, error)
	run        func(context.Context, sdk.Tx, invoice, []receipt, sdk.Values) error
}

func (i invoice) stamp() string {
	return strings.Join([]string{strconv.Itoa(i.payments), strconv.Itoa(i.refunds), strconv.FormatInt(i.left(), 10), i.Due, i.Coming, yes(i.Disputed), i.Fiscal, "."}, "|") // Never a space at an end, which a form takes away.
}

func (q invoiceAsk) ask() sdk.Ask {
	open := func(ctx context.Context, tx sdk.Tx, id string, get func(context.Context, sdk.Tx, string) (invoice, error)) (i invoice, all []receipt, err error) {
		if i, err = get(ctx, tx, id); err != nil {
			return i, nil, err
		}
		if i.Void != "" || !q.allowed(i) {
			return i, nil, sdk.ErrNotFound
		}
		all, err = receiptsOf(ctx, tx, id)

		return i, all, err
	}
	one := sdk.Ask{
		Name: q.name, Permission: q.permission, Danger: q.danger,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			i, all, err := open(ctx, tx, id, findInvoice)
			if err != nil {
				return nil, err
			}
			asked, err := q.form(ctx, tx, i, all)
			if err != nil {
				return nil, err
			}
			asked.Fields = append([]sdk.Field{{Name: "seen", Kind: sdk.FieldHidden, Value: []string{i.stamp()}}}, asked.Fields...)

			return asked, nil
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
			i, all, err := open(ctx, tx, id, lockInvoice)
			if err != nil {
				return nil, err
			}
			if values.Get("seen") != i.stamp() {
				return nil, &sdk.FieldError{Field: "seen", Key: "finance.errors.invoice_changed"}
			}

			return nil, q.run(ctx, tx, i, all, values)
		},
	}
	if q.look != nil {
		one.Look = func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Outlook, error) {
			i, all, err := open(ctx, tx, id, findInvoice)
			if err != nil {
				return nil, err
			}

			return q.look(ctx, tx, i, all, values)
		}
	}

	return one
}

func (i invoice) paid() bool { return i.payments > 0 }

// credits reports whether the agency may still give up some of it, and voids whether all of it: not while money is on its way.
func (i invoice) credits() bool { return i.owes() && i.leftWork() > 0 }
func (i invoice) voids() bool   { return i.owes() && !i.paid() }

func invoiceAsks() []sdk.Ask {
	all := []sdk.Ask{}
	for _, one := range []invoiceAsk{
		{name: "receive", permission: write, allowed: invoice.owes, form: receiveForm, look: receiveLook, run: receive},
		{name: "due", permission: write, allowed: invoice.owes, form: dueForm, run: putOff},
		{name: "credit", permission: write, allowed: invoice.credits, form: creditForm, run: credit},
		{name: "repeat", permission: write, allowed: invoice.mayRepeat, form: repeatForm, run: keepRepeat},
		{name: "fiscal", permission: write, allowed: func(invoice) bool { return true }, form: fiscalForm, run: keepFiscal},
		{name: "refund", permission: write, allowed: invoice.givesBack, form: refundForm, look: refundLook, run: giveBack},
		{name: "unreceive", permission: write, danger: true, allowed: invoice.paid, form: unreceiveForm, run: unreceive},
		{name: "void", permission: erase, danger: true, allowed: invoice.voids, form: voidForm, run: void},
	} {
		all = append(all, one.ask())
	}

	return all
}

// turns are the changes that the invoice allows now, in the order of [invoiceAsks].
func (i invoice) turns(tx sdk.Tx, all []receipt) []sdk.Turn {
	turns := []sdk.Turn{}
	if i.Void != "" {
		return turns
	}
	add := func(name string, may bool) {
		if may {
			turns = append(turns, sdk.Turn{Ask: name, Label: "finance.invoice.turn_" + name})
		}
	}
	add("receive", i.owes())
	add("due", i.owes())
	add("credit", i.credits())
	add("repeat", i.mayRepeat())
	if i.mayRepeat() && i.Series != "" {
		turns[len(turns)-1].Label = "finance.invoice.turn_repeats"
	}
	add("fiscal", true)
	add("refund", i.givesBack())
	add("unreceive", len(all) > 0)
	if i.refunds > 0 {
		turns[len(turns)-1].Label = "finance.invoice.turn_undo"
	}
	add("void", i.voids() && tx.Can(erase))

	return turns
}

func receiveForm(ctx context.Context, tx sdk.Tx, i invoice, all []receipt) (*sdk.AskForm, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	places := sdk.CurrencyPlaces(i.Currency)
	rest, who := "", ""
	if i.held() > 0 { // Nobody explains every month what the invoice already says.
		rest, who = restKept, whoTax
	}
	off := i.early(today)
	if off > 0 {
		rest, who = restEarly, ""
	}
	choose := sdk.Option{Label: "finance.entry.choose"}
	fields := []sdk.Field{
		{Name: "day", Kind: sdk.FieldDate, Label: "finance.invoice.day", Required: true, Value: []string{today}, Half: true},
		{Name: "account", Kind: sdk.FieldSelect, Label: "finance.entry.account_in", Required: true, Options: accounts.receiving(i), Value: []string{i.AccountID}, Half: true},
		{Name: "amount", Kind: sdk.FieldDecimal, Label: "finance.invoice.arrived", Hint: "finance.invoice.arrived_help", Required: true, Unit: i.Currency, Decimals: places, Value: []string{sdk.AmountText(i.toCome()-off+i.lateOn(today, all).total(), i.Currency)}},
		{Name: "rest", Kind: sdk.FieldSelect, Label: "finance.invoice.rest", Hint: "finance.invoice.rest_help", Value: []string{rest}, Options: []sdk.Option{
			{Label: "finance.invoice.rest_none"}, {Value: restOpen, Label: "finance.invoice.rest_open"}, {Value: restKept, Label: "finance.invoice.rest_kept"}, {Value: restForgiven, Label: "finance.invoice.rest_forgiven"},
		}},
		{Name: "who", Kind: sdk.FieldSelect, Label: "finance.invoice.who", Value: []string{who}, When: "rest", Is: []string{restKept}, Options: []sdk.Option{
			choose, {Value: whoFee, Label: "finance.invoice.who_fee"}, {Value: whoTax, Label: "finance.invoice.who_tax"}, {Value: whoBoth, Label: "finance.invoice.who_both"},
		}},
		{Name: "tax", Kind: sdk.FieldDecimal, Label: "finance.invoice.tax", Hint: "finance.invoice.tax_help", Unit: i.Currency, Decimals: places, Value: []string{""}, When: "who", Is: []string{whoBoth}},
	}
	if i.early(i.Due) > 0 { // Whoever registers it later may still choose the day on which the client paid.
		options := &fields[3].Options
		*options = slices.Insert(*options, 1, sdk.Option{Value: restEarly, Label: "finance.invoice.rest_early"})
	}
	if i.Withheld == 0 {
		fields = append(fields, sdk.Field{Name: "keep", Kind: sdk.FieldCheck, Label: "finance.invoice.keep", Hint: "finance.invoice.keep_help", Value: []string{""}, When: "who", Is: []string{whoTax, whoBoth}})
	}

	return &sdk.AskForm{Fields: fields}, nil
}

// answered reads the answers. A choice that a later answer took off the screen does not count.
func answered(values sdk.Values, currency string) answer {
	a := answer{day: values.Get("day"), rest: values.Get("rest")}
	if a.rest == restKept {
		a.who = values.Get("who")
	}
	read := func(field string) int64 {
		money, _ := sdk.ReadMoney(values.Get(field) + " " + currency)

		return money.AmountMinor
	}
	if a.arrived = read("amount"); a.who == whoBoth {
		a.tax = read("tax")
	}

	return a
}

func receiveLook(ctx context.Context, tx sdk.Tx, i invoice, all []receipt, values sdk.Values) (*sdk.Outlook, error) {
	a := answered(values, i.Currency)
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	if a.day == "" || a.day > today {
		return &sdk.Outlook{Blocked: true, Notes: []sdk.Note{{Notice: sdk.Notice{Key: "finance.errors.receipt_later"}, Tone: sdk.ToneWarning}}}, nil
	}
	money := func(amount int64) *sdk.Cell {
		cell := sdk.MoneyCell(amount, i.Currency)

		return &cell
	}
	look := &sdk.Outlook{Shifts: []sdk.Shift{{Label: "finance.invoice.left", To: money(i.left())}}}
	note := func(tone sdk.Tone, key string, values map[string]any) {
		look.Notes = append(look.Notes, sdk.Note{Notice: sdk.Notice{Key: "finance.invoice." + key, Values: values}, Tone: tone})
	}
	late := i.lateOn(a.day, all)
	if late.total() > 0 {
		for _, one := range []struct {
			label  string
			amount int64
		}{{"extra_fine", late.fine}, {"extra_interest", late.interest}, {"extra_carried", late.carried}} {
			if one.amount > 0 {
				look.Shifts = append(look.Shifts, sdk.Shift{Label: "finance.invoice." + one.label, To: money(one.amount)})
			}
		}
		look.Shifts = append(look.Shifts, sdk.Shift{Label: "finance.invoice.owed_then", To: money(i.left() + late.total()), Strong: true})
	}
	if a.arrived <= 0 {
		look.Blocked = true

		return look, nil
	}
	r, gap, wrong := i.reckon(tx, a, all)
	if gap > 0 {
		look.Shifts = append(look.Shifts, sdk.Shift{Label: "finance.invoice.gap", To: money(gap), Strong: true})
	}
	if wrong != nil {
		look.Blocked = true
		look.Notes = append(look.Notes, sdk.Note{Notice: sdk.Notice{Key: wrong.Key, Values: wrong.Values}, Tone: sdk.ToneWarning})

		return look, nil
	}
	month := monthName(tx, i.Belongs)
	if gap > 0 && a.rest == restOpen {
		look.Shifts = append(look.Shifts, sdk.Shift{Label: "finance.invoice.stays_open", To: money(gap), Strong: true})
	} else {
		note("", "will_be_paid", nil)
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	if shut[i.Belongs] && r.Tax+r.Fee+r.Forgiven > 0 {
		note("", "look_month_closed", map[string]any{"month": month, "open": monthName(tx, shut.open(max(monthOf(r.Day), i.Belongs)))})
		month = monthName(tx, shut.open(max(monthOf(r.Day), i.Belongs)))
	}
	known := i.held()
	if r.Tax > 0 && r.Tax <= known {
		note("", "tax_known", map[string]any{"amount": tx.Amount(r.Tax, i.Currency), "month": month})
	} else if r.Tax > 0 {
		note("", "tax_counts", map[string]any{"amount": tx.Amount(r.Tax-known, i.Currency), "month": month})
	}
	if r.Tax > 0 {
		note("", "tax_proof", nil)
	}
	if r.Fee > 0 {
		note("", "fee_counts", map[string]any{"amount": tx.Amount(r.Fee, i.Currency), "month": month})
	}
	if r.OnTime {
		note("", "early_counts", map[string]any{"amount": tx.Amount(r.Forgiven, i.Currency), "month": month})
	} else if r.Forgiven > 0 {
		note("", "forgiven_counts", map[string]any{"amount": tx.Amount(r.Forgiven, i.Currency), "month": month})
	}
	if kept := r.Tax + r.Fee; kept > share(i.total(), muchKept, 100_00) {
		note(sdk.ToneWarning, "kept_much", map[string]any{"percent": tx.Percent(share(100_00, kept, i.total()))})
	}

	return look, nil
}

func receive(ctx context.Context, tx sdk.Tx, i invoice, all []receipt, values sdk.Values) error {
	a := answered(values, i.Currency)
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	if a.day > today {
		return &sdk.FieldError{Field: "day", Key: "finance.errors.receipt_later"}
	}
	if a.arrived <= 0 {
		return &sdk.FieldError{Field: "amount", Key: "finance.errors.amount_positive"}
	}
	r, _, wrong := i.reckon(tx, a, all)
	if wrong != nil {
		return wrong
	}
	if err := lockCategories(ctx, tx, false); err != nil {
		return err
	}
	r.ID, r.AccountID = sdk.NewID(), values.Get("account")
	if i, err = i.settle(ctx, tx, r, "received"); err != nil {
		return err
	}
	if values.Get("keep") != "" && r.Tax > 0 {
		if err := i.keep(ctx, tx, r.Tax); err != nil {
			return err
		}
	}
	if i.left() > 0 {
		tx.Say("finance.invoice.received_part", map[string]any{"amount": tx.Amount(i.left()+r.LateLeft, i.Currency)})
	}

	return nil
}

// settle registers a payment that [invoice.reckon] calculated, and returns the invoice as it is then. action is the one of the
// history.
func (i invoice) settle(ctx context.Context, tx sdk.Tx, r receipt, action string) (invoice, error) {
	if err := r.post(ctx, tx, i); err != nil {
		return i, err
	}
	now, err := findInvoice(ctx, tx, i.ID)
	if err != nil {
		return i, err
	}
	if err := now.post(ctx, tx); err != nil {
		return i, err
	}

	return now, changes{{action, "", amountText(r.Arrived, r.Currency)}, {"left", amountText(i.left(), i.Currency), amountText(now.left(), i.Currency)}}.log(ctx, tx, "invoice_id", i.ID)
}

// takeBack undoes a payment.
func (i invoice) takeBack(ctx context.Context, tx sdk.Tx, r receipt) error {
	if err := dropPieces(ctx, tx, `(receipt_id = $1 OR exchange_id = $1)`, r.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_finance.receipts WHERE id = $1`, r.ID); err != nil {
		return err
	}
	now, err := findInvoice(ctx, tx, i.ID)
	if err != nil {
		return err
	}
	if now.mayGiveBack(false) < 0 || now.mayGiveBack(true) < 0 { // The agency would have given back what it never had.
		return &sdk.FieldError{Field: "receipt", Key: "finance.errors.refund_first", Values: map[string]any{"number": strconv.Itoa(i.Number)}}
	}
	if err := now.post(ctx, tx); err != nil {
		return err
	}

	return changes{{"unreceived", amountText(r.Arrived, i.Currency), ""}}.log(ctx, tx, "invoice_id", i.ID)
}

// keep makes the invoices of the client that are open, and the next one, expect the tax that this one had.
func (i invoice) keep(ctx context.Context, tx sdk.Tx, tax int64) error {
	rate := share(100_00, tax, i.Amount-i.Credit)
	if rate < 1 || rate > 99_99 {
		return nil
	}
	rows, err := tx.Query(ctx, selectInvoices+` AND i.client_id = $1::uuid AND i.withheld = 0 AND (i.id = $2::uuid OR `+isOwed+`) ORDER BY i.id`, i.ClientID, i.ID)
	all, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil {
		return err
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return err
	}
	for _, one := range all {
		if shut[one.Belongs] && one.left() > 0 { // It would take from a result that nobody changes anymore.
			continue
		}
		before, err := lockInvoice(ctx, tx, one.ID)
		if err != nil {
			return err
		}
		next := before
		next.Withheld = rate
		if err := next.update(ctx, tx, before); err != nil {
			return err
		}
	}

	return nil
}

func dueForm(_ context.Context, _ sdk.Tx, i invoice, _ []receipt) (*sdk.AskForm, error) {
	asked := &sdk.AskForm{Fields: []sdk.Field{{Name: "due_on", Kind: sdk.FieldDate, Label: "finance.entry.due_on", Required: true, Value: []string{i.Due}}}}
	if i.Fine > 0 || i.Interest > 0 {
		asked.About = []sdk.Notice{{Key: "finance.invoice.due_help"}}
	}

	return asked, nil
}

func putOff(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt, values sdk.Values) error {
	before := i
	i.Due = values.Get("due_on")

	return i.update(ctx, tx, before)
}

func creditForm(_ context.Context, tx sdk.Tx, i invoice, _ []receipt) (*sdk.AskForm, error) {
	return &sdk.AskForm{
		About: []sdk.Notice{{Key: "finance.invoice.credit_help", Values: map[string]any{"amount": tx.Amount(i.leftWork(), i.Currency)}}},
		Fields: []sdk.Field{
			{Name: "amount", Kind: sdk.FieldDecimal, Label: "finance.invoice.credit_amount", Required: true, Unit: i.Currency, Decimals: sdk.CurrencyPlaces(i.Currency), Value: []string{""}},
			{Name: "reason", Kind: sdk.FieldText, Label: "finance.invoice.reason", Hint: "finance.invoice.credit_reason", Required: true, Max: maxReason, Value: []string{""}},
		},
	}, nil
}

func credit(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt, values sdk.Values) error {
	amount, err := amountIn("amount", values.Get("amount"), account{Currency: i.Currency})
	if err != nil {
		return err
	}
	if amount > i.leftWork() {
		return &sdk.FieldError{Field: "amount", Key: "finance.errors.credit_more", Values: map[string]any{"amount": tx.Amount(i.leftWork(), i.Currency)}}
	}
	if amount == i.left() && !i.paid() {
		return &sdk.FieldError{Field: "amount", Key: "finance.errors.credit_all"}
	}
	before := i
	i.Credit += amount
	if err := i.update(ctx, tx, before); err != nil {
		return err
	}

	return changes{{"credit_reason", "", values.Get("reason")}}.log(ctx, tx, "invoice_id", i.ID)
}

func fiscalForm(_ context.Context, _ sdk.Tx, i invoice, _ []receipt) (*sdk.AskForm, error) {
	return &sdk.AskForm{
		About:  []sdk.Notice{{Key: "finance.invoice.fiscal_help"}},
		Fields: []sdk.Field{{Name: "fiscal", Kind: sdk.FieldText, Label: "finance.invoice.fiscal", Max: maxFiscal, Value: []string{i.Fiscal}}},
	}, nil
}

func keepFiscal(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt, values sdk.Values) error {
	before := i
	i.Fiscal = values.Get("fiscal")

	return i.update(ctx, tx, before)
}

func voidForm(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt) (*sdk.AskForm, error) {
	about := []sdk.Notice{{Key: "finance.invoice.void_help"}}
	if i.Fiscal != "" {
		about = append(about, sdk.Notice{Key: "finance.invoice.void_fiscal", Values: map[string]any{"number": i.Fiscal}})
	}

	fields := []sdk.Field{{Name: "reason", Kind: sdk.FieldText, Label: "finance.invoice.reason", Required: true, Max: maxReason, Value: []string{""}}}
	s, err := i.series(ctx, tx)
	if err != nil {
		return nil, err
	}
	if s != nil && s.next() != "" {
		fields = append(fields, sdk.Field{Name: "next", Kind: sdk.FieldSelect, Label: "finance.invoice.void_next", Required: true, Value: []string{""}, Options: []sdk.Option{
			{Label: "finance.entry.choose"}, {Value: "stop", Label: "finance.invoice.void_next_stop"}, {Value: "go", Label: "finance.invoice.void_next_go"},
		}})
	}

	return &sdk.AskForm{About: about, Fields: fields}, nil
}

func void(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt, values sdk.Values) error {
	before := i
	if values.Get("next") == "stop" {
		if err := i.stopRepeating(ctx, tx); err != nil {
			return err
		}
	}
	i.Void = values.Get("reason")

	return i.update(ctx, tx, before)
}

func unreceiveForm(ctx context.Context, tx sdk.Tx, i invoice, all []receipt) (*sdk.AskForm, error) {
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	options := []sdk.Option{}
	for _, r := range slices.Backward(all) {
		day, err := tx.Date(r.Day)
		if err != nil {
			return nil, err
		}
		options = append(options, sdk.Option{Value: r.ID, Text: strings.Join([]string{day, tx.Amount(r.Arrived, r.Currency), accounts.find(r.AccountID).Name}, ", ")})
	}
	gone, err := refundsOf(ctx, tx, i.ID)
	if err != nil {
		return nil, err
	}
	for n, r := range slices.Backward(gone) { // The last thing that somebody did is the first one.
		day, err := tx.Date(r.Day)
		if err != nil {
			return nil, err
		}
		text, err := tx.Text("finance.invoice.refund_of", map[string]any{"date": day, "amount": tx.Amount(r.Amount, r.Currency), "account": accounts.find(r.AccountID).Name})
		if err != nil {
			return nil, err
		}
		options = slices.Insert(options, len(gone)-1-n, sdk.Option{Value: r.ID, Text: text})
	}

	return &sdk.AskForm{
		About:  []sdk.Notice{{Key: "finance.invoice.unreceive_help"}},
		Fields: []sdk.Field{{Name: "receipt", Kind: sdk.FieldSelect, Label: "finance.invoice.which_receipt", Required: true, Options: options, Value: []string{options[0].Value}}},
	}, nil
}

func unreceive(ctx context.Context, tx sdk.Tx, i invoice, all []receipt, values sdk.Values) error {
	chosen := values.Get("receipt")
	at := slices.IndexFunc(all, func(r receipt) bool { return r.ID == chosen })
	if at < 0 {
		gone, err := refundsOf(ctx, tx, i.ID)
		if err != nil {
			return err
		}
		if at = slices.IndexFunc(gone, func(r refund) bool { return r.ID == chosen }); at < 0 {
			return sdk.ErrNotFound
		}

		return i.undoRefund(ctx, tx, gone[at])
	}

	return i.takeBack(ctx, tx, all[at])
}
