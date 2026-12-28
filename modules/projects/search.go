package projects

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// startsWith puts first what starts with a word, whose parameter is word.
func startsWith(name, word string) string {
	return `STRPOS(core.search_text(` + name + `), core.search_text(` + word + `)) <> 1`
}

// searchProjects finds projects from any page.
func searchProjects(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	where := sdk.NewWhere()
	where.And(sdk.InName(nameOfProject), q.Words())
	order := ` ORDER BY NOT ` + isOpenProject + `, ` + startsWith("p.name", where.Arg(q.Words()[0])) + `, p.id DESC`
	rows, err := tx.Query(ctx, selectProjects+` WHERE p.tenant_id = core.rls_tenant_id()`+where.String()+order+` LIMIT `+where.Arg(q.Limit+1), where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	result := &sdk.SearchResult{Hits: []sdk.Hit{}}
	if len(found) > q.Limit {
		found = found[:q.Limit]
		all, err := whichProjects(ctx, tx, sdk.ListQuery{Search: q.Text, Filters: anyStatus()})
		if err != nil {
			return nil, err
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM mod_projects.projects p WHERE p.tenant_id = core.rls_tenant_id()`+all.String(), all.Args...).Scan(&result.Total); err != nil {
			return nil, err
		}
	}
	names, err := clientsSeen(ctx, tx, found...)
	if err != nil {
		return nil, err
	}
	for _, p := range found {
		hit := sdk.Hit{ID: p.ID, Title: p.Name, Code: p.Code, About: about(names[p.ClientID])}
		if p.Status == done || p.Status == "cancelled" {
			at := slices.IndexFunc(statuses, func(one sdk.Status) bool { return one.Value == p.Status })
			hit.Muted, hit.Status = true, &statuses[at]
		}
		result.Hits = append(result.Hits, hit)
	}

	return result, nil
}

// searchTasks finds tasks and subtasks from any page.
func searchTasks(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	where := sdk.NewWhere()
	where.And(sdk.InName("t.title"), q.Words())
	order := ` ORDER BY t.done_at IS NOT NULL, ` + startsWith("t.title", where.Arg(q.Words()[0])) + `, t.id DESC`
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.tenant_id = core.rls_tenant_id()`+where.String()+order+` LIMIT `+where.Arg(q.Limit+1), where.Args...)
	found, err := sdk.Collect(rows, err, scanTask)
	if err != nil {
		return nil, err
	}
	result := &sdk.SearchResult{Hits: []sdk.Hit{}, Tab: everyone}
	if len(found) > q.Limit {
		found = found[:q.Limit]
		today, err := tx.Today(ctx)
		if err != nil {
			return nil, err
		}
		all, err := whichTasks(ctx, tx, sdk.ListQuery{Tab: everyone, Search: q.Text, Filters: anyStatus()}, today)
		if err != nil {
			return nil, err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)`+fromTasks+all.String(), all.Args...).Scan(&result.Total); err != nil {
			return nil, err
		}
	}

	ids := []string{}
	for _, t := range found {
		ids = append(ids, t.ProjectID)
	}
	projects, err := projectsByID(ctx, tx, ids...) // Only those that the person sees.
	if err != nil {
		return nil, err
	}
	owners := []project{}
	for _, t := range found {
		owners = append(owners, projects[t.ProjectID], project{ClientID: t.ClientID})
	}
	names, err := clientsSeen(ctx, tx, owners...)
	if err != nil {
		return nil, err
	}
	set, err := statusesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, t := range found {
		status, _ := set.find(t.Status)
		hit := sdk.Hit{ID: t.ID, Title: t.Title, Status: &status, Muted: t.Status == done}
		if t.ParentID != "" {
			hit.Within = t.ParentTitle
		} else {
			p := projects[t.ProjectID]
			hit.About = about(names[t.ClientID]+names[p.ClientID], p.Name)
		}
		result.Hits = append(result.Hits, hit)
	}

	return result, nil
}

func anyStatus() map[string][]string { return map[string][]string{"status": {}} }

// clientsSeen has the names of the clients of some projects, by their IDs. A list says the client of a project to
// whoever works on it, but a search only to whoever may open the client.
func clientsSeen(ctx context.Context, tx sdk.Tx, projects ...project) (map[string]string, error) {
	ids := []string{}
	for _, p := range projects {
		ids = append(ids, split(p.ClientID)...)
	}
	found, err := tx.ClientsByID(ctx, ids...)
	names := map[string]string{}
	for id, client := range found {
		if client.Href != "" {
			names[id] = client.Name
		}
	}

	return names, err
}

func about(parts ...string) []string {
	return slices.DeleteFunc(parts, func(part string) bool { return part == "" })
}
