package finance

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What a payment with another amount was. More left the account than the expense said, or less.
const (
	moreLate = "late" // A fine, interest, or a fee: an expense of its own, which the work did not cost.
	moreUp   = "up"   // The expense was worth more.

	lessPart = "part" // The rest is still to pay.
	lessOff  = "off"  // The supplier gave a discount.
	lessTax  = "tax"  // The agency keeps the tax of the supplier, and pays it to the government.
)

// interestCategory has what the agency pays for being late.
const interestCategory = "interest"

// payment is what somebody answered about an expense. Extra is an expense that the payment brought, and rest is what is still to
// pay of the same one. Either may be absent.
type payment struct {
	now         entry // The expense, paid.
	extra, rest *entry
	gap         int64  // What left the account besides what the expense said, or less than zero.
	what        string // One of the constants above, or empty without a gap.
}

// settling registers that the money of an entry came in or went out.
func settling() sdk.Ask {
	return sdk.Ask{
		Name: "settle", Permission: write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			e, err := waiting(ctx, tx, id, find)
			if err != nil {
				return nil, err
			}

			return e.settleForm(ctx, tx)
		},
		Look: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Outlook, error) {
			e, err := waiting(ctx, tx, id, find)
			if err != nil {
				return nil, err
			}

			return e.settleLook(ctx, tx, values)
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
			_, err := settle(ctx, tx, id, values)

			return nil, err
		},
	}
}

func waiting(ctx context.Context, tx sdk.Tx, id string, read func(context.Context, sdk.Tx, string) (entry, error)) (entry, error) {
	e, err := read(ctx, tx, id)
	if err == nil && (e.Paid != "" || e.InvoiceID != "") {
		return e, sdk.ErrNotFound
	}

	return e, err
}

// differs reports that a payment of the entry may have another amount. A bill of a card has its own question, because the
// difference is a purchase that nobody registered.
func (e entry) differs() bool { return e.Kind == kindOut && !e.isBill() }

func (e entry) settleForm(ctx context.Context, tx sdk.Tx) (*sdk.AskForm, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	options := []sdk.Option{}
	for _, a := range accounts.banks() {
		if a.ID == e.AccountID || a.State == stateActive && a.Currency == e.Currency && a.ID != e.ToAccountID {
			options = append(options, sdk.Option{Value: a.ID, Text: a.Name})
		}
	}
	written := sdk.AmountText(e.Amount, e.Currency)
	amount := sdk.Field{Name: "amount", Kind: sdk.FieldDecimal, Label: "finance.entry.paid_amount", Hint: "finance.entry.paid_amount_help", Required: true, Unit: e.Currency, Decimals: sdk.CurrencyPlaces(e.Currency), Value: []string{written}}
	form := &sdk.AskForm{
		About: []sdk.Notice{{Key: "finance.entry.settle_what", Values: map[string]any{"title": e.Title, "amount": tx.Amount(e.Amount, e.Currency)}}},
		Fields: []sdk.Field{
			{Name: "paid_on", Kind: sdk.FieldDate, Label: "finance.entry.paid_on", Required: true, Value: []string{today}, Half: true},
			{Name: "account", Kind: sdk.FieldSelect, Label: "finance.entry.account", Required: true, Options: options, Value: []string{e.AccountID}, Half: true},
		},
	}
	if e.isBill() {
		amount.Name, amount.Label, amount.Hint, amount.Half = "charged", "finance.entry.charged", "finance.entry.charged_help", true
		form.Fields = append(form.Fields, amount, sdk.Field{
			Name: "difference", Kind: sdk.FieldSelect, Label: "finance.entry.difference", Hint: "finance.entry.difference_help", Value: []string{""}, Half: true,
			Options: append([]sdk.Option{{Label: "finance.entry.no_difference"}}, set.options(tx, kindOut, "")...),
		})
	}
	if !e.differs() {
		return form, nil
	}
	choose := sdk.Option{Label: "finance.entry.choose"}
	less := []sdk.Option{choose, {Value: lessPart, Label: "finance.entry.less_part"}, {Value: lessOff, Label: "finance.entry.less_off"}}
	if !set.ofOthers(e.CategoryID) {
		less = append(less, sdk.Option{Value: lessTax, Label: "finance.entry.less_tax"})
	}
	form.Fields = append(form.Fields, amount,
		sdk.Field{Name: "more", Kind: sdk.FieldSelect, Label: "finance.entry.more", Required: true, Value: []string{""}, When: "amount", Over: written, Options: []sdk.Option{
			choose, {Value: moreLate, Label: "finance.entry.more_late"}, {Value: moreUp, Label: "finance.entry.more_up"},
		}},
		sdk.Field{Name: "less", Kind: sdk.FieldSelect, Label: "finance.entry.less", Required: true, Value: []string{""}, When: "amount", Under: written, Options: less},
		sdk.Field{Name: "rest_due", Kind: sdk.FieldDate, Label: "finance.entry.rest_due", Required: true, Value: []string{""}, When: "less", Is: []string{lessPart}},
		sdk.Field{Name: "tax_due", Kind: sdk.FieldDate, Label: "finance.entry.tax_due", Hint: "finance.entry.tax_due_help", Required: true, Value: []string{""}, When: "less", Is: []string{lessTax}},
	)

	return form, nil
}

