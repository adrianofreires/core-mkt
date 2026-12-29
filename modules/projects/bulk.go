package projects

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What a change to many records does with the values that each one has.
const (
	adding    = "add"
	replacing = "replace"
	removing  = "remove"
	delaying  = "later"
	advancing = "earlier"
	setting   = "set"
	clearing  = "clear"
)

const maxDays = 365

func taskBulk() []sdk.Bulk {
	return []sdk.Bulk{
		{
			Name: "status", Version: 1, Label: "projects.task.status", Title: "projects.bulk.status", Icon: sdk.IconDone,
			Fields: func(ctx context.Context, tx sdk.Tx, _ []string) ([]sdk.Field, error) {
				statuses, err := statusesOf(ctx, tx)

				return []sdk.Field{choice("status", "projects.bulk.new_status", statuses.options())}, err
			},
			Each: onTask(func(_ context.Context, _ sdk.Tx, t *task, values sdk.Values) error {
				t.Status = values.Get("status")

				return nil
			}),
			Warn: warnOpenItems, Done: func(ctx context.Context, tx sdk.Tx, values sdk.Values) (sdk.Notice, error) {
				statuses, err := statusesOf(ctx, tx)
				if err != nil {
					return sdk.Notice{}, err
				}
				name, err := statuses.name(tx, values.Get("status"))

				return sdk.Notice{Key: "projects.bulk.status_done", Values: map[string]any{"name": name}}, err
			},
		},
		{
			Name: "assign", Version: 1, Label: "projects.bulk.assign", Title: "projects.bulk.assign", Icon: sdk.IconPeople, Permission: write,
			Fields: peopleFields, Each: onTask(assign), Done: said("projects.bulk.assign_done"),
		},
		{
			Name: "due", Version: 1, Label: "projects.project.due", Title: "projects.bulk.due", Icon: sdk.IconDate,
			Fields: dueFields, Each: onTask(func(_ context.Context, _ sdk.Tx, t *task, values sdk.Values) (err error) {
				t.DueOn, err = newDue(t.StartsOn, t.DueOn, values)

				return err
			}), Done: dueDone,
		},
		{
			Name: "priority", Version: 1, Label: "projects.task.priority", Title: "projects.bulk.priority", Icon: sdk.IconHigh,
			Fields: choose("priority", "projects.bulk.new_priority", priorityChoices()), Each: onTask(func(_ context.Context, _ sdk.Tx, t *task, values sdk.Values) error {
				t.Priority = values.Get("priority")

				return nil
			}),
			Done: doneAs("projects.bulk.priority_done", "priority", "projects.priority."),
		},
		{
			Name: "tags", Version: 1, Label: "projects.project.tags", Title: "projects.bulk.tags", Icon: sdk.IconTag,
			Fields: tagFields(taskKind, "tasks"), Each: tagTask, Done: tagsDone,
		},
		cancelBulk(),
		{
			Name: "delete", Label: "core.records.delete", Title: "projects.bulk.delete_tasks", Help: "projects.bulk.delete_tasks_help", Button: "core.bulk.delete",
			Icon: sdk.IconDelete, Permission: write, Danger: true,
			Each: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
				title, _, err := deleteTask(ctx, tx, id)

				return title, err
			},
			First: partsFirst,
			Warn: func(ctx context.Context, tx sdk.Tx, ids []string, _ sdk.Values) (sdk.Notice, error) {
				parts, err := warnCount(ctx, tx, "projects.bulk.parts_go", `
					SELECT count(*) FROM mod_projects.tasks WHERE parent_id = ANY($1::uuid[]) AND NOT id = ANY($1::uuid[])`, ids)
				if err != nil {
					return parts, err
				}
				repeats, err := warnCount(ctx, tx, "projects.bulk.repeats_stop", `
					SELECT count(*) FROM mod_projects.repeats WHERE task_id = ANY($1::uuid[])`, ids)
				if err != nil || repeats.Key == "" {
					return parts, err
				}
				if parts.Key != "" {
					repeats.Key, repeats.Values["parts"] = "projects.bulk.parts_go_repeats_stop", parts.Values["count"]
				}

				return repeats, nil
			},
			Done: said("core.bulk.deleted"),
		},
	}
}

