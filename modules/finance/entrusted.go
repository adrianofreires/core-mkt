package finance

import (
	"cmp"
	"context"
	"html"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The money of the clients (EM-137): what each one sent for the agency to spend in their name, and what it spent. It is no record of
// its own. Every number comes from the entries of the categories that only pass through the agency, so a correction of one of them
// is here at once.

const (
	moneyKind = "client_money"

	whoseAgency, whoseClient = "agency", "client"

	// reported is how many lines the page and the text for the client have, at most.
	reported = 100
)

// receiptNames say in whose name a tax invoice is.
var receiptNames = map[string]string{whoseClient: "finance.entry.receipt_on_client", whoseAgency: "finance.entry.receipt_on_agency"}

func clientMoney() sdk.Resource {
	return sdk.Resource{
		Kind: moneyKind, Path: "finance-clients", Icon: sdk.IconMoney, Read: results, Write: write, Under: entryKind,
		Gathers: func(ctx context.Context, tx sdk.Tx) (any bool, err error) {
			if !sees(tx) {
				return false, nil
			}
			set, err := categoriesOf(ctx, tx)
			if err != nil {
				return false, err
			}

			return any, tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.client_id IS NOT NULL AND e.category_id = ANY($1::text[]))`, set.passing()).Scan(&any)
		},
		List: listEntrusted, Show: showEntrusted,
		Asks: []sdk.Ask{givingBack(), swapping("keep", kindIn), swapping("absorb", kindOut)},
	}
}

// passing are the categories of the money of clients. What partners and lenders bring is of no client.
func (s categorySet) passing() []string {
	ids := []string{}
	for _, c := range s {
		if c.part == partOutside && c.id != "partners-money" && c.id != "loans" {
			ids = append(ids, c.id)
		}
	}

	return ids
}

// ofClient reports that an entry is of the money of a client.
func (e entry) ofClient(set categorySet) bool {
	return e.ClientID != "" && slices.Contains(set.passing(), e.CategoryID)
}

// entrusted is what a client sent for the agency to spend in their name, in one currency, and what it spent.
type entrusted struct {
	client, currency string
	sent, used       int64 // Until now.
	held             int64 // What is left. Below zero, the agency paid with its own money.
	toSpend, toCome  int64
	next             string // The day of the next expense, or empty.
	onAgency         int    // Expenses whose tax invoice is in the name of the agency.
}

// entrustedTo reads them, of one client or of all. It needs [sees].
func entrustedTo(ctx context.Context, tx sdk.Tx, set categorySet, client ...string) ([]entrusted, error) {
	rows, err := tx.Query(ctx, `
		SELECT e.client_id::text, e.currency, COALESCE(SUM(e.amount) FILTER (WHERE e.paid_on IS NOT NULL AND e.kind = 'in'), 0)::bigint,
			COALESCE(SUM(e.amount) FILTER (WHERE e.paid_on IS NOT NULL AND e.kind = 'out'), 0)::bigint,
			COALESCE(SUM(e.amount) FILTER (WHERE e.paid_on IS NULL AND e.kind = 'out'), 0)::bigint,
			COALESCE(SUM(e.amount) FILTER (WHERE e.paid_on IS NULL AND e.kind = 'in'), 0)::bigint,
			COALESCE((MIN(e.due_on) FILTER (WHERE e.paid_on IS NULL AND e.kind = 'out'))::text, ''), (COUNT(*) FILTER (WHERE e.receipt_on = 'agency'))::int
		FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.client_id IS NOT NULL AND e.category_id = ANY($1::text[])
			AND (CARDINALITY($2::uuid[]) = 0 OR e.client_id = ANY($2::uuid[]))
		GROUP BY e.client_id, e.currency ORDER BY e.client_id, e.currency`, set.passing(), append([]string{}, client...))

	return sdk.Collect(rows, err, func(row sdk.Scanner, o *entrusted) error {
		err := row.Scan(&o.client, &o.currency, &o.sent, &o.used, &o.toSpend, &o.toCome, &o.next, &o.onAgency)
		o.held = o.sent - o.used

		return err
	})
}

// missing is what the agency spent for the client and that nothing to come brings back. What waits to be paid counts too.
func (o entrusted) missing() int64 { return o.toSpend - o.held - o.toCome }

// amounts writes one number of each currency. Each one has its own line, and none is added to another.
func amounts(all []entrusted, number func(entrusted) int64) sdk.Cell {
	parts := []sdk.Worth{}
	for _, one := range all {
		if n := number(one); n != 0 || len(all) == 1 {
			parts = append(parts, sdk.Worth{Label: "finance.client_money.amount", Amount: n, Currency: one.currency})
		}
	}
	if len(parts) == 0 {
		return sdk.LabelCell("finance.client_money.zero")
	}

	return sdk.WorthCell(parts)
}

func sentOf(o entrusted) int64 { return o.sent }
func usedOf(o entrusted) int64 { return o.used }
func heldOf(o entrusted) int64 { return o.held }

// listEntrusted starts with the clients for whom the agency paid with its own money.
func listEntrusted(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	if !sees(tx) {
		return nil, sdk.ErrNotFound
	}
	page := &sdk.List{
		Filters: []sdk.Filter{}, Rows: []sdk.Row{}, Empty: "finance.client_money.none", Hint: "finance.client_money.why",
		Columns: []sdk.Column{{Label: "finance.client_money.sent"}, {Label: "finance.client_money.used"}, {Label: "finance.client_money.balance"}},
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	all, err := entrustedTo(ctx, tx, set)
	if err != nil {
		return nil, err
	}
	terms, err := tx.Terms(ctx)
	if err != nil {
		return nil, err
	}
	ids, of := []string{}, map[string][]entrusted{}
	var theirs, ours []sdk.Money
	holders, debtors := map[string]bool{}, map[string]bool{}
	for _, one := range all {
		if of[one.client] == nil {
			ids = append(ids, one.client)
		}
		of[one.client] = append(of[one.client], one)
		switch {
		case one.held > 0:
			theirs, holders[one.client] = append(theirs, sdk.Money{AmountMinor: one.held, Currency: one.currency}), true
		case one.held < 0:
			ours, debtors[one.client] = append(ours, sdk.Money{AmountMinor: -one.held, Currency: one.currency}), true
		}
	}
	clients, err := tx.ClientsByID(ctx, ids...)
	if err != nil {
		return nil, err
	}
	if len(all) > 0 {
		sum := func(name string, amounts []sdk.Money, count int) sdk.ListSum {
			return sdk.ListSum{Label: "finance.client_money." + name, Amounts: sdk.AddUp(amounts, terms.Currency), About: sdk.Notice{Key: "finance.client_money." + name + "_about", Values: map[string]any{"count": count}}}
		}
		page.Sums = []sdk.ListSum{sum("sum_theirs", theirs, len(holders)), sum("sum_ours", ours, len(debtors))}
		if len(ours) > 0 {
			page.Sums[1].Tone = sdk.ToneWarning
		}
	}
	groups := []string{"ours", "theirs", "even"}
	groupOf := func(id string) string {
		switch {
		case debtors[id]:
			return "ours"
		case holders[id]:
			return "theirs"
		}

		return "even"
	}
	words := sdk.Plain(q.Search)
	ids = slices.DeleteFunc(ids, func(id string) bool { return !strings.Contains(sdk.Plain(clients[id].Name), words) })
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(slices.Index(groups, groupOf(a))-slices.Index(groups, groupOf(b)), strings.Compare(sdk.Plain(clients[a].Name), sdk.Plain(clients[b].Name)), strings.Compare(a, b))
	})
	if words != "" {
		page.Empty = "finance.client_money.no_match"
	}
	page.Total = len(ids)
	for _, name := range groups {
		count := 0
		for _, id := range ids {
			if groupOf(id) == name {
				count++
			}
		}
		page.Groups = append(page.Groups, sdk.Group{Name: name, Label: "finance.client_money.group_" + name, Count: count})
	}
	if q.After != "" {
		ids = ids[slices.Index(ids, q.After)+1:]
	}
	if len(ids) > sdk.PageSize {
		ids, page.More = ids[:sdk.PageSize], true
	}
	for _, id := range ids {
		picture, mine := sdk.ClientCell(clients[id]), of[id]
		row := sdk.Row{ID: id, Title: clients[id].Name, Picture: &picture, Group: groupOf(id), Cells: []sdk.Cell{amounts(mine, sentOf), amounts(mine, usedOf), amounts(mine, heldOf)}}
		if slices.ContainsFunc(mine, func(one entrusted) bool { return one.onAgency > 0 }) {
			row.Marks = []sdk.Mark{{Label: "finance.client_money.on_agency_mark"}}
		}
		if at := slices.IndexFunc(mine, func(one entrusted) bool { return one.toSpend > 0 }); at >= 0 {
			day, err := tx.Date(mine[at].next)
			if err != nil {
				return nil, err
			}
			if row.Within, err = tx.Text("finance.client_money.to_spend", map[string]any{"amount": tx.Amount(mine[at].toSpend, mine[at].currency), "date": day}); err != nil {
				return nil, err
			}
		}
		page.Rows = append(page.Rows, row)
	}

	return page, nil
}

// entrustedOf is the money of a client, or sdk.ErrNotFound when there was never any.
func entrustedOf(ctx context.Context, tx sdk.Tx, client string) (set categorySet, all []entrusted, err error) {
	if !sees(tx) {
		return nil, nil, sdk.ErrNotFound
	}
	if set, err = categoriesOf(ctx, tx); err != nil {
		return nil, nil, err
	}
	if all, err = entrustedTo(ctx, tx, set, client); err == nil && len(all) == 0 {
		err = sdk.ErrNotFound
	}

	return set, all, err
}

// movement is an entry of the money of a client, with what was left after it.
type movement struct {
	entry
	left int64
}

func (m movement) amount() int64 {
	if m.Kind == kindIn {
		return m.Amount
	}

	return -m.Amount
}

// movementsOf are the last ones of a client in a currency, from the newest. What is not paid yet is not there.
func movementsOf(ctx context.Context, tx sdk.Tx, set categorySet, one entrusted) ([]movement, error) {
	rows, err := tx.Query(ctx, selectEntries+` AND e.client_id = $1::uuid AND e.currency = $2 AND e.category_id = ANY($3::text[]) AND e.paid_on IS NOT NULL
		ORDER BY e.paid_on DESC, e.id DESC LIMIT $4`, one.client, one.currency, set.passing(), reported)
	found, err := sdk.Collect(rows, err, scan)
	all, left := []movement{}, one.held
	for _, e := range found {
		m := movement{e, left}
		all = append(all, m)
		left -= m.amount()
	}

	return all, err
}

func showEntrusted(ctx context.Context, tx sdk.Tx, id, _ string) (*sdk.Record, error) {
	set, all, err := entrustedOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	clients, err := tx.ClientsByID(ctx, id)
	if err != nil {
		return nil, err
	}
	record := &sdk.Record{
		Title: clients[id].Name, Tab: tabOverview, Tabs: []sdk.Tab{{Name: tabOverview, Label: "finance.entry.overview"}}, Locked: true, Stays: true, Note: "finance.client_money.why",
		Facts: []sdk.Fact{
			{Label: "finance.entry.client", Cell: sdk.ClientCell(clients[id])}, {Label: "finance.client_money.sent", Cell: amounts(all, sentOf)},
			{Label: "finance.client_money.used", Cell: amounts(all, usedOf)}, {Label: "finance.client_money.balance", Cell: amounts(all, heldOf)},
		},
	}
	has, owes, onAgency := false, false, 0
	for _, one := range all {
		has, owes, onAgency = has || one.held > 0, owes || one.held < 0, onAgency+one.onAgency
		banner, err := one.says(tx)
		if err != nil {
			return nil, err
		}
		if one.missing() > 0 && tx.Can(write) {
			banner.Turns = []sdk.Turn{{Kind: invoiceKind, With: map[string]string{"client": id, "charges": chargesTheirs}, Label: "finance.client_money.charge"}}
		}
		record.Banners = append(record.Banners, banner)
		moves, err := movementsOf(ctx, tx, set, one)
		if err != nil {
			return nil, err
		}
		if len(moves) == 0 {
			continue
		}
		grid := &sdk.Grid{Columns: []sdk.Column{{Label: "finance.entry.name"}, {Label: "finance.entry.day"}, {Label: "finance.entry.amount"}, {Label: "finance.client_money.left", Wide: true}}}
		for _, m := range moves {
			to := "/app/finance/" + m.ID
			if m.InvoiceID != "" {
				to = "/app/finance-invoices/" + m.InvoiceID
			}
			grid.Rows = append(grid.Rows, sdk.GridLine{Cells: []sdk.Cell{sdk.RecordCell(m.Title, to), sdk.DateCell(m.Paid), sdk.MoneyCell(m.amount(), m.Currency), sdk.MoneyCell(m.left, m.Currency)}})
		}
		panel := sdk.Panel{Kind: sdk.PanelTable, Label: "finance.client_money.moves", Table: grid}
		if len(moves) == reported {
			panel.Hint = "finance.client_money.moves_last"
		}
		record.Panels = append(record.Panels, panel)
	}
	if onAgency > 0 {
		record.Banners = append(record.Banners, sdk.Banner{Note: sdk.Note{Notice: sdk.Notice{Key: "finance.client_money.on_agency", Values: map[string]any{"count": onAgency}}, Tone: sdk.ToneWarning}})
	}
	report, err := reportTo(ctx, tx, set, all)
	if err != nil {
		return nil, err
	}
	record.Panels = append(record.Panels, sdk.Panel{Kind: sdk.PanelCopy, Label: "finance.client_money.report", Hint: "finance.client_money.report_help", Text: report})
	if tx.Can(write) {
		record.Turns = []sdk.Turn{{Kind: entryKind, With: map[string]string{"client": id, "list": payables}, Label: "finance.client_money.new", About: "finance.client_money.new_about"}}
		if has {
			record.Turns = append(record.Turns, sdk.Turn{Ask: "give_back", Label: "finance.client_money.ask_give_back", About: "finance.client_money.give_back_about"},
				sdk.Turn{Ask: "keep", Label: "finance.client_money.ask_keep", About: "finance.client_money.keep_about"})
		}
		if owes {
			record.Turns = append(record.Turns, sdk.Turn{Ask: "absorb", Label: "finance.client_money.ask_absorb", About: "finance.client_money.absorb_about"})
		}
	}

	return record, nil
}

// says tells whose money is where, in one sentence.
func (o entrusted) says(tx sdk.Tx) (banner sdk.Banner, err error) {
	day := ""
	if o.next != "" {
		if day, err = tx.Date(o.next); err != nil {
			return banner, err
		}
	}
	notice := sdk.Notice{Key: "finance.client_money.is_even", Values: map[string]any{"amount": tx.Amount(max(o.held, -o.held), o.currency), "spend": tx.Amount(o.toSpend, o.currency), "come": tx.Amount(o.toCome, o.currency), "date": day}}
	switch {
	case o.held > 0 && o.toSpend > 0:
		notice.Key = "finance.client_money.is_theirs_planned"
	case o.held > 0:
		notice.Key = "finance.client_money.is_theirs"
	case o.held < 0 && o.toCome > 0:
		notice.Key = "finance.client_money.is_ours_coming"
	case o.held < 0:
		notice.Key = "finance.client_money.is_ours"
	case o.toSpend > 0:
		notice.Key = "finance.client_money.is_even_planned"
	}
	if banner.Notice = notice; o.held < 0 {
		banner.Tone = sdk.ToneWarning
	}

	return banner, nil
}

// reportTo is a message to the client about their money, for a person to read, copy, and send. It starts where the balance was last
// zero, because what came before is settled.
func reportTo(ctx context.Context, tx sdk.Tx, set categorySet, all []entrusted) (string, error) {
	write := &writer{tx: tx}
	parts := []string{write.text("client_money.report_start", nil)}
	for _, one := range all {
		moves, err := movementsOf(ctx, tx, set, one)
		if err != nil {
			return "", err
		}
		for at, m := range moves {
			if at > 0 && m.left == 0 {
				moves = moves[:at]

				break
			}
		}
		if len(moves) == 0 {
			continue
		}
		slices.Reverse(moves)
		for _, kind := range []string{kindIn, kindOut} {
			lines := []string{write.text("client_money.report_"+kind, nil)}
			if before := moves[0].left - moves[0].amount(); before > 0 && kind == kindIn || before < 0 && kind == kindOut {
				lines = append(lines, write.text("client_money.report_before", map[string]any{"amount": tx.Amount(max(before, -before), one.currency)}))
			}
			for _, m := range moves {
				if m.Kind == kind {
					lines = append(lines, write.text("client_money.report_line", map[string]any{"date": write.date(m.Paid), "title": m.Title, "amount": tx.Amount(m.Amount, m.Currency)}))
				}
			}
			if len(lines) > 1 {
				parts = append(parts, strings.Join(lines, "\n"))
			}
		}
		key := "client_money.report_even"
		if one.held > 0 {
			key = "client_money.report_left"
		} else if one.held < 0 {
			key = "client_money.report_missing"
		}
		parts = append(parts, write.text(key, map[string]any{"amount": tx.Amount(max(one.held, -one.held), one.currency)}))
	}

	return strings.Join(append(parts, write.text("client_money.report_end", nil)), "\n\n"), write.err
}

// moneyOf are the currencies in which a client has money with the agency or, with owes, owes some.
func moneyOf(all []entrusted, owes bool) []entrusted {
	return slices.DeleteFunc(slices.Clone(all), func(one entrusted) bool { return owes && one.held >= 0 || !owes && one.held <= 0 })
}

// amountFields ask how much, starting with everything. Who has money in two currencies says first which one it is.
func amountFields(tx sdk.Tx, some []entrusted) (about sdk.Notice, fields []sdk.Field) {
	whole := func(one entrusted) string { return tx.Amount(max(one.held, -one.held), one.currency) }
	amount := sdk.Field{Name: "amount", Kind: sdk.FieldDecimal, Label: "finance.entry.amount", Required: true, Value: []string{""}, Half: true}
	if len(some) == 1 {
		amount.Unit, amount.Decimals, amount.Value = some[0].currency, sdk.CurrencyPlaces(some[0].currency), []string{sdk.AmountText(max(some[0].held, -some[0].held), some[0].currency)}
	} else {
		choice := sdk.Field{Name: "currency", Kind: sdk.FieldSelect, Label: "finance.entry.currency", Required: true, Value: []string{""}, Half: true, Options: []sdk.Option{{Label: "finance.entry.choose"}}}
		for _, one := range some {
			choice.Options = append(choice.Options, sdk.Option{Value: one.currency, Text: one.currency})
			amount.Decimals = max(amount.Decimals, sdk.CurrencyPlaces(one.currency))
		}
		fields = append(fields, choice)
	}
	texts := []string{}
	for _, one := range some {
		texts = append(texts, whole(one))
	}

	return sdk.Notice{Key: "finance.client_money.there_is", Values: map[string]any{"amount": strings.Join(texts, ", ")}}, append(fields, amount)
}

// amountOf reads what somebody answered, which is never more than there is.
func amountOf(tx sdk.Tx, some []entrusted, values sdk.Values) (entrusted, int64, error) {
	at := 0
	if values.Has("currency") {
		at = slices.IndexFunc(some, func(one entrusted) bool { return one.currency == values.Get("currency") })
	}
	if at < 0 || at >= len(some) {
		return entrusted{}, 0, sdk.ErrNotFound
	}
	amount, err := amountIn("amount", values.Get("amount"), account{Currency: some[at].currency})
	if most := max(some[at].held, -some[at].held); err == nil && amount > most {
		err = &sdk.FieldError{Field: "amount", Key: "finance.errors.more_than_there_is", Values: map[string]any{"amount": tx.Amount(most, some[at].currency)}}
	}

	return some[at], amount, err
}

// lockMoney holds the money of a client until the transaction ends, so that two people do not give the same amount back.
func lockMoney(ctx context.Context, tx sdk.Tx, client string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mod_finance.client_money:' || core.rls_tenant_id()::text || $1, 0))`, client)

	return err
}

// latestOf is the newest entry of the money of a client in a currency. Its category goes on in what comes after it.
func latestOf(ctx context.Context, tx sdk.Tx, set categorySet, one entrusted) (entry, error) {
	moves, err := movementsOf(ctx, tx, set, one)
	if err != nil || len(moves) == 0 {
		return entry{}, cmp.Or(err, sdk.ErrNotFound)
	}

	return moves[0].entry, nil
}

// givingBack registers the money that went back to the client. The profit does not change, and the system sends nothing.
func givingBack() sdk.Ask {
	return sdk.Ask{
		Name: "give_back", Permission: write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			_, all, err := entrustedOf(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			some := moneyOf(all, false)
			if len(some) == 0 {
				return nil, sdk.ErrNotFound
			}
			accounts, err := accountsOf(ctx, tx)
			if err != nil {
				return nil, err
			}
			today, err := tx.Today(ctx)
			if err != nil {
				return nil, err
			}
			about, fields := amountFields(tx, some)
			from := sdk.Field{Name: "account", Kind: sdk.FieldSelect, Label: "finance.entry.account_from", Required: true, Options: []sdk.Option{{Label: "finance.entry.choose"}}, Value: []string{""}, Half: true}
			for _, a := range accounts.banks() {
				if a.State == stateActive && slices.ContainsFunc(some, func(one entrusted) bool { return one.currency == a.Currency }) {
					from.Options = append(from.Options, sdk.Option{Value: a.ID, Text: a.Name})
				}
			}
			if len(from.Options) == 2 {
				from.Value[0] = from.Options[1].Value
			}

			return &sdk.AskForm{
				About:  []sdk.Notice{about, {Key: "finance.client_money.give_back_help"}},
				Fields: append(fields, from, sdk.Field{Name: "day", Kind: sdk.FieldDate, Label: "finance.entry.paid_on", Required: true, Value: []string{today}, Half: true}),
			}, nil
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
			if err := lockMoney(ctx, tx, id); err != nil {
				return nil, err
			}
			set, all, err := entrustedOf(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			one, amount, err := amountOf(tx, moneyOf(all, false), values)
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
			if values.Get("day") > today {
				return nil, &sdk.FieldError{Field: "day", Key: "finance.errors.paid_later"}
			}
			from := accounts.find(values.Get("account"))
			if from.Currency != one.currency {
				return nil, &sdk.FieldError{Field: "account", Key: "finance.errors.other_currency"}
			}
			last, err := latestOf(ctx, tx, set, one)
			if err != nil {
				return nil, err
			}
			title, err := tx.Text("finance.client_money.given_back", nil)
			if err != nil {
				return nil, err
			}

			return nil, entry{
				ID: sdk.NewID(), Kind: kindOut, Title: title, AccountID: from.ID, Currency: one.currency, Amount: amount, CategoryID: last.CategoryID, ClientID: id,
				Paid: values.Get("day"), Belongs: monthOf(values.Get("day")), NoReceipt: true,
			}.insert(ctx, tx)
		},
	}
}

// swapping makes the money of a client change of owner, without leaving any account. With kindIn, what is left becomes revenue of
// the agency. With kindOut, what the agency paid for the client becomes an expense of its own.
func swapping(name, kind string) sdk.Ask {
	owes := kind == kindOut
	// Of the categories of the agency, only those that say what it was: no salary, no tax.
	options := func(tx sdk.Tx, set categorySet) []sdk.Option {
		return slices.DeleteFunc(set.options(tx, kind, ""), func(one sdk.Option) bool {
			c, _ := set.find(one.Value)

			return c.part == partOutside || c.part == partTeam || c.part == partTax || c.part == partGain
		})
	}

	return sdk.Ask{
		Name: name, Permission: write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			set, all, err := entrustedOf(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			some := moneyOf(all, owes)
			if len(some) == 0 {
				return nil, sdk.ErrNotFound
			}
			today, err := tx.Today(ctx)
			if err != nil {
				return nil, err
			}
			about, fields := amountFields(tx, some)
			month := map[string]any{"month": monthName(tx, today)}
			help, why, hint := sdk.Notice{Key: "finance.client_money.keep_help", Values: month}, "finance.client_money.keep_why", "finance.client_money.keep_why_help"
			if owes {
				about.Key = "finance.client_money.there_lacks"
				help, why, hint = sdk.Notice{Key: "finance.client_money.absorb_help", Values: month}, "finance.client_money.absorb_why", "finance.client_money.absorb_why_help"
			}

			return &sdk.AskForm{About: []sdk.Notice{about, help}, Fields: append(fields,
				sdk.Field{Name: "category", Kind: sdk.FieldSelect, Label: "finance.entry.category", Required: true, Options: append([]sdk.Option{{Label: "finance.entry.choose"}}, options(tx, set)...), Value: []string{""}, Half: true},
				sdk.Field{Name: "why", Kind: sdk.FieldText, Label: why, Hint: hint, Required: true, Max: maxReason, Value: []string{""}})}, nil
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
			if err := lockCategories(ctx, tx, false); err != nil {
				return nil, err
			}
			if err := lockMoney(ctx, tx, id); err != nil {
				return nil, err
			}
			set, all, err := entrustedOf(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			one, amount, err := amountOf(tx, moneyOf(all, owes), values)
			if err != nil {
				return nil, err
			}
			last, err := latestOf(ctx, tx, set, one)
			if err != nil {
				return nil, err
			}

			return nil, one.swap(ctx, tx, last, kind, amount, values.Get("category"), values.Get("why"))
		},
	}
}

// swap writes the two entries of a change of owner: one on the side of the client, and the other on that of the agency.
func (o entrusted) swap(ctx context.Context, tx sdk.Tx, last entry, kind string, amount int64, category, why string) error {
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return err
	}
	where := accounts.find(last.AccountID)
	if where.isCard() || where.State != stateActive { // Both are of the same account, so which one does not matter.
		banks := accounts.banks()
		at := slices.IndexFunc(banks, func(a account) bool { return a.State == stateActive && a.Currency == o.currency })
		if at < 0 {
			return &sdk.FieldError{Field: "amount", Key: "finance.errors.no_account_in", Values: map[string]any{"currency": o.currency}}
		}
		where = banks[at]
	}
	title, theirs := "finance.client_money.kept", kindOut
	if kind == kindOut {
		title, theirs = "finance.client_money.absorbed", kindIn
	}
	text, err := tx.Text(title, nil)
	if err != nil {
		return err
	}
	half := entry{
		Title: text, Note: "<p>" + html.EscapeString(why) + "</p>", AccountID: where.ID, Currency: o.currency, Amount: amount, ClientID: o.client, Paid: today, Belongs: monthOf(today),
		SwapID: sdk.NewID(),
	}
	if err := half.elsewhere(ctx, tx); err != nil {
		return err
	}
	half.ID, half.Kind, half.CategoryID, half.NoReceipt = sdk.NewID(), theirs, last.CategoryID, theirs == kindOut
	if err := half.insert(ctx, tx); err != nil {
		return err
	}
	half.ID, half.Kind, half.CategoryID, half.NoReceipt = sdk.NewID(), kind, category, kind == kindOut

	return half.insert(ctx, tx)
}

// takeBack deletes both halves of a change of owner, because one alone would invent money.
func (e entry) takeBack(ctx context.Context, tx sdk.Tx) error {
	if err := lockMoney(ctx, tx, e.ClientID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `DELETE FROM mod_finance.entries WHERE tenant_id = core.rls_tenant_id() AND swap_id = $1::uuid RETURNING id::text`, e.SwapID)
	ids, err := sdk.Collect(rows, err, scanID)
	if err != nil {
		return err
	}

	return tx.Forget(ctx, entryKind, ids...)
}

// clientBanner says, on the page of an expense of a client that waits, whether their money is there.
func (e entry) clientBanner(ctx context.Context, tx sdk.Tx, set categorySet, record *sdk.Record) error {
	if !e.ofClient(set) || !sees(tx) {
		return nil
	}
	record.Turns = append(record.Turns, sdk.Turn{Kind: moneyKind, ID: e.ClientID, Label: "finance.client_money.open"})
	if e.Kind != kindOut || e.Paid != "" {
		return nil
	}
	all, err := entrustedTo(ctx, tx, set, e.ClientID)
	if err != nil {
		return err
	}
	held := int64(0)
	for _, one := range all {
		if one.currency == e.Currency {
			held = one.held
		}
	}
	after := held - e.Amount
	note := sdk.Note{Notice: sdk.Notice{Key: "finance.client_money.enough", Values: map[string]any{"amount": tx.Amount(max(held, 0), e.Currency), "left": tx.Amount(after, e.Currency)}}}
	if after < 0 {
		note.Key, note.Tone, note.Values["left"] = "finance.client_money.not_enough", sdk.ToneWarning, tx.Amount(min(-after, e.Amount), e.Currency)
	}
	record.Banners = append(record.Banners, sdk.Banner{Note: note})

	return nil
}

// whoseField is the first question about what there is to pay. What is of a client is no expense of the agency.
func (e entry) whoseField(set categorySet) sdk.Field {
	whose := whoseAgency
	if e.ClientID != "" && len(set.passing()) > 0 {
		whose = whoseClient
	}

	return sdk.Field{Name: "whose", Kind: sdk.FieldSelect, Label: "finance.entry.whose", Hint: "finance.entry.whose_help", Required: true, Value: []string{whose}, Options: []sdk.Option{
		{Value: whoseAgency, Label: "finance.entry.whose_agency"}, {Value: whoseClient, Label: "finance.entry.whose_client"},
	}}
}

// theirFields ask for which client it is, and what for.
func (e entry) theirFields(set categorySet, clients []sdk.Option) []sdk.Field {
	options, what := slices.Clone(clients), set.ofClients("")
	options[0] = sdk.Option{Label: "finance.entry.choose"}
	first := ""
	if len(what) > 0 {
		first = what[0].Value
	}

	return []sdk.Field{
		{Name: "client_theirs", Kind: sdk.FieldSelect, Label: "finance.entry.client", Required: true, Options: options, Value: []string{e.ClientID}, Half: true, When: "whose", Is: []string{whoseClient}},
		{Name: "category_theirs", Kind: sdk.FieldSelect, Label: "finance.entry.category", Required: true, Options: what, Value: []string{first}, Half: true, When: "whose", Is: []string{whoseClient}},
	}
}

func (e entry) receiptOnField() sdk.Field {
	return sdk.Field{Name: "receipt_on", Kind: sdk.FieldSelect, Label: "finance.entry.receipt_on", Hint: "finance.entry.receipt_on_help", Value: []string{e.ReceiptOn}, Half: true, Options: []sdk.Option{
		{Label: "finance.entry.receipt_on_unknown"}, {Value: whoseClient, Label: receiptNames[whoseClient]}, {Value: whoseAgency, Label: receiptNames[whoseAgency]},
	}}
}
