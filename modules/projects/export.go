package projects

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// withheld are the parts of an export that the settings of the project hide from its page.
func (p project) withheld() (parts []string) {
	if !p.has("tasks") {
		parts = append(parts, "tasks")
	}
	if !p.has("tasks") && !p.has("checklist") {
		parts = append(parts, "checklists")
	}
	if !p.has("activity") {
		parts = append(parts, "activity")
	}

	return parts
}

// contents is what an export of a project needs. Notes belong to who wrote them, so they never leave.
type contents struct {
	project
	parts      []string // Those chosen that the project shows.
	known      lookup
	tasks      []task
	show       taskLookup
	checklists []sdk.Checklist            // Of the project.
	ofTasks    map[string][]sdk.Checklist // By task.
	events     []sdk.Entry
}

func gather(ctx context.Context, tx sdk.Tx, id string, parts []string) (c contents, err error) {
	if c.project, err = find(ctx, tx, id); err != nil {
		return c, err
	}
	withheld := c.withheld()
	parts = slices.DeleteFunc(slices.Clone(parts), func(part string) bool { return slices.Contains(withheld, part) })
	if c.parts = parts; len(parts) == 0 {
		return c, sdk.ErrNotFound
	}
	if c.known, err = lookUp(ctx, tx, c.project); err != nil {
		return c, err
	}
	tasks, lists := slices.Contains(parts, "tasks"), slices.Contains(parts, "checklists")
	if c.has("tasks") && (tasks || lists) {
		rows, err := tx.Query(ctx, selectTasks+`
			WHERE t.project_id = $1 ORDER BY t.done_at IS NOT NULL, COALESCE(t.due_on, DATE 'infinity'), t.id`, id)
		if c.tasks, err = sdk.Collect(rows, err, scanTask); err != nil {
			return c, err
		}
		if c.show, err = lookUpTasks(ctx, tx, c.known.today, c.tasks...); err != nil {
			return c, err
		}
	}
	if lists {
		var ids []string
		for _, t := range c.tasks {
			ids = append(ids, t.ID)
		}
		if c.ofTasks, err = checklistsOf(ctx, tx, "task_id", ids...); err != nil {
			return c, err
		}
	}
	if lists && c.has("checklist") {
		own, err := checklistsOf(ctx, tx, "project_id", id)
		if err != nil {
			return c, err
		}
		c.checklists = own[id]
	}
	if slices.Contains(parts, "activity") {
		c.events, err = activity(ctx, tx, ofProject(id), 0)
	}

	return c, err
}

func export(ctx context.Context, tx sdk.Tx, id string, parts []string) (string, []sdk.Table, error) {
	c, err := gather(ctx, tx, id, parts)
	if err != nil {
		return "", nil, err
	}
	var tables []sdk.Table
	for _, part := range c.parts {
		var table sdk.Table
		switch part {
		case "project":
			table, err = c.projectTable(tx)
		case "description":
			table = sdk.Table{Name: "description", Columns: []string{"code", "name", "description"}, Rows: [][]string{{c.Code, c.Name, sdk.PlainText(c.Description)}}}
		case "tasks":
			table, err = c.taskTable(tx)
		case "checklists":
			table = c.checklistTable()
		case "activity":
			table, err = eventTable(tx, c.events)
		}
		if err != nil {
			return "", nil, err
		}
		tables = append(tables, table)
	}

	return c.Code, tables, nil
}

func (c contents) projectTable(tx sdk.Tx) (sdk.Table, error) {
	status, err := tx.Text("projects.status."+c.Status, nil)

	return sdk.Table{
		Name:    "project",
		Columns: []string{"code", "name", "client", "status", "start", "due", "lead", "team", "estimated_hours", "tags"},
		Rows: [][]string{{
			c.Code, c.Name, c.known.clients[c.ClientID].Name, status, c.StartsOn, c.DueOn, c.known.people[c.LeadID].Name,
			strings.Join(namesOf(c.known.people, c.Team), ", "), plainHours(c.Minutes), strings.Join(tagNames(c.known.tags[c.ID]), ", "),
		}},
	}, err
}