func projectBulk() []sdk.Bulk {
	return []sdk.Bulk{
		{
			Name: "status", Version: 1, Label: "projects.project.status", Title: "projects.bulk.situation", Icon: sdk.IconDone, Permission: write,
			Fields: choose("status", "projects.bulk.new_situation", statusOptions()),
			Each: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
				p, err := find(ctx, tx, id)
				if err != nil {
					return "", err
				}
				if p.Status == values.Get("status") {
					return p.Name, sdk.ErrUnchanged
				}

				return setStatus(ctx, tx, id, values.Get("status"), "")
			},
			Warn: warnOpenTasks, Done: doneAs("projects.bulk.status_done", "status", "projects.status."),
		},
		{
			Name: "lead", Version: 1, Label: "projects.project.lead", Title: "projects.bulk.lead", Help: "projects.bulk.lead_help", Icon: sdk.IconPerson, Permission: write,
			Fields: func(ctx context.Context, tx sdk.Tx, _ []string) ([]sdk.Field, error) {
				people, err := tx.Team(ctx)
				var options []sdk.Option
				for _, person := range people {
					options = append(options, sdk.Option{Value: person.ID, Text: person.Name + ", " + person.RoleName})
				}

				return []sdk.Field{choice("lead", "projects.bulk.new_lead", options)}, err
			},
			Each: onProject(func(p *project, values sdk.Values) error {
				if p.LeadID = values.Get("lead"); !slices.Contains(p.Team, p.LeadID) {
					p.Team = append(slices.Clone(p.Team), p.LeadID)
				}

				return nil
			}),
			Done: func(ctx context.Context, tx sdk.Tx, values sdk.Values) (sdk.Notice, error) {
				people, err := tx.People(ctx, values.Get("lead"))

				return sdk.Notice{Key: "projects.bulk.lead_done", Values: map[string]any{"name": people[values.Get("lead")].Name}}, err
			},
		},
		{
			Name: "due", Version: 1, Label: "projects.project.due", Title: "projects.bulk.due", Icon: sdk.IconDate, Permission: write,
			Fields: dueFields, Each: onProject(func(p *project, values sdk.Values) (err error) {
				p.DueOn, err = newDue(p.StartsOn, p.DueOn, values)

				return err
			}), Done: dueDone,
		},
		{
			Name: "tags", Version: 1, Label: "projects.project.tags", Title: "projects.bulk.tags", Icon: sdk.IconTag, Permission: write,
			Fields: tagFields(kind, "projects"), Each: tagProject, Done: tagsDone,
		},
	}
}

// choice is a field where the person has to choose something.
func choice(name, label string, options []sdk.Option) sdk.Field {
	return sdk.Field{
		Name: name, Kind: sdk.FieldSelect, Label: label, Required: true, Value: []string{""},
		Options: append([]sdk.Option{{Label: "core.bulk.choose"}}, options...),
	}
}

func choose(name, label string, options []sdk.Option) func(context.Context, sdk.Tx, []string) ([]sdk.Field, error) {
	return func(context.Context, sdk.Tx, []string) ([]sdk.Field, error) {
		return []sdk.Field{choice(name, label, options)}, nil
	}
}

func modes(texts map[string]string, order ...string) sdk.Field {
	field := sdk.Field{Name: "mode", Kind: sdk.FieldSelect, Label: "core.bulk.mode", Required: true, Value: order[:1]}
	for _, mode := range order {
		field.Options = append(field.Options, sdk.Option{Value: mode, Label: texts[mode]})
	}

	return field
}

func peopleFields(ctx context.Context, tx sdk.Tx, _ []string) ([]sdk.Field, error) {
	people, err := tx.Team(ctx)
	options := []sdk.Option{}
	for _, person := range people {
		option := sdk.PersonOption(person)
		option.Text += ", " + person.RoleName
		options = append(options, option)
	}

	return []sdk.Field{
		modes(map[string]string{adding: "projects.bulk.people_add", replacing: "projects.bulk.people_replace", removing: "projects.bulk.people_remove"}, adding, replacing, removing),
		{Name: "people", Kind: sdk.FieldChoices, Label: "projects.bulk.people", Required: true, Options: options},
	}, err
}

