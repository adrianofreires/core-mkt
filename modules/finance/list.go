package finance

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The lists of entries.
const (
	tabAll  = "all"
	tabOpen = "open"
	tabPaid = "paid"
)

func tabOf(q sdk.ListQuery) string {
	if q.Tab == tabOpen || q.Tab == tabPaid {
		return q.Tab
	}

	return tabAll
}

// around are the entries that a page may show: those of its client or of its account, and none that the person may not know.
func around(tx sdk.Tx, q sdk.ListQuery, set categorySet) *sdk.Where {
	where := hiding(tx, set)
	if q.List == payables {
		where.And(isPayable)
	}
	if client := q.With["client"]; client != "" {
		where.And(`e.client_id = ?::uuid`, client)
	}
	if account := q.With["account"]; account != "" {
		where.And(`e.account_id = ?::uuid OR e.to_account_id = ?::uuid`, account, account)
	}

	if bill := q.With["bill"]; bill != "" {
		where.And(`e.id IN (SELECT c.entry_id FROM mod_finance.charges c WHERE c.tenant_id = core.rls_tenant_id() AND c.bill_id = ?::uuid)`, bill)
	}

	return where
}

// which has the conditions of a list of entries.
func which(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, set categorySet) (*sdk.Where, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	where := around(tx, q, set)
	tab := tabOf(q)
	if q.List == payables {
		tab = ""
		duesIn(where, q, set, today)
	}
	switch tab {
	case tabOpen:
		where.And(`e.paid_on IS NULL`)
	case tabPaid:
		where.And(`e.paid_on IS NOT NULL`)
	}
	for name, column := range map[string]string{"kind": "e.kind", "category": "e.category_id", "client": "e.client_id::text"} {
		if chosen := q.Chosen(name); len(chosen) > 0 {
			where.And(column+` = ANY(?::text[])`, chosen)
		}
	}
	if chosen := q.Chosen("account"); len(chosen) > 0 {
		where.And(`e.account_id::text = ANY(?::text[]) OR e.to_account_id::text = ANY(?::text[])`, chosen, chosen)
	}
	if chosen := q.Chosen("currency"); len(chosen) > 0 {
		where.And(`e.currency::text = ANY(?::text[]) OR e.to_currency::text = ANY(?::text[])`, chosen, chosen)
	}
	if chosen := q.Chosen("area"); len(chosen) > 0 {
		where.And(`COALESCE(e.area_id::text, CASE WHEN e.kind = 'out' THEN '`+noArea+`' END) = ANY(?::text[])`, chosen)
	}
	if slices.Contains(q.Chosen("repeat"), "yes") { // Each expense once, and not each of its months.
		where.And(`e.id IN (SELECT r.entry_id FROM mod_finance.repeats r WHERE r.tenant_id = core.rls_tenant_id() AND r.born_on IS NOT NULL)`)
	}
	where.Day("e.day", sdk.DayChoice(q.Filters["day"]), today, "e.paid_on IS NULL")
	// The money of a purchase with a card moves when somebody pays each bill.
	if choice := sdk.DayChoice(q.Filters["money"]); choice != "" {
		if from, to := span(choice, today); from == "" {
			where.And(`FALSE`)
		} else {
			where.And(`e.parts IS NULL AND e.paid_on BETWEEN ?::date AND ?::date OR EXISTS (
				SELECT 1 FROM mod_finance.charges c JOIN mod_finance.entries b ON b.tenant_id = c.tenant_id AND b.id = c.bill_id
				WHERE c.tenant_id = e.tenant_id AND c.entry_id = e.id AND b.paid_on BETWEEN ?::date AND ?::date)`, from, to, from, to)
		}
	}
	where.Day("e.belongs_on", sdk.DayChoice(q.Filters["belongs"]), today, "FALSE")
	where.Narrow(q, "e.id", "")
	if search := strings.TrimSpace(q.Search); search != "" {
		clients, err := tx.FindClients(ctx, search)
		if err != nil {
			return nil, err
		}
		where.And(`e.client_id = ANY(?::uuid[]) OR `+sdk.InName("e.title || ' ' || e.supplier"), clients, sdk.Words(search))
	}

	return where, nil
}

func scanID(row sdk.Scanner, id *string) error { return row.Scan(id) }

func matching(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	where, err := which(ctx, tx, q, set)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT e.id::text FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+where.String()+` ORDER BY e.day DESC, e.id DESC LIMIT `+where.Arg(limit), where.Args...)

	return sdk.Collect(rows, err, scanID)
}

