package projects

import (
	"context"

	"github.com/adrianofreires/core-mkt/sdk"
)

// lists are the checklists of a task or of a project.
func (of owner) lists() sdk.Checklists {
	return sdk.Checklists{Schema: "mod_projects", Column: of.column, Log: func(ctx context.Context, tx sdk.Tx, _, action string, details map[string]string) error {
		return log(ctx, tx, of, action, details)
	}}
}

// checklistsOf returns the checklists of each task, or of a project, by the ID of the record.
func checklistsOf(ctx context.Context, tx sdk.Tx, column string, ids ...string) (map[string][]sdk.Checklist, error) {
	return owner{column: column}.lists().Of(ctx, tx, ids...)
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
	return of.lists().Add(ctx, tx, of.id, lists)
}

// changeChecklists applies one change to a record that the caller has locked.
func changeChecklists(ctx context.Context, tx sdk.Tx, of owner, values sdk.Values) error {
	return of.lists().Change(ctx, tx, of.id, values)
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
