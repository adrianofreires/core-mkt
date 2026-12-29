package projects

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxNoteTitle = 160
	// recentActivity is how much of the activity the screen shows. An export has all of it.
	recentActivity = 100
)

func show(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
	p, err := find(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var notes, count int
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM mod_projects.notes WHERE project_id = $1), (SELECT count(*) FROM mod_projects.tasks WHERE project_id = $1 AND parent_id IS NULL)`,
		id).Scan(&notes, &count); err != nil {
		return nil, err
	}
	record := &sdk.Record{
		Title: p.Name, Code: p.Code, Status: p.Status, Tab: "overview",
		Tabs:     []sdk.Tab{{Name: "overview", Label: "projects.tabs.overview"}},
		Withheld: p.withheld(),
	}
	s, err := seriesOf(ctx, tx, ofProject(id))
	if err != nil {
		return nil, err
	}
	if s != nil || tx.Can(write) && p.Status != "done" && p.Status != "cancelled" {
		today, err := tx.Today(ctx)
		if err != nil {
			return nil, err
		}
		record.Repeating = repeating(s, p.StartsOn, p.DueOn, tx.Can(write), true, today)
	}
	for _, name := range tabs {
		if !p.has(name) {
			continue
		}
		one := sdk.Tab{Name: name, Label: "projects.tabs." + name}
		switch name {
		case "tasks":
			one.Count = &count
		case "notes":
			one.Count = &notes
		}
		record.Tabs = append(record.Tabs, one)
		if name == tab {
			record.Tab = tab
		}
	}
	// The team cannot hide the comments: someone may be called in one, and then would not find it.
	at := 1
	if p.has("tasks") {
		at = 2
	}
	record.Tabs = slices.Insert(record.Tabs, at, sdk.Tab{Name: talkTab, Label: "projects.tabs.comments"})
	if tab == talkTab {
		record.Tab = tab
	}
	record.Tabs = slices.Insert(record.Tabs, at, sdk.Tab{Name: filesTab, Label: "projects.tabs.files"})
	if tab == filesTab {
		record.Tab = tab
	}
	record.Tabs = slices.Insert(record.Tabs, at, sdk.Tab{Name: hoursTab, Label: "projects.tabs.hours"})
	stages, err := stagesOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if p.has("tasks") {
		one := sdk.Tab{Name: stagesTab, Label: "projects.tabs.stages"}
		if size := len(stages[id]); size > 0 {
			one.Count = &size
		}
		record.Tabs = slices.Insert(record.Tabs, at, one)
		if tab == stagesTab {
			record.Tab = tab
		}
	}
	if len(stages[id]) == 0 || !p.has("tasks") {
		record.Withheld = append(record.Withheld, "stages")
	}
	if tx.Can(configure) {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mod_projects.tasks WHERE project_id = $1 AND parent_id IS NULL`, id).Scan(&count); err != nil {
			return nil, err
		}
		record.Keeping = &sdk.Keeping{People: true, About: sdk.Notice{Key: "projects.template.keep_project", Values: map[string]any{"stages": len(stages[id]), "tasks": count}}}
	}
	if tab == hoursTab {
		record.Tab = tab
	}
	if p.has("tasks") {
		record.Children = &sdk.Children{Kind: taskKind, Tab: "tasks", With: map[string]string{"project": id}, Quick: "task_add"}
	}
	var panel sdk.Panel
	switch record.Tab {
	case "tasks", talkTab, hoursTab, filesTab: // The Core shows them.
	case stagesTab:
		record.Stages, err = showStages(ctx, tx, p, stages[id])
	case "checklist":
		panel, err = checklistsPanel(ctx, tx, ofProject(id), p.runs(tx))
	case "notes":
		panel, err = notesPanel(ctx, tx, ofProject(id))
	case "activity":
		panel, err = activityPanel(ctx, tx, ofProject(id))
	default:
		record.Facts, record.Panels, err = overview(ctx, tx, p)
	}
	if panel.Kind != "" {
		record.Panels = []sdk.Panel{panel}
	}

	return record, err
}

