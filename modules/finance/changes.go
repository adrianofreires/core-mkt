package finance

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

func bulk() []sdk.Bulk {
	said := func(key string) func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
		return func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) { return sdk.Notice{Key: key}, nil }
	}

	return []sdk.Bulk{
		{
			Name: "settle", Label: "finance.bulk.settle", Title: "finance.bulk.settle_title", Help: "finance.bulk.settle_help", Icon: sdk.IconDone, Permission: write,
			Fields: settleFields, Each: settle, Look: settleAllLook, Done: said("finance.bulk.settle_done"),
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
