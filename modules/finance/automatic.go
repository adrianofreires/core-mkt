package finance

import (
	"context"
	"errors"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The automatic payments of a client (EM-154). The Core keeps what the client allowed, and charges. Here is only what an invoice is one time
// of: a repetition of [invoice.repeats], or the monthly charges of a contract. What a contract charges once is never a part of it.

// onceOf is in the source of a charge that a contract makes only one time.
const onceOf = ":once:"

// again is what the invoice repeats, or nil when it repeats nothing.
func (i invoice) again(ctx context.Context, tx sdk.Tx) (*sdk.PayAgain, error) {
	again := &sdk.PayAgain{}
	switch {
	case i.Void != "":
		return nil, nil
	case i.SourceID != "":
		if strings.Contains(i.Source, onceOf) {
			return nil, nil
		}
		again.ID = i.SourceID
	default:
		s, err := i.anySeries(ctx, tx)
		if errors.Is(err, sdk.ErrNotFound) {
			return nil, nil
		}
		if err != nil || s == nil {
			return nil, err
		}
		again.ID, again.Yearly, again.Last = i.Series, s.Months > 1, s.Born == ""
	}
	next := i // As it is before anybody pays it, and on time.
	next.Credit, next.paidWork, next.paidTheirs, next.paidTax, next.payments = 0, 0, 0, 0, 0
	again.Amount = next.toCome() - next.early(next.Due)

	return again, nil
}

// quiet is for how many days a contract may charge nothing before its automatic payment ends.
const quiet = 400

// nextInvoices are those that still ask for money and were due after a day.
func nextInvoices(ctx context.Context, tx sdk.Tx, again, after string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT i.id::text`+fromInvoices+` AND (i.series_id = $1::uuid OR i.source_id = $1::uuid AND i.source NOT LIKE '%`+onceOf+`%') AND i.due_on > $2::date AND `+isDebt+` ORDER BY i.due_on, i.id LIMIT 24`, again, after)
	ids, err := sdk.Collect(rows, err, scanID)
	if err != nil || len(ids) > 0 {
		return ids, err
	}
	var goes bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM mod_finance.invoice_repeats r WHERE r.tenant_id = core.rls_tenant_id() AND r.id = $1::uuid AND r.born_on IS NOT NULL)
			OR EXISTS (SELECT 1 FROM mod_finance.invoices i WHERE i.tenant_id = core.rls_tenant_id() AND i.source_id = $1::uuid AND i.due_on > CURRENT_DATE - $2::int)`, again, quiet).Scan(&goes)
	if err == nil && !goes {
		err = sdk.ErrNotFound
	}

	return nil, err
}

// toldAuto keeps what happened in the history, and tells who takes care of the payments when nobody is paying anymore.
func toldAuto(ctx context.Context, tx sdk.Tx, id string, what sdk.PayAutomatic) error {
	if err := (changes{{action: "auto_" + string(what)}}).log(ctx, tx, "invoice_id", id); err != nil {
		return err
	}
	if what == sdk.PayAutoMissed {
		tx.Tell(sdk.Event{Notice: sdk.NoticeStatus, Kind: invoiceKind, ID: id, To: []string{tx.Person().MembershipID}, Change: &sdk.Change{Label: "finance.invoice.auto_missed"}})
	}

	return nil
}
