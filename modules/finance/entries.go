package finance

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The kinds of entry.
const (
	kindIn   = "in"
	kindOut  = "out"
	kindMove = "move" // Between two accounts of the agency, which is no revenue and no expense.
)

type entry struct {
	ID, Kind, Title, Note, AccountID, Currency string
	Amount                                     int64
	ToAccountID, ToCurrency                    string
	ToAmount                                   int64
	CategoryID, ClientID                       string
	Belongs, Due, Paid                         string // Civil dates. Belongs is the first day of a month.
	Parts                                      int    // Of a purchase with a card, or 0.
	Bill                                       string // The month in which the bill of a card is due, or empty.
	Series                                     string // The repetition that it is a part of, or empty.
	AreaID                                     string // Of an expense, or empty.
	InvoiceID, ReceiptID, RefundID, Piece      string // Of an entry that an invoice owns, or empty.
	Supplier, Receipt                          string // Of an expense: whom the agency pays, and the number of their tax invoice.
	NoReceipt                                  bool   // Somebody said that this expense has none.
	RestOf                                     string // The expense whose payment left this one to pay, or empty.
	SplitID                                    string // The expense in parts that it is one of, or empty.
	SplitNo, SplitCount                        int
	SwapID                                     string // The change of owner of the money of a client that it is half of, or empty.
	ReceiptOn                                  string // Of an expense of a client: who has the tax invoice in their name, if somebody said it.
	Meant                                      string // The month of the work, when it was closed and this counts in another one, or empty.
	Brought                                    bool   // A statement creates it now. The database does not say it.
}

const entryColumns = `
	e.id::text, e.kind, e.title, e.note, e.account_id::text, e.currency, e.amount, COALESCE(e.to_account_id::text, ''), COALESCE(e.to_currency, ''), COALESCE(e.to_amount, 0),
		COALESCE(e.category_id, ''), COALESCE(e.client_id::text, ''), e.belongs_on::text, COALESCE(e.due_on::text, ''), COALESCE(e.paid_on::text, ''),
		COALESCE(e.parts, 0), COALESCE(e.bill_on::text, ''), COALESCE(e.series_id::text, ''), COALESCE(e.area_id::text, ''),
		COALESCE(e.invoice_id::text, ''), COALESCE(e.receipt_id::text, ''), COALESCE(e.refund_id::text, ''), COALESCE(e.piece, ''),
		e.supplier, e.supplier_receipt, e.no_receipt, COALESCE(e.rest_of::text, ''),
		COALESCE(e.split_id::text, ''), COALESCE(e.split_no, 0), COALESCE(e.split_count, 0),
		COALESCE(e.swap_id::text, ''), COALESCE(e.receipt_on, ''), COALESCE(e.meant_on::text, '')`

const selectEntries = `SELECT ` + entryColumns + ` FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`

func scan(row sdk.Scanner, e *entry) error { return row.Scan(e.places()...) }

// places are where the columns of an entry go.
func (e *entry) places() []any {
	return []any{&e.ID, &e.Kind, &e.Title, &e.Note, &e.AccountID, &e.Currency, &e.Amount, &e.ToAccountID, &e.ToCurrency, &e.ToAmount,
		&e.CategoryID, &e.ClientID, &e.Belongs, &e.Due, &e.Paid, &e.Parts, &e.Bill, &e.Series, &e.AreaID,
		&e.InvoiceID, &e.ReceiptID, &e.RefundID, &e.Piece, &e.Supplier, &e.Receipt, &e.NoReceipt, &e.RestOf,
		&e.SplitID, &e.SplitNo, &e.SplitCount, &e.SwapID, &e.ReceiptOn, &e.Meant}
}

// hiding leaves out the entries of the team for who may not know about them. Every query that finds entries has it. A bill of a
// card with one of them goes too, because the rest of its purchases would say how much it is, unless the person already sees the
// balances, which say as much.
func hiding(tx sdk.Tx, set categorySet) *sdk.Where {
	where := sdk.NewWhere()
	if hidden := set.hidden(tx); len(hidden) > 0 {
		where.And(`e.category_id IS NULL OR NOT e.category_id = ANY(?::text[])`, hidden)
		if !sees(tx) {
			where.And(`e.bill_on IS NULL OR NOT EXISTS (
				SELECT 1 FROM mod_finance.charges c JOIN mod_finance.entries p ON p.tenant_id = c.tenant_id AND p.id = c.entry_id
				WHERE c.tenant_id = e.tenant_id AND c.bill_id = e.id AND p.category_id = ANY(?::text[]))`, hidden)
		}
	}

	return where
}

func one(ctx context.Context, tx sdk.Tx, id, how string) (e entry, err error) {
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return e, err
	}
	where := hiding(tx, set)
	where.And(`e.id = ?::uuid`, id)

	return e, scan(tx.QueryRow(ctx, selectEntries+where.String()+how, where.Args...), &e)
}

