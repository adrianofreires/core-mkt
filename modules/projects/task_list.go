package projects

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The lists of tasks: what the person does, what they follow, and every task that they see.
const (
	mine      = "mine"
	following = "following"
	nobody    = "none"
)

// taskTime puts a task in a group of the list of who does it. $1 is the civil date of today.
const taskTime = `CASE
		WHEN t.done_at IS NOT NULL THEN 'done'
		WHEN t.due_on IS NULL THEN 'undated'
		WHEN t.due_on < $1::date THEN 'late'
		WHEN t.due_on = $1::date THEN 'today'
		WHEN t.due_on <= $1::date + 7 THEN 'week'
		ELSE 'later' END`

// inScope returns the tasks of a list, or of a project. parameter has the ID of the project.
func inScope(scope, parameter string) string {
	from := ` FROM mod_projects.tasks t WHERE t.tenant_id = core.rls_tenant_id() AND `
	switch scope {
	case mine:
		return from + `core.rls_membership_id() = ANY(t.people) AND ` + parameter + `::text <> ''`
	case following:
		return from + `core.rls_membership_id() = ANY(t.followers) AND ` + parameter + `::text <> ''`
	case everyone:
		return from + `NOT EXISTS (SELECT 1 FROM mod_projects.projects p WHERE p.id = t.project_id AND p.hides_tasks) AND ` + parameter + `::text <> ''`
	}

	return from + `t.project_id = ` + parameter + `::uuid`
}

// matchTasks has the filters of a list of tasks. $1 is taken by taskTime, and $3 by inScope.
const matchTasks = `
	  AND ($2::text = '` + everyone + `' OR CASE WHEN $2 = '` + open + `' THEN t.done_at IS NULL ELSE t.status = $2 END)
	  AND ($4::text = '' OR CASE WHEN $4 = '` + nobody + `' THEN t.people = '{}' ELSE $4 = ANY(t.people::text[]) END)
	  AND ($5::text = '' OR t.priority = $5)
	  AND ($6::text = '' OR t.id = ANY($7::uuid[]))
	  AND ($8::text = '' OR CASE WHEN $8 = '` + nobody + `' THEN t.project_id IS NULL AND t.client_id IS NULL
		ELSE $8 IN ('project:' || t.project_id, 'client:' || t.client_id) END)
	  AND ($9::text = '' OR STRPOS(core.search_text(t.title || ' ' || REGEXP_REPLACE(t.description, '<[^>]*>', ' ', 'g')), core.search_text($9)) > 0
		OR t.id = ANY($10::uuid[]) OR t.client_id = ANY($11::uuid[]) OR t.project_id IN (
			SELECT p.id FROM mod_projects.projects p
			WHERE p.client_id = ANY($11::uuid[]) OR STRPOS(core.search_text(p.name), core.search_text($9)) > 0))`

