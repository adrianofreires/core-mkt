package sdk

import (
	"context"
	"strconv"
)

// What all the checklists of a record have together.
const (
	maxListsOfRecord = 50
	maxItemsOfRecord = 1000
)

// Checklists keeps the checklists of the records of a module, for a [PanelChecklists]. Schema has its tables checklists and
// checklist_items, as docs/modules.md describes them, and Column of the first one is the ID of the record.
type Checklists struct {
	Schema, Column string
	// Log writes in the history of the record what somebody did: a [ChecklistOp], "items_add" with a "count", or "item_uncheck".
	// The others have a "name" or a "text".
	Log func(ctx context.Context, tx Tx, id, action string, details map[string]string) error
}

// Room returns [ErrChecklist] when a record has no place for more lists or items.
func (l Checklists) Room(ctx context.Context, tx Tx, id string, lists, items int) error {
	var hasLists, hasItems int
	err := tx.QueryRow(ctx, `
		SELECT count(DISTINCT c.id), count(i.id) FROM `+l.Schema+`.checklists c
		LEFT JOIN `+l.Schema+`.checklist_items i ON i.checklist_id = c.id WHERE c.`+l.Column+` = $1`, id).Scan(&hasLists, &hasItems)
	if err == nil && (lists > 0 && hasLists+lists > maxListsOfRecord || hasItems+items > maxItemsOfRecord) {
		return ErrChecklist
	}

	return err
}

func (l Checklists) ofRecord() string {
	return ` AND checklist_id IN (SELECT id FROM ` + l.Schema + `.checklists WHERE ` + l.Column
}

// Of returns the checklists of some records, by the ID of each one.
func (l Checklists) Of(ctx context.Context, tx Tx, ids ...string) (map[string][]Checklist, error) {
	type line struct {
		record, list, name, id, text, about, by string
	}
	rows, err := tx.Query(ctx, `
		SELECT c.`+l.Column+`::text, c.id::text, c.name, COALESCE(i.id::text, ''), COALESCE(i.text, ''), COALESCE(i.about, ''), COALESCE(i.done_by::text, '')
		FROM `+l.Schema+`.checklists c
		LEFT JOIN `+l.Schema+`.checklist_items i ON i.checklist_id = c.id AND i.removed_at IS NULL
		WHERE c.`+l.Column+` = ANY($1::uuid[]) AND c.removed_at IS NULL
		ORDER BY c.created_at, c.id, i.position, i.id`, ids)
	lines, err := Collect(rows, err, func(row Scanner, one *line) error {
		return row.Scan(&one.record, &one.list, &one.name, &one.id, &one.text, &one.about, &one.by)
	})
	if err != nil {
		return nil, err
	}
	var people []string
	for _, one := range lines {
		if one.by != "" {
			people = append(people, one.by)
		}
	}
	names, err := tx.People(ctx, people...)
	if err != nil {
		return nil, err
	}

	found := map[string][]Checklist{}
	for _, one := range lines {
		lists := found[one.record]
		if len(lists) == 0 || lists[len(lists)-1].ID != one.list {
			lists = append(lists, Checklist{ID: one.list, Name: one.name, Items: []ChecklistItem{}})
		}
		if one.id != "" {
			last := &lists[len(lists)-1]
			last.Items = append(last.Items, ChecklistItem{ID: one.id, Text: one.text, About: one.about, By: names[one.by].Name})
		}
		found[one.record] = lists
	}

	return found, nil
}

// Add gives a record some checklists, with nothing done yet.
func (l Checklists) Add(ctx context.Context, tx Tx, id string, lists []Checklist) error {
	for _, list := range lists {
		change := ChecklistChange{List: NewID(), Name: list.Name}
		for _, item := range list.Items {
			change.Items = append(change.Items, ChecklistItem{ID: NewID(), Text: item.Text, About: item.About})
		}
		if err := l.addList(ctx, tx, id, change); err != nil {
			return err
		}
		if err := l.addItems(ctx, tx, change); err != nil {
			return err
		}
	}

	return nil
}

func (l Checklists) addList(ctx context.Context, tx Tx, id string, c ChecklistChange) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO `+l.Schema+`.checklists (id, tenant_id, `+l.Column+`, name, created_at) VALUES ($1, $2, $3, $4, clock_timestamp())`,
		c.List, tx.Person().TenantID, id, c.Name)

	return err
}

func (l Checklists) addItems(ctx context.Context, tx Tx, c ChecklistChange) error {
	var ids, texts, abouts []string
	for _, item := range c.Items {
		ids, texts, abouts = append(ids, item.ID), append(texts, item.Text), append(abouts, item.About)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO `+l.Schema+`.checklist_items (id, tenant_id, checklist_id, position, text, about)
		SELECT n.id, $1, $2, n.at + COALESCE((SELECT MAX(position) FROM `+l.Schema+`.checklist_items WHERE checklist_id = $2), 0), n.text, n.about
		FROM UNNEST($3::uuid[], $4::text[], $5::text[]) WITH ORDINALITY n (id, text, about, at)`,
		tx.Person().TenantID, c.List, ids, texts, abouts)

	return err
}

