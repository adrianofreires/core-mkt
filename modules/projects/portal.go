package projects

import (
	"cmp"
	"context"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// reveal lets someone show projects and tasks to the clients, and write to them (EM-90).
const reveal = "projects.portal"

// What a client sees is the column shown_to, which has the client and not a yes: a record that goes to another client is
// internal again on its own. The policies projects_portal and tasks_portal decide it, and the queries below that run as a
// contact only choose among what those policies give.

const (
	// shownTask says that somebody showed the task t to the client that it has now, and projectOpen that its project,
	// joined as p, is there too.
	shownTask   = `(t.shown_to IS NOT NULL AND t.shown_to = COALESCE(t.client_id, p.client_id))`
	projectOpen = `(t.project_id IS NULL OR p.shown_to IS NOT NULL AND p.shown_to = p.client_id)`
	// The client knows whether a task waits, goes on, is done, or ended without that, and of a project only whether it
	// ended.
	taskState    = `CASE WHEN t.status = '` + cancelled + `' THEN 'ended' WHEN t.done_at IS NOT NULL THEN 'done' WHEN t.status = '` + todo + `' THEN 'waiting' ELSE 'running' END`
	projectState = `CASE p.status WHEN 'done' THEN 'done' WHEN 'cancelled' THEN 'ended' WHEN 'planned' THEN 'waiting' ELSE 'running' END`
)

func projectPortal() *sdk.Portal {
	return &sdk.Portal{
		Area: "projects", Path: "projects", Permission: reveal, Holds: taskKind,
		Views: projectViews, Show: showProject, List: portalProjects, Open: portalProject,
	}
}

func taskPortal() *sdk.Portal {
	return &sdk.Portal{
		Area: "projects", Path: "tasks", Permission: reveal,
		Views: taskViews, Show: revealTask, List: portalTasks, Open: portalTask, Crowd: whoHearsClient,
	}
}

type view struct {
	id string
	sdk.PortalView
}

func byID(all []view, err error) (map[string]sdk.PortalView, error) {
	found := map[string]sdk.PortalView{}
	for _, one := range all {
		found[one.id] = one.PortalView
	}

	return found, err
}

// projectViews counts the tasks that the client sees, among all of them: whoever sees a project sees its tasks.
func projectViews(ctx context.Context, tx sdk.Tx, ids ...string) (map[string]sdk.PortalView, error) {
	rows, err := tx.Query(ctx, `
		SELECT p.id::text, COALESCE(p.client_id::text, ''), COALESCE(p.shown_to = p.client_id, FALSE), `+projectState+`,
			(SELECT count(*) FROM mod_projects.tasks t WHERE t.project_id = p.id AND t.parent_id IS NULL),
			(SELECT count(*) FROM mod_projects.tasks t WHERE t.project_id = p.id AND t.parent_id IS NULL AND `+shownTask+`)
		FROM mod_projects.projects p WHERE p.id = ANY($1::uuid[])`, ids)

	return byID(sdk.Collect(rows, err, func(row sdk.Scanner, v *view) error {
		err := row.Scan(&v.id, &v.Client, &v.Marked, &v.State, &v.Parts, &v.Seen)
		v.Shown = v.Marked

		return err
	}))
}

func taskViews(ctx context.Context, tx sdk.Tx, ids ...string) (map[string]sdk.PortalView, error) {
	// Which of them the person sees, and whether they also see the project.
	type sight struct {
		id      string
		project bool
	}
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, EXISTS (SELECT 1 FROM mod_projects.projects p WHERE p.id = t.project_id)
		FROM mod_projects.tasks t WHERE t.id = ANY($1::uuid[]) AND t.parent_id IS NULL`, ids)
	seen, err := sdk.Collect(rows, err, func(row sdk.Scanner, s *sight) error { return row.Scan(&s.id, &s.project) })
	if err != nil {
		return nil, err
	}
	sees, some := map[string]bool{}, []string{}
	for _, one := range seen {
		sees[one.id], some = one.project, append(some, one.id)
	}
	var all []view
	// Whoever does a task has to know that the client reads it, also when they do not see its project. They learn only the
	// name of that project, as on the page of the task.
	err = tx.WholeAgency(ctx, func() error {
		rows, err := tx.Query(ctx, `
			SELECT t.id::text, COALESCE(t.client_id, p.client_id)::text, `+shownTask+`, `+projectOpen+`, `+taskState+`,
				COALESCE(p.id::text, ''), COALESCE(p.name, '')
			FROM mod_projects.tasks t LEFT JOIN mod_projects.projects p ON p.id = t.project_id
			WHERE t.id = ANY($1::uuid[]) AND COALESCE(t.client_id, p.client_id) IS NOT NULL`, some)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, v *view) error {
			var open bool
			inside := sdk.Whole{}
			if err := row.Scan(&v.id, &v.Client, &v.Marked, &open, &v.State, &inside.ID, &inside.Title); err != nil {
				return err
			}
			if v.Shown = v.Marked && open; !open {
				if !sees[v.id] {
					inside.ID = ""
				}
				v.Inside = &inside
			}

			return nil
		})

		return err
	})

	return byID(all, err)
}

// turned names the event of the history.
func turned(shown bool) string {
	if shown {
		return "portal_shown"
	}

	return "portal_hidden"
}

func showProject(ctx context.Context, tx sdk.Tx, id string, shown bool) (string, error) {
	p, err := lock(ctx, tx, id)
	if err != nil {
		return "", err
	}
	views, err := projectViews(ctx, tx, id)
	if err != nil {
		return p.Name, err
	}
	switch {
	case views[id].Marked == shown:
		return p.Name, sdk.ErrUnchanged
	case shown && p.ClientID == "":
		return p.Name, &sdk.FieldError{Field: "portal", Key: "projects.errors.portal_no_client"}
	}
	if err := log(ctx, tx, ofProject(id), turned(shown), nil); err != nil {
		return p.Name, err
	}
	_, err = tx.Exec(ctx, `
		UPDATE mod_projects.projects SET shown_to = CASE WHEN $2 THEN client_id END, updated_at = NOW(), updated_by = $3 WHERE id = $1`,
		id, shown, tx.Person().UserID)

	return p.Name, err
}

func revealTask(ctx context.Context, tx sdk.Tx, id string, shown bool) (string, error) {
	t, err := findTask(ctx, tx, id)
	if err != nil {
		return "", err
	}
	if t.ParentID != "" {
		return t.Title, &sdk.FieldError{Field: "portal", Key: "projects.errors.portal_part"}
	}
	// The one who shows it may not be who does it, so lockTask would refuse them: the permission is of the Core.
	if t, err = lockSeen(ctx, tx, id); err != nil {
		return t.Title, err
	}
	views, err := taskViews(ctx, tx, id)
	if err != nil {
		return t.Title, err
	}
	switch view := views[id]; {
	case view.Marked == shown:
		return t.Title, sdk.ErrUnchanged
	case shown && view.Client == "":
		return t.Title, &sdk.FieldError{Field: "portal", Key: "projects.errors.portal_no_client"}
	}
	if shown && t.ProjectID != "" { // Whoever shows it has to know to whom.
		if _, err := find(ctx, tx, t.ProjectID); err != nil {
			return t.Title, err
		}
	}
	if err := log(ctx, tx, ofTask(id), turned(shown), nil); err != nil {
		return t.Title, err
	}
	_, err = tx.Exec(ctx, `
		UPDATE mod_projects.tasks t SET shown_to = CASE WHEN $2 THEN `+clientOfTask+` END, updated_at = NOW(), updated_by = $3 WHERE t.id = $1`,
		id, shown, tx.Person().UserID)

	return t.Title, err
}

func lockSeen(ctx context.Context, tx sdk.Tx, id string) (t task, err error) {
	return t, scanTask(tx.QueryRow(ctx, selectTasks+` WHERE t.id = $1 FOR UPDATE`, id), &t)
}

// whoHearsClient has who does the task and who follows it, or else who answers for it.
func whoHearsClient(ctx context.Context, tx sdk.Tx, id string) ([]string, error) {
	var all, lead, author string
	err := tx.QueryRow(ctx, `
		SELECT ARRAY_TO_STRING(t.people || t.followers, ','), COALESCE((SELECT p.lead_id::text FROM mod_projects.projects p WHERE p.id = t.project_id), ''), t.author_id::text
		FROM mod_projects.tasks t WHERE t.id = $1`, id).Scan(&all, &lead, &author)

	return split(cmp.Or(all, lead, author)), err
}

// From here on, everything runs as a contact.

const portalProjectColumns = `
	SELECT p.id::text, p.name, ` + projectState + `, COALESCE(p.due_on::text, ''), p.description,
		(SELECT count(t.done_at) FROM mod_projects.tasks t WHERE t.project_id = p.id AND ` + deliverable + `),
		(SELECT count(*) FROM mod_projects.tasks t WHERE t.project_id = p.id AND ` + deliverable + `)
	FROM mod_projects.projects p WHERE p.tenant_id = core.rls_tenant_id()`

func scanPortalProject(row sdk.Scanner, item *sdk.PortalItem) error {
	return row.Scan(&item.ID, &item.Title, &item.State, &item.Due, &item.Text, &item.Done, &item.Total)
}

func portalProjects(ctx context.Context, tx sdk.Tx, q sdk.PortalQuery) (*sdk.PortalList, error) {
	page := &sdk.PortalList{}
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE `+isOpenProject+`), count(*) FILTER (WHERE NOT `+isOpenProject+`)
		FROM mod_projects.projects p WHERE p.tenant_id = core.rls_tenant_id()`).Scan(&page.Open, &page.Ended); err != nil {
		return nil, err
	}
	where := sdk.NewWhere()
	if q.IDs != nil {
		where.And(`p.id = ANY(?::uuid[])`, q.IDs)
	}
	if !q.Every {
		where.And(`(`+isOpenProject+`) <> ?::boolean`, q.Done)
	}
	order := `(NOT (` + isOpenProject + `), COALESCE(p.due_on, DATE 'infinity'), p.id)`
	if q.After != "" {
		where.And(order+` > (SELECT NOT (l.status IN ('planned', 'active', 'paused')), COALESCE(l.due_on, DATE 'infinity'), l.id
			FROM mod_projects.projects l WHERE l.id = ?::uuid)`, q.After)
	}
	rows, err := tx.Query(ctx, portalProjectColumns+where.String()+` ORDER BY `+order+` LIMIT `+where.Arg(q.Limit+1), where.Args...)
	page.Items, err = sdk.Collect(rows, err, scanPortalProject)

	return page.Cut(q.Limit), err
}