func overview(ctx context.Context, tx sdk.Tx, p project) ([]sdk.Fact, []sdk.Panel, error) {
	known, err := lookUp(ctx, tx, p)
	if err != nil {
		return nil, nil, err
	}
	facts := []sdk.Fact{
		{Label: "projects.project.client", Cell: known.client(p)},
		{Label: "projects.project.lead", Cell: sdk.PersonCell(known.people[p.LeadID])},
		{Label: "projects.project.start", Cell: sdk.NoValue("projects.project.no_start")},
		{Label: "projects.project.due", Cell: known.due(p)},
		{Label: "projects.project.hours", Cell: sdk.SpentCell(p.Minutes)},
		{Label: "projects.project.tags", Cell: sdk.NoValue("projects.project.no_tags")},
	}
	if p.StartsOn != "" {
		facts[2].Cell = sdk.DateCell(p.StartsOn)
	}
	if tags := known.tags[p.ID]; len(tags) > 0 {
		facts[5].Cell = sdk.TagsCell(tags)
	}

	team := sdk.Panel{Kind: sdk.PanelPeople, Label: "projects.project.team"}
	for _, id := range p.Team {
		member := sdk.Member{Person: known.people[id]}
		if id == p.LeadID {
			member.Role = "projects.project.lead"
		}
		team.People = append(team.People, member)
	}
	if tx.Can(write) {
		team.Hint, team.Add, team.Remove = "projects.project.team_help", "team_add", "team_remove"
		everyone, err := tx.Team(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, person := range everyone {
			if !slices.Contains(p.Team, person.ID) {
				team.Candidates = append(team.Candidates, person)
			}
		}
	}

	panels := []sdk.Panel{}
	if p.has("tasks") {
		pieces, err := piecesFact(ctx, tx, p.ID)
		if err != nil {
			return nil, nil, err
		}
		facts = append(facts, pieces)
		numbers, err := taskNumbers(ctx, tx, p.ID, known.today)
		if err != nil {
			return nil, nil, err
		}
		if numbers.Total > 0 {
			panels = append(panels, numbers)
		}
	}

	return facts, append(panels,
		sdk.Panel{Kind: sdk.PanelText, Label: "projects.project.about", Text: p.Description, Empty: "projects.project.no_description"},
		team), nil
}

func taskNumbers(ctx context.Context, tx sdk.Tx, id, today string) (sdk.Panel, error) {
	var total, finished, late, given int64
	err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE `+deliverable+`), count(t.done_at) FILTER (WHERE `+deliverable+`),
			count(*) FILTER (WHERE t.done_at IS NULL AND t.due_on < $2::date), count(*) FILTER (WHERE NOT `+deliverable+`)
		FROM mod_projects.tasks t WHERE t.project_id = $1 AND t.parent_id IS NULL`, id, today).Scan(&total, &finished, &late, &given)
	tone := sdk.ToneNeutral
	if late > 0 {
		tone = sdk.ToneDanger
	}

	numbers := []sdk.Number{
		{Label: "projects.numbers.total", Value: total},
		{Label: "projects.numbers.open", Value: total - finished},
		{Label: "projects.numbers.done", Value: finished},
		{Label: "projects.numbers.late", Value: late, Tone: tone},
	}
	if given > 0 { // They are not in the total.
		numbers = append(numbers, sdk.Number{Label: "projects.numbers.cancelled", Value: given})
	}

	return sdk.Panel{Kind: sdk.PanelNumbers, Label: "projects.tabs.tasks", Done: finished, Total: total, Numbers: numbers}, err
}

func notesPanel(ctx context.Context, tx sdk.Tx, of owner) (sdk.Panel, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, title, body, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM mod_projects.notes WHERE `+of.column+` = $1 ORDER BY id DESC`, of.id)
	notes, err := sdk.Collect(rows, err, func(row sdk.Scanner, n *sdk.Entry) error {
		return row.Scan(&n.ID, &n.Title, &n.Text, &n.At)
	})

	panel := sdk.Panel{
		Kind: sdk.PanelNotes, Label: "projects.tabs.notes", Hint: "projects.notes.private", Empty: "projects.notes.empty",
		Entries: notes, Add: "note_save", Remove: "note_delete",
	}
	if of.column == "task_id" {
		panel.Empty = "projects.notes.empty_task"
	}

	return panel, err
}

