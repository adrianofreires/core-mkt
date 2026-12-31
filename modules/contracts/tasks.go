package contracts

import (
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What the team keeps with a contract, as with a project (EM-112): tasks, private notes, and checklists. The tasks are of the
// module of the projects, and need no project. Whoever does one learns the name of the contract only if they see it.

const (
	taskKey      = "projects.task"
	tabTasks     = "tasks"
	tabNotes     = "notes"
	tabChecklist = "checklist"
	maxTasks     = 200
)

// extras are the actions of the page. Whoever only reads a contract may still take notes about it.
func extras() []sdk.Action {
	return []sdk.Action{
		{Name: "note_save", Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
			if _, err := find(ctx, tx, id); err != nil {
				return err
			}

			return notebook.Save(ctx, tx, id, values)
		}},
		{Name: "note_delete", Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
			return notebook.Delete(ctx, tx, id, values)
		}},
		{Name: "checklist", Permission: write, Quiet: true, Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
			if _, err := lock(ctx, tx, id); err != nil {
				return err
			}

			return checklists.Change(ctx, tx, id, values)
		}},
	}
}

var (
	notebook   = sdk.Notebook{Schema: "mod_contracts", Column: "contract_id"}
	checklists = sdk.Checklists{Schema: "mod_contracts", Column: "contract_id", Log: func(ctx context.Context, tx sdk.Tx, id, action string, details map[string]string) error {
		about := details["name"] + details["text"] + details["count"] // One of them.

		return changes{change{action: action, to: about}}.log(ctx, tx, id)
	}}
)

// withText are the changes to a checklist, which have the name of it, or what an item says, in their text.
var withText = []string{"list_add", "list_rename", "list_remove", "list_restore", "item_add", "item_edit", "item_check", "item_uncheck", "item_remove", "item_restore"}

func notesOf(ctx context.Context, tx sdk.Tx, c contract) (sdk.Panel, error) {
	notes, err := notebook.Of(ctx, tx, c.ID)

	return sdk.Panel{Kind: sdk.PanelNotes, Label: "contracts.tabs.notes", Hint: "contracts.notes.private", Empty: "contracts.notes.empty", Entries: notes, Add: "note_save", Remove: "note_delete"}, err
}

// countOf is how many notes the person has here, or how many tasks that they see are still open.
func countOf(ctx context.Context, tx sdk.Tx, c contract, tab string) (*int, error) {
	open := 0
	switch tab {
	case tabNotes:
		return &open, tx.QueryRow(ctx, `SELECT count(*) FROM mod_contracts.notes WHERE contract_id = $1`, c.ID).Scan(&open)
	case tabTasks:
		_, states, err := tasksOf(ctx, tx, c)
		for _, state := range states {
			open += state.OpenAll
		}

		return &open, err
	}

	return nil, nil
}

func checklistsOf(ctx context.Context, tx sdk.Tx, c contract) (sdk.Panel, error) {
	lists, err := checklists.Of(ctx, tx, c.ID)
	panel := sdk.Panel{Kind: sdk.PanelChecklists, Label: "contracts.tabs.checklist", Empty: "contracts.checklist.empty", Checklists: lists[c.ID]}
	if tx.Can(write) {
		panel.Add = "checklist"
	}

	return panel, err
}

// hasTasks reports whether the agency uses tasks at all.
func hasTasks(tx sdk.Tx) bool { return tx.Works(taskKey) != nil }

// tasksOf returns the tasks of a contract that nobody deleted, and how they are, for those that the person sees.
func tasksOf(ctx context.Context, tx sdk.Tx, c contract) ([]string, map[string]sdk.WorkState, error) {
	works := tx.Works(taskKey)
	if works == nil {
		return nil, nil, sdk.ErrNotFound
	}
	rows, err := tx.Query(ctx, `SELECT task_id::text FROM mod_contracts.tasks WHERE contract_id = $1 ORDER BY created_at, task_id`, c.ID)
	ids, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
	if err != nil {
		return nil, nil, err
	}
	left, err := works.Exist(ctx, tx, ids)
	if err != nil {
		return nil, nil, err
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return !slices.Contains(left, id) })
	states, err := works.States(ctx, tx, ids)

	return ids, states, err
}

