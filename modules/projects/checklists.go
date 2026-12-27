package projects

import (
	"context"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What all the checklists of a record have together.
const (
	maxLists = 50
	maxItems = 1000
)

// checklistsOf returns the checklists of each task, or of a project, by the ID of the record.
func checklistsOf(ctx context.Context, tx sdk.Tx, column string, ids ...string) (map[string][]sdk.Checklist, error) {
	type line struct {
		record, list, name, id, text, about, by string
	}
	rows, err := tx.Query(ctx, `
		SELECT c.`+column+`::text, c.id::text, c.name, COALESCE(i.id::text, ''), COALESCE(i.text, ''), COALESCE(i.about, ''), COALESCE(i.done_by::text, '')
		FROM mod_projects.checklists c
		LEFT JOIN mod_projects.checklist_items i ON i.checklist_id = c.id AND i.removed_at IS NULL
		WHERE c.`+column+` = ANY($1::uuid[]) AND c.removed_at IS NULL
		ORDER BY c.created_at, c.id, i.position, i.id`, ids)
	lines, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *line) error {
		return row.Scan(&l.record, &l.list, &l.name, &l.id, &l.text, &l.about, &l.by)
	})
	if err != nil {
		return nil, err
	}
	var people []string
	for _, l := range lines {
		if l.by != "" {
			people = append(people, l.by)
		}
	}
	names, err := tx.People(ctx, people...)
	if err != nil {
		return nil, err
	}

	found := map[string][]sdk.Checklist{}
	for _, l := range lines {
		lists := found[l.record]
		if len(lists) == 0 || lists[len(lists)-1].ID != l.list {
			lists = append(lists, sdk.Checklist{ID: l.list, Name: l.name, Items: []sdk.ChecklistItem{}})
		}
		if l.id != "" {
			last := &lists[len(lists)-1]
			last.Items = append(last.Items, sdk.ChecklistItem{ID: l.id, Text: l.text, About: l.about, By: names[l.by].Name})
		}
		found[l.record] = lists
	}

	return found, nil
}

func checklistsPanel(ctx context.Context, tx sdk.Tx, of owner, canChange bool) (sdk.Panel, error) {
	lists, err := checklistsOf(ctx, tx, of.column, of.id)
	panel := sdk.Panel{Kind: sdk.PanelChecklists, Label: "projects.tabs.checklist", Empty: "projects.checklist.empty", Checklists: lists[of.id]}
	if canChange {
		panel.Add = "checklist"
	}
	if err != nil {
		return panel, err
	}
	on := kind
	if of.column == "task_id" {
		on = taskKind
	}

	return panel, shelve(ctx, tx, on, &panel)
}

// addChecklists gives a new record its checklists, with nothing done yet.
func addChecklists(ctx context.Context, tx sdk.Tx, of owner, lists []sdk.Checklist) error {
	for _, list := range lists {
		change := sdk.ChecklistChange{List: sdk.NewID(), Name: list.Name}
		for _, item := range list.Items {
			change.Items = append(change.Items, sdk.ChecklistItem{ID: sdk.NewID(), Text: item.Text, About: item.About})
		}
		if err := addList(ctx, tx, of, change); err != nil {
			return err
		}
		if err := addItems(ctx, tx, change); err != nil {
			return err
		}
	}

	return nil
}

func addList(ctx context.Context, tx sdk.Tx, of owner, c sdk.ChecklistChange) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.checklists (id, tenant_id, `+of.column+`, name, created_at) VALUES ($1, $2, $3, $4, clock_timestamp())`,
		c.List, tx.Person().TenantID, of.id, c.Name)

	return err
}

func addItems(ctx context.Context, tx sdk.Tx, c sdk.ChecklistChange) error {
	var ids, texts, abouts []string
	for _, item := range c.Items {
		ids, texts, abouts = append(ids, item.ID), append(texts, item.Text), append(abouts, item.About)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.checklist_items (id, tenant_id, checklist_id, position, text, about)
		SELECT n.id, $1, $2, n.at + COALESCE((SELECT MAX(position) FROM mod_projects.checklist_items WHERE checklist_id = $2), 0), n.text, n.about
		FROM UNNEST($3::uuid[], $4::text[], $5::text[]) WITH ORDINALITY n (id, text, about, at)`,
		tx.Person().TenantID, c.List, ids, texts, abouts)

	return err
}

// changeChecklists applies one change to a record that the caller has locked.
func changeChecklists(ctx context.Context, tx sdk.Tx, of owner, values sdk.Values) error {
	c, err := sdk.ReadChecklistChange(values)
	if err != nil {
		return err
	}
	// What was removed before today is gone for good.
	if c.Op == sdk.ListRemove || c.Op == sdk.ItemRemove {
		if err := sweep(ctx, tx, of); err != nil {
			return err
		}
	}

	switch c.Op {
	case sdk.ListAdd, sdk.ItemAdd:
		return addToChecklists(ctx, tx, of, c)
	case sdk.ListRename, sdk.ListRemove, sdk.ListRestore:
		return changeList(ctx, tx, of, c)
	case sdk.ItemMove:
		return moveItem(ctx, tx, of, c)
	}

	return changeItem(ctx, tx, of, c)
}