// Change applies the [ChecklistChange] of a panel to a record that the caller has locked, and logs it.
func (l Checklists) Change(ctx context.Context, tx Tx, id string, values Values) error {
	c, err := ReadChecklistChange(values)
	if err != nil {
		return err
	}
	// What was removed before today is gone for good.
	if c.Op == ListRemove || c.Op == ItemRemove {
		if err := l.sweep(ctx, tx, id); err != nil {
			return err
		}
	}

	switch c.Op {
	case ListAdd, ItemAdd:
		return l.more(ctx, tx, id, c)
	case ListRename, ListRemove, ListRestore:
		return l.changeList(ctx, tx, id, c)
	case ItemMove:
		return l.moveItem(ctx, tx, id, c)
	}

	return l.changeItem(ctx, tx, id, c)
}

func (l Checklists) more(ctx context.Context, tx Tx, id string, c ChecklistChange) error {
	lists := 0
	if c.Op == ListAdd {
		lists = 1
	}
	if err := l.Room(ctx, tx, id, lists, len(c.Items)); err != nil {
		return err
	}
	if c.Op == ListAdd {
		if err := l.addList(ctx, tx, id, c); err != nil {
			return err
		}

		return l.Log(ctx, tx, id, string(c.Op), map[string]string{"name": c.Name})
	}

	if err := tx.QueryRow(ctx, `
		SELECT id::text FROM `+l.Schema+`.checklists WHERE id = $1 AND `+l.Column+` = $2`, c.List, id).Scan(&c.List); err != nil {
		return err
	}
	action, details := string(c.Op), map[string]string{"text": c.Items[0].Text}
	if len(c.Items) > 1 { // A list that someone pasted is one event.
		action, details = "items_add", map[string]string{"count": strconv.Itoa(len(c.Items))}
	}
	if err := l.Log(ctx, tx, id, action, details); err != nil {
		return err
	}

	return l.addItems(ctx, tx, c)
}

func (l Checklists) changeList(ctx context.Context, tx Tx, id string, c ChecklistChange) error {
	set, args := `removed_at = NULL`, []any{c.List, id}
	switch c.Op {
	case ListRename:
		set, args = `name = $3`, append(args, c.Name)
	case ListRemove:
		set = `removed_at = NOW()`
	}
	var name string
	if err := tx.QueryRow(ctx, `
		UPDATE `+l.Schema+`.checklists SET `+set+` WHERE id = $1 AND `+l.Column+` = $2 RETURNING name`, args...).Scan(&name); err != nil {
		return err
	}

	return l.Log(ctx, tx, id, string(c.Op), map[string]string{"name": name})
}

func (l Checklists) changeItem(ctx context.Context, tx Tx, id string, c ChecklistChange) error {
	set, args := "", []any{c.Item, id}
	switch c.Op {
	case ItemEdit:
		set, args = `text = $3, about = $4`, append(args, c.Text, c.About)
	case ItemCheck:
		// Checking twice keeps who did it first.
		set = `done_by = CASE WHEN $3::boolean THEN COALESCE(done_by, core.rls_membership_id()) END,
			done_at = CASE WHEN $3::boolean THEN COALESCE(done_at, NOW()) END`
		args = append(args, c.On)
	case ItemRemove:
		set = `removed_at = NOW()`
	case ItemRestore:
		set = `removed_at = NULL`
	}
	var text string
	if err := tx.QueryRow(ctx, `
		UPDATE `+l.Schema+`.checklist_items SET `+set+` WHERE id = $1`+l.ofRecord()+` = $2) RETURNING text`, args...).Scan(&text); err != nil {
		return err
	}
	action := string(c.Op)
	if c.Op == ItemCheck && !c.On {
		action = "item_uncheck"
	}

	return l.Log(ctx, tx, id, action, map[string]string{"text": text})
}

// moveItem puts an item before another one of the same checklist, or at the end, and numbers them again.
func (l Checklists) moveItem(ctx context.Context, tx Tx, id string, c ChecklistChange) error {
	moved, err := tx.Exec(ctx, `
		WITH list AS (
			SELECT checklist_id AS id FROM `+l.Schema+`.checklist_items WHERE id = $1`+l.ofRecord()+` = $2)
		), before AS (
			SELECT position FROM `+l.Schema+`.checklist_items WHERE id = NULLIF($3, '')::uuid AND checklist_id = (SELECT id FROM list)
		), ordered AS (
			SELECT i.id, ROW_NUMBER() OVER (ORDER BY
				CASE WHEN i.id = $1 THEN COALESCE((SELECT position FROM before), 2147483647) ELSE i.position END, i.id <> $1, i.id) AS at
			FROM `+l.Schema+`.checklist_items i WHERE i.checklist_id = (SELECT id FROM list)
		)
		UPDATE `+l.Schema+`.checklist_items i SET position = o.at FROM ordered o WHERE i.id = o.id`, c.Item, id, c.Before)
	if err == nil && moved == 0 {
		return ErrNotFound
	}

	return err
}

func (l Checklists) sweep(ctx context.Context, tx Tx, id string) error {
	if _, err := tx.Exec(ctx, `
		DELETE FROM `+l.Schema+`.checklist_items WHERE removed_at < NOW() - INTERVAL '1 day'`+l.ofRecord()+` = $1)`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		DELETE FROM `+l.Schema+`.checklists WHERE removed_at < NOW() - INTERVAL '1 day' AND `+l.Column+` = $1`, id)

	return err
}