func portalProject(ctx context.Context, tx sdk.Tx, id string) (*sdk.PortalItem, error) {
	item := &sdk.PortalItem{}

	return item, scanPortalProject(tx.QueryRow(ctx, portalProjectColumns+` AND p.id = $1`, id), item)
}

const portalTaskColumns = `
	SELECT t.id::text, t.title, ` + taskState + `, COALESCE(t.due_on::text, ''), t.description, COALESCE(p.id::text, ''), COALESCE(p.name, '')
	FROM mod_projects.tasks t LEFT JOIN mod_projects.projects p ON p.id = t.project_id WHERE t.tenant_id = core.rls_tenant_id()`

func scanPortalTask(row sdk.Scanner, item *sdk.PortalItem) error {
	var inside sdk.Whole
	if err := row.Scan(&item.ID, &item.Title, &item.State, &item.Due, &item.Text, &inside.ID, &inside.Title); err != nil {
		return err
	}
	if inside.ID != "" {
		item.Within = &inside
	}

	return nil
}

func portalTasks(ctx context.Context, tx sdk.Tx, q sdk.PortalQuery) (*sdk.PortalList, error) {
	where := sdk.NewWhere()
	if q.Within != "" {
		where.And(`t.project_id = ?::uuid`, q.Within)
	}
	if q.IDs != nil {
		where.And(`t.id = ANY(?::uuid[])`, q.IDs)
	}
	page := &sdk.PortalList{}
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE t.done_at IS NULL), count(t.done_at)
		FROM mod_projects.tasks t WHERE t.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&page.Open, &page.Ended); err != nil {
		return nil, err
	}
	if search := strings.TrimSpace(q.Search); search != "" {
		where.And(`STRPOS(core.search_text(t.title) || ' ' || t.words, core.search_text(?)) > 0 OR `+sdk.InName("t.title"), search, sdk.Words(search))
	} else if !q.Every {
		where.And(`(t.done_at IS NOT NULL) = ?::boolean`, q.Done)
	}
	if q.After != "" {
		where.And(orderInPortal("t")+` > (SELECT * FROM (SELECT `+strings.Trim(orderInPortal("l"), "()")+` FROM mod_projects.tasks l WHERE l.id = ?::uuid) o)`, q.After)
	}
	rows, err := tx.Query(ctx, portalTaskColumns+where.String()+` ORDER BY `+orderInPortal("t")+` LIMIT `+where.Arg(q.Limit+1), where.Args...)
	page.Items, err = sdk.Collect(rows, err, scanPortalTask)

	return page.Cut(q.Limit), err
}

// orderInPortal puts the open tasks first, by date, and then those that ended, the last ones before the others.
func orderInPortal(t string) string {
	return strings.ReplaceAll(`(#done_at IS NOT NULL,
		CASE WHEN #done_at IS NULL THEN COALESCE(#due_on - DATE '2000-01-01', 1000000) ELSE -EXTRACT(EPOCH FROM #done_at) END, #id)`, "#", t+".")
}

func portalTask(ctx context.Context, tx sdk.Tx, id string) (*sdk.PortalItem, error) {
	item := &sdk.PortalItem{}

	return item, scanPortalTask(tx.QueryRow(ctx, portalTaskColumns+` AND t.id = $1`, id), item)
}