func addToChecklists(ctx context.Context, tx sdk.Tx, of owner, c sdk.ChecklistChange) error {
	var lists, items int
	if err := tx.QueryRow(ctx, `
		SELECT count(DISTINCT c.id), count(i.id) FROM mod_projects.checklists c
		LEFT JOIN mod_projects.checklist_items i ON i.checklist_id = c.id WHERE c.`+of.column+` = $1`, of.id).Scan(&lists, &items); err != nil {
		return err
	}
	if c.Op == sdk.ListAdd && lists >= maxLists || items+len(c.Items) > maxItems {
		return sdk.ErrChecklist
	}
	if c.Op == sdk.ListAdd {
		if err := addList(ctx, tx, of, c); err != nil {
			return err
		}

		return log(ctx, tx, of, string(c.Op), map[string]string{"name": c.Name})
	}

	if err := tx.QueryRow(ctx, `
		SELECT id::text FROM mod_projects.checklists WHERE id = $1 AND `+of.column+` = $2`, c.List, of.id).Scan(&c.List); err != nil {
		return err
	}
	action, details := string(c.Op), map[string]string{"text": c.Items[0].Text}
	if len(c.Items) > 1 { // A list that someone pasted is one event.
		action, details = "items_add", map[string]string{"count": strconv.Itoa(len(c.Items))}
	}
	if err := log(ctx, tx, of, action, details); err != nil {
		return err
	}

	return addItems(ctx, tx, c)
}

func changeList(ctx context.Context, tx sdk.Tx, of owner, c sdk.ChecklistChange) error {
	set, args := `removed_at = NULL`, []any{c.List, of.id}
	switch c.Op {
	case sdk.ListRename:
		set, args = `name = $3`, append(args, c.Name)
	case sdk.ListRemove:
		set = `removed_at = NOW()`
	}
	var name string
	if err := tx.QueryRow(ctx, `
		UPDATE mod_projects.checklists SET `+set+` WHERE id = $1 AND `+of.column+` = $2 RETURNING name`, args...).Scan(&name); err != nil {
		return err
	}

	return log(ctx, tx, of, string(c.Op), map[string]string{"name": name})
}

const ofList = ` AND checklist_id IN (SELECT id FROM mod_projects.checklists WHERE `

func changeItem(ctx context.Context, tx sdk.Tx, of owner, c sdk.ChecklistChange) error {
	set, args := "", []any{c.Item, of.id}
	switch c.Op {
	case sdk.ItemEdit:
		set, args = `text = $3, about = $4`, append(args, c.Text, c.About)
	case sdk.ItemCheck:
		// Checking twice keeps who did it first.
		set = `done_by = CASE WHEN $3::boolean THEN COALESCE(done_by, core.rls_membership_id()) END,
			done_at = CASE WHEN $3::boolean THEN COALESCE(done_at, NOW()) END`
		args = append(args, c.On)
	case sdk.ItemRemove:
		set = `removed_at = NOW()`
	case sdk.ItemRestore:
		set = `removed_at = NULL`
	}
	var text string
	if err := tx.QueryRow(ctx, `
		UPDATE mod_projects.checklist_items SET `+set+` WHERE id = $1`+ofList+of.column+` = $2) RETURNING text`, args...).Scan(&text); err != nil {
		return err
	}
	action := string(c.Op)
	if c.Op == sdk.ItemCheck && !c.On {
		action = "item_uncheck"
	}

	return log(ctx, tx, of, action, map[string]string{"text": text})
}

// moveItem puts an item before another one of the same checklist, or at the end, and numbers them again.
func moveItem(ctx context.Context, tx sdk.Tx, of owner, c sdk.ChecklistChange) error {
	moved, err := tx.Exec(ctx, `
		WITH list AS (
			SELECT checklist_id AS id FROM mod_projects.checklist_items WHERE id = $1`+ofList+of.column+` = $2)
		), before AS (
			SELECT position FROM mod_projects.checklist_items WHERE id = NULLIF($3, '')::uuid AND checklist_id = (SELECT id FROM list)
		), ordered AS (
			SELECT i.id, ROW_NUMBER() OVER (ORDER BY
				CASE WHEN i.id = $1 THEN COALESCE((SELECT position FROM before), 2147483647) ELSE i.position END, i.id <> $1, i.id) AS at
			FROM mod_projects.checklist_items i WHERE i.checklist_id = (SELECT id FROM list)
		)
		UPDATE mod_projects.checklist_items i SET position = o.at FROM ordered o WHERE i.id = o.id`, c.Item, of.id, c.Before)
	if err == nil && moved == 0 {
		return sdk.ErrNotFound
	}

	return err
}

func sweep(ctx context.Context, tx sdk.Tx, of owner) error {
	if _, err := tx.Exec(ctx, `
		DELETE FROM mod_projects.checklist_items WHERE removed_at < NOW() - INTERVAL '1 day'`+ofList+of.column+` = $1)`, of.id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		DELETE FROM mod_projects.checklists WHERE removed_at < NOW() - INTERVAL '1 day' AND `+of.column+` = $1`, of.id)

	return err
}

// projectChecklist is the action of a project: its team changes the checklists, even who only reads.
func projectChecklist(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	if err := lockRunning(ctx, tx, id); err != nil {
		return err
	}

	return changeChecklists(ctx, tx, ofProject(id), values)
}

// lockRunning locks a project for whoever may change its checklists.
func lockRunning(ctx context.Context, tx sdk.Tx, id string) error {
	p, err := lock(ctx, tx, id)
	if err == nil && !p.runs(tx) {
		return sdk.ErrNotFound
	}

	return err
}

func taskChecklist(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	if _, err := lockTask(ctx, tx, id); err != nil {
		return err
	}

	return changeChecklists(ctx, tx, ofTask(id), values)
}