// ofOthers reports that a category has money that only passes through the agency, which the profit never counts.
func (s categorySet) ofOthers(id string) bool {
	c, known := s.find(id)

	return known && c.part == partOutside
}

// pays reads the answers about an expense, and says what the payment does. It writes nothing.
func (e entry) pays(tx sdk.Tx, set categorySet, shut shutMonths, values sdk.Values) (payment, error) {
	p := payment{now: e}
	p.now.Paid, p.now.AccountID = values.Get("paid_on"), cmp.Or(values.Get("account"), e.AccountID)
	if !e.differs() || !values.Has("amount") {
		return p, nil
	}
	paid, err := amountIn("amount", values.Get("amount"), account{Currency: e.Currency})
	if err != nil {
		return p, err
	}
	if p.gap = paid - e.Amount; p.gap == 0 {
		return p, nil
	}
	field := "more"
	if p.gap < 0 {
		field = "less"
	}
	p.what = values.Get(field)

	// other is an entry that this payment creates. It starts as the expense does, and has nothing of its repetition.
	other := func(title string, amount int64) (*entry, error) {
		one := e
		one.ID, one.Note, one.Series, one.Amount = sdk.NewID(), "", "", amount
		one.SplitID, one.SplitNo, one.SplitCount = "", 0, 0
		one.Title, err = titled(tx, title, e.Title)

		return &one, err
	}
	switch p.what {
	case moreLate:
		title, category := "finance.entry.fee_title", feeCategory
		if p.now.Paid > e.Due {
			title, category = "finance.entry.fine_title", interestCategory
		}
		if p.extra, err = other(title, p.gap); err != nil {
			return p, err
		}
		one := p.extra
		one.CategoryID, one.ClientID, one.Receipt, one.RestOf = category, "", "", ""
		one.AccountID, one.Paid, one.Due, one.Belongs = p.now.AccountID, p.now.Paid, "", shut.open(monthOf(p.now.Paid))
	case moreUp, lessOff:
		if !shut[e.Belongs] || set.ofOthers(e.CategoryID) {
			p.now.Amount = paid

			break
		}
		// The closed month keeps the expense as it was, and an open one has the difference.
		title := "finance.entry.more_title"
		if p.what == lessOff {
			title = "finance.entry.off_title"
		}
		if p.extra, err = other(title, max(p.gap, -p.gap)); err != nil {
			return p, err
		}
		one := p.extra
		one.AccountID, one.Paid, one.Due, one.Receipt, one.RestOf = p.now.AccountID, p.now.Paid, "", "", ""
		one.Belongs, one.Meant = shut.open(max(monthOf(p.now.Paid), e.Belongs)), e.Belongs
		if p.what == lessOff {
			if c, _ := set.find(e.CategoryID); c.part == partTeam { // As revenue, who may not see the team would read it.
				return p, closedError(tx, e.Belongs)
			}
			one.Kind, one.CategoryID, one.AreaID, one.Supplier, one.NoReceipt, one.ReceiptOn = kindIn, set.found(), "", "", false, ""
		}
	case lessPart, lessTax:
		p.now.Amount = paid
		title, due := "finance.entry.rest_title", values.Get("rest_due")
		if p.what == lessTax {
			title, due = "finance.entry.tax_title", values.Get("tax_due")
		}
		if due == "" {
			return p, &sdk.FieldError{Field: map[string]string{lessPart: "rest_due", lessTax: "tax_due"}[p.what], Key: "core.form.required"}
		}
		if p.rest, err = other(title, -p.gap); err != nil {
			return p, err
		}
		p.rest.Due, p.rest.RestOf = due, cmp.Or(e.RestOf, e.ID)
		if p.what == lessTax { // It goes to the government, which gives no tax invoice.
			p.rest.Supplier, p.rest.Receipt, p.rest.NoReceipt = "", "", false
		}
	default:
		return p, &sdk.FieldError{Field: field, Key: "finance.errors.which_gap"}
	}

	return p, nil
}

