package projects

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Values of the filters that are not a status or an ID.
const (
	open     = "open" // Not finished and not cancelled.
	everyone = "all"
	internal = "internal" // Without a client.
)

func listProjects(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	status := cmp.Or(q.Filters["status"], open)
	statuses := []string{status}
	switch status {
	case everyone:
		statuses = []string{"planned", "active", "paused", "done", "cancelled"}
	case open:
		statuses = []string{"planned", "active", "paused"}
	}
	client, tag, mine := q.Filters["client"], q.Filters["tag"], q.Filters["mine"] == "1"
	search := strings.TrimSpace(q.Search)

	var tagged, byClient, byTag []string
	var err error
	if tag != "" {
		if tagged, err = tx.WithTag(ctx, kind, tag); err != nil {
			return nil, err
		}
	}
	if search != "" {
		if byClient, err = tx.FindClients(ctx, search); err != nil {
			return nil, err
		}
		if byTag, err = tx.FindByTag(ctx, kind, search); err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(ctx, selectProjects+`
		WHERE p.tenant_id = core.rls_tenant_id() AND p.status = ANY($1)
		  AND ($2::text = '' OR COALESCE(p.client_id::text, '`+internal+`') = $2)
		  AND ($3::text = '' OR p.id = ANY($4::uuid[]))
		  AND (NOT $5::boolean OR core.rls_membership_id() = ANY(p.team))
		  AND ($6::text = '' OR STRPOS(core.search_text(CONCAT_WS(E'\n', p.name, p.code)), core.search_text($6)) > 0
			OR p.client_id = ANY($7::uuid[]) OR p.id = ANY($8::uuid[]))
		  AND ($9::text = '' OR (COALESCE(p.due_on, DATE 'infinity'), p.id) > (
			SELECT COALESCE(l.due_on, DATE 'infinity'), l.id FROM mod_projects.projects l WHERE l.id = NULLIF($9, '')::uuid))
		ORDER BY COALESCE(p.due_on, DATE 'infinity'), p.id LIMIT $10`,
		statuses, client, tag, tagged, mine, search, byClient, byTag, q.After, sdk.PageSize+1)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}

	page := &sdk.List{
		Columns: []sdk.Column{
			{Label: "projects.project.client"}, {Label: "projects.project.lead", Wide: true},
			{Label: "projects.project.status"}, {Label: "projects.tabs.tasks", Wide: true, Extra: true}, {Label: "projects.project.due"},
		},
		Rows: []sdk.Row{},
	}
	if page.Filters, err = filters(ctx, tx, status, client, tag, mine); err != nil {
		return nil, err
	}
	if page.Empty, err = empty(ctx, tx); err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}

	show, err := lookUp(ctx, tx, found...)
	if err != nil {
		return nil, err
	}
	progress, err := progressOf(ctx, tx, found)
	if err != nil {
		return nil, err
	}
	for _, p := range found {
		page.Rows = append(page.Rows, sdk.Row{
			ID: p.ID, Title: p.Name, Code: p.Code, Status: p.Status, Tags: show.tags[p.ID],
			Cells: []sdk.Cell{show.client(p), sdk.PersonCell(show.people[p.LeadID]), sdk.StatusCell(p.Status), progress[p.ID], show.due(p)},
		})
	}

	return page, nil
}

