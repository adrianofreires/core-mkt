package projects

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// How many cards a view brings. The filters reach the rest, and the screen says how many did not fit.
const (
	columnCards   = 50
	calendarCards = 500
	looseCards    = 100
	timelineCards = 400
	// timelinePast is how many days before today the timeline starts.
	timelinePast = 120
)

func taskBoard(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.Board, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	board := &sdk.Board{Today: today, Cards: []sdk.Card{}}
	where, err := whichTasks(ctx, tx, q, today)
	if err != nil {
		return nil, err
	}
	var tasks []task
	switch q.View {
	case sdk.ViewBoard:
		tasks, err = columnsOfTasks(ctx, tx, q, where, board)
	case sdk.ViewCalendar:
		tasks, err = calendarOfTasks(ctx, tx, q, where, board)
	default:
		tasks, err = timelineOfTasks(ctx, tx, where, board)
	}
	if err != nil {
		return nil, err
	}

	show, err := lookUpTasks(ctx, tx, today, tasks...)
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		card := show.card(tx, t, len(q.With) == 0)
		if q.With["client"] != "" {
			card.Within = show.projects[t.ProjectID].Name
		}
		card.Parts = show.partsIn(tx, t, nil)
		board.Cards = append(board.Cards, card)
	}
	if q.View != sdk.ViewTimeline {
		return board, nil
	}
	if project := q.With["project"]; project != "" {
		stages, err := stagesOf(ctx, tx, project)
		if err != nil {
			return nil, err
		}
		if len(stages[project]) > 0 {
			board.Groups = groupsOf(stages[project])
			for i, t := range tasks {
				board.Cards[i].Group = cmp.Or(t.StageID, t.ParentStage)
			}

			return board, nil
		}
	}
	board.Groups = show.groups(tasks)

	return board, nil
}

func tasksIn(ctx context.Context, tx sdk.Tx, query string, args ...any) ([]task, error) {
	rows, err := tx.Query(ctx, query, args...)

	return sdk.Collect(rows, err, scanTask)
}

// columnsOfTasks has the first tasks of each status: those due first, or the last ones that someone
// finished.
func columnsOfTasks(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, where *sdk.Where, board *sdk.Board) ([]task, error) {
	q.Filters = maps.Clone(q.Filters)
	if q.Filters == nil {
		q.Filters = map[string][]string{}
	}
	q.Filters["status"] = []string{}
	all, err := whichTasks(ctx, tx, q, board.Today)
	if err != nil {
		return nil, err
	}
	type count struct {
		status string
		tasks  int
	}
	rows, err := tx.Query(ctx, `SELECT t.status, count(*)`+fromTasks+all.String()+` GROUP BY t.status`, all.Args...)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.status, &c.tasks) })
	if err != nil {
		return nil, err
	}
	board.Counts = map[string]int{}
	for _, one := range counts {
		board.Counts[one.status] = one.tasks
	}

	return tasksIn(ctx, tx, `SELECT `+taskColumns+` FROM (
			SELECT t.*, row_number() OVER (PARTITION BY t.status ORDER BY t.done_at DESC, COALESCE(t.due_on, DATE 'infinity'), t.id) AS position`+
		fromTasks+where.String()+`) t WHERE t.position <= `+where.Arg(columnCards)+` ORDER BY t.position`, where.Args...)
}

// calendarOfTasks has the tasks that are due between two days, and the open ones without a due date.
func calendarOfTasks(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, where *sdk.Where, board *sdk.Board) ([]task, error) {
	loose, conditions := &sdk.Where{Args: slices.Clone(where.Args)}, where.String()
	if err := tx.QueryRow(ctx, `SELECT count(*)`+fromTasks+conditions+` AND t.due_on IS NULL AND t.done_at IS NULL`, where.Args...).Scan(&board.Undated); err != nil {
		return nil, err
	}
	undated, err := tasksIn(ctx, tx, `SELECT `+taskColumns+fromTasks+conditions+` AND t.due_on IS NULL AND t.done_at IS NULL ORDER BY t.id DESC LIMIT `+loose.Arg(looseCards), loose.Args...)
	if err != nil {
		return nil, err
	}
	where.And(`t.due_on BETWEEN ?::date AND ?::date`, q.From, q.To)
	dated, err := fitting(ctx, tx, where, calendarCards, board)

	return append(dated, undated...), err
}