func list(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	if q.List == payables {
		return listPayables(ctx, tx, q)
	}
	page := &sdk.List{
		Tab: tabOf(q), Rows: []sdk.Row{}, Empty: "finance.entry.none", Hint: "finance.entry.none_help",
		Columns: []sdk.Column{{Label: "finance.entry.amount"}, {Label: "finance.entry.day"}, {Label: "finance.entry.situation", Wide: true}},
	}
	if q.With["account"] == "" {
		page.Columns = append(page.Columns, sdk.Column{Label: "finance.entry.account", Wide: true})
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	if q.Search != "" || len(q.Filters) > 0 || page.Tab != tabAll {
		page.Empty, page.Hint = "finance.entry.no_match", ""
	} else if len(accounts) == 0 {
		page.Hint = "finance.entry.no_accounts"
	}
	some := around(tx, q, set)
	var all, open, paid int
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE e.paid_on IS NULL), count(*) FILTER (WHERE e.paid_on IS NOT NULL) FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+some.String(), some.Args...).Scan(&all, &open, &paid); err != nil {
		return nil, err
	}
	page.Tabs = []sdk.Tab{{Name: tabAll, Label: "finance.tab.all", Count: &all}, {Name: tabOpen, Label: "finance.tab.open", Count: &open}, {Name: tabPaid, Label: "finance.tab.paid", Count: &paid}}

	where, err := which(ctx, tx, q, set)
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	// What waits starts with what is due first, and everything else with the newest.
	order, after := ` ORDER BY e.day DESC, e.id DESC LIMIT `, "<"
	if page.Tab == tabOpen {
		order, after = ` ORDER BY e.day, e.id LIMIT `, ">"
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
	clients, err := tx.ClientsByID(ctx, clientsIn(found)...)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	if len(found) > 0 {
		page.Hint = ""
	}
	parts := map[string]charge{}
	if bill := q.With["bill"]; bill != "" {
		if parts, err = chargesIn(ctx, tx, bill); err != nil {
			return nil, err
		}
	}
	areas, err := areasOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, e := range found {
		row, err := e.row(tx, q.With, today, set, accounts)
		if err != nil {
			return nil, err
		}
		if e.Kind == kindOut && areas.used() {
			row.State = stateSpent
		}
		if part, ok := parts[e.ID]; ok { // Only what this bill has of it.
			row.Cells[0] = sdk.MoneyCell(-part.amount, e.Currency)
			if e.Parts > 1 {
				if row.Within, err = tx.Text("finance.entry.part_of", map[string]any{"category": row.Within, "part": part.part, "count": e.Parts}); err != nil {
					return nil, err
				}
			}
		}
		if e.ClientID != "" && q.With["client"] == "" {
			client := sdk.ClientCell(clients[e.ClientID])
			row.For = &client
		}
		page.Rows = append(page.Rows, row)
	}

	return page, nil
}

func clientsIn(all []entry) []string {
	ids := []string{}
	for _, e := range all {
		if e.ClientID != "" {
			ids = append(ids, e.ClientID)
		}
	}

	return ids
}

func (e entry) row(tx sdk.Tx, with map[string]string, today string, set categorySet, accounts accountSet) (row sdk.Row, err error) {
	where := accounts.find(e.AccountID).Name
	if e.Kind == kindMove {
		if where, err = tx.Text("finance.entry.from_to", map[string]any{"from": where, "to": accounts.find(e.ToAccountID).Name}); err != nil {
			return row, err
		}
	}
	row = sdk.Row{ID: e.ID, Title: e.Title, Stays: e.InvoiceID != "", Cells: []sdk.Cell{e.worth(with["account"]), dueCell(e, today), sdk.LabelCell("finance.entry.is_" + e.situation())}}
	if with["account"] == "" {
		row.Cells = append(row.Cells, sdk.TextCell(where))
	} else if e.Kind == kindMove { // The page already says the account, but not the other one.
		row.Within = where
	}
	if c, known := set.find(e.CategoryID); known {
		row.Within, err = c.called(tx)
	}

	return row, err
}

// dueCell says how late an entry is, or how many days are left. What somebody paid is only its date.
func dueCell(e entry, today string) sdk.Cell {
	if e.Paid != "" {
		return sdk.DateCell(e.Paid)
	}
	from, _ := time.Parse(time.DateOnly, today)
	to, _ := time.Parse(time.DateOnly, e.Due) // PostgreSQL wrote both.
	left := int(to.Sub(from).Hours() / 24)

	return sdk.DueCell(e.Due, &left)
}