func (c contents) taskTable(tx sdk.Tx) (sdk.Table, error) {
	table := sdk.Table{Name: "tasks", Rows: [][]string{}, Columns: []string{
		"name", "status", "priority", "people", "followers", "start", "due", "estimated_hours", "tags", "description",
	}}
	for _, t := range c.tasks {
		status, err := tx.Text("projects.task_status."+t.Status, nil)
		if err != nil {
			return table, err
		}
		priority, err := tx.Text("projects.priority."+t.Priority, nil)
		if err != nil {
			return table, err
		}
		table.Rows = append(table.Rows, []string{
			t.Title, status, priority, strings.Join(namesOf(c.show.people, t.People), ", "), strings.Join(namesOf(c.show.people, t.Followers), ", "),
			t.StartsOn, t.DueOn, plainHours(t.Minutes), strings.Join(tagNames(c.show.tags[t.ID]), ", "), sdk.PlainText(t.Description),
		})
	}

	return table, nil
}

func (c contents) checklistTable() sdk.Table {
	table := sdk.Table{Name: "checklists", Columns: []string{"task", "checklist", "item", "description", "done_by"}, Rows: [][]string{}}
	add := func(task string, lists []sdk.Checklist) {
		for _, list := range lists {
			for _, item := range list.Items {
				table.Rows = append(table.Rows, []string{task, list.Name, item.Text, item.About, item.By})
			}
		}
	}
	add("", c.checklists)
	for _, t := range c.tasks {
		add(t.Title, c.ofTasks[t.ID])
	}

	return table
}

func eventTable(tx sdk.Tx, events []sdk.Entry) (sdk.Table, error) {
	table := sdk.Table{Name: "activity", Columns: []string{"at", "person", "event", "from", "to"}, Rows: [][]string{}}
	for _, e := range events {
		row, err := eventRow(tx, e)
		if err != nil {
			return table, err
		}
		table.Rows = append(table.Rows, row)
	}

	return table, nil
}

func eventRow(tx sdk.Tx, e sdk.Entry) ([]string, error) {
	event, err := tx.Text(e.Label, e.Values)
	if err != nil {
		return nil, err
	}
	from, err := cellText(tx, e.From)
	if err != nil {
		return nil, err
	}
	to, err := cellText(tx, e.To)

	return []string{e.At, e.Person, event, from, to}, err
}

// cellText is a value of a change as a text.
func cellText(tx sdk.Tx, cell *sdk.Cell) (string, error) {
	switch {
	case cell == nil:
		return "", nil
	case cell.Kind == "status":
		return tx.Text("projects.status."+cell.Text, nil)
	case cell.Kind == "hours":
		return plainHours(cell.Number), nil
	case cell.Kind == "people":
		return strings.Join(cell.People, ", "), nil
	case cell.Label != "":
		return tx.Text(cell.Label, nil)
	}

	return cell.Text, nil
}

func plainHours(minutes int64) string { return strconv.FormatFloat(float64(minutes)/60, 'f', -1, 64) }