func setStatus(ctx context.Context, tx sdk.Tx, id, status, seen string) (string, error) {
	p, err := lock(ctx, tx, id)
	if err != nil || p.Status == status {
		return p.Name, err
	}
	if seen != "" && seen != p.Status {
		who, err := lastToChange(ctx, tx, ofProject(id), "status")
		if err != nil {
			return "", err
		}
		at := slices.IndexFunc(statuses, func(one sdk.Status) bool { return one.Value == p.Status })
		name, err := tx.Text(statuses[at].Label, nil)

		return "", cmp.Or[error](err, &sdk.Changed{Key: "projects.project.changed_status", Values: map[string]any{"person": who, "project": p.Name, "status": name}})
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.projects SET status = $2, updated_at = NOW(), updated_by = $3 WHERE id = $1`, id, status, tx.Person().UserID); err != nil {
		return "", err
	}

	if err := (changes{{"status", p.Status, status}}).log(ctx, tx, ofProject(id)); err != nil || status != "done" {
		return p.Name, err
	}

	return p.Name, bearNow(ctx, tx, ofProject(id), true)
}

func addToTeam(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	p, err := lock(ctx, tx, id)
	if err != nil {
		return err
	}
	team, err := tx.Team(ctx)
	if err != nil {
		return err
	}
	person := values.Get("person")
	if !slices.ContainsFunc(team, func(one sdk.Person) bool { return one.ID == person }) {
		return &sdk.FieldError{Field: "person", Key: "projects.errors.not_in_team"}
	}
	if slices.Contains(p.Team, person) {
		return nil
	}

	if err := changeTeam(ctx, tx, id, append(p.Team, person)); err != nil {
		return err
	}
	tellTeam(tx, id, p.Team, []string{person})

	return log(ctx, tx, ofProject(id), "person_added", map[string]string{"person": person})
}

func removeFromTeam(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	p, err := lock(ctx, tx, id)
	if err != nil {
		return err
	}
	person := values.Get("person")
	if person == p.LeadID {
		return &sdk.FieldError{Field: "person", Key: "projects.errors.lead_stays"}
	}
	if !slices.Contains(p.Team, person) {
		return nil
	}
	// First the record of it, because whoever leaves may not see the project any more.
	if err := log(ctx, tx, ofProject(id), "person_removed", map[string]string{"person": person}); err != nil {
		return err
	}
	team := slices.DeleteFunc(p.Team, func(one string) bool { return one == person })
	if err := sayWhoLeft(ctx, tx, id, team, "projects.project.team_alone"); err != nil {
		return err
	}

	return changeTeam(ctx, tx, id, team)
}

// sayWhoLeft takes the open tasks of a project from who is not in the team, and tells how many are left
// with nobody.
func sayWhoLeft(ctx context.Context, tx sdk.Tx, id string, team []string, key string) error {
	alone, err := leave(ctx, tx, id, team)
	if alone > 0 {
		tx.Say(key, map[string]any{"count": alone})
	}

	return err
}

func changeTeam(ctx context.Context, tx sdk.Tx, id string, team []string) error {
	_, err := tx.Exec(ctx, `
		UPDATE mod_projects.projects SET team = $2::uuid[], updated_at = NOW(), updated_by = $3 WHERE id = $1`,
		id, team, tx.Person().UserID)

	return stay(err, "person")
}

// deleteProject takes the project and all that is in it, the notes of everyone too.
func deleteProject(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
	p, err := lock(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	rows, err := tx.Query(ctx, `SELECT id::text FROM mod_projects.tasks WHERE project_id = $1`, id)
	ids, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *string) error { return row.Scan(one) })
	if err != nil {
		return "", "", err
	}
	if err := tx.Forget(ctx, taskKind, ids...); err != nil {
		return "", "", err
	}
	if err := tx.Forget(ctx, kind, id); err != nil {
		return "", "", err
	}
	_, err = tx.Exec(ctx, `DELETE FROM mod_projects.projects WHERE id = $1`, id)

	return p.Name, p.Code, err
}

// saveNote writes a note in a record that the caller has found.
func saveNote(ctx context.Context, tx sdk.Tx, of owner, values sdk.Values) error {
	title, text, note := strings.TrimSpace(values.Get("title")), values.Get("text"), values.Get("id")
	switch {
	case title == "":
		return &sdk.FieldError{Field: "title", Key: "projects.errors.note_title"}
	case utf8.RuneCountInString(title) > maxNoteTitle:
		return &sdk.FieldError{Field: "title", Key: "projects.errors.too_long"}
	case len(text) > sdk.MaxRich:
		return &sdk.FieldError{Field: "text", Key: "projects.errors.too_long"}
	}
	text = sdk.Rich(text)
	if note == "" {
		_, err := tx.Exec(ctx, `
			INSERT INTO mod_projects.notes (id, tenant_id, `+of.column+`, author_id, title, body) VALUES ($1, $2, $3, $4, $5, $6)`,
			sdk.NewID(), tx.Person().TenantID, of.id, tx.Person().MembershipID, title, text)

		return err
	}

	return onNote(ctx, tx, `
		UPDATE mod_projects.notes SET title = $3, body = $4, updated_at = NOW() WHERE `+of.column+` = $1 AND id = $2`, of, note, title, text)
}

func deleteNote(ctx context.Context, tx sdk.Tx, of owner, values sdk.Values) error {
	return onNote(ctx, tx, `DELETE FROM mod_projects.notes WHERE `+of.column+` = $1 AND id = $2`, of, values.Get("id"))
}

// onNote changes a note of the person. That of someone else does not exist for them.
func onNote(ctx context.Context, tx sdk.Tx, query string, of owner, noteID string, args ...any) error {
	if !sdk.IsID(noteID) {
		return sdk.ErrNotFound
	}
	changed, err := tx.Exec(ctx, query, append([]any{of.id, noteID}, args...)...)
	if err == nil && changed == 0 {
		return sdk.ErrNotFound
	}

	return err
}
