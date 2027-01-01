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
	to := accounts.find(p.Place)
	switch {
	case i.Void != "":
		return unfit("void")
	case i.left() <= 0:
		return unfit("paid")
	case to.ID == "" || to.isCard() || to.State != stateActive || to.Currency != i.Currency:
		return unfit("account")
	case p.Fee < 0 || p.Gross <= p.Fee || p.Day < to.OpenedOn:
		return unfit("amount")
	}
	r, err := i.fit(tx, p, all)
	if err != nil {
		return err
	}
	r.ID, r.AccountID, r.Day, r.Arrived, r.Fee = sdk.NewID(), p.Place, p.Day, p.Gross-p.Fee, p.Fee
	_, err = i.settle(ctx, tx, r, "received_alone")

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
