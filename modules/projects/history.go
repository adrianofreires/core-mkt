package projects

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// owner is the project or the task that an event, a note, or a checklist belongs to. The column is
// never something that a person sent.
type owner struct{ column, id string }

func ofProject(id string) owner { return owner{"project_id", id} }
func ofTask(id string) owner    { return owner{"task_id", id} }

// change is a field with the values that it had and has. The history keeps both, because nobody can
// find out later what the first one was. People, clients, and projects are IDs.
type change struct{ field, from, to string }

// changes lists the fields that differ.
type changes []change

func (c *changes) add(field, from, to string) {
	if from != to {
		*c = append(*c, change{field, from, to})
	}
}

// addSet ignores the order.
func (c *changes) addSet(field string, from, to []string) {
	if !sameSet(from, to) {
		*c = append(*c, change{field, strings.Join(from, ","), strings.Join(to, ",")})
	}
}

func (c changes) log(ctx context.Context, tx sdk.Tx, of owner) error {
	if err := c.publish(ctx, tx, of); err != nil {
		return err
	}
	for _, one := range c {
		if err := log(ctx, tx, of, "changed_"+one.field, map[string]string{"from": one.from, "to": one.to}); err != nil {
			return err
		}
	}

	return nil
}

func log(ctx context.Context, tx sdk.Tx, of owner, action string, details map[string]string) error {
	if details == nil {
		details = map[string]string{}
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO mod_projects.activity (id, tenant_id, `+of.column+`, actor_id, action, details) VALUES ($1, $2, $3, $4, $5, $6)`,
		sdk.NewID(), tx.Person().TenantID, of.id, tx.Person().MembershipID, action, string(raw))

	return err
}

// logTasks is log for the same thing in many tasks.
func logTasks(ctx context.Context, tx sdk.Tx, tasks []string, action string) error {
	return logTasksWith(ctx, tx, tasks, action, map[string]string{})
}

// logTasksWith is logTasks with the same details for all of them.
func logTasksWith(ctx context.Context, tx sdk.Tx, tasks []string, action string, details map[string]string) error {
	ids := make([]string, len(tasks))
	for i := range ids {
		ids[i] = sdk.NewID()
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	if field, ok := strings.CutPrefix(action, "changed_"); ok {
		if err := (changes{{field: field}}).publish(ctx, tx, ofTask(""), tasks...); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO mod_projects.activity (id, tenant_id, task_id, actor_id, action, details)
		SELECT n.id, $1, n.task, $2, $3, $4::jsonb FROM UNNEST($5::uuid[], $6::uuid[]) n (id, task)`,
		tx.Person().TenantID, tx.Person().MembershipID, action, string(raw), ids, tasks)

	return err
}

