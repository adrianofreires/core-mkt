package projects

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	stagesTab     = "stages"
	maxStages     = 30
	maxStageName  = 60
	maxStageAbout = 500
	// stageCards is how many tasks the tab shows. The counts of each stage have all of them.
	stageCards = 1000
	shiftStage = "stage_shift"
	// lateStage is how the chores of late stages start. The others are IDs of repetitions.
	lateStage = "stage:"
)

var colorOfStage = regexp.MustCompile(`^#[0-9A-F]{6}$`)

// stage is a row of mod_projects.stages.
type stage struct {
	ID, ProjectID      string
	Name, About, Color string
	StartsOn, DueOn    string
}

func (s stage) tag() *sdk.Tag { return &sdk.Tag{ID: s.ID, Name: s.Name, Color: s.Color} }

const selectStages = `SELECT s.id::text, s.project_id::text, s.name, s.about, s.color, COALESCE(s.starts_on::text, ''), COALESCE(s.due_on::text, '')
	FROM mod_projects.stages s`

func scanStage(row sdk.Scanner, s *stage) error {
	return row.Scan(&s.ID, &s.ProjectID, &s.Name, &s.About, &s.Color, &s.StartsOn, &s.DueOn)
}

// stagesOf returns those of some projects, in their order, by project.
func stagesOf(ctx context.Context, tx sdk.Tx, projects ...string) (map[string][]stage, error) {
	rows, err := tx.Query(ctx, selectStages+` WHERE s.project_id = ANY($1::uuid[]) ORDER BY s.position, s.id`, list(projects))
	all, err := sdk.Collect(rows, err, scanStage)
	stages := map[string][]stage{}
	for _, s := range all {
		stages[s.ProjectID] = append(stages[s.ProjectID], s)
	}

	return stages, err
}

// stagesByID finds those that the person sees. An empty ID is none.
func stagesByID(ctx context.Context, tx sdk.Tx, ids ...string) (map[string]stage, error) {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == "" })
	found := map[string]stage{}
	if len(ids) == 0 {
		return found, nil
	}
	rows, err := tx.Query(ctx, selectStages+` WHERE s.id = ANY($1::uuid[])`, ids)
	all, err := sdk.Collect(rows, err, scanStage)
	for _, s := range all {
		found[s.ID] = s
	}

	return found, err
}

func findStage(stages []stage, id string) int {
	return slices.IndexFunc(stages, func(s stage) bool { return s.ID == id })
}

// showStages is the tab of a project.
func showStages(ctx context.Context, tx sdk.Tx, p project, stages []stage) (*sdk.Stages, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	shown := &sdk.Stages{Kind: taskKind, List: []sdk.Stage{}, Cards: []sdk.Card{}, Today: today, Start: p.StartsOn, Due: p.DueOn, Max: maxStages, Can: tx.Can(write)}
	if shown.Can {
		shown.Quick = "task_add"
	}
	type count struct {
		stage             string
		total, done, over int
		given             int
		minutes           int64
	}
	rows, err := tx.Query(ctx, `
		SELECT COALESCE(t.stage_id::text, ''), count(*) FILTER (WHERE `+deliverable+`), count(t.done_at) FILTER (WHERE `+deliverable+`),
			count(*) FILTER (WHERE t.done_at IS NULL AND t.due_on > s.due_on), count(*) FILTER (WHERE NOT `+deliverable+`),
			COALESCE(SUM(COALESCE((SELECT SUM(c.estimated_minutes) FROM mod_projects.tasks c WHERE c.parent_id = t.id), t.estimated_minutes)) FILTER (WHERE `+deliverable+`), 0)
		FROM mod_projects.tasks t LEFT JOIN mod_projects.stages s ON s.id = t.stage_id
		WHERE t.project_id = $1 AND t.parent_id IS NULL GROUP BY 1`, p.ID)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error {
		return row.Scan(&c.stage, &c.total, &c.done, &c.over, &c.given, &c.minutes)
	})
	if err != nil {
		return nil, err
	}
	by, all := map[string]count{}, 0
	for _, c := range counts {
		by[c.stage], all = c, all+c.total+c.given
	}
	for _, s := range stages {
		c := by[s.ID]
		one := sdk.Stage{ID: s.ID, Name: s.Name, About: s.About, Color: s.Color, Start: s.StartsOn, Due: s.DueOn, Done: c.done, Total: c.total, Over: c.over, Planned: c.minutes}
		if s.DueOn != "" && s.DueOn < today && c.done < c.total {
			one.Late = daysBetween(s.DueOn, today)
		}
		shown.List = append(shown.List, one)
	}

	tasks, err := tasksIn(ctx, tx, selectTasks+` WHERE t.project_id = $1 AND t.parent_id IS NULL`+orderOfTasks+` LIMIT $2`, p.ID, stageCards)
	if err != nil {
		return nil, err
	}
	shown.More = max(0, all-len(tasks))
	known, err := lookUpTasks(ctx, tx, today, tasks...)
	for _, t := range tasks {
		card := known.card(tx, t, false)
		card.Group, card.Stage, card.Parts = t.StageID, nil, known.partsIn(tx, t, nil)
		shown.Cards = append(shown.Cards, card)
	}

	return shown, err
}