// find returns sdk.ErrNotFound also for an entry that exists and that the person may not know about.
func find(ctx context.Context, tx sdk.Tx, id string) (entry, error) { return one(ctx, tx, id, "") }

// lock is find for a change. Whoever changes the same entry waits, and so does whoever changes the bills of the same card. Those
// of an invoice change only with it.
func lock(ctx context.Context, tx sdk.Tx, id string) (entry, error) {
	e, err := find(ctx, tx, id)
	if err != nil {
		return e, err
	}
	if e.InvoiceID != "" {
		return e, &sdk.FieldError{Field: "form", Key: "finance.errors.of_invoice"}
	}
	if e.SwapID != "" {
		return e, &sdk.FieldError{Field: "form", Key: "finance.errors.of_swap"}
	}
	if e.isBill() {
		err = lockCard(ctx, tx, e.ToAccountID)
	} else if e.isPurchase() {
		err = lockCard(ctx, tx, e.AccountID)
	}
	if err != nil {
		return e, err
	}

	return one(ctx, tx, id, " FOR UPDATE")
}

func monthOf(day string) string { return day[:len("2027-03")] + "-01" }

func (e entry) day() string { return cmp.Or(e.Paid, e.Due) }

// situation is the end of the key of a text, such as finance.entry.is_paid_out.
func (e entry) situation() string {
	switch {
	case e.isHeld() && e.Paid == "":
		return "will_hold"
	case e.isHeld(), e.Piece == pieceFee, e.Piece == pieceTaxMore:
		return "held"
	case e.Piece == pieceOff:
		return "off"
	case e.RefundID != "":
		return "given_back"
	case e.isBill() && e.Paid != "":
		return "paid_bill"
	case e.isBill():
		return "open_bill"
	case e.isPurchase():
		return "on_card"
	case e.Kind == kindMove:
		return "moved"
	case e.Paid != "":
		return "paid_" + e.Kind
	}

	return "open_" + e.Kind
}

// isHeld reports that a client pays this tax in place of the agency, so that its money never comes to an account.
func (e entry) isHeld() bool { return e.Piece == pieceTax }

// worth is the amount as it changes an account, or without a sign for a transfer that nobody looks at from one side.
func (e entry) worth(from string) sdk.Cell {
	switch {
	case e.Kind == kindMove && from == e.ToAccountID:
		return sdk.MoneyCell(e.ToAmount, e.ToCurrency)
	case e.side() == kindOut, e.Kind == kindMove && from == e.AccountID:
		return sdk.MoneyCell(-e.Amount, e.Currency)
	}

	return sdk.MoneyCell(e.Amount, e.Currency)
}

func changesOf(from, to entry) (all changes) {
	all.add("description", from.Title, to.Title)
	all.add("amount", amountText(from.Amount, from.Currency), amountText(to.Amount, to.Currency))
	all.add("account", from.AccountID, to.AccountID)
	if from.Parts > 0 && to.Parts > 0 {
		all.add("parts", strconv.Itoa(from.Parts), strconv.Itoa(to.Parts))
	}
	if to.Kind == kindMove {
		all.add("to", from.ToAccountID, to.ToAccountID)
		if to.Currency != to.ToCurrency {
			all.add("arrived", amountText(from.ToAmount, from.ToCurrency), amountText(to.ToAmount, to.ToCurrency))
		}
	}
	all.add("category", from.CategoryID, to.CategoryID)
	all.add("client", from.ClientID, to.ClientID)
	all.add("area", from.AreaID, to.AreaID)
	all.add("supplier", from.Supplier, to.Supplier)
	all.add("supplier_receipt", from.Receipt, to.Receipt)
	if from.NoReceipt != to.NoReceipt {
		action := "no_receipt"
		if from.NoReceipt {
			action = "has_receipt"
		}
		all = append(all, change{action: action})
	}
	all.add("receipt_on", from.ReceiptOn, to.ReceiptOn)
	all.add("due", from.Due, to.Due)
	all.add("paid", from.Paid, to.Paid)
	all.add("belongs", from.Belongs, to.Belongs)
	if from.Note != to.Note {
		all = append(all, change{action: "note"})
	}

	return all
}

