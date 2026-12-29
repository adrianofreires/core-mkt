package projects

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The lists of tasks: what the person does, what they follow, and every task that they see.
const (
	mine      = "mine"
	following = "following"
	everyone  = "all"
	ofClient  = "client:"
	ofPerson  = "person:"
)

// taskTime puts a task in a group of the list of who does it. $1 is the civil date of today.
const taskTime = `CASE
		WHEN t.status = '` + cancelled + `' THEN 'cancelled'
		WHEN t.done_at IS NOT NULL THEN 'done'
		WHEN t.waits_on IS NOT NULL THEN 'waiting'
		WHEN t.due_on IS NULL THEN 'undated'
		WHEN t.due_on < $1::date THEN 'late'
		WHEN t.due_on = $1::date THEN 'today'
		WHEN t.due_on <= $1::date + 7 THEN 'week'
		ELSE 'later' END`

const orderOfTasks = ` ORDER BY t.done_at IS NOT NULL, t.status = '` + cancelled + `', t.waits_on IS NOT NULL, COALESCE(t.due_on, DATE 'infinity'), t.id`

// clientOfTask is the client of a task, or that of its project as far as the person sees the project.
const clientOfTask = `COALESCE(t.client_id, (SELECT p.client_id FROM mod_projects.projects p WHERE p.id = t.project_id))`

// scopeOf says which list of tasks the person opened: mine, following, or everyone, or else the ID of a
// project, or that of a client after ofClient, or of a person after ofPerson.
func scopeOf(q sdk.ListQuery) string {
	if project := q.With["project"]; project != "" {
		return project
	}
	if client := q.With["client"]; client != "" {
		return ofClient + client
	}
	if person := q.With["person"]; person != "" {
		return ofPerson + person
	}
	if q.Tab == following || q.Tab == everyone {
		return q.Tab
	}

	return mine
}

// mixesClients reports that the tasks of a list may be of several clients, so each line says which.
func mixesClients(q sdk.ListQuery) bool { return q.With["project"] == "" && q.With["client"] == "" }

// inScope keeps the tasks of a list. A search also finds the tasks that a project keeps out of the list of all.
func inScope(where *sdk.Where, scope string, searching bool) {
	where.And(`t.tenant_id = core.rls_tenant_id()`)
	switch scope {
	case mine:
		where.And(`core.rls_membership_id() = ANY(t.people)`)
	case following:
		where.And(`core.rls_membership_id() = ANY(t.followers)`)
	case everyone:
		if searching {
			return
		}
		where.And(`NOT EXISTS (SELECT 1 FROM mod_projects.projects p WHERE p.id = t.project_id AND p.hides_tasks)`)
	default:
		if client, ok := strings.CutPrefix(scope, ofClient); ok {
			where.And(clientOfTask+` = ?::uuid`, client)

			return
		}
		if person, ok := strings.CutPrefix(scope, ofPerson); ok {
			where.And(`?::uuid = ANY(t.people)`, person)

			return
		}
		where.And(`t.project_id = ?::uuid`, scope)
	}
}

