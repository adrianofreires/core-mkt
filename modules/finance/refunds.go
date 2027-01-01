package finance

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Money that went back to a client (EM-129). A refund takes from what an invoice had, in the month of its work, and the client owes
// nothing again. The agency may also give back what somebody kept on the way, as a payment service does with its fee.

type refund struct {
	ID, AccountID, Currency string
	Day, Reason             string
	Amount                  int64
	Theirs                  bool // Of the money of the client, which was never revenue.
}

func refundsOf(ctx context.Context, tx sdk.Tx, invoice string) ([]refund, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, account_id::text, currency, day::text, amount, theirs, reason
		FROM mod_finance.refunds WHERE tenant_id = core.rls_tenant_id() AND invoice_id = $1::uuid ORDER BY day, id`, invoice)

	return sdk.Collect(rows, err, func(row sdk.Scanner, r *refund) error {
		return row.Scan(&r.ID, &r.AccountID, &r.Currency, &r.Day, &r.Amount, &r.Theirs, &r.Reason)
	})
}

func (r refund) piece() string {
	if r.Theirs {
		return pieceBackTheirs
	}

	return pieceBack
}

// mayGiveBack is what the client paid of a part and that did not go back yet. A tax that the client withheld went to the government.
func (i invoice) mayGiveBack(theirs bool) int64 {
	if theirs {
		return i.paidTheirs - i.backTheirs
	}

	return i.gotten + i.paidFee - i.paidTheirs - i.backWork
}

func (i invoice) givesBack() bool { return i.mayGiveBack(false) > 0 || i.mayGiveBack(true) > 0 }

func refundForm(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt) (*sdk.AskForm, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	fields := []sdk.Field{
		{Name: "account", Kind: sdk.FieldSelect, Label: "finance.entry.account_from", Required: true, Options: accounts.receiving(i), Value: []string{i.AccountID}, Half: true},
		{Name: "day", Kind: sdk.FieldDate, Label: "finance.invoice.refund_day", Required: true, Value: []string{today}, Half: true},
		{Name: "amount", Kind: sdk.FieldDecimal, Label: "finance.invoice.refund_amount", Required: true, Unit: i.Currency, Decimals: sdk.CurrencyPlaces(i.Currency), Value: []string{""}},
	}
	about := sdk.Notice{Key: "finance.invoice.refund_help", Values: map[string]any{"amount": tx.Amount(max(i.mayGiveBack(false), i.mayGiveBack(true)), i.Currency)}}
	if i.mayGiveBack(false) > 0 && i.mayGiveBack(true) > 0 { // Only the person knows which money it was.
		about = sdk.Notice{Key: "finance.invoice.refund_help_both", Values: map[string]any{"work": tx.Amount(i.mayGiveBack(false), i.Currency), "theirs": tx.Amount(i.mayGiveBack(true), i.Currency)}}
		fields = append(fields, sdk.Field{Name: "part", Kind: sdk.FieldSelect, Label: "finance.invoice.refund_part", Required: true, Value: []string{""}, Options: []sdk.Option{
			{Label: "finance.entry.choose"}, {Value: pieceWork, Label: "finance.invoice.refund_work"}, {Value: pieceTheirs, Label: "finance.invoice.theirs"},
		}})
	}
	fields = append(fields, sdk.Field{Name: "reason", Kind: sdk.FieldText, Label: "finance.invoice.reason", Hint: "finance.invoice.credit_reason", Required: true, Max: maxReason, Value: []string{""}})

	return &sdk.AskForm{About: []sdk.Notice{about}, Fields: fields}, nil
}

// refunded reads the answers. The error is about the first one that is missing or wrong.
func (i invoice) refunded(tx sdk.Tx, today string, values sdk.Values) (r refund, wrong *sdk.FieldError) {
	money, _ := sdk.ReadMoney(values.Get("amount") + " " + i.Currency)
	r = refund{AccountID: values.Get("account"), Currency: i.Currency, Day: values.Get("day"), Reason: values.Get("reason"), Amount: money.AmountMinor}
	switch part := values.Get("part"); {
	case i.mayGiveBack(false) <= 0:
		r.Theirs = true
	case i.mayGiveBack(true) <= 0:
	case part == "":
		return r, &sdk.FieldError{Field: "part", Key: "finance.errors.refund_part"}
	default:
		r.Theirs = part == pieceTheirs
	}
	switch most := i.mayGiveBack(r.Theirs); {
	case r.Day == "" || r.Day > today:
		return r, &sdk.FieldError{Field: "day", Key: "finance.errors.receipt_later"}
	case r.Amount <= 0:
		return r, &sdk.FieldError{Field: "amount", Key: "finance.errors.amount_positive"}
	case r.Amount > most:
		return r, &sdk.FieldError{Field: "amount", Key: "finance.errors.refund_more", Values: map[string]any{"amount": tx.Amount(most, i.Currency)}}
	}

	return r, nil
}

func refundLook(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt, values sdk.Values) (*sdk.Outlook, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	look := &sdk.Outlook{}
	r, wrong := i.refunded(tx, today, values)
	if wrong != nil {
		look.Blocked = true
		if r.Amount > 0 && wrong.Field != "part" { // Whoever is still writing needs no warning.
			look.Notes = append(look.Notes, sdk.Note{Notice: sdk.Notice{Key: wrong.Key, Values: wrong.Values}, Tone: sdk.ToneWarning})
		}

		return look, nil
	}
	note := func(key string, values map[string]any) {
		look.Notes = append(look.Notes, sdk.Note{Notice: sdk.Notice{Key: "finance.invoice." + key, Values: values}})
	}
	if r.Theirs {
		note("refund_theirs_counts", nil)
	} else {
		shut, err := closedOf(ctx, tx)
		if err != nil {
			return nil, err
		}
		month := i.Belongs
		if shut[month] {
			month = shut.open(max(monthOf(r.Day), month))
		}
		note("refund_counts", map[string]any{"amount": tx.Amount(r.Amount, i.Currency), "month": monthName(tx, month)})
	}
	note("refund_stays", nil)
	if i.Fiscal != "" {
		note("refund_fiscal", map[string]any{"number": i.Fiscal})
	}

	return look, nil
}

func giveBack(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt, values sdk.Values) error {
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	r, wrong := i.refunded(tx, today, values)
	if wrong != nil {
		return wrong
	}
	if err := lockCategories(ctx, tx, false); err != nil {
		return err
	}
	r.ID = sdk.NewID()

	return i.goesBack(ctx, tx, r, "refunded")
}

// goesBack registers a refund. action is the one of the history.
func (i invoice) goesBack(ctx context.Context, tx sdk.Tx, r refund, action string) error {
	who := tx.Person()
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_finance.refunds (id, tenant_id, invoice_id, account_id, currency, day, amount, theirs, reason, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		r.ID, who.TenantID, i.ID, r.AccountID, r.Currency, r.Day, r.Amount, r.Theirs, r.Reason, who.UserID); err != nil {
		return err
	}
	e, err := i.piece(tx, r.piece(), r.Amount)
	if err != nil {
		return err
	}
	if shut, err := closedOf(ctx, tx); err != nil {
		return err
	} else if shut[i.Belongs] {
		e.Belongs = shut.open(max(monthOf(r.Day), i.Belongs))
	}
	e.AccountID, e.Due, e.Paid, e.RefundID = r.AccountID, r.Day, r.Day, r.ID
	if err := e.postPiece(ctx, tx, ""); err != nil {
		return err
	}

	return changes{{action, "", amountText(r.Amount, r.Currency)}, {"refund_reason", "", r.Reason}}.log(ctx, tx, "invoice_id", i.ID)
}

// undoRefund takes back a refund that somebody registered by mistake.
func (i invoice) undoRefund(ctx context.Context, tx sdk.Tx, r refund) error {
	if err := dropPieces(ctx, tx, `(refund_id = $1 OR exchange_id = $1)`, r.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_finance.refunds WHERE id = $1`, r.ID); err != nil {
		return err
	}

	return changes{{"unrefunded", amountText(r.Amount, r.Currency), ""}}.log(ctx, tx, "invoice_id", i.ID)
}