func show(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
	e, err := find(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	if tab != tabActivity {
		tab = tabOverview
	}
	from := accounts.find(e.AccountID)
	record := &sdk.Record{
		Title: e.Title, Tab: tab,
		Tabs:  []sdk.Tab{{Name: tabOverview, Label: "finance.entry.overview"}, {Name: tabActivity, Label: "finance.activity.title"}},
		Facts: []sdk.Fact{{Label: "finance.entry.amount", Cell: e.worth("")}, {Label: "finance.entry.situation", Cell: sdk.LabelCell("finance.entry.is_" + e.situation())}},
	}
	fact := func(label string, cell sdk.Cell) {
		record.Facts = append(record.Facts, sdk.Fact{Label: "finance.entry." + label, Cell: cell})
	}
	if e.isBill() {
		fact("card", sdk.TextCell(accounts.find(e.ToAccountID).Name))
		cell := sdk.DateCell(e.Due)
		if e.Paid == "" {
			record.Facts = append(record.Facts, sdk.Fact{Label: "finance.account.pays_from", Cell: sdk.TextCell(from.Name)})
			cell = dueCell(e, today)
		} else {
			fact("account_from", sdk.TextCell(from.Name))
		}
		fact("due_on", cell)
		if e.Paid != "" {
			fact("paid_on", sdk.DateCell(e.Paid))
		}
		record.Note = "finance.entry.bill_help"
		record.Children = &sdk.Children{Kind: entryKind, Tab: tabOverview, With: map[string]string{"account": e.ToAccountID, "bill": e.ID}}
		hides, err := hidesTeam(ctx, tx, e.ID, set)
		if err != nil {
			return nil, err
		}
		if hides {
			record.Hint = "finance.entry.bill_team"
		}
	} else if e.Kind == kindMove {
		fact("account_from", sdk.TextCell(from.Name))
		fact("account_to", sdk.TextCell(accounts.find(e.ToAccountID).Name))
		if e.Currency != e.ToCurrency {
			fact("to_amount", sdk.MoneyCell(e.ToAmount, e.ToCurrency))
		}
		fact("paid_on", sdk.DateCell(e.Paid))
	} else {
		fact("account", sdk.TextCell(from.Name))
		if c, known := set.find(e.CategoryID); known {
			fact("category", c.cell())
			fact("part", sdk.LabelCell("finance.part."+c.part))
			record.Note = "finance.part." + c.part + "_about"
		}
		if e.ClientID != "" {
			clients, err := tx.ClientsByID(ctx, e.ClientID)
			if err != nil {
				return nil, err
			}
			fact("client", sdk.ClientCell(clients[e.ClientID]))
		}
		if e.Supplier != "" {
			fact("supplier", sdk.TextCell(e.Supplier))
		}
		if cell, ok := e.receiptCell(set, today); ok {
			fact("supplier_receipt", cell)
		}
		if e.ReceiptOn != "" {
			fact("receipt_on", sdk.LabelCell(receiptNames[e.ReceiptOn]))
		}
		if e.takesReceipt() && tx.Can(write) {
			record.Turns = []sdk.Turn{{Ask: "receipt", Label: "finance.entry.ask_receipt"}}
		}
		if e.AreaID != "" {
			areas, err := areasOf(ctx, tx)
			if err != nil {
				return nil, err
			}
			a, _ := areas.find(e.AreaID)
			fact("area", sdk.TextCell(a.name))
		}
		if e.Due != "" {
			cell := sdk.DateCell(e.Due)
			if e.Paid == "" {
				cell = dueCell(e, today)
			}
			fact("due_on", cell)
		}
		if e.isPurchase() {
			fact("bought_on", sdk.DateCell(e.Paid))
			all, err := chargesOf(ctx, tx, e.ID)
			if err != nil {
				return nil, err
			}
			more, err := e.billFacts(tx, all)
			if err != nil {
				return nil, err
			}
			record.Facts = append(record.Facts, more...)
		} else if e.Paid != "" {
			fact("paid_on", sdk.DateCell(e.Paid))
		}
		fact("belongs", sdk.TextCell(monthName(tx, e.Belongs)))
		if e.Meant != "" && e.Meant != e.Belongs {
			fact("meant", sdk.TextCell(monthName(tx, e.Meant)))
		}
		if e.SplitID != "" {
			part, err := e.splitFact(ctx, tx)
			if err != nil {
				return nil, err
			}
			record.Facts = append(record.Facts, part)
		}
		more, err := repeatFacts(ctx, tx, e)
		if err != nil {
			return nil, err
		}
		record.Facts = append(record.Facts, more...)
	}
	told, err := statementFacts(ctx, tx, e)
	if err != nil {
		return nil, err
	}
	record.Facts = append(record.Facts, told...)
	if e.Paid != "" && e.Paid < from.OpenedOn {
		record.Hint = "finance.entry.before_opening"
	}
	if e.InvoiceID != "" {
		record.Locked, record.Stays, record.Tabs = true, true, record.Tabs[:1]
		record.Banners = []sdk.Banner{{Note: sdk.Note{Notice: sdk.Notice{Key: "finance.entry.of_invoice"}}, Turns: []sdk.Turn{{Kind: invoiceKind, ID: e.InvoiceID, Label: "finance.entry.open_invoice"}}}}
		tab = tabOverview
	} else if e.SwapID != "" {
		record.Locked = true
		record.Banners = []sdk.Banner{{Note: sdk.Note{Notice: sdk.Notice{Key: "finance.entry.of_swap"}}}}
	} else if e.Paid == "" && tx.Can(write) {
		kind := e.Kind
		if e.isBill() {
			kind = "bill"
		}
		turn := sdk.Turn{Ask: "settle", Label: "finance.entry.settle_" + kind}
		day, err := tx.Date(e.Due)
		if err != nil {
			return nil, err
		}
		note := sdk.Note{Notice: sdk.Notice{Key: "finance.entry.waits_" + kind, Values: map[string]any{"date": day}}}
		if e.Due < today {
			note.Key, note.Tone = "finance.entry.late_"+kind, sdk.ToneWarning
		}
		record.Banners = []sdk.Banner{{Note: note, Turns: []sdk.Turn{turn}}}
	}
	if err := e.clientBanner(ctx, tx, set, record); err != nil {
		return nil, err
	}
	if tab == tabActivity {
		panel, err := history(ctx, tx, "entry_id", id)
		if err != nil {
			return nil, err
		}
		record.Panels = []sdk.Panel{panel}

		return record, nil
	}
	record.Panels = []sdk.Panel{{Kind: sdk.PanelText, Label: "finance.entry.note", Empty: "finance.entry.no_note", Text: e.Note}}

	return record, nil
}

// form asks first where the money is, because the account says the currency of the amount.
func form(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	active := slices.DeleteFunc(slices.Clone(accounts), func(a account) bool { return a.State != stateActive })
	e := entry{Kind: kindOut, AccountID: target.With["account"], ToAccountID: target.With["to"], ClientID: target.With["client"], Paid: today}
	if target.With["list"] == payables {
		e.Paid = ""
	}
	if target.Operation == sdk.Create {
		if e, err = shut.begins(ctx, tx, e, target.With, today); err != nil {
			return nil, err
		}
	}
	if e.AccountID == "" && len(active) == 1 {
		e.AccountID = active[0].ID
	}
	if target.Operation != sdk.Create {
		if e, err = find(ctx, tx, target.ID); err != nil {
			return nil, err
		}
		if target.Operation == sdk.Copy { // The next one of the same expense, which nobody paid yet.
			e.Receipt, e.NoReceipt, e.ReceiptOn, e.RestOf = "", false, "", ""
			e.SplitID, e.SplitNo, e.SplitCount, e.SwapID = "", 0, 0, ""
			e.Belongs, e.Series, e.InvoiceID, e.ReceiptID, e.RefundID, e.Piece = "", "", "", "", "", ""
			e.Meant = ""
			switch {
			case e.isPurchase():
				e.Paid = today
			case e.isBill(): // Only its purchases make a bill, so this is a transfer.
				e.Bill, e.ToAccountID, e.Paid, e.Title = "", "", today, ""
			case e.Kind != kindMove:
				e.Paid, e.Due = "", ""
			}
		}
	}
	edits := target.Operation == sdk.Edit
	owes := target.Operation == sdk.Create && target.With["list"] == payables // Somebody writes what there is to pay, and nothing else.
	if edits && (e.InvoiceID != "" || e.SwapID != "") {
		return nil, sdk.ErrNotFound
	}
	if edits && e.isBill() {
		return billForm(e, accounts, today), nil
	}
	from, to := accounts.find(e.AccountID), accounts.find(e.ToAccountID)
	// An amount never changes of currency by itself, so an entry that exists stays in accounts of the same one.
	choose := func(now account, cards bool) []sdk.Option {
		options := []sdk.Option{}
		for _, a := range accounts {
			if a.isCard() && !cards || edits && a.isCard() != now.isCard() {
				continue
			}
			if a.ID == now.ID && now.ID != "" || a.State == stateActive && (!edits || a.Currency == now.Currency) {
				options = append(options, sdk.Option{Value: a.ID, Text: a.Name})
			}
		}

		return options
	}
	places := func(a account) int {
		if a.ID == "" {
			return 2
		}

		return sdk.CurrencyPlaces(a.Currency)
	}
	amount := func(minor int64, a account) []string {
		if minor == 0 {
			return []string{""}
		}

		return []string{sdk.AmountText(minor, a.Currency)}
	}

	fields := []sdk.Field{}
	// kinds says for which of them a field exists. One that exists already has its kind, and nothing to ask about it.
	kinds := func(field sdk.Field, of ...string) {
		switch {
		case !edits && !owes:
			field.When, field.Is = "kind", of
		case !slices.Contains(of, e.Kind):
			return
		}
		fields = append(fields, field)
	}
	// Who works only with some clients would not see an entry of the agency, nor a transfer, after writing it.
	onlyClients := tx.Person().DataScope == sdk.DataScopeAssignedAccounts
	if !edits && !owes {
		options := []sdk.Option{{Value: kindOut, Label: "finance.entry.kind_out"}, {Value: kindIn, Label: "finance.entry.kind_in"}}
		about := ""
		if !onlyClients {
			options, about = append(options, sdk.Option{Value: kindMove, Label: "finance.entry.kind_move"}), "finance.entry.kind_help"
		}
		fields = append(fields, sdk.Field{Name: "kind", Kind: sdk.FieldSelect, Label: "finance.entry.kind", Hint: about, Required: true, Value: []string{e.Kind}, Options: options})
	}
	if owes {
		fields = append(fields, e.whoseField(set))
	}
	fields = append(fields, sdk.Field{Name: "title", Kind: sdk.FieldText, Label: "finance.entry.name", Hint: "finance.entry.name_help", Required: true, Max: maxTitle, Value: []string{e.Title}})
	supplier, err := supplierField(ctx, tx, set, e.Supplier)
	if err != nil {
		return nil, err
	}
	kinds(supplier, kindOut)
	hint, much := "", ""
	if from.isCard() {
		much = "finance.entry.whole_amount"
	}
	if len(active) == 0 {
		hint = "finance.entry.no_accounts"
	} else if edits {
		hint = "finance.entry.account_stays"
	}
	fields = append(fields,
		sdk.Field{Name: "account", Kind: sdk.FieldSelect, Label: "finance.entry.account", Hint: hint, Required: true, Options: append([]sdk.Option{{Label: "finance.entry.choose"}}, choose(from, true)...), Value: []string{e.AccountID}, Half: true},
		sdk.Field{Name: "amount", Kind: sdk.FieldDecimal, Label: "finance.entry.amount", Hint: much, Required: true, Unit: from.Currency, Decimals: places(from), Value: amount(e.Amount, from), Half: true},
	)
	kinds(sdk.Field{Name: "to", Kind: sdk.FieldSelect, Label: "finance.entry.account_to", Required: true, Options: append([]sdk.Option{{Label: "finance.entry.choose"}}, choose(to, false)...), Value: []string{e.ToAccountID}, Half: true}, kindMove)
	if to.ID != "" && from.ID != "" && to.Currency != from.Currency {
		kinds(sdk.Field{Name: "to_amount", Kind: sdk.FieldDecimal, Label: "finance.entry.to_amount", Hint: "finance.entry.to_amount_help", Required: true, Unit: to.Currency, Decimals: places(to), Value: amount(e.ToAmount, to), Half: true}, kindMove)
	}
	for _, kind := range []string{kindOut, kindIn} {
		field := sdk.Field{Name: "category_" + kind, Kind: sdk.FieldSelect, Label: "finance.entry.category", Hint: "finance.entry.category_help", Required: true, Value: []string{""}, Half: true}
		if e.Kind == kind {
			field.Value = []string{e.CategoryID}
		}
		field.Options = append([]sdk.Option{{Label: "finance.entry.choose"}}, set.options(tx, kind, e.CategoryID)...)
		if owes && kind == kindOut {
			field.When, field.Is = "whose", []string{whoseAgency}
			field.Options = slices.DeleteFunc(field.Options, func(one sdk.Option) bool { return slices.Contains(set.passing(), one.Value) })
		}
		kinds(field, kind)
	}
	if target.Operation == sdk.Create {
		if e.ClientID, err = seenClient(ctx, tx, e.ClientID); err != nil {
			return nil, err
		}
	}
	clients, err := clientOptions(ctx, tx, e.ClientID)
	if err != nil {
		return nil, err
	}
	client := "finance.entry.client_help"
	if onlyClients {
		clients[0], client = sdk.Option{Label: "finance.entry.choose"}, "finance.entry.client_only"
	}
	kinds(sdk.Field{Name: "client", Kind: sdk.FieldSelect, Label: "finance.entry.client", Hint: client, Required: onlyClients, Options: clients, Value: []string{e.ClientID}, Half: true}, kindIn, kindOut)
	if owes {
		fields[len(fields)-1].When, fields[len(fields)-1].Is = "whose", []string{whoseAgency}
		fields = append(fields, e.theirFields(set, clients)...)
	}
	areas, err := areasOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	if options := areas.options(e.AreaID); options != nil {
		kinds(areaField(options, e.AreaID), kindOut)
	}

	paid := sdk.Field{Name: "paid", Kind: sdk.FieldSelect, Label: "finance.entry.paid", Required: true, Value: []string{"yes"}, Half: true, Options: []sdk.Option{
		{Value: "yes", Label: "finance.entry.paid_yes"}, {Value: "no", Label: "finance.entry.paid_no"},
	}}
	if e.Paid == "" {
		paid.Value = []string{"no"}
	}
	paidOn := sdk.Field{Name: "paid_on", Kind: sdk.FieldDate, Label: "finance.entry.paid_on", Required: true, Value: []string{cmp.Or(e.Paid, today)}, Half: true}
	if from.isCard() {
		paidOn.Label, paidOn.Value = "finance.entry.bought_on", []string{cmp.Or(e.Paid, today)}
	} else if !edits || e.Kind != kindMove {
		kinds(paid, kindIn, kindOut)
		paidOn.When, paidOn.Is = "paid", []string{"yes"}
	}
	fields = append(fields, paidOn)
	if from.isCard() {
		if fields, err = e.cardFields(ctx, tx, fields, from, edits); err != nil {
			return nil, err
		}
	}
	if (!edits || e.Kind != kindMove) && !from.isCard() {
		fields = append(fields, sdk.Field{Name: "due_on", Kind: sdk.FieldDate, Label: "finance.entry.due_on", Required: true, Value: []string{e.Due}, Half: true, When: "paid", Is: []string{"no"}})
	}
	if !edits || e.Kind != kindMove {
		choices, hint := shut.leaves(months(tx, e, today), e.belongsChoice()), "finance.entry.belongs_help"
		if from.isCard() {
			choices[0].Label, hint = "finance.entry.belongs_bought", "finance.entry.belongs_card"
		}
		if target.Operation == sdk.Create && e.Meant != "" {
			hint = "finance.entry.belongs_meant"
		}
		kinds(sdk.Field{Name: "belongs", Kind: sdk.FieldSelect, Label: "finance.entry.belongs", Hint: hint, Options: choices, Value: []string{e.belongsChoice()}, Half: true}, kindIn, kindOut)
	}
	if !edits || e.Kind == kindOut && e.SplitID == "" {
		s, err := seriesOf(ctx, tx, e)
		if err != nil {
			return nil, err
		}
		again := repeatFields(s, from.isCard())
		if from.isCard() { // What is in parts already goes on in the next months.
			again[0].When, again[0].Is = "parts", []string{"1"}
		} else if !edits {
			again = splitFields(again)
			if !owes {
				again[0].When, again[0].Is = "kind", []string{kindOut}
			}
		}
		fields = append(fields, again...)
	}
	for _, field := range e.receiptFields() {
		kinds(field, kindOut)
	}
	if on := e.receiptOnField(); owes {
		on.When, on.Is = "whose", []string{whoseClient}
		fields = append(fields, on)
	} else if !edits || e.Kind == kindOut {
		on.When, on.Is = "category_out", set.passing()
		fields = append(fields, on)
	}

	if target.Operation == sdk.Create && e.Meant != "" {
		fields = append(fields, sdk.Field{Name: "meant", Kind: sdk.FieldHidden, Value: []string{e.Meant}})
	}

	return append(fields, sdk.Field{Name: "note", Kind: sdk.FieldRich, Label: "finance.entry.note", Value: []string{e.Note}}), nil
}

// belongsChoice is empty while the month of the work is that of the money, as it almost always is.
func (e entry) belongsChoice() string {
	if e.Belongs == "" || e.day() != "" && monthOf(e.day()) == e.Belongs {
		return ""
	}

	return e.Belongs
}

// months are a year before and after today, with the one that the entry has.
func months(tx sdk.Tx, e entry, today string) []sdk.Option {
	days := []string{}
	for n := 12; n >= -12; n-- {
		days = append(days, sdk.AddMonths(monthOf(today), n, 0))
	}
	if now := e.belongsChoice(); now != "" && !slices.Contains(days, now) {
		days = append(days, now)
	}
	options := []sdk.Option{{Label: "finance.entry.belongs_same"}}
	for _, day := range days {
		options = append(options, sdk.Option{Value: day, Text: monthName(tx, day)})
	}

	return options
}

// seenClient keeps the client that an address asked for only if the person sees it, so that no form tells its name.
func seenClient(ctx context.Context, tx sdk.Tx, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	mine, err := tx.Clients(ctx)
	if err != nil || !slices.ContainsFunc(mine, func(c sdk.Client) bool { return c.ID == id }) {
		return "", err
	}

	return id, nil
}

func clientOptions(ctx context.Context, tx sdk.Tx, now string) ([]sdk.Option, error) {
	mine, err := tx.Clients(ctx)
	if err != nil {
		return nil, err
	}
	if now != "" && !slices.ContainsFunc(mine, func(c sdk.Client) bool { return c.ID == now }) {
		known, err := tx.ClientsByID(ctx, now)
		if err != nil {
			return nil, err
		}
		if one, ok := known[now]; ok {
			mine = append(mine, one)
		}
	}
	options := []sdk.Option{{Label: "finance.entry.no_client"}}
	for _, one := range mine {
		options = append(options, sdk.ClientOption(one))
	}

	return options, nil
}

// amountIn reads what somebody typed, in the currency of an account.
func amountIn(field, text string, a account) (int64, error) {
	money, ok := sdk.ReadMoney(text + " " + a.Currency)
	if !ok {
		return 0, &sdk.FieldError{Field: field, Key: "finance.errors.amount"}
	}
	if money.AmountMinor <= 0 || money.AmountMinor > maxAmount {
		return 0, &sdk.FieldError{Field: field, Key: "finance.errors.amount_positive"}
	}

	return money.AmountMinor, nil
}

func save(ctx context.Context, tx sdk.Tx, target sdk.Target, values sdk.Values) (string, error) {
	if err := lockCategories(ctx, tx, false); err != nil {
		return "", err
	}
	before := entry{Kind: values.Get("kind")}
	if target.Operation == sdk.Create && target.With["list"] == payables {
		before.Kind = kindOut
	}
	var err error
	switch target.Operation {
	case sdk.Edit:
		if before, err = lock(ctx, tx, target.ID); err != nil {
			return "", err
		}
	case sdk.Copy: // Nobody copies what they do not see.
		if _, err = find(ctx, tx, target.ID); err != nil {
			return "", err
		}
	case sdk.Create:
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return "", err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return "", err
	}

	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return "", err
	}

	if before.isBill() {
		return before.ID, before.saveBill(ctx, tx, values, today)
	}
	e := before
	e.Title, e.Note, e.AccountID = values.Get("title"), values.Get("note"), values.Get("account")
	from := accounts.find(e.AccountID)
	e.Currency = from.Currency
	if from.isCard() && e.Kind != kindOut {
		return "", &sdk.FieldError{Field: "account", Key: "finance.errors.card_only_out"}
	}
	if e.Amount, err = amountIn("amount", values.Get("amount"), from); err != nil {
		return "", err
	}
	if e.Kind == kindMove {
		// Without the question about the payment, a day may come in the field of either answer.
		e.Paid = cmp.Or(values.Get("paid_on"), values.Get("due_on"))
		e.Belongs = monthOf(e.Paid)
		if err := e.arrive(accounts.find(values.Get("to")), values); err != nil {
			return "", err
		}
	} else {
		e.CategoryID, e.ClientID = values.Get("category_"+e.Kind), values.Get("client")
		if values.Get("whose") == whoseClient {
			e.CategoryID, e.ClientID = values.Get("category_theirs"), values.Get("client_theirs")
		}
		if e.Kind == kindOut {
			if e.ReceiptOn = values.Get("receipt_on"); e.ClientID == "" {
				e.ReceiptOn = ""
			}
			e.Supplier = strings.Join(strings.Fields(values.Get("supplier")), " ")
			e.takeReceipt(values)
		}
		if e.Kind == kindOut && values.Has("area") {
			e.AreaID = values.Get("area")
		}
		if from.isCard() { // Every purchase is done, and its money leaves with the bills.
			e.Paid = values.Get("paid_on")
			e.Parts, _ = strconv.Atoi(values.Get("parts"))
			if err := lockCard(ctx, tx, from.ID); err != nil {
				return "", err
			}
		} else if values.Get("paid") == "yes" {
			e.Paid = values.Get("paid_on")
		} else {
			e.Paid, e.Due = "", values.Get("due_on")
		}
		e.Belongs = cmp.Or(values.Get("belongs"), monthOf(e.day()))
		shut, err := closedOf(ctx, tx)
		if err != nil {
			return "", err
		}
		if shut[e.Belongs] && e.Belongs != before.Belongs && !set.ofOthers(e.CategoryID) {
			return "", &sdk.FieldError{Field: "belongs", Key: "finance.errors.belongs_closed", Values: map[string]any{"month": monthName(tx, e.Belongs)}}
		}
		if meant := values.Get("meant"); target.Operation == sdk.Create && shut[meant] && meant != e.Belongs {
			e.Meant = meant
		}
	}
	if e.Paid > today {
		field := "paid_on"
		if !values.Has(field) {
			field = "due_on"
		}

		key := "finance.errors.paid_later"
		if e.isPurchase() {
			key = "finance.errors.bought_later"
		}

		return "", &sdk.FieldError{Field: field, Key: key}
	}

	if target.Operation == sdk.Edit {
		if e.Currency != before.Currency || e.ToCurrency != before.ToCurrency {
			return "", &sdk.FieldError{Field: "account", Key: "finance.errors.other_currency"}
		}

		if err := e.update(ctx, tx, before); err != nil {
			return e.ID, err
		}
		if err := e.shareReceipt(ctx, tx, before); err != nil {
			return e.ID, err
		}
		if e.isPurchase() {
			if err := rebill(ctx, tx, e, before, from, values.Get("bill")); err != nil {
				return e.ID, err
			}
		}

		return e.ID, e.repeats(ctx, tx, before, from.isCard(), values, today)
	}
	e.ID = sdk.NewID()
	e.Series = ""
	if values.Get("repeat") == repeatParts && e.Kind == kindOut && !from.isCard() {
		count, _ := strconv.Atoi(values.Get("splits"))

		return e.split(ctx, tx, count)
	}
	if err := e.insert(ctx, tx); err != nil {
		return e.ID, err
	}
	if e.isPurchase() {
		if err := place(ctx, tx, e, from, from.billOf(e.Paid)); err != nil {
			return e.ID, err
		}
	}
	if err := e.warnOfDebts(ctx, tx); err != nil {
		return e.ID, err
	}

	return e.ID, e.repeats(ctx, tx, entry{}, from.isCard(), values, today)
}

