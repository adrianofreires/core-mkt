package finance

import (
	"context"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// repeatParts is the answer that an expense is paid in parts. It is no repetition: the agency bought once.
	repeatParts = "parts"
	maxSplits   = 60
)

// splitFields ask, in the form of a new expense, how the agency pays it.
func splitFields(again []sdk.Field) []sdk.Field {
	again[0].Label, again[0].Hint = "finance.entry.how", "finance.entry.how_help"
	again[0].Options[0].Label = "finance.entry.how_once"
	again[0].Options = append(again[0].Options[:1:1], append([]sdk.Option{{Value: repeatParts, Label: "finance.entry.how_parts"}}, again[0].Options[1:]...)...)

	return append(again, sdk.Field{Name: "splits", Kind: sdk.FieldNumber, Label: "finance.entry.splits", Hint: "finance.entry.splits_help", Required: true, Min: 2, Max: maxSplits, Value: []string{"2"}, Half: true, When: "repeat", Is: []string{repeatParts}})
}

// split saves an expense as many entries, one for each part. The amount is that of all of them, and the day is that of the first:
// the others are due on the same day of the next months. Nobody paid those yet. It returns the first one.
func (e entry) split(ctx context.Context, tx sdk.Tx, count int) (string, error) {
	weights := make([]int64, count)
	for i := range weights {
		weights[i] = 1
	}
	amounts, err := sdk.Allocate(e.Amount, weights)
	if err != nil {
		return "", err
	}
	if amounts[count-1] == 0 {
		return "", &sdk.FieldError{Field: "splits", Key: "finance.errors.too_many_parts"}
	}
	title, first, last := e.Title, e.day(), ""
	day, _ := strconv.Atoi(first[8:])
	if e.Paid == "" {
		e.Due = first
	}
	e.SplitID, e.SplitCount = sdk.NewID(), count
	opens := ""
	for i, amount := range amounts {
		one := e
		one.ID, one.Amount, one.SplitNo = sdk.NewID(), amount, i+1
		if one.Title, err = partTitle(tx, title, i+1, count); err != nil {
			return "", err
		}
		if i == 0 {
			opens = one.ID
		} else {
			one.Note, one.Paid, one.Due = "", "", sdk.AddMonths(first, i, day)
			last = one.Due
		}
		if err := one.insert(ctx, tx); err != nil {
			return "", err
		}
	}
	until, err := tx.Date(last)
	if err != nil {
		return "", err
	}
	tx.Say("finance.entry.split_done", map[string]any{"count": count, "date": until})

	return opens, nil
}

// partTitle keeps the number of the part when the name is too long for both.
func partTitle(tx sdk.Tx, title string, number, count int) (string, error) {
	write := func(title string) (string, error) {
		return tx.Text("finance.entry.split_title", map[string]any{"title": title, "number": number, "count": count})
	}
	text, err := write(title)
	if over := len([]rune(text)) - maxTitle; err == nil && over > 0 {
		runes := []rune(title)
		text, err = write(strings.TrimSpace(string(runes[:max(0, len(runes)-over)])))
	}

	return text, err
}

// splitFact says which part an entry is, and how much they all are, with what a payment left to pay of some of them.
func (e entry) splitFact(ctx context.Context, tx sdk.Tx) (sdk.Fact, error) {
	var total int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(e.amount), 0)::bigint FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()
			AND (e.split_id = $1 OR e.rest_of IN (SELECT p.id FROM mod_finance.entries p WHERE p.tenant_id = core.rls_tenant_id() AND p.split_id = $1))`, e.SplitID).Scan(&total); err != nil {
		return sdk.Fact{}, err
	}
	text, err := tx.Text("finance.entry.split_of", map[string]any{"number": e.SplitNo, "count": e.SplitCount, "total": tx.Amount(total, e.Currency)})

	return sdk.Fact{Label: "finance.entry.split", Cell: sdk.TextCell(text)}, err
}

// shareReceipt gives the tax invoice of a part to the others, because the supplier gives one for all of them.
func (e entry) shareReceipt(ctx context.Context, tx sdk.Tx, before entry) error {
	if e.SplitID == "" || e.Receipt == before.Receipt && e.NoReceipt == before.NoReceipt && e.ReceiptOn == before.ReceiptOn {
		return nil
	}
	rows, err := tx.Query(ctx, selectEntries+` AND e.split_id = $1 AND e.id <> $2 ORDER BY e.split_no FOR UPDATE`, e.SplitID, e.ID)
	others, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return err
	}
	for _, other := range others {
		now := other
		now.Receipt, now.NoReceipt, now.ReceiptOn = e.Receipt, e.NoReceipt, e.ReceiptOn
		if err := now.update(ctx, tx, other); err != nil {
			return err
		}
	}

	return nil
}
