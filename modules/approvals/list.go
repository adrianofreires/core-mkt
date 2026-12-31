package approvals

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The lists of pieces.
const (
	tabWaiting = "waiting"
	tabOpen    = "open"
	tabClient  = "client"
	tabAll     = "all"
)

const (
	orderOfPieces = ` ORDER BY COALESCE(p.due_on, DATE 'infinity'), p.id`
	isRunning     = `p.state NOT IN ('approved', 'client', 'client_approved') AND p.archived_at IS NULL`
	isWithClient  = `p.state = 'client' AND p.archived_at IS NULL`
	// isToSend is what the team approved and the client has not seen. It is work only for an agency that sends pieces.
	isToSend = `p.state = 'approved' AND p.archived_at IS NULL`
)

// around narrows a list to the page where it is: of a client, or of a record of another module.
func around(q sdk.ListQuery) *sdk.Where {
	where := sdk.NewWhere()
	if client := q.With["client"]; client != "" {
		where.And(`p.client_id = ?::uuid`, client)
	}
	if beside := q.With["beside"]; beside != "" {
		where.And(`p.record_key = ? AND p.record_id = ?::uuid`, q.With["beside_key"], beside)
	}

	return where
}

// tabsOf counts each list. The first one is that of the work of the person, unless it is empty.
func tabsOf(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) ([]sdk.Tab, string, error) {
	where := around(q)
	sends, err := tx.InPortal(ctx, area)
	if err != nil {
		return nil, "", err
	}
	var waits, runs, theirs, all int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE `+isWaiting+`), count(*) FILTER (WHERE `+withTeam(sends)+`), count(*) FILTER (WHERE `+isWithClient+`), count(*) FILTER (WHERE p.archived_at IS NULL)
		FROM mod_approvals.pieces p WHERE p.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&waits, &runs, &theirs, &all); err != nil {
		return nil, "", err
	}
	tabs := []sdk.Tab{
		{Name: tabWaiting, Label: "approvals.tab.waiting", Count: &waits}, {Name: tabOpen, Label: "approvals.tab.open", Count: &runs}, {Name: tabAll, Label: "approvals.tab.all", Count: &all},
	}

	if sends || theirs > 0 {
		tabs = slices.Insert(tabs, 2, sdk.Tab{Name: tabClient, Label: "approvals.tab.client", Count: &theirs})
	}

	return tabs, tabOf(q, waits), nil
}

// withTeam is what the team still has to do something about.
func withTeam(sends bool) string {
	if sends {
		return "((" + isRunning + ") OR (" + isToSend + "))"
	}

	return isRunning
}

func tabOf(q sdk.ListQuery, waits int) string {
	switch {
	case q.Tab == tabWaiting, q.Tab == tabOpen, q.Tab == tabClient, q.Tab == tabAll:
		return q.Tab
	case len(q.With) > 0 || q.Search != "":
		return tabAll
	case waits > 0:
		return tabWaiting
	}

	return tabOpen
}

// which has the conditions of a list of pieces, in one of the tabs.
func which(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, tab string) (*sdk.Where, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	where := around(q)
	switch away := len(q.Chosen("archived")) > 0; {
	case away:
		where.And(`p.archived_at IS NOT NULL`)
	case tab == tabWaiting:
		where.And(isWaiting)
	case tab == tabOpen:
		sends, err := tx.InPortal(ctx, area)
		if err != nil {
			return nil, err
		}
		where.And(withTeam(sends))
	case tab == tabClient:
		where.And(isWithClient)
	default:
		where.And(`p.archived_at IS NULL`)
	}
	for name, column := range map[string]string{"status": "p.state", "client": "p.client_id::text", "channel": "p.channel", "author": "p.author_id::text"} {
		if chosen := q.Chosen(name); len(chosen) > 0 {
			where.And(column+` = ANY(?::text[])`, chosen)
		}
	}
	if chosen := q.Chosen("reviewer"); len(chosen) > 0 {
		where.And(`p.reviewers::text[] && ?::text[]`, chosen)
	}
	where.Day("p.due_on", sdk.DayChoice(q.Filters["due"]), today, isRunning)
	where.Narrow(q, "p.id", "")
	if search := strings.TrimSpace(q.Search); search != "" {
		clients, err := tx.FindClients(ctx, search)
		if err != nil {
			return nil, err
		}
		where.And(`p.client_id = ANY(?::uuid[]) OR `+sdk.InName("p.name"), clients, sdk.Words(search))
	}

	return where, nil
}

