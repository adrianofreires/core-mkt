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
		board.Cards = append(board.Cards, show.card(tx, t, len(q.With) == 0))
	}
	if q.View == sdk.ViewTimeline {
		board.Groups = show.groups(tasks)
	}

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
			SELECT t.*, row_number() OVER (PARTITION BY t.status ORDER BY t.done_at DESC, COALESCE(t.due_on, DATE 'infinity'), t.id) AS place`+
		fromTasks+where.String()+`) t WHERE t.place <= `+where.Arg(columnCards)+` ORDER BY t.place`, where.Args...)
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
	card.Cells, card.Group = []sdk.Cell{}, t.ProjectID

	return card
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
// person is changing too. A task that already has what the person wants is no conflict.
func notSeen(ctx context.Context, tx sdk.Tx, now, next task, seen sdk.Values) error {
	for _, field := range []struct {
		name, history, now, next string
	}{
		{"status", "task_status", now.Status, next.Status},
		{"start", "start", now.StartsOn, next.StartsOn},
		{"due", "due", now.DueOn, next.DueOn},
	} {
		if !seen.Has(field.name) || seen.Get(field.name) == field.now || field.now == field.next {
			continue
		}

		return changedBy(ctx, tx, now, field.name, field.history)
	}

	return nil
}

func changedBy(ctx context.Context, tx sdk.Tx, now task, field, history string) error {
	var who string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE((SELECT actor_id::text FROM mod_projects.activity WHERE task_id = $1 AND action = $2 ORDER BY id DESC LIMIT 1), '')`,
		now.ID, "changed_"+history).Scan(&who); err != nil {
		return err
	}
	people, err := tx.People(ctx, split(who)...)
	if err != nil {
		return err
	}
	values := map[string]any{"person": people[who].Name, "task": now.Title}
	if field == "status" {
		statuses, err := statusesOf(ctx, tx)
		if err != nil {
			return err
		}
		values["status"], err = statuses.name(tx, now.Status)

		return cmp.Or[error](err, &sdk.Changed{Key: "projects.task.changed_status", Values: values})
	}
	day := map[string]string{"start": now.StartsOn, "due": now.DueOn}[field]
	if day == "" {
		return &sdk.Changed{Key: "projects.task.changed_no_" + field, Values: values}
	}
	values["date"], err = tx.Date(day)

	return cmp.Or[error](err, &sdk.Changed{Key: "projects.task.changed_" + field, Values: values})
}