// progressOf says how many tasks of each project are done.
func progressOf(ctx context.Context, tx sdk.Tx, projects []project) (map[string]sdk.Cell, error) {
	type count struct {
		id          string
		done, total int64
	}
	cells, ids := map[string]sdk.Cell{}, []string{}
	for _, p := range projects {
		cells[p.ID] = sdk.NoValue("projects.project.no_tasks")
		if p.has("tasks") {
			ids = append(ids, p.ID)
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT project_id::text, count(done_at), count(*) FROM mod_projects.tasks WHERE project_id = ANY($1::uuid[]) GROUP BY 1`, ids)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.done, &c.total) })
	for _, c := range counts {
		cells[c.id] = sdk.ProgressCell(c.done, c.total)
	}

	return cells, err
}

func filters(ctx context.Context, tx sdk.Tx, status, client, tag string, mine bool) ([]sdk.Filter, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT client_id::text FROM mod_projects.projects WHERE tenant_id = core.rls_tenant_id() AND client_id IS NOT NULL`)
	ids, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
	if err != nil {
		return nil, err
	}
	names, err := tx.ClientsByID(ctx, ids...)
	if err != nil {
		return nil, err
	}
	clients := []sdk.Option{{Label: "projects.filters.any_client"}, {Value: internal, Label: "projects.project.internal"}}
	for _, c := range byName(names) {
		clients = append(clients, sdk.Option{Value: c.ID, Text: c.Name})
	}

	all, err := tx.Tags(ctx)
	if err != nil {
		return nil, err
	}
	tags := []sdk.Option{{Label: "projects.filters.any_tag"}}
	for _, t := range all {
		tags = append(tags, sdk.Option{Value: t.ID, Text: t.Name})
	}
	checked := ""
	if mine {
		checked = "1"
	}

	return []sdk.Filter{
		{Name: "status", Label: "projects.project.status", Value: status, Options: append(
			append([]sdk.Option{{Value: open, Label: "projects.filters.open"}}, statusOptions()...),
			sdk.Option{Value: everyone, Label: "projects.filters.any_status"})},
		{Name: "client", Label: "projects.project.client", Value: client, Options: clients},
		{Name: "tag", Label: "projects.filters.tag", Value: tag, Options: tags},
		{Name: "mine", Label: "projects.filters.mine", Value: checked},
	}, nil
}

// empty explains why the person sees no project, as far as they may know.
func empty(ctx context.Context, tx sdk.Tx) (string, error) {
	var any bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mod_projects.projects WHERE tenant_id = core.rls_tenant_id())`).Scan(&any); err != nil {
		return "", err
	}
	switch {
	case any:
		return "projects.project.no_match", nil
	case tx.Person().DataScope == sdk.DataScopeAll:
		return "projects.project.empty", nil
	}

	return "projects.project.empty_limited", nil
}

func statusOptions() []sdk.Option {
	var options []sdk.Option
	for _, status := range []string{"planned", "active", "paused", "done", "cancelled"} {
		options = append(options, sdk.Option{Value: status, Label: "projects.status." + status})
	}

	return options
}

// lookup holds what the Core knows about some projects.
type lookup struct {
	clients map[string]sdk.Client
	people  map[string]sdk.Person
	tags    map[string][]sdk.Tag
	today   string
}

func lookUp(ctx context.Context, tx sdk.Tx, projects ...project) (l lookup, err error) {
	var clients, people, ids []string
	for _, p := range projects {
		if p.ID != "" { // The form of a new project has none.
			ids = append(ids, p.ID)
		}
		people = append(people, p.Team...)
		if p.ClientID != "" {
			clients = append(clients, p.ClientID)
		}
	}
	if l.clients, err = tx.ClientsByID(ctx, clients...); err != nil {
		return l, err
	}
	if l.people, err = tx.People(ctx, people...); err != nil {
		return l, err
	}
	if l.tags, err = tx.TagsOf(ctx, kind, ids...); err != nil {
		return l, err
	}
	l.today, err = tx.Today(ctx)

	return l, err
}

func (l lookup) client(p project) sdk.Cell {
	if p.ClientID == "" {
		return sdk.NoValue("projects.project.internal")
	}

	return sdk.ClientCell(l.clients[p.ClientID])
}

func (l lookup) due(p project) sdk.Cell {
	if p.DueOn == "" {
		return sdk.NoValue("projects.project.no_due")
	}
	if p.Status != "active" {
		return sdk.DueCell(p.DueOn, nil)
	}
	left := daysBetween(l.today, p.DueOn)

	return sdk.DueCell(p.DueOn, &left)
}

// daysBetween counts the days from one civil date to another. Both come from the database.
func daysBetween(from, to string) int {
	start, _ := time.Parse(time.DateOnly, from)
	end, _ := time.Parse(time.DateOnly, to)

	return int(end.Sub(start) / (24 * time.Hour))
}
