package projects

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The projects that deliver what the agency sold (EM-106). An order says which services, and never what they cost. Each one
// brings the stages and the tasks of its template, or one task with its name.

// maxOffered is how many projects of a client somebody chooses from.
const maxOffered = 200

func works() *sdk.Works {
	return &sdk.Works{Templates: workTemplates, Place: placeWork, OfClient: workOfClient, States: workStates, Exist: existing}
}

func workTemplates(ctx context.Context, tx sdk.Tx) ([]sdk.Option, error) {
	all, err := libraryOf(ctx, tx)
	options := []sdk.Option{}
	for _, t := range all.of(kind) {
		options = append(options, sdk.Option{Value: t.ID, Text: t.Name})
	}

	return options, err
}

func placeWork(ctx context.Context, tx sdk.Tx, order sdk.Order) (string, error) {
	if order.Name = strings.TrimSpace(order.Name); order.Name == "" || utf8.RuneCountInString(order.Name) > maxName {
		return "", &sdk.FieldError{Field: "name", Key: "projects.errors.work_name"}
	}
	if order.Due != "" && order.Due < order.Start {
		return "", &sdk.FieldError{Field: "due", Key: "projects.errors.due_before_start"}
	}
	active, err := inTeam(ctx, tx)
	if err != nil {
		return "", err
	}
	if !active(order.LeadID) {
		return "", &sdk.FieldError{Field: "lead", Key: "projects.errors.not_in_team"}
	}
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return "", err
	}
	p := project{
		ID: sdk.NewID(), Name: order.Name, ClientID: order.ClientID, Status: "planned", StartsOn: order.Start, DueOn: order.Due,
		LeadID: order.LeadID, Team: []string{order.LeadID}, Tabs: tabs,
	}
	rows, custom := make([][][]string, len(order.Parts)), ""
	for i, part := range order.Parts {
		t := all.find(kind, part.Template)
		if t == nil {
			continue
		}
		first, _, _ := t.firstTasks(all, &p, active)
		rows[i] = sdk.Values{"tasks": first}.Rows("tasks")
		custom = cmp.Or(custom, t.Custom)
	}
	if err := insert(ctx, tx, p, sdk.Target{Operation: sdk.Create}, sdk.Values{}); err != nil {
		return "", err
	}
	if custom != "" {
		if err := tx.SetFields(ctx, kind, map[string]string{p.ID: custom}); err != nil {
			return "", err
		}
	}
	for i, part := range order.Parts {
		if len(rows[i]) == 0 { // Nothing to copy, and the service still needs somebody.
			one := task{Title: part.Name, ProjectID: p.ID, Status: todo, Priority: "normal", StartsOn: p.StartsOn, DueOn: p.DueOn, People: []string{p.LeadID}, ServiceID: part.ID, Service: part.Name}
			if err := insertTask(ctx, tx, &one, nil); err != nil {
				return "", err
			}

			continue
		}
		if err := plantProject(ctx, tx, p, part.Template, rows[i], part); err != nil {
			return "", err
		}
	}

	return p.ID, nil
}

func workOfClient(ctx context.Context, tx sdk.Tx, client string) ([]sdk.Option, error) {
	rows, err := tx.Query(ctx, selectProjects+` WHERE p.client_id = $1 AND p.status <> 'cancelled' ORDER BY p.status = 'done', p.id DESC LIMIT $2`, client, maxOffered)
	all, err := sdk.Collect(rows, err, scan)
	options := []sdk.Option{}
	for _, p := range all {
		options = append(options, sdk.Option{Value: p.ID, Text: p.Name + " (" + p.Code + ")"})
	}

	return options, err
}