func listTasks(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{Rows: []sdk.Row{}, Columns: []sdk.Column{
		{Label: "projects.task.status"}, {Label: "projects.task.people"}, {Label: "projects.project.due"},
	}}
	scope := q.With["project"]
	if scope == "" {
		page.Tabs = []sdk.Tab{
			{Name: mine, Label: "projects.task.tab_mine"},
			{Name: following, Label: "projects.task.tab_following"},
			{Name: everyone, Label: "projects.task.tab_all"},
		}
		page.Tab = mine
		if q.Tab == following || q.Tab == everyone {
			page.Tab = q.Tab
		}
		scope, page.Description = page.Tab, "projects.task.about_"+page.Tab
	}
	filters := map[string]string{}
	for _, name := range []string{"place", "who", "tag", "priority"} {
		filters[name] = q.Filters[name]
	}
	filters["status"] = cmp.Or(q.Filters["status"], open)

	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	search := strings.TrimSpace(q.Search)
	var tagged, byTag, byClient []string
	if filters["tag"] != "" {
		if tagged, err = tx.WithTag(ctx, taskKind, filters["tag"]); err != nil {
			return nil, err
		}
	}
	if search != "" {
		if byTag, err = tx.FindByTag(ctx, taskKind, search); err != nil {
			return nil, err
		}
		if byClient, err = tx.FindClients(ctx, search); err != nil {
			return nil, err
		}
	}
	args := []any{today, filters["status"], scope, filters["who"], filters["priority"], filters["tag"], tagged, filters["place"], search, byTag, byClient}

	type row struct {
		task
		group string
	}
	rows, err := tx.Query(ctx, `SELECT `+taskColumns+`, `+taskTime+inScope(scope, "$3")+matchTasks+`
		  AND ($12::text = '' OR (t.done_at IS NOT NULL, COALESCE(t.due_on, DATE 'infinity'), t.id) > (
			SELECT l.done_at IS NOT NULL, COALESCE(l.due_on, DATE 'infinity'), l.id FROM mod_projects.tasks l WHERE l.id = NULLIF($12, '')::uuid))
		ORDER BY t.done_at IS NOT NULL, COALESCE(t.due_on, DATE 'infinity'), t.id LIMIT $13`,
		append(slices.Clone(args), q.After, sdk.PageSize+1)...)
	found, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error { return scanTask(withGroup{s, &r.group}, &r.task) })
	if err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}

	all := make([]task, len(found))
	for i := range found {
		all[i] = found[i].task
	}
	show, err := lookUpTasks(ctx, tx, today, all...)
	if err != nil {
		return nil, err
	}
	for _, one := range found {
		line := show.row(tx, one.task, len(q.With) == 0)
		if scope == mine {
			line.Group = one.group
		}
		page.Rows = append(page.Rows, line)
	}
	if scope == mine {
		if page.Groups, err = taskGroups(ctx, tx, scope, args); err != nil {
			return nil, err
		}
	}
	if scope == everyone {
		var hiding int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM mod_projects.projects p WHERE p.tenant_id = core.rls_tenant_id() AND p.hides_tasks
			AND EXISTS (SELECT 1 FROM mod_projects.tasks t WHERE t.project_id = p.id)`).Scan(&hiding); err != nil {
			return nil, err
		}
		if hiding > 0 {
			page.Hint, page.HintValues = "projects.task.hidden", map[string]any{"count": hiding}
		}
	}
	page.Filters, err = taskFilters(ctx, tx, scope, filters)
	page.Empty = "projects.task.empty"
	switch {
	case search != "" || filters["status"] != open || filters["place"]+filters["who"]+filters["tag"]+filters["priority"] != "":
		page.Empty = "projects.task.no_match"
	case scope == following:
		page.Empty = "projects.task.empty_following"
	}

	return page, err
}

// withGroup reads the group that comes after the columns of a task.
type withGroup struct {
	sdk.Scanner
	group *string
}

func (w withGroup) Scan(dest ...any) error { return w.Scanner.Scan(append(dest, w.group)...) }

func taskGroups(ctx context.Context, tx sdk.Tx, scope string, args []any) ([]sdk.Group, error) {
	rows, err := tx.Query(ctx, `SELECT `+taskTime+`, count(*)`+inScope(scope, "$3")+matchTasks+` GROUP BY 1`, args...)
	groups, err := sdk.Collect(rows, err, func(row sdk.Scanner, g *sdk.Group) error {
		err := row.Scan(&g.Name, &g.Count)
		g.Label = "projects.task_time." + g.Name

		return err
	})
	order := []string{"late", "today", "week", "later", "undated", "done"}
	slices.SortFunc(groups, func(a, b sdk.Group) int { return slices.Index(order, a.Name) - slices.Index(order, b.Name) })

	return groups, err
}

// taskFilters offers only what the tasks of this list have.
func taskFilters(ctx context.Context, tx sdk.Tx, scope string, chosen map[string]string) ([]sdk.Filter, error) {
	statuses := append(append([]sdk.Option{{Value: open, Label: "projects.task.open"}}, taskStatusOptions()...),
		sdk.Option{Value: everyone, Label: "projects.task.any_status"})
	filters := []sdk.Filter{{Name: "status", Label: "projects.task.status", Value: chosen["status"], Options: statuses}}

	ids := func(column string) ([]string, error) {
		rows, err := tx.Query(ctx, `SELECT DISTINCT `+column+inScope(scope, "$1"), scope)

		return sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
	}
	inProject := sdk.IsID(scope)
	if !inProject {
		places, err := placeOptions(ctx, tx, ids)
		if err != nil {
			return nil, err
		}
		filters = append(filters, sdk.Filter{Name: "place", Label: "projects.task.relation", Value: chosen["place"], Options: places})
	}
	if scope != mine {
		workers, err := ids(`UNNEST(t.people)::text`)
		if err != nil {
			return nil, err
		}
		known, err := tx.People(ctx, workers...)
		if err != nil {
			return nil, err
		}
		people := []sdk.Option{}
		for id, person := range known {
			people = append(people, sdk.Option{Value: id, Text: person.Name})
		}
		slices.SortFunc(people, byText)
		filters = append(filters, sdk.Filter{Name: "who", Label: "projects.task.person", Value: chosen["who"],
			Options: append([]sdk.Option{{Label: "projects.task.anyone"}, {Value: nobody, Label: "projects.task.nobody"}}, people...)})
	}
	all, err := tx.Tags(ctx)
	if err != nil {
		return nil, err
	}
	tags := []sdk.Option{{Label: "projects.filters.any_tag"}}
	for _, tag := range all {
		tags = append(tags, sdk.Option{Value: tag.ID, Text: tag.Name})
	}
	ranks := []sdk.Option{{Label: "projects.filters.any_tag"}}
	for _, priority := range slices.Backward(priorities) {
		ranks = append(ranks, sdk.Option{Value: priority, Label: "projects.priority." + priority})
	}

	return append(filters,
		sdk.Filter{Name: "tag", Label: "projects.filters.tag", Value: chosen["tag"], Options: tags},
		sdk.Filter{Name: "priority", Label: "projects.task.priority", Value: chosen["priority"], Options: ranks}), nil
}

func placeOptions(ctx context.Context, tx sdk.Tx, ids func(column string) ([]string, error)) ([]sdk.Option, error) {
	projectIDs, err := ids(`COALESCE(t.project_id::text, '')`)
	if err != nil {
		return nil, err
	}
	clientIDs, err := ids(`COALESCE(t.client_id::text, '')`)
	if err != nil {
		return nil, err
	}
	known, err := projectsByID(ctx, tx, projectIDs...)
	if err != nil {
		return nil, err
	}
	names, err := tx.ClientsByID(ctx, slices.DeleteFunc(clientIDs, func(id string) bool { return id == "" })...)
	if err != nil {
		return nil, err
	}
	options, clients := []sdk.Option{}, []sdk.Option{}
	for id, p := range known {
		options = append(options, sdk.Option{Value: "project:" + id, Text: p.Name, Group: "projects.project.title"})
	}
	for id, client := range names {
		clients = append(clients, sdk.Option{Value: "client:" + id, Text: client.Name, Group: "projects.task.clients"})
	}
	slices.SortFunc(options, byText)
	slices.SortFunc(clients, byText)

	return slices.Concat([]sdk.Option{{Label: "projects.task.anything"}, {Value: nobody, Label: "projects.task.internal_many"}}, options, clients), nil
}

func byText(a, b sdk.Option) int {
	return cmp.Or(strings.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text)), strings.Compare(a.Value, b.Value))
}

// taskLookup holds what is around some tasks.
type taskLookup struct {
	lookup
	projects map[string]project
	items    map[string][2]int // How many items are done, of how many.
	links    map[string]int
}

func lookUpTasks(ctx context.Context, tx sdk.Tx, today string, tasks ...task) (l taskLookup, err error) {
	var ids, projects, clients, people []string
	for _, t := range tasks {
		ids, projects = append(ids, t.ID), append(projects, t.ProjectID)
		people = append(append(append(people, t.People...), t.Followers...), t.AuthorID)
		clients = append(clients, split(t.ClientID)...)
	}
	l.today = today
	if l.projects, err = projectsByID(ctx, tx, projects...); err != nil {
		return l, err
	}
	for _, p := range l.projects {
		clients = append(clients, split(p.ClientID)...)
	}
	if l.clients, err = tx.ClientsByID(ctx, clients...); err != nil {
		return l, err
	}
	if l.people, err = tx.People(ctx, people...); err != nil {
		return l, err
	}
	if l.tags, err = tx.TagsOf(ctx, taskKind, ids...); err != nil {
		return l, err
	}
	type count struct {
		id                 string
		done, items, links int
	}
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, COALESCE(i.done, 0), COALESCE(i.items, 0), (SELECT count(*) FROM mod_projects.links l WHERE l.task_id = t.id)
		FROM UNNEST($1::uuid[]) t (id) LEFT JOIN LATERAL (
			SELECT count(i.done_at) AS done, count(*) AS items FROM mod_projects.checklists c
			JOIN mod_projects.checklist_items i ON i.checklist_id = c.id AND i.removed_at IS NULL
			WHERE c.task_id = t.id AND c.removed_at IS NULL) i ON true`, ids)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.done, &c.items, &c.links) })
	l.items, l.links = map[string][2]int{}, map[string]int{}
	for _, c := range counts {
		l.items[c.id], l.links[c.id] = [2]int{c.done, c.items}, c.links
	}

	return l, err
}