func (l lookup) tasks(ctx context.Context, tx sdk.Tx, c contract) (sdk.Panel, error) {
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.tasks.title", Hint: "contracts.tasks.hint", Empty: "contracts.tasks.none", Table: &sdk.Grid{
		Columns: []sdk.Column{{Label: "contracts.tasks.task"}, {Label: "contracts.tasks.status"}, {Label: "contracts.tasks.who"}, {Label: "contracts.tasks.due"}}, Rows: []sdk.GridLine{},
	}}
	ids, states, err := tasksOf(ctx, tx, c)
	if err != nil {
		return panel, err
	}
	nothing := sdk.TextCell("")
	for _, closed := range []bool{false, true} { // What is still open comes first.
		for _, id := range ids {
			state, seen := states[id]
			if seen && (state.OpenAll == 0) == closed {
				row := []sdk.Cell{sdk.RecordCell(state.Title, state.Href), state.Status, sdk.PeopleCell(state.People), nothing}
				if state.Due != "" {
					row[3] = sdk.DateCell(state.Due)
					if !closed {
						left := daysBetween(l.today, state.Due)
						row[3] = sdk.DueCell(state.Due, &left)
					}
				}
				panel.Table.Rows = append(panel.Table.Rows, sdk.GridLine{Cells: row})
			}
		}
	}
	for _, id := range ids {
		if _, seen := states[id]; !seen {
			panel.Table.Rows = append(panel.Table.Rows, sdk.GridLine{Cells: []sdk.Cell{sdk.NoValue("contracts.tasks.hidden"), nothing, nothing, nothing}})
		}
	}
	if tx.Can(write) {
		if tx.Works(taskKey).Place != nil {
			panel.Turns = append(panel.Turns, sdk.Turn{Ask: "task_new", Label: "contracts.contract.ask_task_new"})
		}
		panel.Turns = append(panel.Turns, sdk.Turn{Ask: "task_link", Label: "contracts.contract.ask_task_link"})
		if len(states) > 0 {
			panel.Turns = append(panel.Turns, sdk.Turn{Ask: "task_unlink", Label: "contracts.contract.ask_task_unlink"})
		}
	}

	return panel, nil
}

// always is for what a contract may have in every situation.
func always(contract) bool { return true }

func newTaskForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	if !hasTasks(tx) || tx.Works(taskKey).Place == nil {
		return nil, sdk.ErrNotFound
	}
	client, err := tx.ClientsByID(ctx, c.ClientID)
	if err != nil {
		return nil, err
	}
	team, err := tx.Team(ctx)
	if err != nil {
		return nil, err
	}
	about := "contracts.tasks.about"
	if client[c.ClientID].Lead {
		about = "contracts.tasks.about_lead"
	}
	leads := []sdk.Option{}
	for _, person := range team {
		leads = append(leads, sdk.PersonOption(person))
	}

	return &sdk.AskForm{About: []sdk.Notice{{Key: about}}, Fields: []sdk.Field{
		{Name: "name", Kind: sdk.FieldText, Label: "contracts.tasks.name", Required: true, Max: maxTitle, Value: []string{""}},
		{Name: "lead", Kind: sdk.FieldSelect, Label: "contracts.tasks.who", Required: true, Options: leads, Value: []string{tx.Person().MembershipID}},
		{Name: "due", Kind: sdk.FieldDate, Label: "contracts.tasks.due", Value: []string{""}},
	}}, nil
}

func createTask(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	if !hasTasks(tx) || tx.Works(taskKey).Place == nil {
		return nil, sdk.ErrNotFound
	}
	if err := c.hasRoom(ctx, tx); err != nil {
		return nil, err
	}
	client, err := tx.ClientsByID(ctx, c.ClientID)
	if err != nil {
		return nil, err
	}
	order := sdk.Order{Name: sent.Get("name"), ClientID: c.ClientID, LeadID: sent.Get("lead"), Due: sent.Get("due")}
	if client[c.ClientID].Lead { // Nobody works for them yet.
		order.ClientID = ""
	}
	id, err := tx.Works(taskKey).Place(ctx, tx, order)
	if err != nil {
		return nil, err
	}

	return c.keepTask(ctx, tx, id, "task_made")
}