// whichTasks has the conditions of a list of tasks. $1 is today, for taskTime.
func whichTasks(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, today string) (*sdk.Where, error) {
	where := sdk.NewWhere(today)
	where.And(`$1::date IS NOT NULL`) // PostgreSQL refuses a value that nothing uses.
	inScope(where, scopeOf(q), q.Search != "")
	if chosen := q.Chosen("status", open); len(chosen) > 0 {
		where.And(`t.status = ANY(?::text[]) OR '`+open+`' = ANY(?::text[]) AND t.done_at IS NULL`, chosen, chosen)
	}
	if chosen := q.Chosen("level"); len(chosen) > 0 {
		where.And(`CASE WHEN t.parent_id IS NULL THEN 'main' ELSE 'part' END = ANY(?::text[])`, chosen)
	}
	if chosen := q.Chosen("client"); len(chosen) > 0 {
		// Whoever does not see the project of a task does not learn whether it has a client.
		where.And(clientOfTask+`::text = ANY(?::text[]) OR '`+nobody+`' = ANY(?::text[]) AND `+clientOfTask+` IS NULL
			AND (t.project_id IS NULL OR EXISTS (SELECT 1 FROM mod_projects.projects p WHERE p.id = t.project_id))`, chosen, chosen)
	}
	if chosen := q.Chosen("project"); len(chosen) > 0 {
		where.And(`t.project_id::text = ANY(?::text[])`, chosen)
	}
	if chosen := q.Chosen("people"); len(chosen) > 0 && scopeOf(q) != mine {
		where.And(`t.people::text[] && ?::text[] OR '`+nobody+`' = ANY(?::text[]) AND t.people = '{}'`, chosen, chosen)
	}
	where.Day("t.due_on", sdk.DayChoice(q.Filters["due"]), today, "t.done_at IS NULL AND t.waits_on IS NULL")
	where.Day("t.starts_on", sdk.DayChoice(q.Filters["start"]), today, "false")
	if chosen := q.Chosen("priority"); len(chosen) > 0 {
		where.And(`t.priority = ANY(?::text[])`, chosen)
	}
	if chosen := q.Chosen("channel"); len(chosen) > 0 {
		where.And(`EXISTS (SELECT 1 FROM jsonb_array_elements(t.pieces) x WHERE x->>'channel' = ANY(?::text[]))`, chosen)
	}
	if chosen := q.Chosen("author"); len(chosen) > 0 {
		where.And(`t.author_id::text = ANY(?::text[])`, chosen)
	}
	if err := byHours(ctx, tx, where, q.Chosen("hours")); err != nil {
		return nil, err
	}
	if err := withTags(ctx, tx, where, taskKind, "t.id", q.Filters["tag"]); err != nil {
		return nil, err
	}
	where.Narrow(q, "t.id", "t.parent_id")
	if search := strings.TrimSpace(q.Search); search != "" {
		byTag, err := tx.FindByTag(ctx, taskKind, search)
		if err != nil {
			return nil, err
		}
		byClient, err := tx.FindClients(ctx, search)
		if err != nil {
			return nil, err
		}
		where.And(`STRPOS(core.search_text(CONCAT_WS(' ', t.title, t.parent_title)) || ' ' || t.words, core.search_text(?)) > 0
			OR t.id = ANY(?::uuid[]) OR t.client_id = ANY(?::uuid[]) OR t.project_id IN (
				SELECT p.id FROM mod_projects.projects p
				WHERE p.client_id = ANY(?::uuid[]) OR STRPOS(core.search_text(p.name), core.search_text(?)) > 0)
			OR `+sdk.InName("t.title"), search, byTag, byClient, byClient, search, sdk.Words(search))
	}

	return where, nil
}

// byHours keeps the tasks that took longer than their estimate, or that have none. The estimate of a task with
// subtasks is theirs, and so is the time.
func byHours(ctx context.Context, tx sdk.Tx, where *sdk.Where, chosen []string) error {
	if len(chosen) == 0 {
		return nil
	}
	ids, minutes, err := spentOn(ctx, tx)
	if err != nil {
		return err
	}
	where.And(`'none' = ANY(?::text[]) AND `+plannedMinutes+` = 0 OR 'over' = ANY(?::text[]) AND `+overPlan("?", "?"), chosen, chosen, ids, minutes)

	return nil
}

// plannedMinutes is the estimate of the task t: the sum of its subtasks, when it has any.
const plannedMinutes = `COALESCE((SELECT SUM(c.estimated_minutes) FROM mod_projects.tasks c WHERE c.parent_id = t.id), t.estimated_minutes)`

