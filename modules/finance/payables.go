package finance

import (
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What the agency still has to pay (EM-134). It is no record of its own, but another list of the entries: the expenses that
// nobody paid yet, with the bills of the cards. Nothing here pays anything.

const (
	payables = "payables"

	tabNoReceipt = "receipt"

	maxSupplier  = 120
	maxSuppliers = 300 // That the form suggests.
	soonDays     = 7
)

// isPayable is the condition of an expense of the agency, or of a bill. Those that an invoice owns are of a client.
const isPayable = `e.kind = 'out' AND e.invoice_id IS NULL OR e.bill_on IS NOT NULL`

// lacksReceipt is the condition of an expense whose tax invoice should have arrived. Only what says whom the agency pays asks
// for it, so that an agency that does not keep this hears of nothing. One in parts asks once. Its values are the categories and the day of today.
const lacksReceipt = `e.kind = 'out' AND e.supplier <> '' AND e.supplier_receipt = '' AND NOT e.no_receipt
	AND e.rest_of IS NULL AND COALESCE(e.split_no, 1) = 1
	AND NOT e.category_id = ANY(?::text[]) AND (e.paid_on IS NOT NULL OR e.belongs_on <= ?::date)`

// withoutReceipts are the categories whose expenses have no tax invoice: rents, taxes, and what a bank charges.
func (s categorySet) withoutReceipts() []string {
	ids := []string{"rent"}
	for _, c := range s {
		if c.part == partTax || c.part == partBank {
			ids = append(ids, c.id)
		}
	}

	return ids
}

// takesReceipt reports whether somebody may say the tax invoice of an entry.
func (e entry) takesReceipt() bool { return e.Kind == kindOut && e.InvoiceID == "" }

// lacks is [lacksReceipt] for an entry that is already here.
func (e entry) lacks(set categorySet, today string) bool {
	return e.takesReceipt() && e.Supplier != "" && e.Receipt == "" && !e.NoReceipt && e.RestOf == "" && e.SplitNo <= 1 &&
		!slices.Contains(set.withoutReceipts(), e.CategoryID) && (e.Paid != "" || e.Belongs <= today)
}

// receiptCell says nothing of an expense for which nobody expects a tax invoice.
func (e entry) receiptCell(set categorySet, today string) (sdk.Cell, bool) {
	switch {
	case e.Receipt != "":
		return sdk.TextCell(e.Receipt), true
	case e.NoReceipt:
		return sdk.LabelCell("finance.entry.without_receipt"), true
	}

	return sdk.LabelCell("finance.entry.lacks_receipt"), e.lacks(set, today)
}

func (e entry) receiptFields() []sdk.Field {
	no := ""
	if e.NoReceipt {
		no = "1"
	}

	return []sdk.Field{
		{Name: "supplier_receipt", Kind: sdk.FieldText, Label: "finance.entry.supplier_receipt", Hint: "finance.entry.supplier_receipt_help", Max: maxFiscal, Value: []string{e.Receipt}, Half: true},
		{Name: "no_receipt", Kind: sdk.FieldCheck, Label: "finance.entry.no_receipt", Hint: "finance.entry.no_receipt_help", Value: []string{no}, Half: true},
	}
}

// takeReceipt believes the number when somebody also said that there is none.
func (e *entry) takeReceipt(values sdk.Values) {
	e.Receipt = strings.TrimSpace(values.Get("supplier_receipt"))
	e.NoReceipt = values.Get("no_receipt") == "1" && e.Receipt == ""
}

// supplierField suggests the names that the person already sees somewhere.
func supplierField(ctx context.Context, tx sdk.Tx, set categorySet, now string) (sdk.Field, error) {
	field := sdk.Field{Name: "supplier", Kind: sdk.FieldText, Label: "finance.entry.supplier", Hint: "finance.entry.supplier_help", Max: maxSupplier, Value: []string{now}}
	where := hiding(tx, set)
	where.And(`e.supplier <> ''`)
	rows, err := tx.Query(ctx, `SELECT e.supplier FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+where.String()+`
		GROUP BY e.supplier ORDER BY MAX(e.day) DESC, e.supplier LIMIT `+where.Arg(maxSuppliers), where.Args...)
	names, err := sdk.Collect(rows, err, scanID)
	for _, name := range names {
		field.Options = append(field.Options, sdk.Option{Value: name, Text: name})
	}

	return field, err
}

// receiving keeps the number of a tax invoice that arrived after the expense was here.
func receiving() sdk.Ask {
	return sdk.Ask{
		Name: "receipt", Permission: write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			e, err := find(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if !e.takesReceipt() {
				return nil, sdk.ErrNotFound
			}

			return &sdk.AskForm{Fields: e.receiptFields()}, nil
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
			before, err := lock(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			e := before
			e.takeReceipt(values)
			if err := e.update(ctx, tx, before); err != nil {
				return nil, err
			}

			return nil, e.shareReceipt(ctx, tx, before)
		},
	}
}

// duesTab starts with what waits.
func duesTab(q sdk.ListQuery) string {
	if q.Tab == tabLate || q.Tab == tabNoReceipt || q.Tab == tabPaid {
		return q.Tab
	}

	return tabOpen
}

// duesIn has the condition of each tab. A purchase with a card is there only for its tax invoice, because what the agency pays is
// the bill.
func duesIn(where *sdk.Where, q sdk.ListQuery, set categorySet, today string) {
	switch duesTab(q) {
	case tabLate:
		where.And(`e.paid_on IS NULL AND e.due_on < ?::date`, today)
	case tabNoReceipt:
		where.And(lacksReceipt, set.withoutReceipts(), today)
	case tabPaid:
		where.And(`e.paid_on IS NOT NULL AND e.parts IS NULL`)
	default:
		where.And(`e.paid_on IS NULL`)
	}
}

func listPayables(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{
		Tab: duesTab(q), Rows: []sdk.Row{}, Description: "finance.entry.payables_description", Empty: "finance.payables.none", Hint: "finance.payables.help",
		Columns: []sdk.Column{{Label: "finance.entry.amount"}, {Label: "finance.entry.due_on"}, {Label: "finance.entry.account", Wide: true}},
	}
	if page.Tab == tabPaid || page.Tab == tabNoReceipt {
		page.Columns[1].Label = "finance.entry.day"
	}
	if q.Search != "" || len(q.Filters) > 0 || page.Tab != tabOpen {
		page.Empty = "finance.payables.no_match"
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	soon := sdk.AddDays(today, soonDays)

	some := around(tx, q, set)
	day, without := some.Arg(today), some.Arg(set.withoutReceipts())
	var open, late, lacks, paid int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE e.paid_on IS NULL), count(*) FILTER (WHERE e.paid_on IS NULL AND e.due_on < `+day+`::date),
			count(*) FILTER (WHERE `+strings.NewReplacer("?::text[]", without+"::text[]", "?::date", day+"::date").Replace(lacksReceipt)+`), count(*) FILTER (WHERE e.paid_on IS NOT NULL AND e.parts IS NULL)
		FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+some.String(), some.Args...).Scan(&open, &late, &lacks, &paid); err != nil {
		return nil, err
	}
	page.Tabs = []sdk.Tab{{Name: tabOpen, Label: "finance.payables.tab_open", Count: &open}, {Name: tabLate, Label: "finance.payables.tab_late", Count: &late}, {Name: tabNoReceipt, Label: "finance.payables.tab_receipt", Count: &lacks}, {Name: tabPaid, Label: "finance.payables.tab_paid", Count: &paid}}
	if err := addDues(ctx, tx, page, q, set, accounts, today, soon); err != nil {
		return nil, err
	}

	where, err := which(ctx, tx, q, set)
	if err != nil {
		return nil, err
	}
	first, err := which(ctx, tx, q, set)
	if err != nil {
		return nil, err
	}
	day, until := first.Arg(today), first.Arg(soon)
	var past, near int
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE e.due_on < `+day+`::date), count(*) FILTER (WHERE e.due_on BETWEEN `+day+`::date AND `+until+`::date)
		FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+first.String(), first.Args...).Scan(&page.Total, &past, &near); err != nil {
		return nil, err
	}
	if page.Tab == tabOpen && page.Total > 0 {
		page.Groups = []sdk.Group{{Name: "late", Label: "finance.payables.late", Count: past}, {Name: "soon", Label: "finance.payables.soon", Count: near}, {Name: "later", Label: "finance.payables.later", Count: page.Total - past - near}}
	}
	order, after := ` ORDER BY e.day, e.id LIMIT `, ">"
	if page.Tab == tabPaid || page.Tab == tabNoReceipt {
		order, after = ` ORDER BY e.day DESC, e.id DESC LIMIT `, "<"
	}
	if q.After != "" {
		where.And(`(e.day, e.id) `+after+` (SELECT b.day, b.id FROM mod_finance.entries b WHERE b.id = ?::uuid)`, q.After)
	}
	rows, err := tx.Query(ctx, selectEntries+where.String()+order+where.Arg(sdk.PageSize+1), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}
	if page.Filters, err = filters(ctx, tx, q, set, accounts); err != nil {
		return nil, err
	}
	page.Filters = slices.DeleteFunc(page.Filters, func(one sdk.Filter) bool { return one.Name == "kind" || one.Name == "money" })
	clients, err := tx.ClientsByID(ctx, clientsIn(found)...)
	if err != nil {
		return nil, err
	}
	areas, err := areasOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, e := range found {
		row, err := e.due(tx, set, accounts, today, soon)
		if err != nil {
			return nil, err
		}
		if page.Groups == nil {
			row.Group = ""
		}
		if e.Kind == kindOut && areas.used() {
			row.State = stateSpent
		}
		if e.ClientID != "" {
			client := sdk.ClientCell(clients[e.ClientID])
			row.For = &client
		}
		page.Rows = append(page.Rows, row)
	}

	return page, nil
}

// due is the line of an entry in the list of what the agency pays. Every amount there goes out, so none has a sign.
func (e entry) due(tx sdk.Tx, set categorySet, accounts accountSet, today, soon string) (row sdk.Row, err error) {
	row = sdk.Row{ID: e.ID, Title: e.Title, Within: e.Supplier, Repeats: e.Series != "", Group: "later", Cells: []sdk.Cell{sdk.MoneyCell(e.Amount, e.Currency), dueCell(e, today), sdk.TextCell(accounts.find(e.AccountID).Name)}}
	if c, known := set.find(e.CategoryID); known && e.Supplier == "" {
		if row.Within, err = c.called(tx); err != nil {
			return row, err
		}
	}
	if e.Due < today {
		row.Group = "late"
	} else if e.Due <= soon {
		row.Group = "soon"
	}
	if e.lacks(set, today) {
		row.Marks = []sdk.Mark{{Label: "finance.entry.lacks_receipt"}}
	}
	if e.Paid == "" && tx.Can(write) {
		row.Turn = &sdk.Turn{Ask: "settle", Label: "finance.payables.paid"}
	}

	return row, nil
}

// owed is what the agency has to pay in a currency.
type owed struct {
	currency                string
	late, soon, all         int64
	manyLate, manySoon, big int
}

// addDues writes the sums above the list, and whether the money of today is enough for them.
func addDues(ctx context.Context, tx sdk.Tx, page *sdk.List, q sdk.ListQuery, set categorySet, accounts accountSet, today, soon string) error {
	where := around(tx, q, set)
	where.And(`e.paid_on IS NULL`)
	day, until := where.Arg(today), where.Arg(soon)
	rows, err := tx.Query(ctx, `
		SELECT e.currency, COALESCE(SUM(e.amount) FILTER (WHERE e.due_on < `+day+`::date), 0)::bigint, COALESCE(SUM(e.amount) FILTER (WHERE e.due_on BETWEEN `+day+`::date AND `+until+`::date), 0)::bigint, SUM(e.amount)::bigint,
			COUNT(*) FILTER (WHERE e.due_on < `+day+`::date)::int, COUNT(*) FILTER (WHERE e.due_on BETWEEN `+day+`::date AND `+until+`::date)::int, COUNT(*)::int
		FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+where.String()+` GROUP BY e.currency`, where.Args...)
	dues, err := sdk.Collect(rows, err, func(row sdk.Scanner, o *owed) error {
		return row.Scan(&o.currency, &o.late, &o.soon, &o.all, &o.manyLate, &o.manySoon, &o.big)
	})
	if err != nil || len(dues) == 0 {
		return err
	}
	terms, err := tx.Terms(ctx)
	if err != nil {
		return err
	}
	var late, near, all []sdk.Money
	var manyLate, manySoon, many int
	for _, o := range dues {
		late = append(late, sdk.Money{AmountMinor: o.late, Currency: o.currency})
		near = append(near, sdk.Money{AmountMinor: o.soon, Currency: o.currency})
		all = append(all, sdk.Money{AmountMinor: o.all, Currency: o.currency})
		manyLate, manySoon, many = manyLate+o.manyLate, manySoon+o.manySoon, many+o.big
	}
	sum := func(label string, amounts []sdk.Money, count int) sdk.ListSum {
		return sdk.ListSum{Label: "finance.payables." + label, Amounts: sdk.AddUp(amounts, terms.Currency), About: sdk.Notice{Key: "finance.payables.count", Values: map[string]any{"count": count}}}
	}
	page.Sums = []sdk.ListSum{sum("late", late, manyLate), sum("soon", near, manySoon), sum("all", all, many)}
	if manyLate > 0 {
		page.Sums[0].Tone = sdk.ToneDanger
	}
	// Whoever does not see every expense would read that the money is enough when it is not.
	if !sees(tx) || !tx.Can(salaries) {
		return nil
	}

	return cover(ctx, tx, page, set, accounts, all, terms.Currency)
}

// entrusted is what a client sent for the agency to spend in their name, without what it already spent.
type entrusted struct {
	client, currency string
	held, toSpend    int64
}

// entrustedTo reads them. It needs [sees]. What partners and lenders bring is of no client.
func entrustedTo(ctx context.Context, tx sdk.Tx, set categorySet) ([]entrusted, error) {
	ids := []string{}
	for _, c := range set {
		if c.part == partOutside && c.id != "partners-money" && c.id != "loans" {
			ids = append(ids, c.id)
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT e.client_id::text, e.currency, COALESCE(SUM(CASE WHEN e.kind = 'in' THEN e.amount ELSE -e.amount END) FILTER (WHERE e.paid_on IS NOT NULL), 0)::bigint,
			COALESCE(SUM(e.amount) FILTER (WHERE e.paid_on IS NULL AND e.kind = 'out'), 0)::bigint
		FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.client_id IS NOT NULL AND e.category_id = ANY($1::text[]) GROUP BY e.client_id, e.currency`, ids)

	return sdk.Collect(rows, err, func(row sdk.Scanner, o *entrusted) error {
		return row.Scan(&o.client, &o.currency, &o.held, &o.toSpend)
	})
}

// cover compares what the accounts have with what there is to pay, in each currency. Money that is of a client pays only what the
// agency spends in the name of that client.
func cover(ctx context.Context, tx sdk.Tx, page *sdk.List, set categorySet, accounts accountSet, all []sdk.Money, home string) error {
	banks := accounts.banks()
	balance, err := balances(ctx, tx, banks.ids()...)
	if err != nil {
		return err
	}
	clients, err := entrustedTo(ctx, tx, set)
	if err != nil {
		return err
	}
	for _, toPay := range sdk.AddUp(all, home) {
		var has, theirs int64
		for _, a := range banks {
			if a.Currency == toPay.Currency {
				has += balance[a.ID]
			}
		}
		left := toPay.AmountMinor
		for _, one := range clients {
			if one.currency == toPay.Currency && one.held > 0 {
				theirs += one.held
				left -= min(one.held, one.toSpend)
			}
		}
		covered, missing := "finance.payables.covered", "finance.payables.short"
		if theirs > 0 {
			covered, missing = "finance.payables.covered_theirs", "finance.payables.short_theirs"
		}
		note := sdk.Note{Notice: sdk.Notice{Key: covered, Values: map[string]any{"currency": toPay.Currency, "theirs": tx.Amount(theirs, toPay.Currency)}}}
		if short := left - (has - theirs); short > 0 {
			note.Key, note.Tone = missing, sdk.ToneWarning
			note.Values["amount"] = tx.Amount(short, toPay.Currency)
		}
		page.Notes = append(page.Notes, note)
	}

	return nil
}