func (c contract) hasRoom(ctx context.Context, tx sdk.Tx) error {
	var count int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM mod_contracts.tasks WHERE contract_id = $1`, c.ID).Scan(&count)
	if err == nil && count >= maxTasks {
		return &sdk.FieldError{Field: "task", Key: "contracts.errors.many_tasks", Values: map[string]any{"max": maxTasks}}
	}

	return err
}

func (c contract) keepTask(ctx context.Context, tx sdk.Tx, id, action string) (*sdk.Goes, error) {
	who := tx.Person()
	if _, err := tx.Exec(ctx, `INSERT INTO mod_contracts.tasks (tenant_id, contract_id, task_id, author_id) VALUES ($1, $2, $3, $4)`, who.TenantID, c.ID, id, who.MembershipID); err != nil {
		return nil, err
	}

	return &sdk.Goes{ID: c.ID, Tab: tabTasks}, changes{change{action: action, to: id}}.log(ctx, tx, c.ID)
}

// otherTasks are those of the client that the contract does not have, and that the person sees.
func otherTasks(ctx context.Context, tx sdk.Tx, c contract) ([]sdk.Option, error) {
	had, _, err := tasksOf(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	all, err := tx.Works(taskKey).OfClient(ctx, tx, c.ClientID)

	return slices.DeleteFunc(all, func(one sdk.Option) bool { return slices.Contains(had, one.Value) }), err
}

func linkTaskForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	all, err := otherTasks(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	about := "contracts.tasks.link_about"
	if len(all) == 0 {
		about = "contracts.tasks.no_other"
	}

	return &sdk.AskForm{About: []sdk.Notice{{Key: about}}, Fields: []sdk.Field{
		{Name: "task", Kind: sdk.FieldSelect, Label: "contracts.tasks.task", Required: true, Options: append([]sdk.Option{{Label: "contracts.works.choose"}}, all...), Value: []string{""}},
	}}, nil
}

func linkTask(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	all, err := otherTasks(ctx, tx, *c)
	if err != nil {
		return nil, err
	}
	id := sent.Get("task")
	if !slices.ContainsFunc(all, func(one sdk.Option) bool { return one.Value == id }) {
		return nil, &sdk.FieldError{Field: "task", Key: "contracts.errors.no_task"}
	}
	if err := c.hasRoom(ctx, tx); err != nil {
		return nil, err
	}

	return c.keepTask(ctx, tx, id, "task_linked")
}

func unlinkTaskForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	ids, states, err := tasksOf(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	field := sdk.Field{Name: "tasks", Kind: sdk.FieldChoices, Label: "contracts.tabs.tasks", Required: true, Options: []sdk.Option{}, Value: []string{}}
	for _, id := range ids {
		if state, seen := states[id]; seen {
			field.Options = append(field.Options, sdk.Option{Value: id, Text: state.Title})
		}
	}
	if len(field.Options) == 0 {
		return nil, sdk.ErrNotFound
	}

	return &sdk.AskForm{About: []sdk.Notice{{Key: "contracts.tasks.unlink_about"}}, Fields: []sdk.Field{field}}, nil
}

func unlinkTasks(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	ids, states, err := tasksOf(ctx, tx, *c)
	if err != nil {
		return nil, err
	}
	all := changes{}
	for _, id := range ids {
		if _, seen := states[id]; !seen || !slices.Contains(sent["tasks"], id) {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.tasks WHERE contract_id = $1 AND task_id = $2`, c.ID, id); err != nil {
			return nil, err
		}
		all = append(all, change{action: "task_unlinked", to: id})
	}
	if len(all) == 0 {
		return nil, &sdk.FieldError{Field: "tasks", Key: "contracts.errors.no_task"}
	}

	return &sdk.Goes{ID: c.ID, Tab: tabTasks}, all.log(ctx, tx, c.ID)
}

// aboutTask reports whether a line of the history is about a task. It keeps only the ID, because whoever reads the history may
// not know what the task is called.
func aboutTask(action string) bool { return strings.HasPrefix(action, "task_") }

// contractsOf says on the page of a task which contracts have it, to who sees them.
func contractsOf(ctx context.Context, tx sdk.Tx, task string) ([]sdk.Panel, error) {
	if !tx.Can(read) {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT contract_id::text FROM mod_contracts.tasks WHERE task_id = $1`, task)
	ids, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	found, err := some(ctx, tx, ids)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.told.contract", Table: &sdk.Grid{Columns: []sdk.Column{{Label: "contracts.contract.one"}, {Label: "contracts.told.code"}}, Rows: []sdk.GridLine{}}}
	for _, c := range found {
		panel.Table.Rows = append(panel.Table.Rows, sdk.GridLine{Cells: []sdk.Cell{sdk.RecordCell(c.Title, "/app/contracts/"+c.ID+"?tab="+tabTasks), sdk.TextCell(c.Code)}})
	}

	return []sdk.Panel{panel}, nil
}