// tagFields offers nothing about a record that the policies of its table hide.
func tagFields(kind, table string) func(context.Context, sdk.Tx, []string) ([]sdk.Field, error) {
	return func(ctx context.Context, tx sdk.Tx, ids []string) ([]sdk.Field, error) {
		seen, err := idsIn(ctx, tx, `SELECT id::text FROM mod_projects.`+table+` WHERE id = ANY($1::uuid[])`, ids)
		if err != nil {
			return nil, err
		}

		return sdk.TagFields(ctx, tx, kind, seen)
	}
}

func dueFields(context.Context, sdk.Tx, []string) ([]sdk.Field, error) {
	return []sdk.Field{
		modes(map[string]string{
			delaying: "projects.bulk.due_later", advancing: "projects.bulk.due_earlier", setting: "projects.bulk.due_set", clearing: "projects.bulk.due_clear",
		}, delaying, advancing, setting, clearing),
		{
			Name: "days", Kind: sdk.FieldNumber, Label: "projects.bulk.days", Hint: "projects.bulk.days_help", Required: true, Min: 1, Max: maxDays, Value: []string{"7"},
			When: "mode", Is: []string{delaying, advancing},
		},
		{Name: "date", Kind: sdk.FieldDate, Label: "projects.bulk.new_due", Required: true, When: "mode", Is: []string{setting}},
	}, nil
}

// newDue returns the due date that the person chose for a record that starts and ends on these dates.
func newDue(start, due string, values sdk.Values) (string, error) {
	next := ""
	switch mode := values.Get("mode"); mode {
	case setting:
		next = values.Get("date")
	case delaying, advancing:
		if due == "" {
			return due, &sdk.Refusal{Key: "projects.bulk.no_due"}
		}
		days, _ := strconv.Atoi(values.Get("days")) // The Core checked it.
		if mode == advancing {
			days = -days
		}
		next = later(due, days)
	}
	if start != "" && next != "" && next < start {
		return due, &sdk.Refusal{Key: "projects.bulk.before_start"}
	}

	return next, nil
}

// onTask changes a task as its page would. Whoever only reads it changes nothing.
func onTask(change func(context.Context, sdk.Tx, *task, sdk.Values) error) func(context.Context, sdk.Tx, string, sdk.Values) (string, error) {
	return func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
		before, err := taskToChange(ctx, tx, id)
		if err != nil {
			return before.Title, err
		}
		t := before
		if err := change(ctx, tx, &t, values); err != nil {
			return t.Title, err
		}
		if t.Status == before.Status && t.DueOn == before.DueOn && t.Priority == before.Priority && sameSet(t.People, before.People) {
			return t.Title, sdk.ErrUnchanged
		}

		if t.WaitsOn != "" && t.Status != before.Status {
			return t.Title, &sdk.Refusal{Key: "projects.errors.step_waits"}
		}
		if err := updateTask(ctx, tx, before, t, nil); err != nil {
			return t.Title, stayInTask(err)
		}
		_, _, err = measure(ctx, tx, before, t)

		return t.Title, err
	}
}

// taskToChange is lockTask, but it says the name of a task that the person only reads.
func taskToChange(ctx context.Context, tx sdk.Tx, id string) (task, error) {
	t, err := findTask(ctx, tx, id)
	if err != nil {
		return t, err
	}
	if !t.isFor(tx) {
		return t, &sdk.Refusal{Key: "projects.bulk.only_people"}
	}

	return lockTask(ctx, tx, id)
}

func assign(ctx context.Context, tx sdk.Tx, t *task, values sdk.Values) error {
	chosen, mode := values["people"], values.Get("mode")
	if mode != removing && t.ProjectID != "" {
		if out, err := outsiders(ctx, tx, t.ProjectID, chosen); err != nil {
			return err
		} else if out != nil {
			return out
		}
	}
	switch mode {
	case adding:
		t.People = append(slices.Clone(t.People), slices.DeleteFunc(slices.Clone(chosen), func(id string) bool { return slices.Contains(t.People, id) })...)
	case replacing:
		t.People = chosen
	case removing:
		t.People = slices.DeleteFunc(slices.Clone(t.People), func(id string) bool { return slices.Contains(chosen, id) })
	}

	return nil
}