// document is the same export, to read on paper.
func document(ctx context.Context, tx sdk.Tx, id string, parts []string) (string, *sdk.Document, error) {
	c, err := gather(ctx, tx, id, parts)
	if err != nil {
		return "", nil, err
	}
	parts = c.parts
	write := &writer{tx: tx}
	doc := &sdk.Document{Title: c.Name, Code: c.Code}
	if slices.Contains(parts, "project") {
		doc.Parts = append(doc.Parts, sdk.DocumentPart{Facts: c.factsOnPaper(write)})
	}
	if slices.Contains(parts, "description") && c.Description != "" {
		doc.Parts = append(doc.Parts, sdk.DocumentPart{Title: write.text("projects.project.about"), Rich: c.Description})
	}
	withLists := slices.Contains(parts, "checklists")
	if withLists && len(c.checklists) > 0 {
		doc.Parts = append(doc.Parts, sdk.DocumentPart{Title: write.text("projects.export.project_checklist"), Checklists: c.checklists})
	}
	if withTasks := slices.Contains(parts, "tasks"); withTasks || withLists {
		part := sdk.DocumentPart{Title: write.text("projects.tabs.tasks")}
		if !withTasks {
			part.Title = write.text("projects.export.task_checklists")
		}
		for _, t := range c.tasks {
			entry := sdk.DocumentEntry{Title: t.Title, Checklists: c.ofTasks[t.ID]}
			if withTasks {
				entry.Detail = strings.Join([]string{
					write.text("projects.task_status." + t.Status),
					write.or(strings.Join(namesOf(c.show.people, t.People), ", "), "projects.export.nobody"),
					write.date(t.DueOn, "projects.project.no_due"),
				}, " · ")
			}
			if withTasks || len(entry.Checklists) > 0 {
				part.Entries = append(part.Entries, entry)
			}
		}
		if len(part.Entries) > 0 {
			doc.Parts = append(doc.Parts, part)
		}
	}
	if len(c.events) > 0 {
		part := sdk.DocumentPart{Title: write.text("projects.tabs.activity")}
		var at []string
		for _, e := range c.events {
			at = append(at, e.At)
		}
		moments, err := tx.Moments(ctx, at...)
		if err != nil {
			return "", nil, err
		}
		for i, e := range c.events {
			row, err := eventRow(tx, e)
			if err != nil {
				return "", nil, err
			}
			detail := moments[i]
			if row[3] != "" || row[4] != "" {
				detail += " · " + write.textOf("projects.export.change", map[string]any{"from": row[3], "to": row[4]})
			}
			part.Entries = append(part.Entries, sdk.DocumentEntry{Title: e.Person + " " + row[2], Detail: detail})
		}
		doc.Parts = append(doc.Parts, part)
	}

	return c.Code, doc, write.err
}

func (c contents) factsOnPaper(write *writer) []sdk.DocumentFact {
	hours := write.text("projects.project.no_hours")
	if c.Minutes > 0 {
		hours = write.textOf("projects.export.hours", map[string]any{"hours": plainHours(c.Minutes)})
	}

	return []sdk.DocumentFact{
		{Name: write.text("projects.project.client"), Value: write.or(c.known.clients[c.ClientID].Name, "projects.project.internal")},
		{Name: write.text("projects.project.status"), Value: write.text("projects.status." + c.Status)},
		{Name: write.text("projects.project.lead"), Value: c.known.people[c.LeadID].Name},
		{Name: write.text("projects.project.hours"), Value: hours},
		{Name: write.text("projects.project.start"), Value: write.date(c.StartsOn, "projects.project.no_start")},
		{Name: write.text("projects.project.due"), Value: write.date(c.DueOn, "projects.project.no_due")},
		{Name: write.text("projects.project.team"), Value: strings.Join(namesOf(c.known.people, c.Team), ", ")},
		{Name: write.text("projects.project.tags"), Value: write.or(strings.Join(tagNames(c.known.tags[c.ID]), ", "), "projects.project.no_tags")},
	}
}

// writer translates many texts and keeps the first error.
type writer struct {
	tx  sdk.Tx
	err error
}

func (w *writer) text(key string) string { return w.textOf(key, nil) }

func (w *writer) textOf(key string, values map[string]any) string {
	text, err := w.tx.Text(key, values)

	return w.keep(text, err)
}

func (w *writer) keep(text string, err error) string {
	if w.err == nil {
		w.err = err
	}

	return text
}

func (w *writer) or(text, key string) string {
	if text != "" {
		return text
	}

	return w.text(key)
}

func (w *writer) date(day, key string) string {
	if day == "" {
		return w.text(key)
	}

	text, err := w.tx.Date(day)

	return w.keep(text, err)
}