func (e entry) insert(ctx context.Context, tx sdk.Tx) error {
	who := tx.Person()
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_finance.entries (id, tenant_id, kind, title, note, account_id, currency, amount, to_account_id, to_currency, to_amount, category_id, client_id, belongs_on, due_on, paid_on, parts, series_id, area_id, created_by, updated_by, supplier, supplier_receipt, no_receipt, rest_of, split_id, split_no, split_count, swap_id, receipt_on, meant_on)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, '')::uuid, NULLIF($10, ''), NULLIF($11::bigint, 0), NULLIF($12, ''), NULLIF($13, '')::uuid, $14, NULLIF($15, '')::date, NULLIF($16, '')::date, NULLIF($17, 0), NULLIF($18, '')::uuid, NULLIF($19, '')::uuid, $20, $20, $21, $22, $23, NULLIF($24, '')::uuid, NULLIF($25, '')::uuid, NULLIF($26, 0), NULLIF($27, 0), NULLIF($28, '')::uuid, NULLIF($29, ''), NULLIF($30, '')::date)`,
		e.ID, who.TenantID, e.Kind, e.Title, e.Note, e.AccountID, e.Currency, e.Amount, e.ToAccountID, e.ToCurrency, e.ToAmount, e.CategoryID, e.ClientID, e.Belongs, e.Due, e.Paid, e.Parts, e.Series, e.AreaID, who.UserID, e.Supplier, e.Receipt, e.NoReceipt, e.RestOf, e.SplitID, e.SplitNo, e.SplitCount, e.SwapID, e.ReceiptOn, e.Meant); err != nil {
		return err
	}

	action := "created"
	if e.Series != "" {
		action = "repeated"
	} else if e.Brought {
		action = "brought"
	}

	return changes{{action: action}}.log(ctx, tx, "entry_id", e.ID)
}

// arrive says where a transfer goes, and how much gets there. Only a person knows it when the currencies differ.
func (e *entry) arrive(to account, values sdk.Values) error {
	if to.ID == e.AccountID {
		return &sdk.FieldError{Field: "to", Key: "finance.errors.same_account"}
	}
	e.ToAccountID, e.ToCurrency, e.ToAmount = to.ID, to.Currency, e.Amount
	if to.Currency == e.Currency {
		return nil
	}
	var err error
	e.ToAmount, err = amountIn("to_amount", values.Get("to_amount"), to)

	return err
}

func (e entry) update(ctx context.Context, tx sdk.Tx, before entry) error {
	if e.ClientID == "" {
		e.ReceiptOn = ""
	}
	all := changesOf(before, e)
	if len(all) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mod_finance.entries SET title = $2, note = $3, account_id = $4, amount = $5, to_account_id = NULLIF($6, '')::uuid, to_amount = NULLIF($7::bigint, 0),
			category_id = NULLIF($8, ''), client_id = NULLIF($9, '')::uuid, belongs_on = $10, due_on = NULLIF($11, '')::date, paid_on = NULLIF($12, '')::date, parts = NULLIF($13, 0), area_id = NULLIF($14, '')::uuid, updated_at = NOW(), updated_by = $15,
			supplier = $16, supplier_receipt = $17, no_receipt = $18, receipt_on = NULLIF($19, '')
		WHERE id = $1`, e.ID, e.Title, e.Note, e.AccountID, e.Amount, e.ToAccountID, e.ToAmount, e.CategoryID, e.ClientID, e.Belongs, e.Due, e.Paid, e.Parts, e.AreaID, tx.Person().UserID, e.Supplier, e.Receipt, e.NoReceipt, e.ReceiptOn); err != nil {
		return err
	}

	return all.log(ctx, tx, "entry_id", e.ID)
}

func remove(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
	if swap, err := find(ctx, tx, id); err != nil || swap.SwapID != "" {
		return swap.Title, "", cmp.Or(err, swap.takeBack(ctx, tx))
	}
	e, err := lock(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	if e.isBill() {
		return e.Title, "", &sdk.FieldError{Field: "form", Key: "finance.errors.bill_stays"}
	}
	left := []string{}
	if e.isPurchase() {
		if left, err = takeOut(ctx, tx, id); err != nil {
			return e.Title, "", err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_finance.entries WHERE id = $1`, id); err != nil {
		return "", "", err
	}
	if err := recount(ctx, tx, left); err != nil {
		return "", "", err
	}

	return e.Title, "", tx.Forget(ctx, entryKind, id)
}