func tagTask(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
	t, err := taskToChange(ctx, tx, id)
	if err != nil {
		return t.Title, err
	}
	names, err := sdk.ChangedTags(ctx, tx, taskKind, id, values)
	if err != nil {
		return t.Title, err
	}

	return t.Title, updateTask(ctx, tx, t, t, &names)
}

// onProject changes a project as its form would.
func onProject(change func(*project, sdk.Values) error) func(context.Context, sdk.Tx, string, sdk.Values) (string, error) {
	return func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
		before, err := find(ctx, tx, id)
		if err != nil {
			return "", err
		}
		p := before
		if err := change(&p, values); err != nil {
			return p.Name, err
		}
		if p.LeadID == before.LeadID && p.DueOn == before.DueOn {
			return p.Name, sdk.ErrUnchanged
		}
		tags, err := tx.TagsOf(ctx, kind, id)
		if err != nil {
			return p.Name, err
		}

		return p.Name, update(ctx, tx, p, tagNames(tags[id]))
	}
}

func tagProject(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
	p, err := lock(ctx, tx, id)
	if err != nil {
		return "", err
	}
	names, err := sdk.ChangedTags(ctx, tx, kind, id, values)
	if err != nil {
		return p.Name, err
	}

	return p.Name, update(ctx, tx, p, names)
}