// logInProject tells the team of the project what happened to one of its tasks. Whoever does the task
// without seeing the project changes nothing there.
func logInProject(ctx context.Context, tx sdk.Tx, t task, action string) error {
	if t.ProjectID == "" || t.ParentID != "" { // A subtask is in the history of its task.
		return nil
	}
	var seen bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mod_projects.projects WHERE id = $1)`, t.ProjectID).Scan(&seen); err != nil || !seen {
		return err
	}

	return log(ctx, tx, ofProject(t.ProjectID), action, map[string]string{"title": t.Title})
}

func activityPanel(ctx context.Context, tx sdk.Tx, of owner) (sdk.Panel, error) {
	entries, err := activity(ctx, tx, of, recentActivity+1)
	panel := sdk.Panel{Kind: sdk.PanelEvents, Label: "projects.tabs.activity", Entries: entries}
	if len(entries) > recentActivity {
		panel.Entries, panel.Hint = entries[:recentActivity], "projects.activity.recent"
	}

	return panel, err
}

// ofParts are the events of a subtask that the history of its main task shows too.
var ofParts = []string{
	"changed_title", "changed_task_status", "changed_priority", "changed_start", "changed_due", "changed_hours", "changed_people",
}

// activity returns the latest events, the newest first. Each name is the current one.
func activity(ctx context.Context, tx sdk.Tx, of owner, limit int) ([]sdk.Entry, error) {
	rows, err := tx.Query(ctx, `
		SELECT a.id::text, a.actor_id::text, 'projects.activity.' || a.action, a.details::text,
			to_char(a.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), COALESCE(p.title, '')
		FROM mod_projects.activity a LEFT JOIN mod_projects.tasks p ON p.id = a.task_id AND p.parent_id = $1
		WHERE a.`+of.column+` = $1 OR p.id IS NOT NULL AND a.action = ANY($3::text[])
		ORDER BY a.id DESC LIMIT NULLIF($2::int, 0)`, of.id, limit, ofParts)
	entries, err := sdk.Collect(rows, err, func(row sdk.Scanner, e *sdk.Entry) error {
		var details string
		if err := row.Scan(&e.ID, &e.Person, &e.Label, &details, &e.At, &e.Title); err != nil {
			return err
		}

		return json.Unmarshal([]byte(details), &e.Values)
	})
	if err != nil {
		return nil, err
	}

	names, err := lookUpEvents(ctx, tx, entries)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		e := &entries[i]
		e.Mine = e.Person == tx.Person().MembershipID
		e.Person = names.people[e.Person].Name
		if strings.HasSuffix(e.Label, "born") { // Nobody did it.
			e.Mine, e.Person = false, ""
		}
		// The task has the same event as its project, but without the title.
		if _, titled := e.Values["title"]; e.Label == "projects.activity.task_born" && !titled {
			e.Label = "projects.activity.task_repeated"
		}
		if person, ok := e.Values["person"].(string); ok {
			e.Values["person"] = names.people[person].Name
		}
		if isAboutHours(e.Label) {
			if err := readHours(tx, e.Values); err != nil {
				return nil, err
			}
		}
		if field, ok := strings.CutPrefix(e.Label, "projects.activity.changed_"); ok {
			from, _ := e.Values["from"].(string)
			to, _ := e.Values["to"].(string)
			e.From, e.To = names.cell(field, from), names.cell(field, to)
			delete(e.Values, "from")
			delete(e.Values, "to")
			if field == "stage" {
				inside, _ := e.Values["projects"].(string)
				if slices.ContainsFunc(split(inside), func(id string) bool { _, seen := names.projects[id]; return !seen }) {
					e.From, e.To = nil, nil
				}
				delete(e.Values, "projects")
			}
		}
	}

	return entries, nil
}

// eventNames are the names of whom the events mention.
type eventNames struct {
	people   map[string]sdk.Person
	clients  map[string]sdk.Client
	projects map[string]project
	statuses statusSet
}

func lookUpEvents(ctx context.Context, tx sdk.Tx, entries []sdk.Entry) (n eventNames, err error) {
	var people, clients, projects []string
	for _, e := range entries {
		people = append(people, e.Person)
		if person, ok := e.Values["person"].(string); ok {
			people = append(people, person)
		}
		field, _ := strings.CutPrefix(e.Label, "projects.activity.changed_")
		for _, end := range []string{"from", "to"} {
			value, _ := e.Values[end].(string)
			switch field {
			case "stage":
				inside, _ := e.Values["projects"].(string)
				projects = append(projects, split(inside)...)
			case "people", "followers", "team", "lead":
				people = append(people, split(value)...)
			case "client":
				clients = append(clients, split(value)...)
			case "relation":
				if id, ok := strings.CutPrefix(value, "project:"); ok {
					projects = append(projects, id)
				} else if id, ok := strings.CutPrefix(value, "client:"); ok {
					clients = append(clients, id)
				}
			}
		}
	}
	if n.people, err = tx.People(ctx, people...); err != nil {
		return n, err
	}
	if n.clients, err = tx.ClientsByID(ctx, clients...); err != nil {
		return n, err
	}
	if n.statuses, err = statusesOf(ctx, tx); err != nil {
		return n, err
	}
	n.projects, err = projectsByID(ctx, tx, projects...)

	return n, err
}

// cell shows a value of a change, or nil for a field whose values are too long for a line.
func (n eventNames) cell(field, value string) *sdk.Cell {
	cell := sdk.TextCell(value)
	if value == "" {
		cell = sdk.NoValue("projects.activity.nothing")
	}
	switch field {
	case "description", "settings", "everyone", "stage_about", "stage_color":
		return nil
	case "stage":
		if value == "" {
			cell = sdk.NoValue("projects.task.no_stage")
		}
	case "status":
		cell = sdk.StatusCell(value)
	case "task_status":
		cell = sdk.StatusCell(value)
		if status, inUse := n.statuses.find(value); !inUse && value != cancelled {
			cell = sdk.Cell{Kind: "text", Text: status.Text, Label: status.Label}
		}
	case "priority":
		cell = sdk.LabelCell("projects.priority." + value)
	case "start", "due", "stage_start", "stage_due":
		if value != "" {
			cell = sdk.DateCell(value)
		}
	case "air":
		if value != "" {
			cell = sdk.MomentCell(value)
		}
	case "hours":
		if minutes := number(value); minutes > 0 {
			cell = sdk.HoursCell(minutes)
		} else {
			cell = sdk.NoValue("projects.activity.nothing")
		}
	case "people", "followers", "team", "lead":
		if value != "" {
			cell = sdk.PeopleCell(namesOf(n.people, split(value)))
		}
	case "client":
		if value != "" {
			cell = sdk.TextCell(n.clients[value].Name)
		}
	case "relation":
		if id, ok := strings.CutPrefix(value, "project:"); ok {
			cell = sdk.NoValue("projects.task.other_project")
			if p, ok := n.projects[id]; ok {
				cell = sdk.TextCell(p.Name)
			}
		} else if id, ok := strings.CutPrefix(value, "client:"); ok {
			cell = sdk.TextCell(n.clients[id].Name)
		}
	}
	cell.Href = ""

	return &cell
}

func namesOf(people map[string]sdk.Person, ids []string) []string {
	names := []string{}
	for _, id := range ids {
		if person, ok := people[id]; ok {
			names = append(names, person.Name)
		}
	}

	return names
}

func tagNames(tags []sdk.Tag) []string {
	names := []string{}
	for _, tag := range tags {
		names = append(names, tag.Name)
	}

	return names
}

// addTags compares names as the Core does, without the case.
func (c *changes) addTags(from []sdk.Tag, to []string) {
	lower := func(names []string) []string {
		all := []string{}
		for _, name := range names {
			all = append(all, strings.ToLower(name))
		}

		return all
	}
	if had := tagNames(from); !sameSet(lower(had), lower(to)) {
		sorted := slices.Sorted(slices.Values(to))
		*c = append(*c, change{"tags", strings.Join(had, ", "), strings.Join(sorted, ", ")})
	}
}
