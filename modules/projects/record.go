package projects

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxNoteTitle = 160
	maxNoteText  = 20000
	// recentActivity is how much of the activity the screen shows. An export has all of it.
	recentActivity = 100
)

func show(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
	p, err := find(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var notes int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mod_projects.notes WHERE project_id = $1`, id).Scan(&notes); err != nil {
		return nil, err
	}
	record := &sdk.Record{
		Title: p.Name, Code: p.Code, Status: p.Status, Tab: tab,
		Tabs: []sdk.Tab{
			{Name: "overview", Label: "projects.tabs.overview"},
			{Name: "notes", Label: "projects.tabs.notes", Count: &notes},
			{Name: "activity", Label: "projects.tabs.activity"},
		},
	}
	switch tab {
	case "notes":
		record.Panels, err = notesPanel(ctx, tx, id)
	case "activity":
		record.Panels, err = activityPanel(ctx, tx, id)
	default:
		record.Tab = "overview"
		record.Facts, record.Panels, err = overview(ctx, tx, p)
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
		{Label: "projects.project.hours", Cell: sdk.NoValue("projects.project.no_hours")},
		{Label: "projects.project.tags", Cell: sdk.NoValue("projects.project.no_tags")},
	}
	if p.StartsOn != "" {
		facts[2].Cell = sdk.DateCell(p.StartsOn)
	}
	if p.Minutes > 0 {
		facts[4].Cell = sdk.HoursCell(p.Minutes)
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

	return facts, []sdk.Panel{
		{Kind: sdk.PanelText, Label: "projects.project.about", Text: p.Description, Empty: "projects.project.no_description"},
		team,
	}, nil
}

func notesPanel(ctx context.Context, tx sdk.Tx, id string) ([]sdk.Panel, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, title, body, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM mod_projects.notes WHERE project_id = $1 ORDER BY id DESC`, id)
	notes, err := sdk.Collect(rows, err, func(row sdk.Scanner, n *sdk.Entry) error {
		return row.Scan(&n.ID, &n.Title, &n.Text, &n.At)
	})

	return []sdk.Panel{{
		Kind: sdk.PanelNotes, Label: "projects.tabs.notes", Hint: "projects.notes.private", Empty: "projects.notes.empty",
		Entries: notes, Add: "note_save", Remove: "note_delete",
	}}, err
}

func activityPanel(ctx context.Context, tx sdk.Tx, id string) ([]sdk.Panel, error) {
	entries, err := activity(ctx, tx, id, recentActivity+1)
	panel := sdk.Panel{Kind: sdk.PanelEvents, Label: "projects.tabs.activity", Entries: entries}
	if len(entries) > recentActivity {
		panel.Entries, panel.Hint = entries[:recentActivity], "projects.activity.recent"
	}

	return []sdk.Panel{panel}, err
}

// activity returns the latest events of a project, the newest first. Each name is the current one.
func activity(ctx context.Context, tx sdk.Tx, id string, limit int) ([]sdk.Entry, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, actor_id::text, 'projects.activity.' || action, details::text,
			to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM mod_projects.activity WHERE project_id = $1 ORDER BY id DESC LIMIT NULLIF($2::int, 0)`, id, limit)
	entries, err := sdk.Collect(rows, err, func(row sdk.Scanner, e *sdk.Entry) error {
		var details string
		if err := row.Scan(&e.ID, &e.Person, &e.Label, &details, &e.At); err != nil {
			return err
		}

		return json.Unmarshal([]byte(details), &e.Values)
	})
	if err != nil {
		return nil, err
	}

	var ids []string
	for _, e := range entries {
		ids = append(ids, e.Person)
		if person, ok := e.Values["person"].(string); ok {
			ids = append(ids, person)
		}
	}
	people, err := tx.People(ctx, ids...)
	for i := range entries {
		entries[i].Person = people[entries[i].Person].Name
		if person, ok := entries[i].Values["person"].(string); ok {
			entries[i].Values["person"] = people[person].Name
		}
	}

	return entries, err
}

func setStatus(ctx context.Context, tx sdk.Tx, id, status string) (string, error) {
	p, err := lock(ctx, tx, id)
	if err != nil || p.Status == status {
		return p.Name, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.projects SET status = $2, updated_at = NOW(), updated_by = $3 WHERE id = $1`, id, status, tx.Person().UserID); err != nil {
		return "", err
	}

	return p.Name, log(ctx, tx, id, "status_changed", map[string]string{"status": status})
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

	return changeTeam(ctx, tx, id, append(p.Team, person), "person_added", person)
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
	if err := log(ctx, tx, id, "person_removed", map[string]string{"person": person}); err != nil {
		return err
	}

	return changeTeam(ctx, tx, id, slices.DeleteFunc(p.Team, func(one string) bool { return one == person }), "", "")
}

func changeTeam(ctx context.Context, tx sdk.Tx, id string, team []string, action, person string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.projects SET team = $2::uuid[], updated_at = NOW(), updated_by = $3 WHERE id = $1`,
		id, team, tx.Person().UserID); err != nil {
		return stay(err, "person")
	}
	if action == "" {
		return nil
	}

	return log(ctx, tx, id, action, map[string]string{"person": person})
}

func saveNote(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	title, text, note := strings.TrimSpace(values.Get("title")), strings.TrimSpace(values.Get("text")), values.Get("id")
	switch {
	case title == "":
		return &sdk.FieldError{Field: "title", Key: "projects.errors.note_title"}
	case utf8.RuneCountInString(title) > maxNoteTitle:
		return &sdk.FieldError{Field: "title", Key: "projects.errors.too_long"}
	case utf8.RuneCountInString(text) > maxNoteText:
		return &sdk.FieldError{Field: "text", Key: "projects.errors.too_long"}
	}
	if _, err := find(ctx, tx, id); err != nil {
		return err
	}
	if note == "" {
		_, err := tx.Exec(ctx, `
			INSERT INTO mod_projects.notes (id, tenant_id, project_id, author_id, title, body) VALUES ($1, $2, $3, $4, $5, $6)`,
			sdk.NewID(), tx.Person().TenantID, id, tx.Person().MembershipID, title, text)

		return err
	}

	return onNote(ctx, tx, `
		UPDATE mod_projects.notes SET title = $3, body = $4, updated_at = NOW() WHERE project_id = $1 AND id = $2`, id, note, title, text)
}

func deleteNote(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	return onNote(ctx, tx, `DELETE FROM mod_projects.notes WHERE project_id = $1 AND id = $2`, id, values.Get("id"))
}

// onNote changes a note of the person. That of someone else does not exist for them.
func onNote(ctx context.Context, tx sdk.Tx, query, projectID, noteID string, args ...any) error {
	if !sdk.IsID(noteID) {
		return sdk.ErrNotFound
	}
	changed, err := tx.Exec(ctx, query, append([]any{projectID, noteID}, args...)...)
	if err == nil && changed == 0 {
		return sdk.ErrNotFound
	}

	return err
}
