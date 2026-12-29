package projects

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

const isOpenProject = `p.status IN ('planned', 'active', 'paused')`

// nameOfProject is where a search looks.
const nameOfProject = `CONCAT_WS(E'\n', p.name, p.code)`

const orderOfProjects = ` ORDER BY COALESCE(p.due_on, DATE 'infinity'), p.id`

// whichProjects has the conditions of a list of projects.
func whichProjects(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.Where, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	where := sdk.NewWhere()
	if chosen := q.Chosen("status", open); len(chosen) > 0 {
		where.And(`p.status = ANY(?::text[]) OR '`+open+`' = ANY(?::text[]) AND `+isOpenProject, chosen, chosen)
	}
	if client := q.With["client"]; client != "" {
		where.And(`p.client_id = ?::uuid`, client)
	}
	if person := q.With["person"]; person != "" {
		where.And(`?::uuid = ANY(p.team)`, person) // Who leads it is there too.
	}
	if chosen := q.Chosen("client"); len(chosen) > 0 {
		where.And(`COALESCE(p.client_id::text, '`+nobody+`') = ANY(?::text[])`, chosen)
	}
	if chosen := q.Chosen("lead"); len(chosen) > 0 {
		where.And(`p.lead_id::text = ANY(?::text[])`, chosen)
	}
	if chosen := q.Chosen("team"); len(chosen) > 0 {
		where.And(`p.team::text[] && ?::text[]`, chosen)
	}
	where.Day("p.due_on", sdk.DayChoice(q.Filters["due"]), today, isOpenProject)
	where.Day("p.starts_on", sdk.DayChoice(q.Filters["start"]), today, "false")
	if err := withTags(ctx, tx, where, kind, "p.id", q.Filters["tag"]); err != nil {
		return nil, err
	}
	where.Narrow(q, "p.id", "")
	if search := strings.TrimSpace(q.Search); search != "" {
		byClient, err := tx.FindClients(ctx, search)
		if err != nil {
			return nil, err
		}
		byTag, err := tx.FindByTag(ctx, kind, search)
		if err != nil {
			return nil, err
		}
		where.And(`STRPOS(core.search_text(`+nameOfProject+`), core.search_text(?)) > 0
			OR p.client_id = ANY(?::uuid[]) OR p.id = ANY(?::uuid[]) OR `+sdk.InName(nameOfProject), search, byClient, byTag, sdk.Words(search))
	}

	return where, nil
}

func matchingProjects(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
	where, err := whichProjects(ctx, tx, q)
	if err != nil {
		return nil, err
	}

	return idsIn(ctx, tx, `SELECT p.id::text FROM mod_projects.projects p WHERE p.tenant_id = core.rls_tenant_id()`+where.String()+
		orderOfProjects+` LIMIT `+where.Arg(limit), where.Args...)
}

func listProjects(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{
		Columns: []sdk.Column{
			{Label: "projects.project.client"}, {Label: "projects.project.lead", Wide: true},
			{Label: "projects.project.status"}, {Label: "projects.tabs.tasks", Wide: true, Extra: true}, {Label: "projects.project.due"},
		},
		Rows: []sdk.Row{},
	}
	alone := q.With["client"] == "" // The page of a client does not repeat it in each line.
	if !alone {
		page.Columns = page.Columns[1:]
	}
	where, err := whichProjects(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM mod_projects.projects p WHERE p.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	if q.After != "" {
		where.And(`(COALESCE(p.due_on, DATE 'infinity'), p.id) > (
			SELECT COALESCE(l.due_on, DATE 'infinity'), l.id FROM mod_projects.projects l WHERE l.id = ?::uuid)`, q.After)
	}
	rows, err := tx.Query(ctx, selectProjects+` WHERE p.tenant_id = core.rls_tenant_id()`+where.String()+orderOfProjects+
		` LIMIT `+where.Arg(sdk.PageSize+1), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if page.Filters, err = projectFilters(ctx, tx, q); err != nil {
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
	ids := []string{}
	for _, p := range found {
		ids = append(ids, p.ID)
	}
	repeats, err := repeatingAmong(ctx, tx, "project_id", ids)
	if err != nil {
		return nil, err
	}
	for _, p := range found {
		cells := []sdk.Cell{sdk.PersonCell(show.people[p.LeadID]), sdk.StatusCell(p.Status), progress[p.ID], show.due(p)}
		if alone {
			cells = append([]sdk.Cell{show.client(p)}, cells...)
		}
		page.Rows = append(page.Rows, sdk.Row{
			ID: p.ID, Title: p.Name, Code: p.Code, Status: p.Status, Tags: show.tags[p.ID], Repeats: repeats[p.ID], Cells: cells,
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
		SELECT t.project_id::text, count(t.done_at), count(*) FROM mod_projects.tasks t
		WHERE t.project_id = ANY($1::uuid[]) AND t.parent_id IS NULL AND `+deliverable+` GROUP BY 1`, ids)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.done, &c.total) })
	for _, c := range counts {
		cells[c.id] = sdk.ProgressCell(c.done, c.total)
	}

	return cells, err
}

// projectFilters offers only what the projects of the person have.
func projectFilters(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) ([]sdk.Filter, error) {
	const from = ` FROM mod_projects.projects WHERE tenant_id = core.rls_tenant_id()`
	ids, err := idsIn(ctx, tx, `SELECT DISTINCT client_id::text`+from+` AND client_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	clients, err := clientChoices(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	if ids, err = idsIn(ctx, tx, `SELECT DISTINCT lead_id::text`+from); err != nil {
		return nil, err
	}
	leads, err := peopleChoices(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	if ids, err = idsIn(ctx, tx, `SELECT DISTINCT UNNEST(team)::text`+from); err != nil {
		return nil, err
	}
	team, err := peopleChoices(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	tags, err := tagChoices(ctx, tx)

	filters := []sdk.Filter{
		{Name: "status", Label: "projects.project.status", Options: statusChoices(statuses), Value: q.Chosen("status", open), Usual: []string{open}},
		{Name: "client", Label: "projects.project.client", Options: append(clients, sdk.Option{Value: nobody, Label: "projects.filters.internal_many"}), Value: q.Chosen("client")},
		{Name: "lead", Label: "projects.project.lead", Options: leads, Value: q.Chosen("lead")},
		{Name: "team", Label: "projects.filters.team", Options: team, Value: q.Chosen("team")},
		dayFilter(q, "due", "projects.project.due", "projects.project.no_due", true),
		dayFilter(q, "start", "projects.project.start", "projects.project.no_start", false),
		{Name: "tag", Label: "projects.filters.tag", Options: tags, Value: q.Chosen("tag")},
	}
	if q.With["client"] != "" {
		filters = slices.DeleteFunc(filters, func(filter sdk.Filter) bool { return filter.Name == "client" })
	}

	return filters, err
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
	for _, status := range statuses {
		options = append(options, sdk.Option{Value: status.Value, Label: status.Label})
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