func titled(tx sdk.Tx, key, title string) (string, error) {
	text, err := tx.Text(key, map[string]any{"title": title})

	return short(text), err
}

// unpaid are those of some entries that a person sees and that still wait.
func unpaid(ctx context.Context, tx sdk.Tx, set categorySet, ids []string) ([]entry, error) {
	where := hiding(tx, set)
	where.And(`e.id = ANY(?::uuid[]) AND e.paid_on IS NULL AND e.invoice_id IS NULL`, ids)
	rows, err := tx.Query(ctx, selectEntries+where.String(), where.Args...)

	return sdk.Collect(rows, err, scan)
}

func settleFields(ctx context.Context, tx sdk.Tx, ids []string) ([]sdk.Field, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	found, err := unpaid(ctx, tx, set, ids)
	if err != nil {
		return nil, err
	}
	fields := []sdk.Field{{Name: "paid_on", Kind: sdk.FieldDate, Label: "finance.entry.paid_on", Required: true, Value: []string{today}}}
	if len(found) == 0 || slices.ContainsFunc(found, func(e entry) bool { return e.Currency != found[0].Currency }) {
		return fields, nil
	}
	options := []sdk.Option{{Label: "finance.bulk.own_account"}}
	for _, a := range accounts.banks() {
		if a.State == stateActive && a.Currency == found[0].Currency {
			options = append(options, sdk.Option{Value: a.ID, Text: a.Name})
		}
	}

	return append(fields, sdk.Field{Name: "account", Kind: sdk.FieldSelect, Label: "finance.entry.account", Options: options, Value: []string{""}}), nil
}