// overPlan finds the tasks t that took longer than their estimate, with the arguments that have what [spentOn] returns.
func overPlan(ids, minutes string) string {
	return plannedMinutes + ` > 0 AND ` + plannedMinutes + ` < (
		SELECT COALESCE(SUM(s.minutes), 0) FROM UNNEST(` + ids + `::uuid[], ` + minutes + `::bigint[]) s (id, minutes) JOIN mod_projects.tasks c ON c.id = s.id
		WHERE c.id = t.id OR c.parent_id = t.id)`
}

// spentOn has the tasks of the agency with hours, and how many minutes each one has.
func spentOn(ctx context.Context, tx sdk.Tx) (ids []string, minutes []int64, err error) {
	spent, err := tx.Spent(ctx, taskKind)
	ids, minutes = []string{}, []int64{}
	for id, sum := range spent {
		ids, minutes = append(ids, id), append(minutes, sum)
	}

	return ids, minutes, err
}

// topTasks are the tasks that a list shows on lines of their own. A subtask is inside its task when both are
// in the list.
const topTasks = ` FROM found t WHERE (t.parent_id IS NULL OR NOT EXISTS (SELECT 1 FROM found m WHERE m.id = t.parent_id))`

const fromTasks = ` FROM mod_projects.tasks t WHERE true`

func matchingTasks(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	where, err := whichTasks(ctx, tx, q, today)
	if err != nil {
		return nil, err
	}

	return idsIn(ctx, tx, `SELECT t.id::text`+fromTasks+where.String()+orderOfTasks+` LIMIT `+where.Arg(limit), where.Args...)
}

