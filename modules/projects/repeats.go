package projects

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// series is a row of mod_projects.repeats: the repetition of a task, by its due date, or of a project, by
// its start.
type series struct {
	ID, ProjectID, TaskID string
	Rule                  sdk.RepeatRule
	Base                  string
	Span, Turn            int
	BornOn, IntoProject   string
	SetBy                 string
	calendar              sdk.WorkCalendar
}

const selectSeries = `
	SELECT r.id::text, COALESCE(r.project_id::text, ''), COALESCE(r.task_id::text, ''), r.rule::text, r.base::text, r.span, r.turn,
		COALESCE(r.born_on::text, ''), COALESCE(r.into_project::text, ''), r.set_by::text
	FROM mod_projects.repeats r`

func scanSeries(row sdk.Scanner, s *series) error {
	var rule string
	if err := row.Scan(&s.ID, &s.ProjectID, &s.TaskID, &rule, &s.Base, &s.Span, &s.Turn, &s.BornOn, &s.IntoProject, &s.SetBy); err != nil {
		return err
	}

	return json.Unmarshal([]byte(rule), &s.Rule)
}

// seriesOf returns the repetition of a record, or nil. The caller has locked the record to change it.
func seriesOf(ctx context.Context, tx sdk.Tx, of owner) (*series, error) {
	var s series
	err := scanSeries(tx.QueryRow(ctx, selectSeries+` WHERE r.`+of.column+` = $1`, of.id), &s)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil, nil
	}

	if err == nil {
		s.calendar, err = tx.Calendar(ctx)
	}

	return &s, err
}

// turn is the next one of a series.
type turn struct {
	Base       string // What the rule says.
	Start, Due string
	Born       string
}

// next returns the turn after base, or nil after the last one.
func (s series) next(rule sdk.RepeatRule, base string) *turn {
	dates := rule.Next(base, 1)
	if len(dates) == 0 {
		return nil
	}
	date := rule.Settle(dates[0], s.calendar)
	n := &turn{Base: dates[0], Start: later(date, -s.Span), Due: date}
	if s.ProjectID != "" {
		n.Start, n.Due = date, later(date, s.Span)
	}
	n.Born = n.Start
	if s.ProjectID != "" {
		n.Born = later(n.Start, -rule.Ahead)
	}

	return n
}

// upcoming returns the turn to create now and the series after it. The turns that nobody created in time, such as
// while the server was off, or while the one before was late, do not come all at once: only the last one does.
func (s series) upcoming(today string) (n *turn, after series) {
	after = s
	for {
		following := after.next(after.Rule, after.Base)
		if following == nil {
			return n, after
		}
		// The first always counts. Another one replaces it when its day has come too or, after a late end, when
		// the day of the first is already gone. Turns that a holiday or a weekend puts on the same day are one.
		if n != nil && s.date(following) != s.date(n) && (s.Rule.When != "done" && following.Born > today || s.Rule.When == "done" && s.date(n) >= today) {
			return n, after
		}
		n, after.Base, after.Rule, after.Turn = following, following.Base, after.Rule.After(), after.Turn+1
	}
}

func (s series) date(n *turn) string {
	if s.ProjectID != "" {
		return n.Start
	}

	return n.Due
}

// schedule says when the next turn is born.
func (s *series) schedule() {
	s.BornOn = ""
	if n := s.next(s.Rule, s.Base); n != nil && s.Rule.When != "done" {
		s.BornOn = n.Born
	}
}