// settleAllLook adds up what somebody chose, and says what each account has afterwards to whoever sees the balances.
func settleAllLook(ctx context.Context, tx sdk.Tx, ids []string, values sdk.Values) (*sdk.Outlook, error) {
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	found, err := unpaid(ctx, tx, set, ids)
	if err != nil {
		return nil, err
	}
	look, sums, moves := &sdk.Outlook{}, []sdk.Money{}, map[string]int64{}
	for _, e := range found {
		moved := -e.Amount
		if e.Kind == kindIn {
			moved = e.Amount
		}
		from := cmp.Or(values.Get("account"), e.AccountID)
		moves[from] += moved
		if e.Kind == kindMove && !e.isBill() {
			moves[e.ToAccountID] += e.ToAmount
		}
		sums = append(sums, sdk.Money{AmountMinor: e.Amount, Currency: e.Currency})
	}
	// A sum of what came in and what went out says nothing.
	if !slices.ContainsFunc(found, func(e entry) bool { return e.Kind != found[0].Kind && !(isOut(e) && isOut(found[0])) }) {
		for _, sum := range sdk.AddUp(sums) {
			cell := sdk.MoneyCell(sum.AmountMinor, sum.Currency)
			look.Shifts = append(look.Shifts, sdk.Shift{Label: "finance.bulk.sum", To: &cell, Strong: true})
		}
	}
	if !sees(tx) {
		return look, nil
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	banks := accounts.banks()
	balance, err := balances(ctx, tx, banks.ids()...)
	if err != nil {
		return nil, err
	}
	below := false
	for _, a := range banks {
		if moves[a.ID] == 0 {
			continue
		}
		after := balance[a.ID] + moves[a.ID]
		from, to := sdk.MoneyCell(balance[a.ID], a.Currency), sdk.MoneyCell(after, a.Currency)
		look.Shifts = append(look.Shifts, sdk.Shift{Text: a.Name, From: &from, To: &to})
		below = below || after < 0 && moves[a.ID] < 0
	}
	if below {
		look.Notes = append(look.Notes, sdk.Note{Notice: sdk.Notice{Key: "finance.entry.look_below"}, Tone: sdk.ToneWarning})
	}

	return look, nil
}

func isOut(e entry) bool { return e.Kind == kindOut || e.isBill() }

// settle keeps the month of the work: paying later does not change when the work was.
func settle(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
	before, err := lock(ctx, tx, id)
	if err != nil {
		return "", err
	}
	if before.Paid != "" {
		return before.Title, &sdk.Refusal{Key: "finance.bulk.already_paid"}
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return before.Title, err
	}
	if values.Get("paid_on") > today {
		return before.Title, &sdk.FieldError{Field: "paid_on", Key: "finance.errors.paid_later"}
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return before.Title, err
	}
	if chosen := values.Get("account"); chosen != "" && chosen != before.AccountID {
		if a := accounts.find(chosen); a.ID == "" || a.isCard() || a.Currency != before.Currency {
			return before.Title, &sdk.Refusal{Key: "finance.bulk.other_currency"}
		}
		if chosen == before.ToAccountID {
			return before.Title, &sdk.Refusal{Key: "finance.errors.same_account"}
		}
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return before.Title, err
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return before.Title, err
	}
	p, err := before.pays(tx, set, shut, values)
	if err != nil {
		return before.Title, err
	}
	if before.isBill() && values.Has("charged") {
		if err := p.now.reckon(ctx, tx, accounts.find(before.ToAccountID), values); err != nil {
			return before.Title, err
		}
	}
	if err := p.now.update(ctx, tx, before); err != nil {
		return before.Title, err
	}
	for _, one := range []*entry{p.extra, p.rest} {
		if one == nil {
			continue
		}
		if err := one.insert(ctx, tx); err != nil {
			return before.Title, err
		}
	}
	if p.rest != nil {
		tx.Say("finance.entry.settle_rest_done", map[string]any{"amount": tx.Amount(p.rest.Amount, p.rest.Currency)})
	}

	return before.Title, nil
}

// settleLook says what the payment would change, before anybody saves it.
func (e entry) settleLook(ctx context.Context, tx sdk.Tx, values sdk.Values) (*sdk.Outlook, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	look := &sdk.Outlook{}
	note := func(tone sdk.Tone, key string, values map[string]any) {
		look.Notes = append(look.Notes, sdk.Note{Notice: sdk.Notice{Key: key, Values: values}, Tone: tone})
	}
	if day := values.Get("paid_on"); day == "" || day > today {
		look.Blocked = true
		if day != "" {
			note(sdk.ToneWarning, "finance.errors.paid_later", nil)
		}

		return look, nil
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	if e.differs() && values.Get("amount") == "" {
		look.Blocked = true

		return look, nil
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	p, err := e.pays(tx, set, shut, values)
	if p.gap != 0 {
		cell, label := sdk.MoneyCell(p.gap, e.Currency), "finance.entry.gap_more"
		if p.gap < 0 {
			cell, label = sdk.MoneyCell(-p.gap, e.Currency), "finance.entry.gap_less"
		}
		look.Shifts = append(look.Shifts, sdk.Shift{Label: label, To: &cell, Strong: true})
	}
	if wrong := (*sdk.FieldError)(nil); errors.As(err, &wrong) { // The field says what is missing.
		look.Blocked = true

		return look, nil
	}
	if err != nil {
		return nil, err
	}
	if err := e.balanceAfter(ctx, tx, look, p, set, values); err != nil {
		return nil, err
	}
	amount, month := tx.Amount(max(p.gap, -p.gap), e.Currency), monthName(tx, e.Belongs)
	switch {
	case p.what == moreLate:
		note("", "finance.entry.look_late", map[string]any{"amount": amount, "month": monthName(tx, p.extra.Belongs)})
	case p.rest != nil:
		day, err := tx.Date(p.rest.Due)
		if err != nil {
			return nil, err
		}
		note("", "finance.entry.look_"+p.what, map[string]any{"amount": amount, "date": day})
	case p.extra != nil:
		note("", "finance.entry.look_closed_"+p.what, map[string]any{"amount": amount, "month": month, "open": monthName(tx, p.extra.Belongs)})
	case p.gap != 0 && set.ofOthers(e.CategoryID):
		note("", "finance.entry.look_others", map[string]any{"amount": tx.Amount(p.now.Amount, e.Currency)})
	case p.gap > 0:
		note("", "finance.entry.look_up", map[string]any{"amount": amount, "month": month})
	case p.gap < 0:
		note("", "finance.entry.look_off", map[string]any{"amount": amount, "month": month})
	}
	if e.Series != "" && (p.what == moreUp || p.what == lessOff) && p.extra == nil {
		s, err := seriesOf(ctx, tx, e)
		if err != nil {
			return nil, err
		}
		if s != nil && s.EntryID == e.ID {
			note("", "finance.entry.look_next", map[string]any{"amount": tx.Amount(p.now.Amount, e.Currency)})
		}
	}

	return look, nil
}

// balanceAfter says what the account has after the payment, to whoever sees the balances, and warns when the money is not there or
// is of a client.
func (e entry) balanceAfter(ctx context.Context, tx sdk.Tx, look *sdk.Outlook, p payment, set categorySet, values sdk.Values) error {
	if !sees(tx) {
		return nil
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return err
	}
	banks := accounts.banks()
	balance, err := balances(ctx, tx, banks.ids()...)
	if err != nil {
		return err
	}
	leaves := e.Amount + p.gap
	if p.rest == nil && p.extra == nil {
		leaves = p.now.Amount
	}
	if e.isBill() && values.Get("charged") != "" {
		if leaves, err = amountIn("charged", values.Get("charged"), account{Currency: e.Currency}); err != nil {
			look.Blocked = true

			return nil
		}
	}
	if e.Kind == kindIn {
		leaves = -leaves
	}
	has := balance[p.now.AccountID]
	from, to := sdk.MoneyCell(has, e.Currency), sdk.MoneyCell(has-leaves, e.Currency)
	look.Shifts = append(look.Shifts, sdk.Shift{Text: accounts.find(p.now.AccountID).Name, From: &from, To: &to})
	warn := func(key string) {
		look.Notes = append(look.Notes, sdk.Note{Notice: sdk.Notice{Key: key}, Tone: sdk.ToneWarning})
	}
	if leaves <= 0 || e.Kind == kindMove && !e.isBill() {
		return nil
	}
	if has < leaves {
		warn("finance.entry.look_below")

		return nil
	}
	clients, err := entrustedTo(ctx, tx, set)
	if err != nil {
		return err
	}
	own := -leaves
	for _, a := range banks {
		if a.Currency == e.Currency {
			own += balance[a.ID]
		}
	}
	for _, one := range clients {
		if one.currency != e.Currency || one.held <= 0 {
			continue
		}
		own -= one.held
		if one.client == e.ClientID && set.ofOthers(e.CategoryID) { // It is there for this.
			own += min(one.held, leaves)
		}
	}
	if own < 0 {
		warn("finance.entry.look_theirs")
	}

	return nil
}