// filters offer only what the entries that the person sees have.
func filters(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, set categorySet, accounts accountSet) ([]sdk.Filter, error) {
	some := around(tx, q, set)
	var ofClients, ofCategories, ofAccounts, ofAreas, currencies []string
	for column, into := range map[string]*[]string{
		"e.client_id::text": &ofClients, "e.category_id": &ofCategories, "e.area_id::text": &ofAreas, "UNNEST(ARRAY[e.account_id, e.to_account_id])::text": &ofAccounts, "UNNEST(ARRAY[e.currency, e.to_currency])::text": &currencies,
	} {
		rows, err := tx.Query(ctx, `SELECT v FROM (SELECT DISTINCT `+column+` AS v FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+some.String()+`) f WHERE v IS NOT NULL ORDER BY v`, some.Args...)
		if *into, err = sdk.Collect(rows, err, scanID); err != nil {
			return nil, err
		}
	}

	all := []sdk.Filter{{Name: "kind", Label: "finance.entry.kind", Value: q.Chosen("kind"), Options: []sdk.Option{
		{Value: kindIn, Label: "finance.entry.kind_in"}, {Value: kindOut, Label: "finance.entry.kind_out"}, {Value: kindMove, Label: "finance.entry.kind_move"},
	}}}
	categories := []sdk.Option{}
	for _, part := range parts {
		for _, c := range set {
			if c.part == part && slices.Contains(ofCategories, c.id) {
				categories = append(categories, sdk.Option{Value: c.id, Text: c.name, Label: c.label(), Group: "finance.part." + part})
			}
		}
	}
	all = append(all, sdk.Filter{Name: "category", Label: "finance.entry.category", Options: categories, Value: q.Chosen("category")})
	if q.With["account"] == "" {
		options := []sdk.Option{}
		for _, a := range accounts {
			if slices.Contains(ofAccounts, a.ID) {
				options = append(options, sdk.Option{Value: a.ID, Text: a.Name})
			}
		}
		all = append(all, sdk.Filter{Name: "account", Label: "finance.entry.account", Options: options, Value: q.Chosen("account")})
	}
	if q.With["client"] == "" {
		one, err := clientFilter(ctx, tx, q, ofClients)
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	areas, err := areasOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	if areas.used() || len(ofAreas) > 0 || len(q.Chosen("area")) > 0 {
		options := []sdk.Option{{Value: noArea, Label: "finance.entry.no_area"}}
		for _, a := range areas {
			if slices.Contains(ofAreas, a.id) {
				options = append(options, sdk.Option{Value: a.id, Text: a.name})
			}
		}
		all = append(all, sdk.Filter{Name: "area", Label: "finance.entry.area", Options: options, Value: q.Chosen("area")})
	}
	all = append(all, sdk.Filter{Name: "repeat", Label: "finance.entry.repeat_filter", Options: []sdk.Option{{Value: "yes", Label: "finance.entry.repeat_only"}}, Value: q.Chosen("repeat")})
	if len(currencies) > 1 || len(q.Chosen("currency")) > 0 {
		all = append(all, currencyFilter(q, currencies))
	}
	for _, one := range []sdk.Filter{
		{Name: "day", Label: "finance.entry.day", Dates: true, Late: true, Options: []sdk.Option{}},
		{Name: "belongs", Label: "finance.entry.belongs", Dates: true, Options: []sdk.Option{}},
	} {
		if choice := sdk.DayChoice(q.Filters[one.Name]); choice != "" {
			one.Value = []string{choice}
		}
		all = append(all, one)
	}

	if len(accounts.cards()) > 0 {
		one := sdk.Filter{Name: "money", Label: "finance.entry.money", Dates: true, Options: []sdk.Option{}}
		if choice := sdk.DayChoice(q.Filters["money"]); choice != "" {
			one.Value = []string{choice}
		}
		all = append(all, one)
	}

	return all, nil
}

func clientFilter(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, ids []string) (sdk.Filter, error) {
	known, err := tx.ClientsByID(ctx, ids...)
	options := []sdk.Option{}
	for _, one := range known {
		options = append(options, sdk.ClientOption(one))
	}
	slices.SortFunc(options, func(a, b sdk.Option) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text)), strings.Compare(a.Value, b.Value))
	})

	return sdk.Filter{Name: "client", Label: "finance.entry.client", Options: options, Value: q.Chosen("client")}, err
}

func currencyFilter(q sdk.ListQuery, codes []string) sdk.Filter {
	options := []sdk.Option{}
	for _, one := range codes {
		options = append(options, sdk.Option{Value: one, Text: one, As: "currency"})
	}

	return sdk.Filter{Name: "currency", Label: "finance.entry.currency", Options: options, Value: q.Chosen("currency")}
}

// search finds entries from any page. What it returns has to be in the list too.
func search(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	clients, err := tx.FindClients(ctx, q.Text)
	if err != nil {
		return nil, err
	}
	where := hiding(tx, set)
	where.And(`e.client_id = ANY(?::uuid[]) OR `+sdk.InName("e.title || ' ' || e.supplier"), clients, q.Words())
	result := &sdk.SearchResult{Hits: []sdk.Hit{}, Tab: tabAll}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&result.Total); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectEntries+where.String()+` ORDER BY e.day DESC, e.id DESC LIMIT `+where.Arg(q.Limit), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if result.Total <= q.Limit {
		result.Total = 0 // The page already has them all.
	}
	known, err := tx.ClientsByID(ctx, clientsIn(found)...)
	if err != nil {
		return nil, err
	}
	for _, e := range found {
		day, err := tx.Date(e.day())
		if err != nil {
			return nil, err
		}
		about := []string{day, tx.Amount(e.Amount, e.Currency)}
		if e.ClientID != "" {
			about = append(about, known[e.ClientID].Name)
		}
		result.Hits = append(result.Hits, sdk.Hit{ID: e.ID, Title: e.Title, About: about})
	}

	return result, nil
}
