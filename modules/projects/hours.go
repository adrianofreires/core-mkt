package projects

import (
	"context"
	"slices"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

// hoursTab is the tab of the hours of a project, which the Core draws.
const hoursTab = "hours"

func timedTasks() *sdk.Timed {
	return &sdk.Timed{
		Group: kind, GroupTab: hoursTab,
		Find: timedOf, Search: searchTimed, Within: timedIn, Open: openWork,
		Log: func(ctx context.Context, tx sdk.Tx, id, action string, details map[string]string) error {
			return log(ctx, tx, ofTask(id), action, details)
		},
	}
}

// timedOf describes tasks for their hours. Whoever does not see the project of their task still gets its ID and
// that of its client, without a name, because they decide what the hour is worth.
func timedOf(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.TimedRecord, error) {
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.id = ANY($1::uuid[])`, ids)
	found, err := sdk.Collect(rows, err, scanTask)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	parts, err := partsOf(ctx, tx, ids...)
	if err != nil {
		return nil, err
	}
	groups, clientIDs := []string{}, []string{}
	for _, t := range found {
		clientIDs = append(clientIDs, t.ClientID)
		if t.ProjectID != "" {
			groups = append(groups, t.ProjectID)
		}
	}
	seen, err := projectsByID(ctx, tx, groups...)
	if err != nil {
		return nil, err
	}
	for _, p := range seen {
		clientIDs = append(clientIDs, p.ClientID)
	}
	names, err := clientNames(ctx, tx, clientIDs)
	if err != nil {
		return nil, err
	}
	var all map[string]project
	if err := tx.WholeAgency(ctx, func() (err error) {
		all, err = projectsByID(ctx, tx, groups...)

		return err
	}); err != nil {
		return nil, err
	}

	records := map[string]sdk.TimedRecord{}
	for _, t := range found {
		p := seen[t.ProjectID]
		one := sdk.TimedRecord{
			ID: t.ID, Title: t.Title, WholeTitle: t.ParentTitle, Whole: t.ParentID, Planned: t.Minutes, Can: t.isFor(tx),
			GroupID: t.ProjectID, GroupTitle: p.Name, ClientID: t.ClientID, ClientTitle: names[t.ClientID].Name,
		}
		if t.ProjectID != "" {
			one.ClientID, one.ClientTitle = all[t.ProjectID].ClientID, names[p.ClientID].Name
		}
		one.Place = place(one.ClientTitle, one.GroupTitle)
		if inside := parts[t.ID]; len(inside) > 0 {
			one.Planned = sumOf(inside)
			for _, part := range inside {
				one.Parts = append(one.Parts, part.ID)
			}
		}
		records[t.ID] = one
	}

	return records, nil
}

// searchTimed has first the open tasks of the person, then the other open ones, and then those that are done.
func searchTimed(ctx context.Context, tx sdk.Tx, text string, limit int) ([]string, error) {
	where := sdk.NewWhere(tx.Person().MembershipID)
	if !tx.Can(write) {
		where.And(`$1::uuid = ANY(t.people) OR EXISTS (SELECT 1 FROM mod_projects.tasks m WHERE m.id = t.parent_id AND $1::uuid = ANY(m.people))`)
	}
	if text != "" {
		byClient, err := tx.FindClients(ctx, text)
		if err != nil {
			return nil, err
		}
		where.And(`STRPOS(core.search_text(t.title), core.search_text(?)) > 0 OR `+clientOfTask+` = ANY(?::uuid[]) OR EXISTS (
			SELECT 1 FROM mod_projects.projects p WHERE p.id = t.project_id AND STRPOS(core.search_text(CONCAT_WS(E'\n', p.name, p.code)), core.search_text(?)) > 0)`,
			text, byClient, text)
	}

	return idsIn(ctx, tx, `SELECT t.id::text FROM mod_projects.tasks t WHERE t.tenant_id = core.rls_tenant_id()`+where.String()+`
		ORDER BY t.done_at IS NOT NULL, NOT $1::uuid = ANY(t.people), COALESCE(t.done_at, '-infinity') DESC, COALESCE(t.due_on, DATE 'infinity'), t.id
		LIMIT `+where.Arg(limit), where.Args...)
}

func timedIn(ctx context.Context, tx sdk.Tx, id string) (*sdk.TimedGroup, error) {
	p, err := find(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	tasks, err := idsIn(ctx, tx, `SELECT id::text FROM mod_projects.tasks WHERE project_id = $1 ORDER BY id`, id)

	return &sdk.TimedGroup{Planned: p.Minutes, ClientID: p.ClientID, Records: tasks}, err
}

// openWork has the tasks without subtasks that are not done, except those of a project that is over.
func openWork(ctx context.Context, tx sdk.Tx) ([]sdk.OpenWork, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, t.estimated_minutes, ARRAY_TO_STRING(t.people, ','), COALESCE(t.starts_on::text, ''), COALESCE(t.due_on::text, '')
		FROM mod_projects.tasks t LEFT JOIN mod_projects.projects p ON p.id = t.project_id
		WHERE t.tenant_id = core.rls_tenant_id() AND t.done_at IS NULL AND (p.id IS NULL OR `+isOpenProject+`)
		  AND NOT EXISTS (SELECT 1 FROM mod_projects.tasks c WHERE c.parent_id = t.id)
		ORDER BY COALESCE(t.due_on, DATE 'infinity'), t.id`)

	return sdk.Collect(rows, err, func(row sdk.Scanner, w *sdk.OpenWork) error {
		var people string
		err := row.Scan(&w.ID, &w.Planned, &people, &w.Start, &w.Due)
		w.People = split(people)

		return err
	})
}

// readHours turns what the Core wrote about a change to the hours of someone into what people read.
func readHours(tx sdk.Tx, values map[string]any) error {
	if day, ok := values["day"].(string); ok {
		text, err := tx.Date(day)
		if err != nil {
			return err
		}
		values["day"] = text
	}
	for _, end := range []string{"from", "to"} {
		if text, ok := values[end].(string); ok {
			minutes, _ := strconv.ParseInt(text, 10, 64) // The Core wrote it.
			values[end] = sdk.Clock(minutes)
		}
	}

	return nil
}

var hoursActions = []string{"projects.activity." + sdk.HoursAdded, "projects.activity." + sdk.HoursChanged, "projects.activity." + sdk.HoursRemoved}

func isAboutHours(label string) bool { return slices.Contains(hoursActions, label) }