// lockStages returns a project that the person changes, with its stages. Nobody else changes them until this
// transaction ends. Whoever writes in the history of the project does not wait for it.
func lockStages(ctx context.Context, tx sdk.Tx, id string) (p project, stages []stage, err error) {
	if err := scan(tx.QueryRow(ctx, selectProjects+` WHERE p.id = $1 FOR NO KEY UPDATE`, id), &p); err != nil {
		return p, nil, err
	}
	if !p.has("tasks") {
		return p, nil, sdk.ErrNotFound
	}
	known, err := stagesOf(ctx, tx, id)

	return p, known[id], err
}

func readStage(values sdk.Values) (stage, error) {
	s := stage{
		ID: values.Get("id"), Name: strings.TrimSpace(values.Get("name")), About: strings.TrimSpace(values.Get("about")),
		Color: strings.ToUpper(values.Get("color")), StartsOn: values.Get("start"), DueOn: values.Get("due"),
	}
	switch {
	case s.Name == "" || utf8.RuneCountInString(s.Name) > maxStageName:
		return s, &sdk.FieldError{Field: "name", Key: "projects.errors.stage_name"}
	case utf8.RuneCountInString(s.About) > maxStageAbout:
		return s, &sdk.FieldError{Field: "about", Key: "projects.errors.too_long"}
	case !colorOfStage.MatchString(s.Color):
		return s, &sdk.FieldError{Field: "color", Key: "projects.errors.stage_color"}
	case !isDate(s.StartsOn):
		return s, &sdk.FieldError{Field: "start", Key: "projects.errors.date"}
	case !isDate(s.DueOn):
		return s, &sdk.FieldError{Field: "due", Key: "projects.errors.date"}
	case s.StartsOn != "" && s.DueOn != "" && s.DueOn < s.StartsOn:
		return s, &sdk.FieldError{Field: "due", Key: "projects.errors.due_before_start"}
	}

	return s, nil
}

