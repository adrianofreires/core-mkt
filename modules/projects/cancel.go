package projects

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

// cancelled closes a task that nobody will finish. It is no status of the agency: a task only gets it through
// [sdk.Cancel]. The task is closed as one that is done, but nothing counts it as delivered.
const cancelled = "cancelled"

var cancelledStatus = sdk.Status{
	Value: cancelled, Kind: cancelled, Label: "projects.task_status.cancelled", Icon: sdk.IconCancelled, Final: true, Aside: true,
}

// deliverable are the tasks t that count in the progress of a project or of a stage.
const deliverable = `t.status <> '` + cancelled + `'`

// going leaves out the tasks that someone cancelled.
func going(tasks []task) []task {
	return slices.DeleteFunc(slices.Clone(tasks), func(t task) bool { return t.Status == cancelled })
}

// cancelTask is [sdk.Cancel] on the page of a task.
func cancelTask(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	title, parts, err := cancel(ctx, tx, id, values)
	if errors.Is(err, sdk.ErrUnchanged) { // Somebody closed it meanwhile.
		return nil
	}
	if err == nil {
		tx.Say("projects.task.cancelled", map[string]any{"name": title, "count": parts})
	}

	return err
}

// cancel closes a task and its open subtasks, and returns how many of those there were.
func cancel(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (title string, count int, err error) {
	t, err := lockTask(ctx, tx, id)
	if err != nil {
		return "", 0, err
	}
	why := strings.TrimSpace(values.Get("why"))
	if utf8.RuneCountInString(why) > sdk.MaxCancelWhy {
		return t.Title, 0, &sdk.FieldError{Field: "why", Key: "projects.errors.cancel_why"}
	}
	if !isOpen(t) {
		return t.Title, 0, sdk.ErrUnchanged
	}
	if values.Get("ends") != "" { // Before the change below, which could create the next one.
		if err := stopRepeat(ctx, tx, ofTask(id)); err != nil {
			return t.Title, 0, err
		}
	}
	parts, err := lockParts(ctx, tx, id)
	if err != nil {
		return t.Title, 0, err
	}
	// None has its turn on the way.
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.tasks SET freed = parent_id = $1 OR freed, waits_on = NULL WHERE (id = $1 OR parent_id = $1) AND waits_on IS NOT NULL`, id); err != nil {
		return t.Title, 0, err
	}
	for _, one := range append(parts, t) { // The task goes last, as when someone finishes them all.
		if !isOpen(one) {
			continue
		}
		before := one
		before.WaitsOn = ""
		next := before
		next.Status = cancelled
		if err := updateTask(ctx, tx, before, next, nil); err != nil {
			return t.Title, 0, err
		}
		if one.ID != id {
			count++
		} else if _, _, err := measure(ctx, tx, before, next); err != nil { // Nobody waits for a late step any more.
			return t.Title, 0, err
		}
	}
	if why != "" {
		if err := log(ctx, tx, ofTask(id), "cancel_why", map[string]string{"why": why}); err != nil {
			return t.Title, 0, err
		}
	}

	return t.Title, count, nil
}

// whyCancelled returns the reason that someone gave, or an empty text.
func whyCancelled(ctx context.Context, tx sdk.Tx, t task) (why string, err error) {
	if t.Status != cancelled {
		return "", nil
	}
	// One from before the task was open again does not count.
	err = tx.QueryRow(ctx, `
		SELECT COALESCE((SELECT a.details ->> 'why' FROM mod_projects.activity a
			WHERE a.task_id = $1 AND a.action = 'cancel_why' AND a.id > (
				SELECT MAX(s.id::text)::uuid FROM mod_projects.activity s WHERE s.task_id = $1 AND s.action = 'changed_task_status')
			ORDER BY a.id DESC LIMIT 1), '')`, t.ID).Scan(&why)

	return why, err
}

// cancelBulk cancels many tasks, each one as its page does.
func cancelBulk() sdk.Bulk {
	return sdk.Bulk{
		Name: sdk.Cancel, Version: 1, Label: "projects.task.cancel", Title: "projects.bulk.cancel", Help: "projects.bulk.cancel_help", Button: "projects.bulk.cancel_button",
		Icon: sdk.IconCancelled, Permission: write,
		Fields: func(context.Context, sdk.Tx, []string) ([]sdk.Field, error) {
			return []sdk.Field{{Name: "why", Kind: sdk.FieldTextArea, Label: "core.records.cancel_why", Max: sdk.MaxCancelWhy, Value: []string{""}}}, nil
		},
		Each: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
			t, err := findTask(ctx, tx, id)
			if err != nil {
				return "", err
			}
			_, _, err = cancel(ctx, tx, id, sdk.Values{"why": values["why"]})

			return t.Title, err
		},
		First: partsFirst,
		Warn: func(ctx context.Context, tx sdk.Tx, ids []string, _ sdk.Values) (sdk.Notice, error) {
			return warnCount(ctx, tx, "projects.bulk.parts_cancelled", `
				SELECT count(*) FROM mod_projects.tasks WHERE parent_id = ANY($1::uuid[]) AND NOT id = ANY($1::uuid[]) AND done_at IS NULL`, ids)
		},
		Done: said("projects.bulk.cancel_done"),
	}
}