// workStates counts the main tasks that the person sees.
func workStates(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.WorkState, error) {
	projects, err := projectsByID(ctx, tx, ids...)
	if err != nil || len(projects) == 0 {
		return nil, err
	}
	leads, seen := []string{}, []string{}
	for id, p := range projects {
		leads, seen = append(leads, p.LeadID), append(seen, id)
	}
	people, err := tx.People(ctx, leads...)
	if err != nil {
		return nil, err
	}
	states := map[string]sdk.WorkState{}
	for id, p := range projects {
		at := slices.IndexFunc(statuses, func(one sdk.Status) bool { return one.Value == p.Status })
		states[id] = sdk.WorkState{Title: p.Name, Status: sdk.LabelCell(statuses[at].Label), Lead: people[p.LeadID], Open: map[string]int{}}
	}
	type count struct {
		project, service string
		done, total      int64
		open             int
	}
	rows, err := tx.Query(ctx, `
		SELECT t.project_id::text, COALESCE(t.service_id::text, ''), count(t.done_at) FILTER (WHERE `+deliverable+`), count(*) FILTER (WHERE `+deliverable+`), count(*) FILTER (WHERE t.done_at IS NULL)
		FROM mod_projects.tasks t WHERE t.project_id = ANY($1::uuid[]) AND t.parent_id IS NULL GROUP BY 1, 2`, seen)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error {
		return row.Scan(&c.project, &c.service, &c.done, &c.total, &c.open)
	})
	for _, one := range counts {
		s := states[one.project]
		s.Done, s.Total, s.OpenAll = s.Done+one.done, s.Total+one.total, s.OpenAll+one.open
		if one.service != "" && one.open > 0 {
			s.Open[one.service] = one.open
		}
		states[one.project] = s
	}

	return states, err
}

func existing(ctx context.Context, tx sdk.Tx, ids []string) ([]string, error) {
	return idsIn(ctx, tx, `SELECT p.id::text FROM mod_projects.projects p WHERE p.tenant_id = core.rls_tenant_id() AND p.id = ANY($1::uuid[])`, ids)
}

// taskWorks lets another module start one task, such as a contract with something to do before anybody signs it (EM-112).
func taskWorks() *sdk.Works {
	return &sdk.Works{Place: placeTask, OfClient: tasksToOffer, States: taskStates, Exist: existingTasks}
}

func placeTask(ctx context.Context, tx sdk.Tx, order sdk.Order) (string, error) {
	if order.Name = strings.TrimSpace(order.Name); order.Name == "" || utf8.RuneCountInString(order.Name) > maxName {
		return "", &sdk.FieldError{Field: "name", Key: "projects.errors.work_task_name"}
	}
	active, err := inTeam(ctx, tx)
	if err != nil {
		return "", err
	}
	if !active(order.LeadID) {
		return "", &sdk.FieldError{Field: "lead", Key: "projects.errors.not_in_team"}
	}
	one := task{Title: order.Name, ClientID: order.ClientID, Status: todo, Priority: "normal", StartsOn: order.Start, DueOn: order.Due, People: []string{order.LeadID}}

	err = insertTask(ctx, tx, &one, nil)

	return one.ID, err
}

// tasksToOffer has the main tasks of a client, also those of its projects, and the open ones first.
func tasksToOffer(ctx context.Context, tx sdk.Tx, client string) ([]sdk.Option, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, t.title, COALESCE((SELECT p.name FROM mod_projects.projects p WHERE p.id = t.project_id), '')
		FROM mod_projects.tasks t WHERE t.parent_id IS NULL AND t.status <> 'cancelled' AND `+clientOfTask+` = $1
		ORDER BY t.done_at IS NOT NULL, t.id DESC LIMIT $2`, client, maxOffered)

	return sdk.Collect(rows, err, func(row sdk.Scanner, o *sdk.Option) error {
		var project string
		if err := row.Scan(&o.Value, &o.Text, &project); err != nil {
			return err
		}
		if project != "" {
			o.Text += " (" + project + ")"
		}

		return nil
	})
}

func taskStates(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.WorkState, error) {
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.id = ANY($1::uuid[])`, ids)
	found, err := sdk.Collect(rows, err, scanTask)
	if err != nil {
		return nil, err
	}
	doers := []string{}
	for _, t := range found {
		doers = append(doers, t.People...)
	}
	people, err := tx.People(ctx, doers...)
	if err != nil {
		return nil, err
	}
	set, err := statusesOf(ctx, tx)
	states := map[string]sdk.WorkState{}
	for _, t := range found {
		status, _ := set.find(t.Status)
		state := sdk.WorkState{Title: t.Title, Status: sdk.Cell{Kind: "text", Text: status.Text, Label: status.Label}, People: namesOf(people, t.People), Due: t.DueOn}
		if t.Status != cancelled {
			state.Total = 1
		}
		if t.Status == done {
			state.Done = 1
		}
		if isOpen(t) {
			state.OpenAll = 1
		}
		states[t.ID] = state
	}

	return states, err
}

func existingTasks(ctx context.Context, tx sdk.Tx, ids []string) ([]string, error) {
	return idsIn(ctx, tx, `SELECT t.id::text FROM mod_projects.tasks t WHERE t.tenant_id = core.rls_tenant_id() AND t.id = ANY($1::uuid[])`, ids)
}