func listTasks(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{Rows: []sdk.Row{}, Columns: []sdk.Column{
		{Label: "projects.task.status"}, {Label: "projects.task.people"}, {Label: "projects.project.due"},
	}}
	scope, alone := scopeOf(q), mixesClients(q)
	if len(q.With) == 0 {
		page.Tabs = []sdk.Tab{
			{Name: mine, Label: "projects.task.tab_mine"},
			{Name: following, Label: "projects.task.tab_following"},
			{Name: everyone, Label: "projects.task.tab_all"},
		}
		page.Tab, page.Description = scope, "projects.task.about_"+scope
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	where, err := whichTasks(ctx, tx, q, today)
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*), count(t.parent_id)`+fromTasks+where.String(), where.Args...).Scan(&page.Total, &page.Parts); err != nil {
		return nil, err
	}
	if q.View != "" { // The board has the tasks.
		page.Filters, err = taskFilters(ctx, tx, q, scope)

		return page, err
	}
	if scope == mine {
		if page.Groups, err = taskGroups(ctx, tx, where); err != nil {
			return nil, err
		}
	}

	type row struct {
		task
		group string
	}
	// What a person has to do goes by date, each subtask on its own.
	page.Nested = scope != mine && scope != following
	with, from := ``, fromTasks+where.String()
	matching := slices.Clone(where.Args)
	if page.Nested {
		with, from = `WITH found AS (SELECT t.*`+from+`) `, topTasks
	}
	if q.After != "" {
		from += ` AND (t.done_at IS NOT NULL, t.status = 'cancelled', t.waits_on IS NOT NULL, COALESCE(t.due_on, DATE 'infinity'), t.id) > (
			SELECT l.done_at IS NOT NULL, l.status = 'cancelled', l.waits_on IS NOT NULL, COALESCE(l.due_on, DATE 'infinity'), l.id FROM mod_projects.tasks l WHERE l.id = ` + where.Arg(q.After) + `::uuid)`
	}
	rows, err := tx.Query(ctx, with+`SELECT `+taskColumns+`, `+taskTime+from+orderOfTasks+` LIMIT `+where.Arg(sdk.PageSize+1), where.Args...)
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
	var listed []string // the subtasks that pass the filters too
	if page.Nested {
		listed, err = idsIn(ctx, tx, `SELECT t.id::text`+fromTasks+where.String()+
			` AND t.parent_id = ANY($`+strconv.Itoa(len(matching)+1)+`::uuid[])`, append(matching, idsOf(all))...)
		if err != nil {
			return nil, err
		}
	}
	for _, one := range found {
		line := show.row(tx, one.task, alone)
		if q.With["client"] != "" {
			line.Within = show.projects[one.ProjectID].Name
		}
		line.Parts = show.partsIn(tx, one.task, listed)
		if scope == mine {
			line.Group = one.group
		}
		page.Rows = append(page.Rows, line)
	}
	if scope == everyone && q.Search == "" {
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
	page.Filters, err = taskFilters(ctx, tx, q, scope)
	page.Empty = "projects.task.empty"
	switch {
	case narrowed(q):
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

func taskGroups(ctx context.Context, tx sdk.Tx, where *sdk.Where) ([]sdk.Group, error) {
	rows, err := tx.Query(ctx, `SELECT `+taskTime+`, count(*)`+fromTasks+where.String()+` GROUP BY 1`, where.Args...)
	groups, err := sdk.Collect(rows, err, func(row sdk.Scanner, g *sdk.Group) error {
		err := row.Scan(&g.Name, &g.Count)
		g.Label = "projects.task_time." + g.Name

		return err
	})
	order := []string{"late", "today", "week", "later", "undated", "waiting", "done", cancelled}
	slices.SortFunc(groups, func(a, b sdk.Group) int { return slices.Index(order, a.Name) - slices.Index(order, b.Name) })

	return groups, err
}

// taskFilters offers only what the tasks of this list have.
func taskFilters(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, scope string) ([]sdk.Filter, error) {
	among := sdk.NewWhere()
	inScope(among, scope, false)
	ids := func(column string) ([]string, error) {
		return idsIn(ctx, tx, `SELECT id FROM (SELECT DISTINCT `+column+` AS id`+fromTasks+among.String()+`) i WHERE id IS NOT NULL`, among.Args...)
	}
	statuses, err := statusesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	filters := []sdk.Filter{{
		Name: "status", Label: "projects.task.status", Options: statusChoices(statuses.all()), Value: q.Chosen("status", open), Usual: []string{open},
	}}

	parts, err := ids(`CASE WHEN t.parent_id IS NOT NULL THEN 'part' END`)
	if err != nil {
		return nil, err
	}
	if len(parts) > 0 {
		filters = append(filters, sdk.Filter{Name: "level", Label: "projects.task.level", Value: q.Chosen("level"), Options: []sdk.Option{
			{Value: "main", Label: "projects.task.level_main", Icon: sdk.IconTasks}, {Value: "part", Label: "projects.task.parts", Icon: sdk.IconPart},
		}})
	}
	if mixesClients(q) {
		clientIDs, err := ids(clientOfTask + `::text`)
		if err != nil {
			return nil, err
		}
		clients, err := clientChoices(ctx, tx, clientIDs)
		if err != nil {
			return nil, err
		}
		filters = append(filters, sdk.Filter{
			Name: "client", Label: "projects.project.client", Options: append(clients, sdk.Option{Value: nobody, Label: "projects.filters.no_client"}), Value: q.Chosen("client"),
		})
	}
	if q.With["project"] == "" {
		projectIDs, err := ids(`t.project_id::text`)
		if err != nil {
			return nil, err
		}
		known, err := projectsByID(ctx, tx, projectIDs...)
		if err != nil {
			return nil, err
		}
		projects := []sdk.Option{}
		for id, p := range known {
			projects = append(projects, sdk.Option{Value: id, Text: p.Name})
		}
		slices.SortFunc(projects, byText)
		filters = append(filters, sdk.Filter{Name: "project", Label: "projects.project.one", Options: projects, Value: q.Chosen("project")})
	}
	if scope != mine {
		workers, err := ids(`UNNEST(t.people)::text`)
		if err != nil {
			return nil, err
		}
		people, err := peopleChoices(ctx, tx, workers)
		if err != nil {
			return nil, err
		}
		filters = append(filters, sdk.Filter{
			Name: "people", Label: "projects.task.person", Options: append(people, sdk.Option{Value: nobody, Label: "projects.task.nobody"}), Value: q.Chosen("people"),
		})
	}
	tags, err := tagChoices(ctx, tx)
	if err != nil {
		return nil, err
	}
	channels, err := channelsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	places := channelSet(slices.Clone(channels))
	for i := range places { // Tasks may still have those that no longer have a use.
		places[i].off = false
	}
	writers, err := ids(`t.author_id::text`)
	if err != nil {
		return nil, err
	}
	authors, err := peopleChoices(ctx, tx, writers)

	return append(filters,
		dayFilter(q, "due", "projects.project.due", "projects.project.no_due", true),
		dayFilter(q, "start", "projects.project.start", "projects.project.no_start", false),
		sdk.Filter{Name: "priority", Label: "projects.task.priority", Options: priorityChoices(), Value: q.Chosen("priority")},
		sdk.Filter{Name: "channel", Label: "projects.task.channel", Options: places.options(nil), Value: q.Chosen("channel")},
		sdk.Filter{Name: "tag", Label: "projects.filters.tag", Options: tags, Value: q.Chosen("tag")},
		sdk.Filter{Name: "hours", Label: "projects.tabs.hours", Value: q.Chosen("hours"), Options: []sdk.Option{
			{Value: "over", Label: "projects.filters.hours_over", Icon: sdk.IconWaiting}, {Value: "none", Label: "projects.filters.hours_none"},
		}},
		sdk.Filter{Name: "author", Label: "projects.task.author", Options: authors, Value: q.Chosen("author")}), err
}

// priorityChoices starts with the highest.
func priorityChoices() []sdk.Option {
	options := []sdk.Option{}
	for _, priority := range slices.Backward(priorities) {
		look := map[string]sdk.Option{
			"low": {Icon: sdk.IconLow}, "normal": {Icon: sdk.IconNormal}, "high": {Icon: sdk.IconHigh}, "urgent": {Icon: sdk.IconUrgent, Tone: sdk.ToneDanger},
		}[priority]
		look.Value, look.Label = priority, "projects.priority."+priority
		options = append(options, look)
	}

	return options
}

// taskLookup holds what is around some tasks.
type taskLookup struct {
	lookup
	projects map[string]project
	items    map[string][2]int // How many items are done, of how many.
	statuses statusSet
	inside   map[string][]task // The subtasks of each task.
	repeats  map[string]bool
	stages   map[string]stage
	channels channelSet
	after    map[string]string  // The step before each one, whatever its status.
	before   map[string]waiting // The open step before some, by the ID of that one.
}

func lookUpTasks(ctx context.Context, tx sdk.Tx, today string, tasks ...task) (l taskLookup, err error) {
	var ids, projects, clients, people []string
	for _, t := range tasks {
		if t.ParentID == "" {
			ids = append(ids, t.ID)
		}
	}
	if l.inside, err = partsOf(ctx, tx, ids...); err != nil {
		return l, err
	}
	l.after = map[string]string{}
	for _, t := range tasks {
		for i, part := range l.inside[t.ID] {
			if t.FlowID != "" && i > 0 {
				l.after[part.ID] = l.inside[t.ID][i-1].ID
			}
		}
	}
	for _, parts := range l.inside {
		tasks = append(slices.Clip(tasks), parts...)
	}
	if l.before, err = waitedFor(ctx, tx, tasks); err != nil {
		return l, err
	}
	for _, one := range l.before {
		people = append(people, one.people...)
	}
	ids = nil
	for _, t := range tasks {
		ids, projects = append(ids, t.ID), append(projects, t.ProjectID)
		people = append(append(append(people, t.People...), t.Followers...), append(split(t.BackBy), t.AuthorID)...)
		clients = append(clients, split(t.ClientID)...)
	}
	l.today = today
	if l.statuses, err = statusesOf(ctx, tx); err != nil {
		return l, err
	}
	if l.channels, err = channelsOf(ctx, tx); err != nil {
		return l, err
	}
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
	if l.repeats, err = repeatingAmong(ctx, tx, "task_id", ids); err != nil {
		return l, err
	}
	stages := []string{}
	for _, t := range tasks {
		stages = append(stages, t.StageID, t.ParentStage)
	}
	if l.stages, err = stagesByID(ctx, tx, stages...); err != nil {
		return l, err
	}
	type count struct {
		id          string
		done, items int
	}
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, COALESCE(i.done, 0), COALESCE(i.items, 0)
		FROM UNNEST($1::uuid[]) t (id) LEFT JOIN LATERAL (
			SELECT count(i.done_at) AS done, count(*) AS items FROM mod_projects.checklists c
			JOIN mod_projects.checklist_items i ON i.checklist_id = c.id AND i.removed_at IS NULL
			WHERE c.task_id = t.id AND c.removed_at IS NULL) i ON true`, ids)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.done, &c.items) })
	l.items = map[string][2]int{}
	for _, c := range counts {
		l.items[c.id] = [2]int{c.done, c.items}
	}

	return l, err
}