func warnOpenItems(ctx context.Context, tx sdk.Tx, ids []string, values sdk.Values) (sdk.Notice, error) {
	if values.Get("status") != done {
		return sdk.Notice{}, nil
	}

	var parts, items int
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT count(DISTINCT p.parent_id) FROM mod_projects.tasks p
			WHERE p.parent_id = ANY($1::uuid[]) AND p.done_at IS NULL AND NOT p.id = ANY($1::uuid[])),
			(SELECT count(DISTINCT c.task_id) FROM mod_projects.checklists c
			JOIN mod_projects.checklist_items i ON i.checklist_id = c.id AND i.removed_at IS NULL AND i.done_at IS NULL
			WHERE c.task_id = ANY($1::uuid[]) AND c.removed_at IS NULL)`, ids).Scan(&parts, &items); err != nil {
		return sdk.Notice{}, err
	}
	switch {
	case parts > 0 && items > 0:
		return sdk.Notice{Key: "projects.bulk.open_both", Values: map[string]any{"parts": parts, "items": items}}, nil
	case parts > 0:
		return sdk.Notice{Key: "projects.bulk.open_parts", Values: map[string]any{"count": parts}}, nil
	case items > 0:
		return sdk.Notice{Key: "projects.bulk.open_items", Values: map[string]any{"count": items}}, nil
	}

	return sdk.Notice{}, nil
}

func warnOpenTasks(ctx context.Context, tx sdk.Tx, ids []string, values sdk.Values) (sdk.Notice, error) {
	if status := values.Get("status"); status != "done" && status != "cancelled" {
		return sdk.Notice{}, nil
	}

	return warnCount(ctx, tx, "projects.bulk.open_tasks", `
		SELECT count(*) FROM mod_projects.tasks WHERE project_id = ANY($1::uuid[]) AND done_at IS NULL AND parent_id IS NULL`, ids)
}

func warnCount(ctx context.Context, tx sdk.Tx, key, query string, ids []string) (sdk.Notice, error) {
	var count int
	if err := tx.QueryRow(ctx, query, ids).Scan(&count); err != nil || count == 0 {
		return sdk.Notice{}, err
	}

	return sdk.Notice{Key: key, Values: map[string]any{"count": count}}, nil
}

func said(key string) func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
	return func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) { return sdk.Notice{Key: key}, nil }
}

// doneAs names the option that the person chose, whose text is the prefix and its value.
func doneAs(key, field, prefix string) func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
	return func(_ context.Context, tx sdk.Tx, values sdk.Values) (sdk.Notice, error) {
		name, err := tx.Text(prefix+values.Get(field), nil)

		return sdk.Notice{Key: key, Values: map[string]any{"name": name}}, err
	}
}

func dueDone(_ context.Context, tx sdk.Tx, values sdk.Values) (sdk.Notice, error) {
	notice := sdk.Notice{Key: "projects.bulk.due_done_" + values.Get("mode"), Values: map[string]any{}}
	switch values.Get("mode") {
	case setting:
		date, err := tx.Date(values.Get("date"))
		notice.Values["date"] = date

		return notice, err
	case delaying, advancing:
		notice.Values["days"], _ = strconv.Atoi(values.Get("days"))
	}

	return notice, nil
}

func tagsDone(_ context.Context, _ sdk.Tx, values sdk.Values) (sdk.Notice, error) {
	return sdk.Notice{Key: "core.bulk.tags_done_" + values.Get("mode")}, nil
}

// clientWork tells the Core which clients have projects that are not finished.
func clientWork() sdk.ClientWork {
	return sdk.ClientWork{
		Permission: read, Label: "projects.project.title", Column: "projects.clients.open",
		With: "projects.clients.with", Without: "projects.clients.without", Refusal: "projects.clients.busy",
		Count: func(ctx context.Context, tx sdk.Tx) (map[string]int, error) {
			type count struct {
				client string
				open   int
			}
			rows, err := tx.Query(ctx, `
				SELECT p.client_id::text, count(*) FROM mod_projects.projects p
				WHERE p.tenant_id = core.rls_tenant_id() AND p.client_id IS NOT NULL AND `+isOpenProject+` GROUP BY 1`)
			counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.client, &c.open) })
			found := map[string]int{}
			for _, c := range counts {
				found[c.client] = c.open
			}

			return found, err
		},
	}
}

func exportTasks(ctx context.Context, tx sdk.Tx, ids []string, paper bool) (*sdk.Exported, error) {
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.id = ANY($1::uuid[])`+orderOfTasks, ids)
	found, err := sdk.Collect(rows, err, scanTask)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	show, err := lookUpTasks(ctx, tx, today, found...)
	if err != nil {
		return nil, err
	}
	out := &sdk.Exported{}
	tasks := slices.DeleteFunc(arrange(found), func(t task) bool {
		if t.ProjectID == "" {
			return false
		}
		// Whoever does not see the project does not know either whether it lets its tasks leave.
		p, seen := show.projects[t.ProjectID]
		if seen && p.has("tasks") && !p.HidesTasks {
			return false
		}
		out.Left = append(out.Left, sdk.Left{ID: t.ID, Title: t.Title, Why: &sdk.Refusal{Key: "projects.bulk.project_hides"}})

		return true
	})
	if len(tasks) == 0 {
		return out, nil
	}
	if !paper {
		table, err := show.table(tx, tasks, true)
		out.Tables = []sdk.Table{table}

		return out, err
	}

	write := &writer{tx: tx}
	part := sdk.DocumentPart{}
	for _, t := range tasks {
		client := show.forWhom(t)
		part.Entries = append(part.Entries, sdk.DocumentEntry{ID: t.ID, Title: t.Title, Detail: strings.Join(slices.DeleteFunc([]string{
			cmp.Or(client.Text, write.textIf(client.Label)), show.projects[t.ProjectID].Name, show.onPaper(write, t),
		}, func(text string) bool { return text == "" }), " · ")})
	}
	out.Document = &sdk.Document{Title: write.text("projects.task.title"), Parts: []sdk.DocumentPart{part}}

	return out, write.err
}

func exportProjects(ctx context.Context, tx sdk.Tx, ids []string, paper bool) (*sdk.Exported, error) {
	rows, err := tx.Query(ctx, selectProjects+` WHERE p.id = ANY($1::uuid[])`+orderOfProjects, ids)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil || len(found) == 0 {
		return &sdk.Exported{}, err
	}
	known, err := lookUp(ctx, tx, found...)
	if err != nil {
		return nil, err
	}
	if !paper {
		table, err := known.projectTable(tx, "projects", found...)

		return &sdk.Exported{Tables: []sdk.Table{table}}, err
	}
	write := &writer{tx: tx}
	doc := &sdk.Document{Title: write.text("projects.project.title")}
	for _, p := range found {
		doc.Parts = append(doc.Parts, sdk.DocumentPart{ID: p.ID, Title: p.Code + " " + p.Name, Facts: known.factsOnPaper(write, p)})
	}

	return &sdk.Exported{Document: doc}, write.err
}