func timelineOfTasks(ctx context.Context, tx sdk.Tx, where *sdk.Where, board *sdk.Board) ([]task, error) {
	if err := tx.QueryRow(ctx, `SELECT count(*)`+fromTasks+where.String()+` AND t.due_on IS NULL AND t.starts_on IS NULL`, where.Args...).Scan(&board.Undated); err != nil {
		return nil, err
	}
	where.And(`COALESCE(t.due_on, t.starts_on) >= ?::date - ?::int`, board.Today, timelinePast)

	return fitting(ctx, tx, where, timelineCards, board)
}

// fitting has the first tasks, and counts those that did not fit.
func fitting(ctx context.Context, tx sdk.Tx, where *sdk.Where, limit int, board *sdk.Board) ([]task, error) {
	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*)`+fromTasks+where.String(), where.Args...).Scan(&total); err != nil {
		return nil, err
	}
	board.More = max(0, total-limit)

	return tasksIn(ctx, tx, `SELECT `+taskColumns+fromTasks+where.String()+orderOfTasks+` LIMIT `+where.Arg(limit), where.Args...)
}

func (l taskLookup) card(tx sdk.Tx, t task, alone bool) sdk.Card {
	card := sdk.Card{
		Row: l.row(tx, t, alone), Start: t.StartsOn, Due: t.DueOn, People: namesOf(l.people, t.People),
		Priority: "projects.priority." + t.Priority, Mark: markOf(t), Done: l.items[t.ID][0], Items: l.items[t.ID][1],
	}
	card.Cells, card.Group, card.Stage, card.After = []sdk.Cell{}, t.ProjectID, nil, l.after[t.ID]

	return card
}

// groupsOf are the stages of a project, and what is in none.
func groupsOf(stages []stage) []sdk.BoardGroup {
	groups := []sdk.BoardGroup{}
	for _, s := range stages {
		groups = append(groups, sdk.BoardGroup{Name: s.ID, Title: s.Name, Color: s.Color, Start: s.StartsOn, Due: s.DueOn})
	}

	return append(groups, sdk.BoardGroup{Label: "projects.task.no_stage"})
}

// groups has the projects of some tasks. Those with nothing left to do come last, and then what has no
// project.
func (l taskLookup) groups(tasks []task) []sdk.BoardGroup {
	open := map[string]bool{}
	groups := []sdk.BoardGroup{}
	for _, t := range tasks {
		open[t.ProjectID] = open[t.ProjectID] || t.Status != done
		if slices.ContainsFunc(groups, func(g sdk.BoardGroup) bool { return g.Name == t.ProjectID }) {
			continue
		}
		group := sdk.BoardGroup{Name: t.ProjectID, Label: "projects.task.no_project"}
		if p, seen := l.projects[t.ProjectID]; seen {
			client := l.forWhom(t)
			group.Title, group.Label, group.For, group.Start, group.Due = p.Name, "", &client, p.StartsOn, p.DueOn
		} else if t.ProjectID != "" {
			group.Label = "projects.task.other_project"
		}
		groups = append(groups, group)
	}
	rank := func(g sdk.BoardGroup) string {
		place := "0"
		if g.Name == "" {
			place = "1"
		}
		if !open[g.Name] {
			place = "2"
		}

		return place + g.Start
	}
	slices.SortStableFunc(groups, func(a, b sdk.BoardGroup) int { return strings.Compare(rank(a), rank(b)) })

	return groups
}

// notSeen returns [sdk.Changed] when someone else changed, after the person saw them, the fields that the
// person is changing too. A task that already has what the person wants is no conflict. People and tags are
// not here, because merge keeps the changes of both.
func notSeen(ctx context.Context, tx sdk.Tx, now, next task, seen sdk.Values) error {
	saw := func(name string) string {
		if name == "pieces" {
			return strings.Join(seen[name], "")
		}

		return seen.Get(name)
	}
	for _, field := range []struct {
		name, history, label string
		now, next            string
	}{
		{"title", "title", "", now.Title, next.Title},
		{"status", "task_status", "", now.Status, next.Status},
		{"start", "start", "", now.StartsOn, next.StartsOn},
		{"due", "due", "", now.DueOn, next.DueOn},
		{"description", "description", "projects.project.about", now.Description, next.Description},
		{"relation", "relation", "projects.task.relation", now.relation(), next.relation()},
		{sdk.StageField, "stage", "projects.task.stage", now.StageID, next.StageID},
		{"priority", "priority", "projects.task.priority", now.Priority, next.Priority},
		{"hours", "hours", "projects.project.hours", hours(now.Minutes), hours(next.Minutes)},
		{"pieces", "pieces", "projects.task.pieces", strings.Join(piecesValue(now.Pieces), ""), strings.Join(piecesValue(next.Pieces), "")},
		{"airs", "air", "projects.task.airs", now.AirsAt, next.AirsAt},
		{"everyone", "everyone", "projects.task.everyone", oneIf(now.Everyone), oneIf(next.Everyone)},
	} {
		if !seen.Has(field.name) || saw(field.name) == field.now || field.now == field.next {
			continue
		}
		who, err := lastToChange(ctx, tx, ofTask(now.ID), field.history)
		if err != nil {
			return err
		}
		values := map[string]any{"person": who, "task": now.Title}
		if field.label != "" {
			values["field"], err = tx.Text(field.label, nil)

			return cmp.Or[error](err, &sdk.Changed{Key: "projects.task.changed_field", Values: values})
		}

		return changedTo(ctx, tx, field.name, field.now, values)
	}

	return nil
}

// changedTo also says what the field has now.
func changedTo(ctx context.Context, tx sdk.Tx, field, now string, values map[string]any) error {
	changed := &sdk.Changed{Key: "projects.task.changed_" + field, Values: values}
	var err error
	switch {
	case field == "status":
		var statuses statusSet
		if statuses, err = statusesOf(ctx, tx); err == nil {
			values["status"], err = statuses.name(tx, now)
		}
	case now == "":
		changed.Key = "projects.task.changed_no_" + field
	case field != "title": // The start and the due date.
		values["date"], err = tx.Date(now)
	}

	return cmp.Or[error](err, changed)
}

func oneIf(yes bool) string {
	if yes {
		return "1"
	}

	return ""
}

// lastToChange returns the name of the last person who changed a field.
func lastToChange(ctx context.Context, tx sdk.Tx, of owner, field string) (string, error) {
	var who string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE((SELECT actor_id::text FROM mod_projects.activity WHERE `+of.column+` = $1 AND action = $2 ORDER BY id DESC LIMIT 1), '')`,
		of.id, "changed_"+field).Scan(&who); err != nil {
		return "", err
	}
	people, err := tx.People(ctx, split(who)...)

	return people[who].Name, err
}

// merge does to the list that a task has now what the person did to the one that they saw, so that two
// people who add someone at the same time both succeed. The case of a tag does not matter.
func merge(now, sent, seen []string) []string {
	has := func(list []string, one string) bool {
		return slices.ContainsFunc(list, func(other string) bool { return strings.EqualFold(one, other) })
	}
	merged := slices.DeleteFunc(slices.Clone(now), func(one string) bool { return has(seen, one) && !has(sent, one) })
	for _, one := range sent {
		if !has(seen, one) && !has(merged, one) {
			merged = append(merged, one)
		}
	}

	return merged
}