func (l taskLookup) due(t task) sdk.Cell {
	if t.DueOn == "" {
		return sdk.NoValue("projects.project.no_due")
	}
	if !isOpen(t) || t.WaitsOn != "" { // Nobody is late before their turn.
		return sdk.DateCell(t.DueOn)
	}
	left := daysBetween(l.today, t.DueOn)

	return sdk.DueCell(t.DueOn, &left)
}

// forWhom is the client of a task, or why it has none.
func (l taskLookup) forWhom(t task) sdk.Cell {
	client := t.ClientID
	if t.ProjectID != "" {
		p, seen := l.projects[t.ProjectID]
		if !seen {
			return sdk.NoValue("projects.task.other_project")
		}
		client = p.ClientID
	}
	if client == "" {
		return sdk.NoValue("projects.task.internal_short")
	}

	return sdk.ClientCell(l.clients[client])
}

// row is a line of a list. A list of the tasks of one project does not repeat it in each line.
func (l taskLookup) row(tx sdk.Tx, t task, alone bool) sdk.Row {
	row := sdk.Row{
		ID: t.ID, Title: t.Title, Status: t.Status, Tags: l.tags[t.ID], Own: t.isFor(tx),
		Pending: l.items[t.ID][1] - l.items[t.ID][0], Muted: !isOpen(t), PartOf: t.wholeOf(), Repeats: l.repeats[t.ID],
		Marks: published(t), Waits: l.waits(t),
	}
	if alone {
		client := l.forWhom(t)
		row.For, row.Within = &client, l.projects[t.ProjectID].Name
	}
	if s, ok := l.stages[t.StageID]; ok {
		row.Stage = s.tag()
	}
	due := l.due(t)
	due.Mark = markOf(t)
	row.Cells = []sdk.Cell{sdk.StatusCell(t.Status), sdk.PeopleCell(namesOf(l.people, t.People)), due}

	return row
}

// partsIn are the subtasks of a task, for a line, a card, or a page that has it. Only a list has cells.
func (l taskLookup) partsIn(tx sdk.Tx, t task, listed []string) []sdk.Card {
	parts := []sdk.Card{}
	for _, part := range l.inside[t.ID] {
		card := l.card(tx, part, false)
		if slices.Contains(listed, part.ID) {
			card.Cells = l.row(tx, part, false).Cells
		}
		parts = append(parts, card)
	}

	return parts
}

// markOf calls attention to a high priority.
func markOf(t task) *sdk.Mark {
	switch t.Priority {
	case "high":
		return &sdk.Mark{Icon: sdk.IconHigh, Label: "projects.priority.high"}
	case "urgent":
		return &sdk.Mark{Icon: sdk.IconUrgent, Label: "projects.priority.urgent", Tone: sdk.ToneDanger}
	}

	return nil
}
