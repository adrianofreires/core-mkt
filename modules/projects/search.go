package projects

import (
	"context"
	"slices"
	"strings"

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
	result.Hits, err = projectHits(ctx, tx, found)

	return result, err
}

func projectHits(ctx context.Context, tx sdk.Tx, found []project) ([]sdk.Hit, error) {
	names, err := clientsSeen(ctx, tx, found...)
	if err != nil {
		return nil, err
	}
	hits := []sdk.Hit{}
	for _, p := range found {
		hit := sdk.Hit{ID: p.ID, Title: p.Name, Code: p.Code, About: about(names[p.ClientID])}
		if p.Status == done || p.Status == "cancelled" {
			at := slices.IndexFunc(statuses, func(one sdk.Status) bool { return one.Value == p.Status })
			hit.Muted, hit.Status = true, &statuses[at]
		}
		hits = append(hits, hit)
	}

	return hits, nil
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
	result.Hits, err = taskHits(ctx, tx, found)

	return result, err
}

func taskHits(ctx context.Context, tx sdk.Tx, found []task) ([]sdk.Hit, error) {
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
	hits := []sdk.Hit{}
	for _, t := range found {
		status, _ := set.find(t.Status)
		hit := sdk.Hit{ID: t.ID, Title: t.Title, Status: &status, Muted: t.Status == done}
		if t.ParentID != "" {
			hit.Within = t.ParentTitle
		} else {
			p := projects[t.ProjectID]
			hit.About = about(names[t.ClientID]+names[p.ClientID], p.Name)
		}
		hits = append(hits, hit)
	}

	return hits, nil
}

// searchInProjects finds projects by their descriptions, and by their checklists while they show them.
func searchInProjects(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	where := sdk.NewWhere()
	where.And(sdk.InWords("p.words"), q.Words())
	// What the other search shows already goes after the rest.
	order := ` ORDER BY ` + named(nameOfProject, where.Arg(q.Words())) + `, p.id DESC LIMIT ` + where.Arg(q.Limit+1)
	rows, err := tx.Query(ctx, selectProjects+` WHERE p.tenant_id = core.rls_tenant_id()`+where.String()+order, where.Args...)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	result := &sdk.SearchResult{More: len(found) > q.Limit}
	found = found[:min(len(found), q.Limit)]
	if result.Hits, err = projectHits(ctx, tx, found); err != nil {
		return nil, err
	}
	for i, p := range found {
		result.Hits[i].In, result.Hits[i].Excerpt = sdk.InDescription, sdk.Excerpt(sdk.PlainText(p.Description), q.Words())
	}

	lines, more, err := searchChecklists(ctx, tx, q, `c.project_id`, `
		AND EXISTS (SELECT 1 FROM mod_projects.projects p WHERE p.id = c.project_id AND 'checklist' = ANY(p.tabs))`)
	if err != nil || len(lines) == 0 {
		return result, err
	}
	result.More = result.More || more
	projects, err := projectsByID(ctx, tx, recordsOf(lines)...)
	if err != nil {
		return nil, err
	}
	owners := []project{}
	for _, one := range lines {
		owners = append(owners, projects[one.record])
	}
	hits, err := projectHits(ctx, tx, owners)
	for i, hit := range hits {
		hit.In, hit.Excerpt, hit.Href = sdk.InChecklist, sdk.Excerpt(lines[i].text, q.Words()), "/app/projects/"+hit.ID+"?tab=checklist"
		result.Hits = append(result.Hits, hit)
	}

	return result, err
}

// searchInTasks finds tasks and subtasks by their descriptions and checklists.
func searchInTasks(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	where := sdk.NewWhere()
	where.And(sdk.InWords("t.words"), q.Words())
	order := ` ORDER BY ` + named("t.title", where.Arg(q.Words())) + `, t.id DESC LIMIT ` + where.Arg(q.Limit+1)
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.tenant_id = core.rls_tenant_id()`+where.String()+order, where.Args...)
	found, err := sdk.Collect(rows, err, scanTask)
	if err != nil {
		return nil, err
	}
	result := &sdk.SearchResult{More: len(found) > q.Limit}
	found = found[:min(len(found), q.Limit)]
	if result.Hits, err = taskHits(ctx, tx, found); err != nil {
		return nil, err
	}
	for i, t := range found {
		result.Hits[i].In, result.Hits[i].Excerpt = sdk.InDescription, sdk.Excerpt(sdk.PlainText(t.Description), q.Words())
	}

	lines, more, err := searchChecklists(ctx, tx, q, `c.task_id`, ``)
	if err != nil || len(lines) == 0 {
		return result, err
	}
	result.More = result.More || more
	rows, err = tx.Query(ctx, selectTasks+` WHERE t.id = ANY($1::uuid[]) ORDER BY t.id DESC`, recordsOf(lines))
	if found, err = sdk.Collect(rows, err, scanTask); err != nil {
		return nil, err
	}
	hits, err := taskHits(ctx, tx, found)
	for _, hit := range hits {
		at := slices.IndexFunc(lines, func(one lineFound) bool { return one.record == hit.ID })
		hit.In, hit.Excerpt = sdk.InChecklist, sdk.Excerpt(lines[at].text, q.Words())
		result.Hits = append(result.Hits, hit)
	}

	return result, err
}

// lineFound is a line of a checklist, or the name of one, and the record that has it.
type lineFound struct{ record, text string }

func recordsOf(lines []lineFound) (ids []string) {
	for _, one := range lines {
		ids = append(ids, one.record)
	}

	return ids
}

// searchChecklists finds one line of each record, the latest records first. The policies of the checklists hide
// those of records that the person does not see.
func searchChecklists(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery, record, also string) (lines []lineFound, more bool, err error) {
	where := sdk.NewWhere()
	where.And(sdk.InWords("l.words"), q.Words())
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (l.record) l.record::text, l.text FROM (
			SELECT `+record+` AS record, i.words, CONCAT_WS(' ', i.text, i.about) AS text, i.id
			FROM mod_projects.checklist_items i JOIN mod_projects.checklists c ON c.tenant_id = i.tenant_id AND c.id = i.checklist_id
			WHERE i.tenant_id = core.rls_tenant_id() AND i.removed_at IS NULL AND c.removed_at IS NULL AND `+record+` IS NOT NULL`+also+`
			UNION ALL
			SELECT `+record+`, core.search_text(c.name), c.name, c.id FROM mod_projects.checklists c
			WHERE c.tenant_id = core.rls_tenant_id() AND c.removed_at IS NULL AND `+record+` IS NOT NULL`+also+`
		) l WHERE true`+where.String()+`
		ORDER BY l.record DESC, l.id LIMIT `+where.Arg(q.Limit+1), where.Args...)
	lines, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *lineFound) error { return row.Scan(&one.record, &one.text) })
	more = len(lines) > q.Limit

	return lines[:min(len(lines), q.Limit)], more, err
}

// named puts last what the search by name shows already.
func named(name, words string) string { return strings.Replace(sdk.InName(name), "?", words, 1) }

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
