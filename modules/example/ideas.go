package example

import (
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

const maxName = 160

type idea struct{ ID, Name, Description, ClientID, LeadID, Status string }

const selectIdeas = `
	SELECT i.id::text, i.name, i.description, COALESCE(i.client_id::text, ''), i.lead_id::text, i.status
	FROM mod_example.ideas i WHERE i.tenant_id = core.rls_tenant_id()`

func scan(row sdk.Scanner, i *idea) error {
	return row.Scan(&i.ID, &i.Name, &i.Description, &i.ClientID, &i.LeadID, &i.Status)
}

// find returns sdk.ErrNotFound for an idea that does not exist and for one that the person does not see: the
// policies hide it, so nobody learns which of the two it is.
func find(ctx context.Context, tx sdk.Tx, id string) (i idea, err error) {
	return i, scan(tx.QueryRow(ctx, selectIdeas+` AND i.id = $1`, id), &i)
}

// lock is find for a change. Whoever changes the same idea waits.
func lock(ctx context.Context, tx sdk.Tx, id string) (i idea, err error) {
	return i, scan(tx.QueryRow(ctx, selectIdeas+` AND i.id = $1 FOR UPDATE`, id), &i)
}

func list(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{
		Columns: []sdk.Column{{Label: "example.idea.client"}, {Label: "example.idea.lead", Wide: true}, {Label: "example.idea.status"}},
		Rows:    []sdk.Row{}, Empty: "example.idea.none",
	}
	chosen := q.Chosen("status")
	filter := sdk.Filter{Name: "status", Label: "example.idea.status", Value: chosen}
	for _, status := range statuses {
		filter.Options = append(filter.Options, sdk.StatusOption(status))
	}
	page.Filters = []sdk.Filter{filter}

	where := sdk.NewWhere()
	if len(chosen) > 0 {
		where.And(`i.status = ANY(?::text[])`, chosen)
	}
	where.Narrow(q, "i.id", "") // The filters of the custom fields.
	if search := strings.TrimSpace(q.Search); search != "" {
		where.And(sdk.InName("i.name"), sdk.Words(search))
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+selectIdeas+where.String()+`) found`, where.Args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	// A page starts after the last idea of the one before, so it is as fast on the thousandth as on the first.
	if q.After != "" {
		where.And(`i.id < ?::uuid`, q.After)
	}
	rows, err := tx.Query(ctx, selectIdeas+where.String()+` ORDER BY i.id DESC LIMIT `+where.Arg(sdk.PageSize+1), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}

	clients, people, err := around(ctx, tx, found...)
	if err != nil {
		return nil, err
	}
	for _, i := range found {
		page.Rows = append(page.Rows, sdk.Row{
			ID: i.ID, Title: i.Name, Status: i.Status,
			Cells: []sdk.Cell{clientCell(clients, i), sdk.PersonCell(people[i.LeadID]), sdk.StatusCell(i.Status)},
		})
	}

	return page, nil
}

// search finds ideas from any page of the system. What it returns has to be in the list too.
func search(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	where := sdk.NewWhere()
	where.And(sdk.InName("i.name"), q.Words())
	result := &sdk.SearchResult{Hits: []sdk.Hit{}}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+selectIdeas+where.String()+`) found`, where.Args...).Scan(&result.Total); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectIdeas+where.String()+` ORDER BY i.id DESC LIMIT `+where.Arg(q.Limit), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	for _, i := range found {
		result.Hits = append(result.Hits, sdk.Hit{ID: i.ID, Title: i.Name})
	}

	return result, err
}

// searchTexts finds ideas by what is written about them. With many long texts, keep their words in a column: see
// [sdk.InWords].
func searchTexts(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	where := sdk.NewWhere()
	where.And(sdk.InWords("core.search_rich(i.description)"), q.Words())
	rows, err := tx.Query(ctx, selectIdeas+where.String()+` ORDER BY i.id DESC LIMIT `+where.Arg(q.Limit+1), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	result := &sdk.SearchResult{Hits: []sdk.Hit{}, More: len(found) > q.Limit}
	for _, i := range found[:min(len(found), q.Limit)] {
		result.Hits = append(result.Hits, sdk.Hit{ID: i.ID, Title: i.Name, In: sdk.InDescription, Excerpt: sdk.Excerpt(sdk.PlainText(i.Description), q.Words())})
	}

	return result, err
}

// around finds the clients and the people of some ideas, with one query for each.
func around(ctx context.Context, tx sdk.Tx, ideas ...idea) (map[string]sdk.Client, map[string]sdk.Person, error) {
	var clients, people []string
	for _, i := range ideas {
		if i.ClientID != "" {
			clients = append(clients, i.ClientID)
		}
		people = append(people, i.LeadID)
	}
	byClient, err := tx.ClientsByID(ctx, clients...)
	if err != nil {
		return nil, nil, err
	}
	byPerson, err := tx.People(ctx, people...)

	return byClient, byPerson, err
}

func clientCell(clients map[string]sdk.Client, i idea) sdk.Cell {
	if i.ClientID == "" {
		return sdk.NoValue("example.idea.internal")
	}

	return sdk.ClientCell(clients[i.ClientID])
}

func show(ctx context.Context, tx sdk.Tx, id, _ string) (*sdk.Record, error) {
	i, err := find(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	clients, people, err := around(ctx, tx, i)
	if err != nil {
		return nil, err
	}

	return &sdk.Record{
		Title: i.Name, Status: i.Status, Tab: "overview",
		Tabs: []sdk.Tab{{Name: "overview", Label: "example.idea.overview"}},
		Facts: []sdk.Fact{
			{Label: "example.idea.client", Cell: clientCell(clients, i)},
			{Label: "example.idea.lead", Cell: sdk.PersonCell(people[i.LeadID])},
		},
		Panels: []sdk.Panel{{Kind: sdk.PanelText, Label: "example.idea.about", Empty: "example.idea.no_about", Text: i.Description}},
	}, nil
}

func form(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
	i := idea{Status: "open", LeadID: tx.Person().MembershipID}
	if target.Operation != sdk.Create {
		var err error
		if i, err = find(ctx, tx, target.ID); err != nil {
			return nil, err
		}
	}
	// Only the clients that the person sees, and the one that the idea already has.
	clients := []sdk.Option{{Label: "example.idea.internal"}}
	mine, err := tx.Clients(ctx)
	if err != nil {
		return nil, err
	}
	known, people, err := around(ctx, tx, i)
	if err != nil {
		return nil, err
	}
	if now, ok := known[i.ClientID]; ok && !slices.ContainsFunc(mine, func(c sdk.Client) bool { return c.ID == now.ID }) {
		mine = append(mine, now)
	}
	for _, client := range mine {
		clients = append(clients, sdk.ClientOption(client))
	}
	team, err := tx.Team(ctx)
	if err != nil {
		return nil, err
	}
	if now, ok := people[i.LeadID]; ok && !now.Active { // Who left the agency still leads what they led.
		team = append(team, now)
	}
	leads, situations := []sdk.Option{}, []sdk.Option{}
	for _, person := range team {
		leads = append(leads, sdk.PersonOption(person))
	}
	for _, status := range statuses {
		situations = append(situations, sdk.StatusOption(status))
	}

	return []sdk.Field{
		{Name: "name", Kind: sdk.FieldText, Label: "example.idea.name", Required: true, Max: maxName, Value: []string{i.Name}},
		{Name: "client", Kind: sdk.FieldSelect, Label: "example.idea.client", Options: clients, Value: []string{i.ClientID}, Half: true},
		{Name: "lead", Kind: sdk.FieldSelect, Label: "example.idea.lead", Required: true, Options: leads, Value: []string{i.LeadID}, Half: true},
		{Name: "status", Kind: sdk.FieldSelect, Label: "example.idea.status", Required: true, Options: situations, Value: []string{i.Status}, Half: true},
		{Name: "description", Kind: sdk.FieldRich, Label: "example.idea.about", Value: []string{i.Description}},
	}, nil
}

// save receives only values that the fields of form allow: the Core checked them.
func save(ctx context.Context, tx sdk.Tx, target sdk.Target, values sdk.Values) (string, error) {
	i := idea{
		ID: target.ID, Name: values.Get("name"), Description: values.Get("description"),
		ClientID: values.Get("client"), LeadID: values.Get("lead"), Status: values.Get("status"),
	}
	who := tx.Person()
	if target.Operation == sdk.Edit {
		if _, err := lock(ctx, tx, i.ID); err != nil {
			return "", err
		}
		_, err := tx.Exec(ctx, `
			UPDATE mod_example.ideas SET name = $2, description = $3, client_id = NULLIF($4, '')::uuid, lead_id = $5, status = $6,
				updated_at = NOW(), updated_by = $7
			WHERE id = $1`, i.ID, i.Name, i.Description, i.ClientID, i.LeadID, i.Status, who.UserID)

		return i.ID, err
	}

	if target.Operation == sdk.Copy { // Nobody copies what they do not see.
		if _, err := find(ctx, tx, target.ID); err != nil {
			return "", err
		}
	}
	i.ID = sdk.NewID()
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_example.ideas (id, tenant_id, name, description, client_id, lead_id, status, created_by, updated_by)
		VALUES ($1, $2, $3, $4, NULLIF($5, '')::uuid, $6, $7, $8, $8)`,
		i.ID, who.TenantID, i.Name, i.Description, i.ClientID, i.LeadID, i.Status, who.UserID)

	return i.ID, err
}

// setStatus refuses when someone else changed the status after the person saw it, in place of undoing it.
func setStatus(ctx context.Context, tx sdk.Tx, id, status, seen string) (string, error) {
	i, err := lock(ctx, tx, id)
	if err != nil {
		return "", err
	}
	if seen != "" && seen != i.Status && i.Status != status {
		at := slices.IndexFunc(statuses, func(one sdk.Status) bool { return one.Value == i.Status })
		now, err := tx.Text(statuses[at].Label, nil)
		if err != nil {
			return "", err
		}

		return "", &sdk.Changed{Key: "example.idea.changed_status", Values: map[string]any{"name": i.Name, "status": now}}
	}
	_, err = tx.Exec(ctx, `UPDATE mod_example.ideas SET status = $2, updated_at = NOW(), updated_by = $3 WHERE id = $1`, id, status, tx.Person().UserID)

	return i.Name, err
}

func remove(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
	i, err := lock(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_example.ideas WHERE id = $1`, id); err != nil {
		return "", "", err
	}

	return i.Name, "", tx.Forget(ctx, kind, id)
}
