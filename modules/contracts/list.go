package contracts

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The lists of contracts.
const (
	tabAll     = "all"
	tabMine    = "mine"
	tabWaiting = "waiting"
)

// isWaiting has who refused too: both wait for the team.
const isWaiting = `c.state IN ('waiting', 'refused')`

const isMine = `c.owner_id = core.rls_membership_id()`

func around(q sdk.ListQuery) *sdk.Where {
	where := sdk.NewWhere()
	if client := q.With["client"]; client != "" {
		where.And(`c.client_id = ?::uuid`, client)
	}

	return where
}

func tabOf(q sdk.ListQuery) string {
	if q.Tab == tabMine || q.Tab == tabWaiting {
		return q.Tab
	}

	return tabAll
}

// tabsOf counts each list.
func tabsOf(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) ([]sdk.Tab, error) {
	where := around(q)
	var all, mine, waits int
	err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE `+isMine+`), count(*) FILTER (WHERE `+isWaiting+`) FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&all, &mine, &waits)

	return []sdk.Tab{{Name: tabAll, Label: "contracts.tab.all", Count: &all}, {Name: tabMine, Label: "contracts.tab.mine", Count: &mine}, {Name: tabWaiting, Label: "contracts.tab.waiting", Count: &waits}}, err
}

// which has the conditions of a list of contracts. None of them is about a value, because finding one by it says it.
func which(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.Where, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	where := around(q)
	switch tabOf(q) {
	case tabMine:
		where.And(isMine)
	case tabWaiting:
		where.And(isWaiting)
	}
	for name, column := range map[string]string{
		"client": "c.client_id::text", "type": "c.type_id", "owner": "c.owner_id::text", "company": "COALESCE(c.company_id::text, '')",
	} {
		if chosen := q.Chosen(name); len(chosen) > 0 {
			where.And(column+` = ANY(?::text[])`, chosen)
		}
	}
	if chosen := q.Chosen("situation"); len(chosen) > 0 {
		inSituation(where, today, chosen)
	}
	if sees(tx) && len(q.Chosen("adjust")) > 0 {
		where.And(`c.adjust_on <= ?::date`, sdk.AddDays(today, soon))
	}
	if chosen := q.Chosen("currency"); sees(tx) && len(chosen) > 0 {
		where.And(`c.currency::text = ANY(?::text[])`, chosen)
	}
	where.Day("c.starts_on", sdk.DayChoice(q.Filters["start"]), today, "TRUE")
	where.Day("c.ends_on", sdk.DayChoice(q.Filters["end"]), today, "TRUE")
	where.Narrow(q, "c.id", "")
	if search := strings.TrimSpace(q.Search); search != "" {
		clients, err := tx.FindClients(ctx, search)
		if err != nil {
			return nil, err
		}
		where.And(`c.client_id = ANY(?::uuid[]) OR `+sdk.InName(nameOf), clients, sdk.Words(search))
	}

	return where, nil
}

const nameOf = "c.title || ' ' || c.code"