func matching(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
	_, tab, err := tabsOf(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	where, err := which(ctx, tx, q, tab)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT p.id::text FROM mod_approvals.pieces p WHERE p.tenant_id = core.rls_tenant_id()`+where.String()+orderOfPieces+` LIMIT `+where.Arg(limit), where.Args...)

	return sdk.Collect(rows, err, scanID)
}

func list(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{
		Columns: []sdk.Column{
			{Label: "approvals.piece.status"}, {Label: "approvals.piece.version", Wide: true, Extra: true}, {Label: "approvals.piece.reviewers", Wide: true}, {Label: "approvals.piece.due"},
		},
		Rows: []sdk.Row{},
	}
	var err error
	if page.Tabs, page.Tab, err = tabsOf(ctx, tx, q); err != nil {
		return nil, err
	}
	where, err := which(ctx, tx, q, page.Tab)
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mod_approvals.pieces p WHERE p.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	if q.After != "" {
		where.And(`(COALESCE(p.due_on, DATE 'infinity'), p.id) > (
			SELECT COALESCE(l.due_on, DATE 'infinity'), l.id FROM mod_approvals.pieces l WHERE l.id = ?::uuid)`, q.After)
	}
	rows, err := tx.Query(ctx, selectPieces+where.String()+orderOfPieces+` LIMIT `+where.Arg(sdk.PageSize+1), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}
	if page.Filters, err = filters(ctx, tx, q); err != nil {
		return nil, err
	}
	page.Empty = emptyText(q, page)
	l, err := lookUp(ctx, tx, found...)
	if err != nil {
		return nil, err
	}
	for _, p := range found {
		row, err := l.row(tx, p, q.With["client"] == "")
		if err != nil {
			return nil, err
		}
		page.Rows = append(page.Rows, row)
	}

	return page, nil
}

func emptyText(q sdk.ListQuery, page *sdk.List) string {
	switch {
	case q.Search != "" || len(q.Filters) > 0:
		return "approvals.piece.no_match"
	case page.Tab == tabWaiting:
		return "approvals.piece.none_waiting"
	case page.Tab == tabClient:
		return "approvals.piece.none_client"
	}

	return "approvals.piece.none"
}

func filters(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) ([]sdk.Filter, error) {
	ids := func(column string) ([]string, error) {
		rows, err := tx.Query(ctx, `SELECT DISTINCT `+column+` FROM mod_approvals.pieces WHERE tenant_id = core.rls_tenant_id()`)

		return sdk.Collect(rows, err, scanID)
	}
	byText := func(a, b sdk.Option) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text)), strings.Compare(a.Value, b.Value))
	}
	people := func(column string) ([]sdk.Option, error) {
		all, err := ids(column)
		if err != nil {
			return nil, err
		}
		known, err := tx.People(ctx, all...)
		options := []sdk.Option{}
		for _, one := range known {
			options = append(options, sdk.PersonOption(one))
		}
		slices.SortFunc(options, byText)

		return options, err
	}
	some, err := ids("client_id::text")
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
	reviewers, err := people("UNNEST(reviewers)::text")
	if err != nil {
		return nil, err
	}
	authors, err := people("author_id::text")
	if err != nil {
		return nil, err
	}
	states := []sdk.Option{}
	for _, one := range statuses {
		states = append(states, sdk.StatusOption(one))
	}
	due := sdk.Filter{Name: "due", Label: "approvals.piece.due", Dates: true, Late: true, None: "approvals.piece.no_due", Options: []sdk.Option{}}
	if choice := sdk.DayChoice(q.Filters["due"]); choice != "" {
		due.Value = []string{choice}
	}
	all := []sdk.Filter{
		{Name: "status", Label: "approvals.piece.status", Options: states, Value: q.Chosen("status")},
		{Name: "client", Label: "approvals.piece.client", Options: clients, Value: q.Chosen("client")},
		{Name: "channel", Label: "approvals.piece.channel", Options: channelOptions(), Value: q.Chosen("channel")},
		{Name: "reviewer", Label: "approvals.piece.reviewers", Options: reviewers, Value: q.Chosen("reviewer")},
		{Name: "author", Label: "approvals.piece.author", Options: authors, Value: q.Chosen("author")},
		due,
		{Name: "archived", Label: "approvals.piece.archive", Options: []sdk.Option{{Value: "yes", Label: "approvals.piece.only_archived", Icon: sdk.IconArchive}}, Value: q.Chosen("archived")},
	}
	if q.With["client"] != "" {
		all = slices.DeleteFunc(all, func(one sdk.Filter) bool { return one.Name == "client" })
	}

	return all, nil
}

// lookup holds what the Core knows about some pieces.
type lookup struct {
	clients map[string]sdk.Client
	people  map[string]sdk.Person
	tasks   map[string]sdk.Other
	today   string
}

func lookUp(ctx context.Context, tx sdk.Tx, pieces ...piece) (l lookup, err error) {
	clients, people, tasks := []string{}, []string{}, []string{}
	for _, p := range pieces {
		clients, people = append(clients, p.ClientID), slices.Concat(people, p.Reviewers, []string{p.AuthorID})
		if p.TaskID != "" {
			tasks = append(tasks, p.TaskID)
		}
	}
	if l.clients, err = tx.ClientsByID(ctx, clients...); err != nil {
		return l, err
	}
	if l.people, err = tx.People(ctx, people...); err != nil {
		return l, err
	}
	if l.tasks, err = tx.Others(ctx, taskKey, tasks...); err != nil {
		return l, err
	}
	l.today, err = tx.Today(ctx)

	return l, err
}

func (l lookup) due(p piece) sdk.Cell {
	if p.DueOn == "" {
		return sdk.NoValue("approvals.piece.no_due")
	}
	if p.approved() || p.Archived {
		return sdk.DueCell(p.DueOn, nil)
	}
	start, _ := time.Parse(time.DateOnly, l.today) // Both come from the database.
	end, _ := time.Parse(time.DateOnly, p.DueOn)
	left := int(end.Sub(start) / (24 * time.Hour))

	return sdk.DueCell(p.DueOn, &left)
}

func (l lookup) reviewers(p piece) sdk.Cell {
	if len(p.Reviewers) == 0 {
		return sdk.NoValue("approvals.piece.no_reviewers")
	}
	names := []string{}
	for _, id := range p.Reviewers {
		names = append(names, l.people[id].Name)
	}

	return sdk.PeopleCell(names)
}

func (l lookup) row(tx sdk.Tx, p piece, named bool) (sdk.Row, error) {
	state, version := sdk.StatusCell(p.State), sdk.NoValue("approvals.piece.no_version")
	if p.Version > 0 {
		version = sdk.NumberCell(int64(p.Version))
	}
	if p.State == sdk.ReviewWaiting || p.State == sdk.ReviewWithClient {
		text := ""
		var err error
		switch {
		case p.State == sdk.ReviewWithClient && p.Asked > 1:
			text, err = tx.Text("approvals.piece.some_approved", map[string]any{"some": p.Answered, "all": p.Asked})
		case p.State == sdk.ReviewWithClient:
		case p.waits(tx.Person().MembershipID):
			text, err = tx.Text("approvals.piece.waits_you", nil)
		case p.NeedsAll:
			text, err = tx.Text("approvals.piece.some_approved", map[string]any{"some": len(p.Approved), "all": len(p.Reviewers)})
		}
		if err != nil {
			return sdk.Row{}, err
		}
		if text != "" {
			state.Mark = &sdk.Mark{Text: text, Label: "approvals.piece.status"}
		}
	}
	row := sdk.Row{ID: p.ID, Title: p.Name, Status: p.State, State: "active", Cells: []sdk.Cell{state, version, l.reviewers(p), l.due(p)}}
	if p.Archived {
		row.State, row.Muted = "archived", true
	}
	if named {
		client := sdk.ClientCell(l.clients[p.ClientID])
		row.For = &client
	}
	if p.Channel != "" {
		within, err := tx.Text("approvals.channel."+p.Channel, nil)
		if err != nil {
			return row, err
		}
		row.Within, row.WithinIcon = within, sdk.ChannelIcon(p.Channel, "")
	}

	return row, nil
}

// search finds pieces from any page. What it returns has to be in the list too.
func search(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	where := sdk.NewWhere()
	where.And(sdk.InName("p.name"), q.Words())
	where.And(`p.archived_at IS NULL`)
	result := &sdk.SearchResult{Hits: []sdk.Hit{}, Tab: tabAll}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+selectPieces+where.String()+`) found`, where.Args...).Scan(&result.Total); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectPieces+where.String()+` ORDER BY p.state IN ('approved', 'client_approved'), p.id DESC LIMIT `+where.Arg(q.Limit), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if result.Total <= q.Limit {
		result.Total = 0 // The page already has them all.
	}
	l, err := lookUp(ctx, tx, found...)
	for _, p := range found {
		at := slices.IndexFunc(statuses, func(one sdk.Status) bool { return one.Value == p.State })
		hit := sdk.Hit{ID: p.ID, Title: p.Name, About: []string{l.clients[p.ClientID].Name}, Muted: p.State == sdk.ReviewApproved || p.State == sdk.ReviewClientApproved}
		if p.State != sdk.ReviewDraft {
			hit.Status = &statuses[at]
		}
		result.Hits = append(result.Hits, hit)
	}

	return result, err
}