func returned(accounts accountSet, all []refund) sdk.Panel {
	grid := &sdk.Grid{Columns: []sdk.Column{{Label: "finance.entry.day"}, {Label: "finance.entry.account_from"}, {Label: "finance.entry.amount"}}}
	for _, r := range all {
		line := sdk.GridLine{
			Cells:   []sdk.Cell{sdk.DateCell(r.Day), sdk.TextCell(accounts.find(r.AccountID).Name), sdk.MoneyCell(r.Amount, r.Currency)},
			Details: []sdk.Fact{{Label: "finance.invoice.reason", Cell: sdk.TextCell(r.Reason)}},
		}
		if r.Theirs {
			line.Cells[1].Mark = &sdk.Mark{Label: "finance.invoice.theirs_about"}
		}
		grid.Rows = append(grid.Rows, line)
	}

	return sdk.Panel{Kind: sdk.PanelTable, Label: "finance.invoice.refunds", Table: grid}
}

// receiving are the accounts for the money of an invoice: those in its currency, and its own.
func (s accountSet) receiving(i invoice) []sdk.Option {
	options := []sdk.Option{}
	for _, a := range slices.DeleteFunc(s.banks(), func(a account) bool {
		return a.ID != i.AccountID && (a.State != stateActive || a.Currency != i.Currency)
	}) {
		options = append(options, sdk.Option{Value: a.ID, Text: a.Name})
	}

	return options
}