func matching(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
	where, err := which(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT c.id::text FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id()`+where.String()+` ORDER BY c.id DESC LIMIT `+where.Arg(limit), where.Args...)

	return sdk.Collect(rows, err, scanID)
}

func list(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{Tab: tabOf(q), Columns: []sdk.Column{{Label: "contracts.contract.situation"}}, Rows: []sdk.Row{}, Empty: "contracts.contract.none", Hint: "contracts.contract.none_help"}
	if sees(tx) {
		page.Columns = append(page.Columns, sdk.Column{Label: "contracts.contract.value"})
	}
	page.Columns = append(page.Columns, sdk.Column{Label: "contracts.contract.term"}, sdk.Column{Label: "contracts.contract.owner", Wide: true})
	if q.Search != "" || len(q.Filters) > 0 || page.Tab != tabAll {
		page.Empty, page.Hint = "contracts.contract.no_match", ""
	}
	var err error
	if page.Tabs, err = tabsOf(ctx, tx, q); err != nil {
		return nil, err
	}
	where, err := which(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	if q.After != "" {
		where.And(`c.id < ?::uuid`, q.After)
	}
	rows, err := tx.Query(ctx, selectContracts+where.String()+` ORDER BY c.id DESC LIMIT `+where.Arg(sdk.PageSize+1), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}
	l, err := lookUp(ctx, tx, found...)
	if err != nil {
		return nil, err
	}
	if err := load(ctx, tx, found, l.sees); err != nil {
		return nil, err
	}
	if page.Filters, err = filters(ctx, tx, q, l); err != nil {
		return nil, err
	}
	for _, c := range found {
		row := sdk.Row{ID: c.ID, Title: c.Title, Code: c.Code, Cells: []sdk.Cell{c.situationCell(l.today)}, Stays: c.stays() != ""}
		if l.sees {
			worth := sdk.NoValue("contracts.contract.no_value")
			if parts := c.worth(l.today); len(parts) > 0 {
				worth = sdk.WorthCell(parts)
			}
			row.Cells = append(row.Cells, worth)
		}
		row.Cells = append(row.Cells, sdk.PeriodCell(c.Start, c.End), sdk.PersonCell(l.people[c.OwnerID]))
		if q.With["client"] == "" {
			client := sdk.ClientCell(l.clients[c.ClientID])
			row.For = &client
		}
		if t := l.types.find(c.TypeID); t != nil {
			if row.Within, err = t.called(tx); err != nil {
				return nil, err
			}
		}
		page.Rows = append(page.Rows, row)
	}

	return page, nil
}

func filters(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, l lookup) ([]sdk.Filter, error) {
	ids := func(column string) ([]string, error) {
		rows, err := tx.Query(ctx, `SELECT DISTINCT `+column+`::text FROM mod_contracts.contracts WHERE tenant_id = core.rls_tenant_id()`)

		return sdk.Collect(rows, err, scanID)
	}
	byText := func(a, b sdk.Option) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text)), strings.Compare(a.Value, b.Value))
	}
	all := []sdk.Filter{}
	if q.With["client"] == "" {
		some, err := ids("client_id")
		if err != nil {
			return nil, err
		}
		known, err := tx.ClientsByID(ctx, some...)
		if err != nil {
			return nil, err
		}
		clients := []sdk.Option{}
		for _, one := range known {
			clients = append(clients, sdk.ClientOption(one))
		}
		slices.SortFunc(clients, byText)
		all = append(all, sdk.Filter{Name: "client", Label: "contracts.contract.client", Options: clients, Value: q.Chosen("client")})
	}
	types := l.types.options("")[1:]
	for _, t := range l.types {
		if t.off {
			types = append(types, sdk.Option{Value: t.id, Text: t.name, Label: t.label()})
		}
	}
	money := []sdk.Option{}
	if l.sees { // Which one says something about the values.
		used, err := ids("currency")
		if err != nil {
			return nil, err
		}
		for _, one := range used {
			money = append(money, sdk.Option{Value: one, Text: one, As: "currency"})
		}
	}
	where := []sdk.Option{}
	for _, one := range situations {
		where = append(where, sdk.Option{Value: one, Label: "contracts.situation." + one})
	}
	all = append(all, sdk.Filter{Name: "situation", Label: "contracts.contract.situation", Options: where, Value: q.Chosen("situation")})
	if l.sees {
		all = append(all, sdk.Filter{Name: "adjust", Label: "contracts.contract.adjust", Options: []sdk.Option{{Value: "due", Label: "contracts.adjust.due"}}, Value: q.Chosen("adjust")})
	}
	if len(money) > 1 || len(q.Chosen("currency")) > 0 {
		all = append(all, sdk.Filter{Name: "currency", Label: "contracts.contract.currency", Options: money, Value: q.Chosen("currency")})
	}
	all = append(all, sdk.Filter{Name: "type", Label: "contracts.contract.type", Options: types, Value: q.Chosen("type")})
	some, err := ids("owner_id")
	if err != nil {
		return nil, err
	}
	known, err := tx.People(ctx, some...)
	if err != nil {
		return nil, err
	}
	owners := []sdk.Option{}
	for _, one := range known {
		owners = append(owners, sdk.PersonOption(one))
	}
	slices.SortFunc(owners, byText)
	all = append(all, sdk.Filter{Name: "owner", Label: "contracts.contract.owner", Options: owners, Value: q.Chosen("owner")})
	if len(l.companies) > 1 {
		companies := []sdk.Option{}
		for _, one := range l.companies {
			companies = append(companies, sdk.Option{Value: one.ID, Text: one.Name})
		}
		all = append(all, sdk.Filter{Name: "company", Label: "contracts.contract.company", Options: companies, Value: q.Chosen("company")})
	}
	for _, one := range []sdk.Filter{
		{Name: "start", Label: "contracts.contract.start", Dates: true, Options: []sdk.Option{}},
		{Name: "end", Label: "contracts.contract.end", Dates: true, None: "contracts.contract.no_end", Options: []sdk.Option{}},
	} {
		if choice := sdk.DayChoice(q.Filters[one.Name]); choice != "" {
			one.Value = []string{choice}
		}
		all = append(all, one)
	}

	return all, nil
}

// search finds contracts from any page. What it returns has to be in the list too.
func search(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	clients, err := tx.FindClients(ctx, q.Text)
	if err != nil {
		return nil, err
	}
	where := sdk.NewWhere()
	where.And(`c.client_id = ANY(?::uuid[]) OR `+sdk.InName(nameOf), clients, q.Words())
	result := &sdk.SearchResult{Hits: []sdk.Hit{}, Tab: tabAll}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+selectContracts+where.String()+`) found`, where.Args...).Scan(&result.Total); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectContracts+where.String()+` ORDER BY c.id DESC LIMIT `+where.Arg(q.Limit), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if result.Total <= q.Limit {
		result.Total = 0 // The page already has them all.
	}
	l, err := lookUp(ctx, tx, found...)
	for _, c := range found {
		result.Hits = append(result.Hits, sdk.Hit{ID: c.ID, Title: c.Title, Code: c.Code, About: []string{l.clients[c.ClientID].Name}})
	}

	return result, err
}