func saveStage(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	s, err := readStage(values)
	if err != nil {
		return err
	}
	_, stages, err := lockStages(ctx, tx, id)
	if err != nil {
		return err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	// Whoever saves a date that has passed already knows it.
	const told = `CASE WHEN NULLIF($7, '')::date < $8::date THEN $7::date END`
	if s.ID == "" {
		if len(stages) >= maxStages {
			return &sdk.FieldError{Field: "name", Key: "projects.errors.too_many_stages"}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_projects.stages (id, tenant_id, project_id, name, about, color, starts_on, due_on, told_late, position)
			VALUES ($1, $9, $2, $3, $4, $5, NULLIF($6, '')::date, NULLIF($7, '')::date, `+told+`,
				1 + COALESCE((SELECT MAX(o.position) FROM mod_projects.stages o WHERE o.project_id = $2), 0))`,
			sdk.NewID(), id, s.Name, s.About, s.Color, s.StartsOn, s.DueOn, today, tx.Person().TenantID); err != nil {
			return err
		}
		tx.Say("projects.stage.created", map[string]any{"name": s.Name})

		return log(ctx, tx, ofProject(id), "stage_added", map[string]string{"name": s.Name})
	}

	at := findStage(stages, s.ID)
	if at < 0 {
		return sdk.ErrNotFound
	}
	before := stages[at]
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.stages SET name = $3, about = $4, color = $5, starts_on = NULLIF($6, '')::date, due_on = NULLIF($7, '')::date,
			told_late = CASE WHEN due_on IS NOT DISTINCT FROM NULLIF($7, '')::date THEN told_late ELSE `+told+` END
		WHERE id = $1 AND project_id = $2`, s.ID, id, s.Name, s.About, s.Color, s.StartsOn, s.DueOn, today); err != nil {
		return err
	}
	for _, one := range []change{
		{"stage_name", before.Name, s.Name}, {"stage_about", before.About, s.About}, {"stage_color", before.Color, s.Color},
		{"stage_start", before.StartsOn, s.StartsOn}, {"stage_due", before.DueOn, s.DueOn},
	} {
		if one.from == one.to {
			continue
		}
		if err := log(ctx, tx, ofProject(id), "changed_"+one.field, map[string]string{"name": s.Name, "from": one.from, "to": one.to}); err != nil {
			return err
		}
	}
	tx.Say("projects.stage.saved", map[string]any{"name": s.Name})

	return offerStageShift(ctx, tx, id, before, s)
}

func isDate(text string) bool {
	return text == "" || len(text) == len("2006-01-02") && later(text, 0) == text && text >= "1900"
}

// offerStageShift offers to move the open tasks of a stage as much as its due date moved.
func offerStageShift(ctx context.Context, tx sdk.Tx, project string, before, s stage) error {
	if before.DueOn == "" || s.DueOn == "" || before.DueOn == s.DueOn {
		return nil
	}
	days := daysBetween(before.DueOn, s.DueOn)
	if max(days, -days) > maxShift {
		return nil
	}
	var count int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM mod_projects.tasks WHERE stage_id = $1 AND done_at IS NULL AND due_on IS NOT NULL`, s.ID).Scan(&count); err != nil || count == 0 {
		return err
	}
	label := "projects.stage.tasks_later"
	if days < 0 {
		label = "projects.stage.tasks_earlier"
	}
	tx.Say("projects.stage.tasks_stay", map[string]any{"name": s.Name})
	tx.Offer(sdk.Offer{
		Label: label, LabelValues: map[string]any{"count": count, "days": max(days, -days)},
		ID: project, Action: shiftStage, Values: sdk.Values{"id": {s.ID}, "days": {strconv.Itoa(days)}},
	})

	return nil
}

// shiftTasks moves the open tasks of a stage, each with its open subtasks.
func shiftTasks(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	days, err := strconv.Atoi(values.Get("days"))
	if err != nil || max(days, -days) > maxShift {
		return sdk.ErrNotFound
	}
	_, stages, err := lockStages(ctx, tx, id)
	if err != nil {
		return err
	}
	if findStage(stages, values.Get("id")) < 0 {
		return sdk.ErrNotFound
	}
	tasks, err := tasksIn(ctx, tx, selectTasks+` WHERE t.stage_id = $1 AND t.done_at IS NULL AND t.due_on IS NOT NULL ORDER BY t.id FOR UPDATE OF t`, values.Get("id"))
	if err != nil {
		return err
	}
	for _, t := range tasks {
		parts, err := lockParts(ctx, tx, t.ID)
		if err != nil {
			return err
		}
		for _, one := range append([]task{t}, parts...) {
			if !isOpen(one) || one.DueOn == "" {
				continue
			}
			next := one
			next.StartsOn, next.DueOn = later(one.StartsOn, days), later(one.DueOn, days)
			next.AirsAt = laterMoment(one.AirsAt, days)
			if err := updateTask(ctx, tx, one, next, nil); err != nil {
				return err
			}
		}
	}
	tx.Say("projects.stage.tasks_moved", map[string]any{"count": len(tasks)})

	return nil
}

func moveStage(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	_, stages, err := lockStages(ctx, tx, id)
	if err != nil {
		return err
	}
	from := findStage(stages, values.Get("id"))
	to, err := strconv.Atoi(values.Get("to"))
	if from < 0 || err != nil || to < 0 || to >= len(stages) {
		return sdk.ErrNotFound
	}
	if from == to {
		return nil
	}
	moved := stages[from]
	stages = slices.Insert(slices.Delete(stages, from, from+1), to, moved)
	ids := make([]string, len(stages))
	for i, s := range stages {
		ids[i] = s.ID
	}
	_, err = tx.Exec(ctx, `
		UPDATE mod_projects.stages s SET position = n.at FROM UNNEST($2::uuid[]) WITH ORDINALITY n (id, at) WHERE s.id = n.id AND s.project_id = $1`, id, ids)

	return err
}

// deleteStage leaves its tasks in another stage, or in none.
// logStage tells the history of some tasks that they changed their stage. It keeps the projects of both, because
// whoever sees a task without its project learns nothing of its stages.
func logStage(ctx context.Context, tx sdk.Tx, tasks []string, from, to stage) error {
	projects := slices.DeleteFunc([]string{from.ProjectID, to.ProjectID}, func(id string) bool { return id == "" })

	return logTasksWith(ctx, tx, tasks, "changed_stage", map[string]string{
		"from": from.Name, "to": to.Name, "projects": strings.Join(slices.Compact(projects), ","),
	})
}

func deleteStage(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	_, stages, err := lockStages(ctx, tx, id)
	if err != nil {
		return err
	}
	at, to := findStage(stages, values.Get("id")), values.Get("to")
	if at < 0 || to == values.Get("id") {
		return sdk.ErrNotFound
	}
	gone, into := stages[at], stage{}
	if to != "" {
		next := findStage(stages, to)
		if next < 0 {
			return sdk.ErrNotFound
		}
		into = stages[next]
	}
	tasks, err := idsIn(ctx, tx, `SELECT id::text FROM mod_projects.tasks WHERE stage_id = $1 ORDER BY id FOR UPDATE`, gone.ID)
	if err != nil {
		return err
	}
	if len(tasks) > 0 {
		if err := logStage(ctx, tx, tasks, gone, into); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE mod_projects.tasks SET stage_id = NULLIF($2, '')::uuid, updated_at = NOW(), updated_by = $3 WHERE id = ANY($1::uuid[])`,
			tasks, to, tx.Person().UserID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_projects.stages WHERE id = $1`, gone.ID); err != nil {
		return err
	}
	tx.Say("projects.stage.deleted", map[string]any{"name": gone.Name, "count": len(tasks)})

	return log(ctx, tx, ofProject(id), "stage_deleted", map[string]string{"name": gone.Name})
}

// copyStages gives a project the stages of another, some days later, and returns the new ID of each one.
func copyStages(ctx context.Context, tx sdk.Tx, from, to string, days int) (map[string]string, error) {
	known, err := stagesOf(ctx, tx, from)
	if err != nil {
		return nil, err
	}
	copies := map[string]string{}
	for i, s := range known[from] {
		old := s.ID
		s.ID, s.ProjectID, s.StartsOn, s.DueOn = sdk.NewID(), to, later(s.StartsOn, days), later(s.DueOn, days)
		if err := putStage(ctx, tx, s, i+1); err != nil {
			return nil, err
		}
		copies[old] = s.ID
	}

	return copies, nil
}

// putStage creates a stage in a new project.
func putStage(ctx context.Context, tx sdk.Tx, s stage, position int) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.stages (id, tenant_id, project_id, name, about, color, starts_on, due_on, position)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, '')::date, NULLIF($8, '')::date, $9)`,
		s.ID, tx.Person().TenantID, s.ProjectID, s.Name, s.About, s.Color, s.StartsOn, s.DueOn, position)

	return err
}

// sameStage finds in another project the stage that has the name of this one, or nothing.
func sameStage(ctx context.Context, tx sdk.Tx, id, project string) (string, error) {
	if id == "" {
		return "", nil
	}
	found, err := idsIn(ctx, tx, `
		SELECT n.id::text FROM mod_projects.stages o JOIN mod_projects.stages n ON n.project_id = $2 AND n.name = o.name
		WHERE o.id = $1 ORDER BY n.position LIMIT 1`, id, project)
	if len(found) == 0 {
		return "", err
	}

	return found[0], err
}

// isLate is the condition of a stage that ended with something open, about which nobody has heard.
const isLate = `s.due_on < $1::date AND s.told_late IS DISTINCT FROM s.due_on
	AND EXISTS (SELECT 1 FROM mod_projects.tasks t WHERE t.stage_id = s.id AND t.done_at IS NULL)
	AND EXISTS (SELECT 1 FROM mod_projects.projects p WHERE p.id = s.project_id AND p.status NOT IN ('done', 'cancelled'))`

func lateStages(ctx context.Context, tx sdk.Tx, today string) ([]sdk.Chore, error) {
	rows, err := tx.Query(ctx, `
		SELECT s.id::text, l.lead_id::text FROM mod_projects.stages s JOIN mod_projects.projects l ON l.id = s.project_id
		WHERE s.tenant_id = core.rls_tenant_id() AND `+isLate+` ORDER BY s.due_on, s.id LIMIT 200`, today)

	return sdk.Collect(rows, err, func(row sdk.Scanner, c *sdk.Chore) error {
		err := row.Scan(&c.ID, &c.By)
		c.ID = lateStage + c.ID

		return err
	})
}

// tellLate tells the lead of a project, only once, that a stage ended with something open.
func tellLate(ctx context.Context, tx sdk.Tx, today, id string) error {
	var s stage
	if err := scanStage(tx.QueryRow(ctx, selectStages+` WHERE `+isLate+` AND s.id = $2 FOR UPDATE OF s SKIP LOCKED`, today, id), &s); err != nil {
		return err
	}
	var lead string
	var open int
	if err := tx.QueryRow(ctx, `
		SELECT p.lead_id::text, (SELECT count(*) FROM mod_projects.tasks t WHERE t.stage_id = $2 AND t.done_at IS NULL)
		FROM mod_projects.projects p WHERE p.id = $1`, s.ProjectID, s.ID).Scan(&lead, &open); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE mod_projects.stages SET told_late = due_on WHERE id = $1`, s.ID); err != nil {
		return err
	}
	tx.Tell(sdk.Event{Notice: sdk.NoticeStage, Kind: kind, ID: s.ProjectID, To: []string{lead}, Change: &sdk.Change{Label: "projects.notice.stage_late", From: s.Name, Count: open}})

	return nil
}
