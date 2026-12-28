package projects

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// withheld are the parts of an export that the settings of the project hide from its page.
func (p project) withheld() (parts []string) {
	if !p.has("tasks") {
		parts = append(parts, "tasks", "stages")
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
	stages     *sdk.Stages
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
		c.tasks = arrange(c.tasks)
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
	if slices.Contains(parts, "stages") {
		known, err := stagesOf(ctx, tx, id)
		if err != nil {
			return c, err
		}
		if c.stages, err = showStages(ctx, tx, c.project, known[id]); err != nil {
			return c, err
		}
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
			table, err = c.known.projectTable(tx, "project", c.project)
		case "description":
			table = sdk.Table{Name: "description", Columns: []string{"code", "name", "description"}, Rows: [][]string{{c.Code, c.Name, sdk.PlainText(c.Description)}}}
		case "stages":
			table = c.stageTable()
		case "tasks":
			table, err = c.show.table(tx, c.tasks, false)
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

func (c contents) stageTable() sdk.Table {
	table := sdk.Table{Name: "stages", Columns: []string{"name", "start", "due", "tasks", "done", "estimated_hours", "description"}, Rows: [][]string{}}
	for _, s := range c.stages.List {
		table.Rows = append(table.Rows, []string{s.Name, s.Start, s.Due, strconv.Itoa(s.Total), strconv.Itoa(s.Done), plainHours(s.Planned), s.About})
	}

	return table
}

func (l lookup) projectTable(tx sdk.Tx, name string, projects ...project) (sdk.Table, error) {
	table := sdk.Table{Name: name, Columns: []string{"code", "name", "client", "status", "start", "due", "lead", "team", "estimated_hours", "tags"}}
	for _, p := range projects {
		status, err := tx.Text("projects.status."+p.Status, nil)
		if err != nil {
			return table, err
		}
		table.IDs = append(table.IDs, p.ID)
		table.Rows = append(table.Rows, []string{
			p.Code, p.Name, l.clients[p.ClientID].Name, status, p.StartsOn, p.DueOn, l.people[p.LeadID].Name,
			strings.Join(namesOf(l.people, p.Team), ", "), plainHours(p.Minutes), strings.Join(tagNames(l.tags[p.ID]), ", "),
		})
	}

	return table, nil
}

// table has one line for each task. Those of one project do not repeat it.
func (l taskLookup) table(tx sdk.Tx, tasks []task, alone bool) (sdk.Table, error) {
	table := sdk.Table{Name: "tasks", Kind: taskKind, Rows: [][]string{}, Columns: []string{
		"name", "part_of", "stage", "status", "priority", "people", "followers", "start", "due", "estimated_hours", "subtasks_hours", "channels", "airs_at", "tags", "description",
	}}
	if alone {
		table.Columns = append([]string{"client", "project"}, table.Columns...)
	}
	for _, t := range tasks {
		status, err := l.statuses.name(tx, t.Status)
		if err != nil {
			return table, err
		}
		priority, err := tx.Text("projects.priority."+t.Priority, nil)
		if err != nil {
			return table, err
		}
		// Each hour is in one line of the first column, so that its sum is right.
		own, inside := plainHours(t.Minutes), ""
		if parts := l.inside[t.ID]; len(parts) > 0 {
			own, inside = "", plainHours(sumOf(parts))
		}
		channels, err := l.channels.spoken(tx, t.Pieces)
		if err != nil {
			return table, err
		}
		row := []string{
			t.Title, t.ParentTitle, l.stages[cmp.Or(t.StageID, t.ParentStage)].Name, status, priority, strings.Join(namesOf(l.people, t.People), ", "), strings.Join(namesOf(l.people, t.Followers), ", "),
			t.StartsOn, t.DueOn, own, inside, channels, t.AirsAt, strings.Join(tagNames(l.tags[t.ID]), ", "), sdk.PlainText(t.Description),
		}
		if alone {
			row = append([]string{l.forWhom(t).Text, l.projects[t.ProjectID].Name}, row...)
		}
		table.IDs, table.Rows = append(table.IDs, t.ID), append(table.Rows, row)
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
	case cell.Kind == "moment":
		return momentText(tx, cell.Text)
	case cell.Kind == "people":
		return strings.Join(cell.People, ", "), nil
	case cell.Label != "":
		return tx.Text(cell.Label, nil)
	}

	return cell.Text, nil
}

// momentText is a date with its time, for a text that people read.
func momentText(tx sdk.Tx, at string) (string, error) {
	day, clock, _ := strings.Cut(at, "T")
	date, err := tx.Date(day)

	return date + " " + clock, err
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
		doc.Parts = append(doc.Parts, sdk.DocumentPart{Facts: c.known.factsOnPaper(write, c.project)})
	}
	if slices.Contains(parts, "description") && c.Description != "" {
		doc.Parts = append(doc.Parts, sdk.DocumentPart{Title: write.text("projects.project.about"), Rich: c.Description})
	}
	if slices.Contains(parts, "stages") && len(c.stages.List) > 0 {
		part := sdk.DocumentPart{Title: write.text("projects.tabs.stages")}
		for _, s := range c.stages.List {
			part.Entries = append(part.Entries, sdk.DocumentEntry{Title: s.Name, Detail: strings.Join([]string{
				write.date(s.Start, "projects.project.no_start") + " – " + write.date(s.Due, "projects.project.no_due"),
				write.textOf("projects.stage.progress", map[string]any{"done": s.Done, "total": s.Total}),
			}, " · ")})
		}
		doc.Parts = append(doc.Parts, part)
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
				entry.ID, entry.Kind, entry.Detail = t.ID, taskKind, c.show.onPaper(write, t)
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

// onPaper is what a document says of a task: its status, who does it, and by when.
func (l taskLookup) onPaper(write *writer, t task) string {
	status, err := l.statuses.name(write.tx, t.Status)
	write.err = cmp.Or(write.err, err)
	if t.ParentID != "" {
		status = write.textOf("projects.task.part_of", map[string]any{"name": t.ParentTitle}) + " · " + status
	}

	details := []string{
		status,
		write.or(strings.Join(namesOf(l.people, t.People), ", "), "projects.export.nobody"),
		write.date(t.DueOn, "projects.project.no_due"),
	}
	if len(t.Pieces) > 0 {
		channels, err := l.channels.spoken(write.tx, t.Pieces)
		details = append(details, write.keep(channels, err))
	}
	if t.AirsAt != "" {
		at, err := momentText(write.tx, t.AirsAt)
		details = append(details, write.textOf("projects.task.airs_at", map[string]any{"at": write.keep(at, err)}))
	}

	return strings.Join(details, " · ")
}

func (l lookup) factsOnPaper(write *writer, p project) []sdk.DocumentFact {
	hours := write.text("projects.project.no_hours")
	if p.Minutes > 0 {
		hours = write.textOf("projects.export.hours", map[string]any{"hours": plainHours(p.Minutes)})
	}

	return []sdk.DocumentFact{
		{Name: write.text("projects.project.client"), Value: write.or(l.clients[p.ClientID].Name, "projects.project.internal")},
		{Name: write.text("projects.project.status"), Value: write.text("projects.status." + p.Status)},
		{Name: write.text("projects.project.lead"), Value: l.people[p.LeadID].Name},
		{Name: write.text("projects.project.hours"), Value: hours},
		{Name: write.text("projects.project.start"), Value: write.date(p.StartsOn, "projects.project.no_start")},
		{Name: write.text("projects.project.due"), Value: write.date(p.DueOn, "projects.project.no_due")},
		{Name: write.text("projects.project.team"), Value: strings.Join(namesOf(l.people, p.Team), ", ")},
		{Name: write.text("projects.project.tags"), Value: write.or(strings.Join(tagNames(l.tags[p.ID]), ", "), "projects.project.no_tags")},
	}
}

// writer translates many texts and keeps the first error.
type writer struct {
	tx  sdk.Tx
	err error
}

func (w *writer) text(key string) string { return w.textOf(key, nil) }

func (w *writer) textIf(key string) string {
	if key == "" {
		return ""
	}

	return w.text(key)
}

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