// place says what a task belongs to, or the key of a text that does.
func (l taskLookup) place(t task) (text, label string) {
	if t.ProjectID != "" {
		p, ok := l.projects[t.ProjectID]
		if !ok {
			return "", "projects.task.other_project"
		}
		if client := l.clients[p.ClientID].Name; client != "" {
			return p.Name + ", " + client, ""
		}

		return p.Name, ""
	}
	if t.ClientID != "" {
		return l.clients[t.ClientID].Name, ""
	}

	return "", "projects.task.internal_one"
}

func (l taskLookup) due(t task) sdk.Cell {
	if t.DueOn == "" {
		return sdk.NoValue("projects.project.no_due")
	}
	if t.Status == done {
		return sdk.DateCell(t.DueOn)
	}
	left := daysBetween(l.today, t.DueOn)

	return sdk.DueCell(t.DueOn, &left)
}

func (l taskLookup) row(tx sdk.Tx, t task, withPlace bool) sdk.Row {
	row := sdk.Row{ID: t.ID, Title: t.Title, Status: t.Status, Tags: l.tags[t.ID], Own: t.isFor(tx)}
	switch t.Priority {
	case "high":
		row.Marks = append(row.Marks, sdk.Mark{Icon: sdk.IconHigh, Label: "projects.priority.high"})
	case "urgent":
		row.Marks = append(row.Marks, sdk.Mark{Icon: sdk.IconUrgent, Label: "projects.priority.urgent", Tone: sdk.ToneDanger})
	}
	if withPlace {
		text, label := l.place(t)
		row.Marks = append(row.Marks, sdk.Mark{Text: text, Label: label})
	}
	if items := l.items[t.ID]; items[1] > 0 {
		row.Pending = items[1] - items[0]
		row.Marks = append(row.Marks, sdk.Mark{Icon: sdk.IconChecklist, Label: "projects.tabs.checklist", Text: fmt.Sprintf("%d/%d", items[0], items[1])})
	}
	if links := l.links[t.ID]; links > 0 {
		row.Marks = append(row.Marks, sdk.Mark{Icon: sdk.IconLink, Label: "projects.task.links", Text: fmt.Sprint(links)})
	}
	row.Cells = []sdk.Cell{sdk.StatusCell(t.Status), sdk.PeopleCell(namesOf(l.people, t.People)), l.due(t)}

	return row
}
