package projects

import (
	"context"

	"github.com/adrianofreires/core-mkt/sdk"
)

// filesTab is where the Core shows the files of a project and of its tasks. The team cannot hide it, as the comments.
const filesTab = "files"

func idsBy(ctx context.Context, tx sdk.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, query, args...)

	return sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
}

func keepsProjectFiles(_ context.Context, tx sdk.Tx, projects []string) ([]string, error) {
	if !tx.Can(write) {
		return nil, nil
	}

	return projects, nil
}

// keepsTaskFiles returns the tasks that the person may change.
func keepsTaskFiles(ctx context.Context, tx sdk.Tx, tasks []string) (keeps []string, err error) {
	if tx.Can(write) {
		return tasks, nil
	}
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.id = ANY($1::uuid[])`, tasks)
	found, err := sdk.Collect(rows, err, scanTask)
	for _, t := range found {
		if t.isFor(tx) {
			keeps = append(keeps, t.ID)
		}
	}

	return keeps, err
}

func tasksWithFiles(ctx context.Context, tx sdk.Tx, project string) (string, []string, error) {
	found, err := idsBy(ctx, tx, `SELECT t.id::text FROM mod_projects.tasks t WHERE t.project_id = $1`, project)

	return taskKind, found, err
}

func projectsOfClient(ctx context.Context, tx sdk.Tx, client string) ([]string, error) {
	return idsBy(ctx, tx, `SELECT p.id::text FROM mod_projects.projects p WHERE p.client_id = $1`, client)
}

func tasksOfClient(ctx context.Context, tx sdk.Tx, client string) ([]string, error) {
	return idsBy(ctx, tx, `SELECT t.id::text FROM mod_projects.tasks t WHERE `+clientOfTask+` = $1`, client)
}

func clientsBy(ctx context.Context, tx sdk.Tx, query string, ids []string) (map[string]string, error) {
	type pair struct{ id, client string }
	rows, err := tx.Query(ctx, query, ids)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, p *pair) error { return row.Scan(&p.id, &p.client) })
	clients := map[string]string{}
	for _, one := range found {
		clients[one.id] = one.client
	}

	return clients, err
}

func clientsOfProjects(ctx context.Context, tx sdk.Tx, projects []string) (map[string]string, error) {
	return clientsBy(ctx, tx, `SELECT p.id::text, p.client_id::text FROM mod_projects.projects p WHERE p.id = ANY($1::uuid[]) AND p.client_id IS NOT NULL`, projects)
}

func clientsOfTasks(ctx context.Context, tx sdk.Tx, tasks []string) (map[string]string, error) {
	return clientsBy(ctx, tx, `SELECT t.id::text, `+clientOfTask+`::text FROM mod_projects.tasks t WHERE t.id = ANY($1::uuid[]) AND `+clientOfTask+` IS NOT NULL`, tasks)
}
