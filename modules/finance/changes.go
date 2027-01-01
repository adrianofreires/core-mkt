package finance

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// settling says that the money of an entry moved.
func settling() sdk.Ask {
	return sdk.Ask{
		Name: "settle", Permission: write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			e, err := find(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if e.Paid != "" || e.InvoiceID != "" {
				return nil, sdk.ErrNotFound
			}
			fields, err := settleFields(ctx, tx, nil)
			if err != nil {
				return nil, err
			}
			accounts, err := accountsOf(ctx, tx)
			if err != nil {
				return nil, err
			}
			options := []sdk.Option{}
			for _, a := range accounts {
				if !a.isCard() && (a.ID == e.AccountID || a.State == stateActive && a.Currency == e.Currency) {
					options = append(options, sdk.Option{Value: a.ID, Text: a.Name})
				}
			}

			fields = append(fields, sdk.Field{Name: "account", Kind: sdk.FieldSelect, Label: "finance.entry.account", Required: true, Options: options, Value: []string{e.AccountID}, Half: true})
			if e.isBill() {
				set, err := categoriesOf(ctx, tx)
				if err != nil {
					return nil, err
				}
				fields = append(fields,
					sdk.Field{Name: "charged", Kind: sdk.FieldDecimal, Label: "finance.entry.charged", Hint: "finance.entry.charged_help", Required: true, Unit: e.Currency, Decimals: sdk.CurrencyPlaces(e.Currency), Value: []string{sdk.AmountText(e.Amount, e.Currency)}, Half: true},
					sdk.Field{Name: "difference", Kind: sdk.FieldSelect, Label: "finance.entry.difference", Hint: "finance.entry.difference_help", Options: append([]sdk.Option{{Label: "finance.entry.no_difference"}}, set.options(tx, kindOut, "")...), Value: []string{""}, Half: true},
				)
			}

			return &sdk.AskForm{Fields: fields, About: []sdk.Notice{{Key: "finance.entry.settle_what", Values: map[string]any{"title": e.Title, "amount": tx.Amount(e.Amount, e.Currency)}}}}, nil
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
			_, err := settle(ctx, tx, id, values)

			return nil, err
		},
	}
}

func settleFields(ctx context.Context, tx sdk.Tx, _ []string) ([]sdk.Field, error) {
	today, err := tx.Today(ctx)

	return []sdk.Field{{Name: "paid_on", Kind: sdk.FieldDate, Label: "finance.entry.paid_on", Required: true, Value: []string{today}, Half: true}}, err
}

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
	e := before
	if e.Paid = values.Get("paid_on"); e.Paid > today {
		return before.Title, &sdk.FieldError{Field: "paid_on", Key: "finance.errors.paid_later"}
	}
	if values.Has("account") {
		e.AccountID = values.Get("account")
	}
	if e.isBill() && values.Has("charged") {
		accounts, err := accountsOf(ctx, tx)
		if err != nil {
			return e.Title, err
		}
		if err := e.reckon(ctx, tx, accounts.find(e.ToAccountID), values); err != nil {
			return e.Title, err
		}
	}

	return e.Title, e.update(ctx, tx, before)
}

func bulk() []sdk.Bulk {
	said := func(key string) func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
		return func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) { return sdk.Notice{Key: key}, nil }
	}

	return []sdk.Bulk{
		{
			Name: "settle", Label: "finance.bulk.settle", Title: "finance.bulk.settle_title", Help: "finance.bulk.settle_help", Icon: sdk.IconDone, Permission: write,
			Fields: settleFields, Each: settle, Done: said("finance.bulk.settle_done"),
		},
		assigning(),
		{
			Name: "delete", Label: "core.records.delete", Title: "finance.bulk.delete", Help: "finance.bulk.delete_help", Button: "core.bulk.delete",
			Icon: sdk.IconDelete, Permission: erase, Danger: true, Done: said("core.bulk.deleted"),
			Each: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
				title, _, err := remove(ctx, tx, id)

				return title, err
			},
		},
	}
}

func exportMany(ctx context.Context, tx sdk.Tx, ids []string, paper bool) (*sdk.Exported, error) {
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	where := hiding(tx, set)
	where.And(`e.id = ANY(?::uuid[])`, ids)
	rows, err := tx.Query(ctx, selectEntries+where.String()+` ORDER BY e.day, e.id`, where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	clients, err := tx.ClientsByID(ctx, clientsIn(found)...)
	if err != nil {
		return nil, err
	}
	out := &sdk.Exported{}
	if len(found) == 0 {
		return out, nil
	}
	if paper {
		out.Document, err = onPaper(tx, found, clients, accounts)

		return out, err
	}
	areas, err := areasOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	table := sdk.Table{Name: "entries", Columns: []string{"kind", "description", "amount", "currency", "account", "to_account", "to_amount", "to_currency", "part", "category", "client", "work_month", "due_on", "paid_on", "card_parts", "area", "supplier", "supplier_receipt"}}
	for _, e := range found {
		c, _ := set.find(e.CategoryID)
		category := ""
		if c.id != "" {
			if category, err = c.called(tx); err != nil {
				return nil, err
			}
		}
		arrived := ""
		if e.Kind == kindMove {
			arrived = sdk.AmountText(e.ToAmount, e.ToCurrency)
		}
		cardParts := ""
		if e.isPurchase() {
			cardParts = strconv.Itoa(e.Parts)
		}
		area, _ := areas.find(e.AreaID)
		table.IDs = append(table.IDs, e.ID)
		table.Rows = append(table.Rows, []string{
			e.Kind, e.Title, sdk.AmountText(e.Amount, e.Currency), e.Currency, accounts.find(e.AccountID).Name, accounts.find(e.ToAccountID).Name, arrived, e.ToCurrency,
			c.part, category, clients[e.ClientID].Name, e.Belongs[:len("2027-03")], e.Due, e.Paid, cardParts, area.name, e.Supplier, e.Receipt,
		})
	}
	out.Tables = []sdk.Table{table}

	return out, nil
}

func onPaper(tx sdk.Tx, found []entry, clients map[string]sdk.Client, accounts accountSet) (*sdk.Document, error) {
	title, err := tx.Text("finance.entry.title", nil)
	if err != nil {
		return nil, err
	}
	part := sdk.DocumentPart{}
	for _, e := range found {
		day, err := tx.Date(e.day())
		if err != nil {
			return nil, err
		}
		situation, err := tx.Text("finance.entry.is_"+e.situation(), nil)
		if err != nil {
			return nil, err
		}
		detail := []string{tx.Amount(e.Amount, e.Currency), situation, day, accounts.find(e.AccountID).Name, accounts.find(e.ToAccountID).Name, clients[e.ClientID].Name}
		part.Entries = append(part.Entries, sdk.DocumentEntry{ID: e.ID, Title: e.Title, Detail: strings.Join(slices.DeleteFunc(detail, func(text string) bool { return text == "" }), " · ")})
	}

	return &sdk.Document{Title: title, Parts: []sdk.DocumentPart{part}}, nil
}
