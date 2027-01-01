package finance

import (
	"context"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Payments that come by a service such as Asaas (EM-149). The Core asks the service what happened, and here the invoice says what
// it means: the same as a person who registers a payment would answer. Nothing is guessed. What does not fit waits for somebody.

// lateSlack is how much more than the module expects a late payment may have, in hundredths of a percent of what is left: the
// service calculates the fine and the interest with its own rounding, and sometimes over an amount that already has the fine.
const lateSlack = 1_00

// terms are what a service charges. One charge is right until somebody changes the invoice, because the service itself takes the
// discount away after the due date, and adds the fine and the interest. pay is what the invoice asks for today.
func (i invoice) terms(today string, pay int64) sdk.PayTerms {
	t := sdk.PayTerms{Amount: i.toCome(), Discount: i.early(today), Due: i.Due, Fine: i.Fine, Interest: i.Interest}
	if i.Due < today { // No service takes a day that is over, so the fine is in the amount, once.
		t.Amount, t.Discount, t.Due, t.Fine = pay, 0, today, 0
	}
	parts := []string{i.Due, i.AccountID}
	for _, n := range []int64{i.left(), i.held(), i.Discount, i.Fine, i.Interest, int64(i.payments), int64(i.refunds)} {
		parts = append(parts, strconv.FormatInt(n, 10))
	}
	t.Stamp = strings.Join(parts, "|")

	return t
}

// payPlaces are the accounts where a service may put money.
func payPlaces(ctx context.Context, tx sdk.Tx) ([]sdk.PayPlace, error) {
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	places := []sdk.PayPlace{}
	for _, a := range accounts.banks() {
		if a.State != stateActive {
			continue
		}
		company, err := invoice{AccountID: a.ID}.from(ctx, tx, accounts)
		if err != nil {
			return nil, err
		}
		places = append(places, sdk.PayPlace{ID: a.ID, Name: a.Name, Company: company.Name, CompanyID: company.ID, Currency: a.Currency})
	}

	return places, nil
}

// unfit is why a payment waits for a person.
func unfit(why string) error { return &sdk.Refusal{Key: "finance.invoice.unfit_" + why} }

// paidBy registers a payment that came by a service.
func paidBy(ctx context.Context, tx sdk.Tx, id string, p sdk.Payment) error {
	if err := lockCategories(ctx, tx, false); err != nil {
		return err
	}
	i, err := lockInvoice(ctx, tx, id)
	if err != nil {
		return err
	}
	all, err := receiptsOf(ctx, tx, id)
	if err != nil {
		return err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return err
	}
	place := accounts.find(p.Place)
	to, exchanged := place, p.Settled.Currency != ""
	worth := p.Gross // What the fee is a part of.
	if exchanged {   // The money is of the invoice first, and the service then took it to another currency.
		to, worth = accounts.find(i.AccountID), p.Settled.AmountMinor
	}
	switch {
	case i.Void != "":
		return unfit("void")
	case i.left() <= 0:
		return unfit("paid")
	case to.ID == "" || to.isCard() || to.State != stateActive || to.Currency != i.Currency:
		return unfit("account")
	case exchanged && !place.exchanges(to, p.Settled.Currency):
		return unfit("account")
	case p.Fee < 0 || p.Gross <= 0 || worth <= p.Fee || p.Day < to.OpenedOn || p.Day < place.OpenedOn:
		return unfit("amount")
	}
	r, err := i.fit(tx, p, all)
	if err != nil {
		return err
	}
	before := i // The money of the card is here, and nobody waits for it anymore.
	i.Coming, i.Disputed = "", false
	if err := i.update(ctx, tx, before); err != nil {
		return err
	}
	r.ID, r.AccountID, r.Day, r.Arrived, r.Fee = sdk.NewID(), to.ID, p.Day, p.Gross-p.Fee, p.Fee
	if exchanged {
		r.Arrived, r.Fee = p.Gross, 0
	}
	if _, err = i.settle(ctx, tx, r, "received_alone"); err != nil || !exchanged {
		return err
	}
	if err := i.exchange(ctx, tx, r.ID, p.Day, to, place, p.Gross, p.Settled.AmountMinor); err != nil {
		return err
	}
	if p.Fee == 0 {
		return nil
	}
	fee, err := i.piece(tx, pieceFee, p.Fee)
	if err != nil {
		return err
	}
	if shut, err := closedOf(ctx, tx); err != nil {
		return err
	} else if shut[i.Belongs] {
		fee.Belongs = shut.open(max(monthOf(p.Day), i.Belongs))
	}
	fee.AccountID, fee.Currency, fee.Due, fee.Paid = place.ID, place.Currency, p.Day, p.Day

	return fee.comesWith(ctx, tx, r.ID)
}

// exchanges reports whether a may be where a service left money that was of another account, in another currency.
func (a account) exchanges(other account, currency string) bool {
	return a.ID != "" && !a.isCard() && a.State == stateActive && a.Currency == currency && a.Currency != other.Currency
}

// exchange writes that a service took money from a currency to another one, with the two amounts that it said. Nothing is calculated here.
func (i invoice) exchange(ctx context.Context, tx sdk.Tx, of, day string, from, to account, out, in int64) error {
	title, err := tx.Text("finance.invoice.exchange", map[string]any{"title": i.Title})
	if err != nil {
		return err
	}
	e := entry{ID: sdk.NewID(), Kind: kindMove, Title: short(title), AccountID: from.ID, Currency: from.Currency, Amount: out, ToAccountID: to.ID, ToCurrency: to.Currency, ToAmount: in, Belongs: monthOf(day), Due: day, Paid: day}

	return e.comesWith(ctx, tx, of)
}

// comesWith adds an entry that goes away with a payment or a refund. It is no piece of the invoice, whose sums are of one currency.
func (e entry) comesWith(ctx context.Context, tx sdk.Tx, of string) error {
	e.InvoiceID, e.Piece = "", ""
	if err := e.insert(ctx, tx); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE mod_finance.entries SET exchange_id = $2 WHERE id = $1`, e.ID, of)

	return err
}

// fit says what a payment had, from what the client paid alone. The day is when they paid, and not when the money arrived: a
// boleto of the due date arrives on the next day, and is not late.
func (i invoice) fit(tx sdk.Tx, p sdk.Payment, all []receipt) (r receipt, err error) {
	left, whole := i.left(), i.toCome()
	r = receipt{InvoiceID: i.ID, Currency: i.Currency, Work: i.leftWork(), Theirs: i.leftTheirs()}
	switch off := i.early(i.Due); {
	case p.Gross >= whole:
		r.Late, r.Tax = p.Gross-whole, left-whole
		if r.Late > 0 && r.Late > i.lateOn(p.PaidOn, all).total()+share(left, lateSlack, 100_00) {
			return r, unfit("more")
		}
	case off > 0 && p.Gross == whole-off:
		r.Forgiven, r.Tax, r.OnTime = off, left-whole, true
		r.Work -= off
	default: // A part of it, such as the charge of before somebody changed the invoice.
		part, _, wrong := i.reckon(tx, answer{day: p.PaidOn, arrived: p.Gross, rest: restOpen}, all)
		if wrong != nil {
			return r, unfit("amount")
		}

		return part, nil
	}

	return r, nil
}

// awaitsBy keeps that the client paid and that the money is still to come, or that they contested the payment.
func awaitsBy(ctx context.Context, tx sdk.Tx, id string, now sdk.PayAwaited) error {
	if err := lockCategories(ctx, tx, false); err != nil {
		return err
	}
	before, err := lockInvoice(ctx, tx, id)
	if err != nil || before.Void != "" {
		return err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	i := before
	i.Coming, i.Disputed = now.Day, now.Disputed
	switch {
	case i.left() == 0:
		i.Coming = ""
	case i.Coming != "" && i.Coming < today: // The service is late, and nobody expects money in the past.
		i.Coming = today
	}

	return i.update(ctx, tx, before)
}

// returnedBy registers money that a service gave back.
func returnedBy(ctx context.Context, tx sdk.Tx, id string, p sdk.PayReturn) error {
	if err := lockCategories(ctx, tx, false); err != nil {
		return err
	}
	i, err := lockInvoice(ctx, tx, id)
	if err != nil {
		return err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return err
	}
	from, place := accounts.find(p.Place), account{}
	if p.Settled.Currency != "" { // It left the balance in another currency, and came back to that of the invoice first.
		place, from = from, accounts.find(i.AccountID)
		if !place.exchanges(from, p.Settled.Currency) || p.Settled.AmountMinor <= 0 {
			return unfit("account")
		}
	}
	if from.ID == "" || from.isCard() || from.State != stateActive || from.Currency != i.Currency {
		return unfit("account")
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	if p.Reason == "" {
		key := "finance.invoice.back_alone"
		if p.Disputed {
			key = "finance.invoice.back_disputed"
		}
		if p.Reason, err = tx.Text(key, nil); err != nil {
			return err
		}
	}
	work, theirs, ok := i.parts(p.Amount)
	if !ok {
		return unfit("back")
	}
	for _, one := range []refund{{Amount: work}, {Amount: theirs, Theirs: true}} {
		if one.Amount == 0 {
			continue
		}
		one.ID, one.AccountID, one.Currency, one.Day, one.Reason = sdk.NewID(), from.ID, i.Currency, today, p.Reason
		if place.ID != "" { // Once, with the first part.
			if err := i.exchange(ctx, tx, one.ID, today, place, from, p.Settled.AmountMinor, p.Amount); err != nil {
				return err
			}
			place = account{}
		}
		if err := i.goesBack(ctx, tx, one, "refunded_alone"); err != nil {
			return err
		}
	}

	return nil
}

// parts says which money went back: that of the agency, or that of the client. When it may be any of the two, only a person knows.
func (i invoice) parts(amount int64) (work, theirs int64, ok bool) {
	ours, lent := max(0, i.mayGiveBack(false)), max(0, i.mayGiveBack(true))
	switch {
	case amount == ours+lent:
		return ours, lent, true
	case amount > ours+lent, ours > 0 && lent > 0:
		return 0, 0, false
	case ours > 0:
		return amount, 0, true
	}

	return 0, amount, true
}