func (s series) save(ctx context.Context, tx sdk.Tx) error {
	rule, err := json.Marshal(s.Rule)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO mod_projects.repeats (id, tenant_id, project_id, task_id, rule, base, span, turn, born_on, into_project, set_by)
		VALUES ($1, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, $5, $6, $7, $8, NULLIF($9, '')::date, NULLIF($10, '')::uuid, $11)
		ON CONFLICT (id) DO UPDATE SET project_id = EXCLUDED.project_id, task_id = EXCLUDED.task_id, rule = EXCLUDED.rule, base = EXCLUDED.base,
			span = EXCLUDED.span, turn = EXCLUDED.turn, born_on = EXCLUDED.born_on, into_project = EXCLUDED.into_project, set_by = EXCLUDED.set_by`,
		s.ID, tx.Person().TenantID, s.ProjectID, s.TaskID, string(rule), s.Base, s.Span, s.Turn, s.BornOn, s.IntoProject, s.SetBy)

	return err
}

// repeating is what the page of a record says of its repetition.
func repeating(s *series, start, due string, can, project bool, today string) *sdk.Repeating {
	date := due
	if project {
		date = start
	}
	r := &sdk.Repeating{Start: project, Date: date, Base: cmp.Or(date, start, today), Turn: 1, Can: can}
	if start != "" && due != "" {
		r.Span = daysBetween(start, due)
	}
	if s == nil {
		return r
	}
	r.Rule, r.Base, r.Span, r.Turn = &s.Rule, s.Base, s.Span, s.Turn
	n := s.next(s.Rule, s.Base)
	if n == nil {
		r.Last = true

		return r
	}
	r.NextStart, r.NextDue, r.Born = n.Start, n.Due, s.BornOn

	return r
}

func setRepeat(ctx context.Context, tx sdk.Tx, of owner, values sdk.Values, start, due string) error {
	s, err := seriesOf(ctx, tx, of)
	if err != nil {
		return err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	r := repeating(s, start, due, true, of.column == "project_id", today)
	rule, err := sdk.ParseRepeat(values.Get("rule"), r.Base)
	if err != nil {
		return sdk.ErrNotFound
	}
	if rule.Name = strings.TrimSpace(rule.Name); rule.Name == "" || len([]rune(rule.Name)) > maxName {
		return &sdk.FieldError{Field: "name", Key: "projects.errors.task_name"}
	}
	if len(rule.Next(r.Base, 1)) == 0 {
		return &sdk.FieldError{Field: "rule", Key: "projects.errors.repeat_never"}
	}
	action := "repeat_changed"
	if s == nil {
		calendar, err := tx.Calendar(ctx)
		if err != nil {
			return err
		}
		s, action = &series{calendar: calendar, ID: sdk.NewID(), Base: r.Base, Span: min(max(r.Span, 0), 3650), Turn: 1}, "repeat_set"
		if of.column == "project_id" {
			s.ProjectID = of.id
		} else {
			s.TaskID = of.id
		}
	}
	s.Rule, s.SetBy = rule, tx.Person().MembershipID
	s.schedule()
	if err := s.save(ctx, tx); err != nil {
		return err
	}

	return log(ctx, tx, of, action, nil)
}

func stopRepeat(ctx context.Context, tx sdk.Tx, of owner) error {
	stopped, err := tx.Exec(ctx, `DELETE FROM mod_projects.repeats WHERE `+of.column+` = $1`, of.id)
	if err != nil || stopped == 0 {
		return err
	}

	return log(ctx, tx, of, "repeat_stopped", nil)
}

// repeatFrom makes the next ones follow the date that the record has now.
func repeatFrom(ctx context.Context, tx sdk.Tx, of owner, start, due string) error {
	s, err := seriesOf(ctx, tx, of)
	if err != nil {
		return err
	}
	base := due
	if of.column == "project_id" {
		base = start
	}
	if s == nil || base == "" {
		return sdk.ErrNotFound
	}
	s.Base, s.Rule, s.SetBy = base, s.Rule.From(base), tx.Person().MembershipID
	if start != "" && due != "" {
		s.Span = min(max(daysBetween(start, due), 0), 3650)
	}
	s.schedule()
	if err := s.save(ctx, tx); err != nil {
		return err
	}

	return log(ctx, tx, of, "repeat_changed", nil)
}

// offerRepeat says that only this turn moved, and offers to move the next ones too.
func offerRepeat(ctx context.Context, tx sdk.Tx, of owner, name, before, now string) (offered bool, err error) {
	if before == now || now == "" {
		return false, nil
	}
	s, err := seriesOf(ctx, tx, of)
	if err != nil || s == nil || !tx.Can(write) || s.Rule.Settle(s.Base, s.calendar) == now {
		return false, err
	}
	date, err := tx.Date(now)
	if err != nil {
		return false, err
	}
	kind := "task"
	if of.column == "project_id" {
		kind = "project"
	}
	tx.Say("projects."+kind+".repeat_stays", map[string]any{"name": name, "date": date})
	tx.Offer(sdk.Offer{Label: "projects." + kind + ".repeat_from", ID: of.id, Action: sdk.RepeatFrom})

	return true, nil
}

// rename gives the next ones the new name of this one, with the month and the year of each.
func (s *series) rename(tx sdk.Tx, before, name string) error {
	date := s.Rule.Settle(s.Base, s.calendar)
	was, err := fill(tx, s.Rule.Name, date)
	if err != nil || was != before {
		return err // The person chose another name for the next ones.
	}
	for _, token := range []string{"{month}", "{year}"} {
		if !strings.Contains(s.Rule.Name, token) {
			continue
		}
		value, err := fill(tx, token, date)
		if err != nil {
			return err
		}
		name = strings.Replace(name, value, token, 1)
	}
	s.Rule.Name = name

	return nil
}

// renameNext is rename for the repetition of a record, if it has one that the person may change.
func renameNext(ctx context.Context, tx sdk.Tx, of owner, before, name string) error {
	s, err := seriesOf(ctx, tx, of)
	if err != nil || s == nil || !tx.Can(write) {
		return err
	}
	was := s.Rule.Name
	if err := s.rename(tx, before, name); err != nil || s.Rule.Name == was {
		return err
	}
	s.SetBy = tx.Person().MembershipID

	return s.save(ctx, tx)
}

// fill puts the month and the year of a date in a name.
func fill(tx sdk.Tx, name, date string) (string, error) {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return "", err
	}
	months, err := tx.Text("core.format.months", nil)
	if err != nil {
		return "", err
	}
	named := strings.Split(months, ",")
	name = strings.NewReplacer("{month}", named[int(day.Month())-1], "{year}", date[:4]).Replace(name)
	if runes := []rune(name); len(runes) > maxName {
		name = string(runes[:maxName])
	}

	return name, nil
}

// bearTask creates the next task of a series, and moves the series to it. It needs WholeAgency.
func bearTask(ctx context.Context, tx sdk.Tx, s series, today string) (born task, err error) {
	n, after := s.upcoming(today)
	if n == nil {
		return born, nil
	}
	old, err := findTask(ctx, tx, s.TaskID)
	if err != nil {
		return born, err
	}
	born = old
	born.Born, born.DueOn, born.StartsOn, born.DoneOn = true, n.Due, "", ""
	born.AirsAt = laterMoment(old.AirsAt, daysBetween(s.Base, n.Due))
	if old.StartsOn != "" {
		born.StartsOn = n.Start
	}
	if s.IntoProject != "" {
		into, err := find(ctx, tx, s.IntoProject)
		if err != nil {
			return born, err
		}
		if n.Due >= into.StartsOn {
			born.relate("project:" + into.ID)
			if born.StageID, err = sameStage(ctx, tx, old.StageID, into.ID); err != nil {
				return born, err
			}
			after.IntoProject = ""
		}
	}
	if born.Title, err = fill(tx, s.Rule.Name, n.Due); err != nil {
		return born, err
	}
	if born.ID, err = again(ctx, tx, old.ID, born); err != nil {
		return born, err
	}
	if _, err := copyParts(ctx, tx, old.ID, born, daysBetween(s.Base, n.Due)); err != nil {
		return born, err
	}
	after.TaskID = born.ID
	after.schedule()
	if err := after.save(ctx, tx); err != nil {
		return born, err
	}
	tx.Tell(sdk.Event{Notice: sdk.NoticeRepeat, Kind: taskKind, ID: born.ID, To: born.People})

	return born, nil
}

// bearProject creates the next project of a series, with its tasks, and moves the series to it. It needs
// WholeAgency.
func bearProject(ctx context.Context, tx sdk.Tx, s series, today string) (born project, err error) {
	n, after := s.upcoming(today)
	if n == nil {
		return born, nil
	}
	old, err := find(ctx, tx, s.ProjectID)
	if err != nil {
		return born, err
	}
	days := daysBetween(s.Base, n.Start)
	born = old
	born.ID, born.Status, born.StartsOn, born.DueOn = sdk.NewID(), "planned", n.Start, ""
	if old.DueOn != "" {
		born.DueOn = n.Due
	}
	if born.Name, err = fill(tx, s.Rule.Name, n.Start); err != nil {
		return born, err
	}
	if born.Team, err = active(ctx, tx, old.Team); err != nil {
		return born, err
	}
	if !slices.Contains(born.Team, old.LeadID) { // Someone has to answer for it until the agency chooses who.
		born.Team = append(born.Team, old.LeadID)
	}
	if born.Code, err = tx.NextCode(ctx, kind, "PRJ"); err != nil {
		return born, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.projects (id, tenant_id, code, name, description, client_id, status, starts_on, due_on,
			estimated_minutes, lead_id, team, tabs, hides_tasks, created_by, updated_by)
		SELECT $1, tenant_id, $3, $4, description, client_id, $5, $6::date, NULLIF($7, '')::date, estimated_minutes, lead_id, $8::uuid[], tabs, hides_tasks, created_by, $9
		FROM mod_projects.projects WHERE id = $2`,
		born.ID, old.ID, born.Code, born.Name, born.Status, born.StartsOn, born.DueOn, born.Team, tx.Person().UserID); err != nil {
		return born, err
	}
	if err := publishAll(ctx, tx, kind, sdk.TopicCreated, born.ID); err != nil {
		return born, err
	}
	if err := log(ctx, tx, ofProject(born.ID), "born", map[string]string{"code": old.Code}); err != nil {
		return born, err
	}
	tags, err := tx.TagsOf(ctx, kind, old.ID)
	if err != nil {
		return born, err
	}
	if len(tags[old.ID]) > 0 {
		if err := tx.AddTags(ctx, kind, map[string][]string{born.ID: tagNames(tags[old.ID])}); err != nil {
			return born, err
		}
	}
	lists, err := checklistsOf(ctx, tx, "project_id", old.ID)
	if err != nil {
		return born, err
	}
	if err := tx.CopyRate(ctx, kind, old.ID, born.ID); err != nil {
		return born, err
	}
	if err := tx.CopyFields(ctx, kind, map[string]string{born.ID: old.ID}); err != nil {
		return born, err
	}
	if err := addChecklists(ctx, tx, ofProject(born.ID), lists[old.ID]); err != nil {
		return born, err
	}

	stages, err := copyStages(ctx, tx, old.ID, born.ID, days)
	if err != nil {
		return born, err
	}

	// A task that repeats on its own is not copied, or it would be born twice. Its next turns are born here.
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.repeats r SET into_project = $2 FROM mod_projects.tasks t WHERE t.id = r.task_id AND t.project_id = $1`, old.ID, born.ID); err != nil {
		return born, err
	}
	rows, err := tx.Query(ctx, selectTasks+`
		WHERE t.project_id = $1 AND t.parent_id IS NULL AND `+deliverable+` AND NOT EXISTS (SELECT 1 FROM mod_projects.repeats r WHERE r.task_id = t.id) ORDER BY t.id`, old.ID)
	all, err := sdk.Collect(rows, err, scanTask)
	if err != nil {
		return born, err
	}
	for _, t := range all {
		from, in := t.ID, stages[t.StageID]
		t.Born, t.StartsOn, t.DueOn = true, later(t.StartsOn, days), later(t.DueOn, days)
		t.AirsAt = laterMoment(t.AirsAt, days)
		t.relate("project:" + born.ID)
		t.StageID = in
		if t.ID, err = again(ctx, tx, from, t); err != nil {
			return born, err
		}
		if _, err := copyParts(ctx, tx, from, t, days); err != nil {
			return born, err
		}
	}
	after.ProjectID = born.ID
	after.schedule()
	if err := after.save(ctx, tx); err != nil {
		return born, err
	}
	tx.Tell(sdk.Event{Notice: sdk.NoticeRepeat, Kind: kind, ID: born.ID, To: born.Team})

	return born, nil
}

// bearNow creates the next one at once, because the person finished this one or takes only this one away, and
// offers to open it. With whenDone it does so only for a series that waits for the end of each one.
func bearNow(ctx context.Context, tx sdk.Tx, of owner, whenDone bool) error {
	s, err := seriesOf(ctx, tx, of)
	if err != nil || s == nil || whenDone && s.Rule.When != "done" {
		return err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}

	return tx.WholeAgency(ctx, func() error {
		id, date, name := "", "", "task"
		if of.column == "project_id" {
			born, err := bearProject(ctx, tx, *s, today)
			if err != nil {
				return err
			}
			id, date, name = born.ID, born.StartsOn, "project"
		} else {
			born, err := bearTask(ctx, tx, *s, today)
			if err != nil {
				return err
			}
			id, date = born.ID, born.DueOn
		}
		if date == "" { // There is none after the last one.
			return nil
		}
		said, err := tx.Date(date)
		if err != nil {
			return err
		}
		tx.Say("projects."+name+".repeat_born", map[string]any{"date": said})
		tx.Offer(sdk.Offer{Label: "projects." + name + ".repeat_open", ID: id})

		return nil
	})
}

// Chores implements sdk.ChoreRunner. Nothing is born in a project that is over: it waits until someone opens
// the project again, or until the project that comes after it exists.
func (module) Chores(ctx context.Context, tx sdk.Tx, today string) ([]sdk.Chore, error) {
	rows, err := tx.Query(ctx, `
		SELECT r.id::text, r.set_by::text FROM mod_projects.repeats r
		LEFT JOIN mod_projects.tasks t ON t.id = r.task_id
		LEFT JOIN mod_projects.projects p ON p.id = COALESCE(r.into_project, t.project_id)
		WHERE r.tenant_id = core.rls_tenant_id() AND r.born_on <= $1::date AND (p.id IS NULL OR p.status NOT IN ('done', 'cancelled'))
		ORDER BY r.born_on, r.id LIMIT 200`, today)

	born, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *sdk.Chore) error { return row.Scan(&c.ID, &c.By) })
	if err != nil {
		return nil, err
	}
	late, err := lateStages(ctx, tx, today)

	return append(born, late...), err
}

// RunChore tells of a late stage, or creates the next one of a series. For a series it locks the project, the task, and the series in this order, as
// people's changes do, and leaves what someone else holds for the next time.
func (module) RunChore(ctx context.Context, tx sdk.Tx, today, id string) error {
	busy := func(err error) error {
		if errors.Is(err, sdk.ErrNotFound) {
			return nil
		}

		return err
	}
	if id, late := strings.CutPrefix(id, lateStage); late {
		return busy(tellLate(ctx, tx, today, id))
	}
	var s series
	if err := scanSeries(tx.QueryRow(ctx, selectSeries+` WHERE r.id = $1`, id), &s); err != nil {
		return busy(err)
	}
	var locked string
	if s.TaskID != "" {
		t, err := findTask(ctx, tx, s.TaskID)
		if err != nil {
			return busy(err)
		}
		if t.ProjectID != "" {
			if err := tx.QueryRow(ctx, `SELECT id::text FROM mod_projects.projects WHERE id = $1 FOR KEY SHARE SKIP LOCKED`, t.ProjectID).Scan(&locked); err != nil {
				return busy(err)
			}
		}
		if err := tx.QueryRow(ctx, `SELECT id::text FROM mod_projects.tasks WHERE id = $1 FOR UPDATE SKIP LOCKED`, s.TaskID).Scan(&locked); err != nil {
			return busy(err)
		}
	} else if err := tx.QueryRow(ctx, `SELECT id::text FROM mod_projects.projects WHERE id = $1 FOR UPDATE SKIP LOCKED`, s.ProjectID).Scan(&locked); err != nil {
		return busy(err)
	}
	before := s
	if err := scanSeries(tx.QueryRow(ctx, selectSeries+` WHERE r.id = $1 AND r.born_on <= $2::date FOR UPDATE SKIP LOCKED`, id, today), &s); err != nil {
		return busy(err)
	}
	calendar, err := tx.Calendar(ctx)
	if err != nil {
		return err
	}
	s.calendar = calendar
	if s.TaskID != before.TaskID || s.ProjectID != before.ProjectID {
		return nil // Another worker has just created it.
	}
	if s.TaskID != "" {
		_, err := bearTask(ctx, tx, s, today)

		return err
	}
	_, err = bearProject(ctx, tx, s, today)

	return err
}

// taskAction and projectAction run an action on the repetition of a record that the person changes.
func taskAction(run func(context.Context, sdk.Tx, owner, sdk.Values, string, string) error) func(context.Context, sdk.Tx, string, sdk.Values) error {
	return func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
		t, err := lockWhole(ctx, tx, id)
		if err != nil {
			return err
		}

		return run(ctx, tx, ofTask(id), values, t.StartsOn, t.DueOn)
	}
}

func projectAction(run func(context.Context, sdk.Tx, owner, sdk.Values, string, string) error) func(context.Context, sdk.Tx, string, sdk.Values) error {
	return func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
		p, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}

		return run(ctx, tx, ofProject(id), values, p.StartsOn, p.DueOn)
	}
}

func repeatActions(on func(func(context.Context, sdk.Tx, owner, sdk.Values, string, string) error) func(context.Context, sdk.Tx, string, sdk.Values) error) []sdk.Action {
	return []sdk.Action{
		{Name: sdk.RepeatSet, Permission: write, Run: on(setRepeat)},
		{Name: sdk.RepeatStop, Permission: write, Run: on(func(ctx context.Context, tx sdk.Tx, of owner, _ sdk.Values, _, _ string) error {
			return stopRepeat(ctx, tx, of)
		})},
		{Name: sdk.RepeatFrom, Permission: write, Run: on(func(ctx context.Context, tx sdk.Tx, of owner, _ sdk.Values, start, due string) error {
			return repeatFrom(ctx, tx, of, start, due)
		})},
	}
}
