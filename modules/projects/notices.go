package projects

import (
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// tellTask tells who takes part in a task what changed in it. The Core leaves out who did it.
func tellTask(ctx context.Context, tx sdk.Tx, before, t task) error {
	event := func(notice sdk.NoticeKind, to []string, change *sdk.Change) {
		tx.Tell(sdk.Event{Notice: notice, Kind: taskKind, ID: t.ID, To: to, Change: change})
	}
	if added := without(t.People, before.People); len(added) > 0 && !t.Born && t.WaitsOn == "" { // Whoever waits hears of it when the turn comes.
		event(sdk.NoticeAssigned, added, nil)
	}
	if before.ID == "" { // A new one.
		return nil
	}
	near := intersect(slices.Concat(t.People, t.Followers), slices.Concat(before.People, before.Followers))
	if t.DueOn != before.DueOn {
		label := "projects.notice.due_changed"
		if t.DueOn == "" {
			label = "projects.notice.due_cleared"
		} else if before.DueOn == "" {
			label = "projects.notice.due_set"
		}
		event(sdk.NoticeDue, near, &sdk.Change{Label: label, From: before.DueOn, To: t.DueOn, Dates: true})
		if err := tx.DueChanged(ctx, taskKind, t.ID, t.DueOn); err != nil {
			return err
		}
	}
	if t.Status == before.Status {
		return nil
	}
	if t.Status == done {
		event(sdk.NoticeDone, []string{t.AuthorID}, nil)
		event(sdk.NoticeStatus, near, &sdk.Change{Label: "projects.notice.finished"})

		return nil
	}
	if t.Status == cancelled { // Also whoever asked for the work.
		event(sdk.NoticeStatus, append(without(near, []string{t.AuthorID}), t.AuthorID), &sdk.Change{Label: "projects.notice.cancelled"})

		return nil
	}
	statuses, err := statusesOf(ctx, tx)
	if err != nil {
		return err
	}
	status, _ := statuses.find(t.Status)
	change := &sdk.Change{Label: "projects.notice.status", To: status.Text}
	if status.Text == "" {
		change.ToLabel = status.Label
	}
	event(sdk.NoticeStatus, near, change)

	return nil
}

// tellTeam welcomes who has just come into a project.
func tellTeam(tx sdk.Tx, id string, before, team []string) {
	tx.Tell(sdk.Event{Notice: sdk.NoticeAssigned, Kind: kind, ID: id, To: without(team, before)})
}

func without(ids, others []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(others, id) })
}

func taskBriefs(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.id = ANY($1::uuid[])`, ids)
	found, err := sdk.Collect(rows, err, scanTask)
	if err != nil {
		return nil, err
	}
	projectIDs, clientIDs := []string{}, []string{}
	for _, t := range found {
		projectIDs, clientIDs = append(projectIDs, t.ProjectID), append(clientIDs, t.ClientID)
	}
	projects, err := projectsByID(ctx, tx, projectIDs...)
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		clientIDs = append(clientIDs, p.ClientID)
	}
	clients, err := clientNames(ctx, tx, clientIDs)
	if err != nil {
		return nil, err
	}
	briefs := map[string]sdk.Brief{}
	for _, t := range found {
		p := projects[t.ProjectID]
		briefs[t.ID] = sdk.Brief{Title: t.Title, Place: place(p.Name, clients[t.ClientID].Name, clients[p.ClientID].Name), Due: t.DueOn}
	}

	return briefs, nil
}

func projectBriefs(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
	projects, err := projectsByID(ctx, tx, ids...)
	if err != nil {
		return nil, err
	}
	clientIDs := []string{}
	for _, p := range projects {
		clientIDs = append(clientIDs, p.ClientID)
	}
	clients, err := clientNames(ctx, tx, clientIDs)
	briefs := map[string]sdk.Brief{}
	for id, p := range projects {
		briefs[id] = sdk.Brief{Title: p.Name, Place: clients[p.ClientID].Name, Due: p.DueOn}
	}

	return briefs, err
}

func clientNames(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Client, error) {
	ids = slices.DeleteFunc(ids, func(id string) bool { return id == "" })
	if len(ids) == 0 {
		return nil, nil
	}

	return tx.ClientsByID(ctx, ids...)
}

func place(names ...string) string {
	return strings.Join(slices.DeleteFunc(names, func(name string) bool { return name == "" }), ", ")
}

// taskDay has the open tasks of the person that are due until tomorrow, without those of a project that is over.
func taskDay(ctx context.Context, tx sdk.Tx, q sdk.DayQuery) (work sdk.DayWork, err error) {
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, t.due_on::text FROM mod_projects.tasks t LEFT JOIN mod_projects.projects p ON p.id = t.project_id
		WHERE t.tenant_id = core.rls_tenant_id() AND t.people @> ARRAY[core.rls_membership_id()] AND t.done_at IS NULL AND t.waits_on IS NULL AND t.due_on <= $1::date + 1
		  AND (p.id IS NULL OR p.status NOT IN ('done', 'cancelled'))
		ORDER BY t.due_on, t.id`, q.Today)
	work.Items, err = sdk.Collect(rows, err, scanDay)

	return work, err
}

// projectDay has the projects that the person answers for.
func projectDay(ctx context.Context, tx sdk.Tx, q sdk.DayQuery) (work sdk.DayWork, err error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, due_on::text FROM mod_projects.projects
		WHERE tenant_id = core.rls_tenant_id() AND lead_id = core.rls_membership_id() AND status NOT IN ('done', 'cancelled') AND due_on = ANY($1::date[])
		ORDER BY due_on, id`, q.Deadlines)
	work.Deadlines, err = sdk.Collect(rows, err, scanDay)

	return work, err
}

func scanDay(row sdk.Scanner, item *sdk.DayItem) error { return row.Scan(&item.ID, &item.Due) }

// followingOf says why the person receives the notices of a task.
func followingOf(t task, known taskLookup, me string) *sdk.Following {
	f := &sdk.Following{Followers: namesOf(known.people, t.Followers), Takes: slices.Contains(t.People, me), Follows: slices.Contains(t.Followers, me)}
	p, ok := known.projects[t.ProjectID]
	// Only the team of a project takes part in its tasks.
	f.Can = !f.Takes && !f.Follows && (t.ProjectID == "" || ok && slices.Contains(p.Team, me))

	return f
}

// follow is for whoever sees a task, also without changing it.
func follow(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) error {
	t, err := lockFollowed(ctx, tx, id)
	if err != nil {
		return err
	}
	me := tx.Person().MembershipID
	known, err := projectsByID(ctx, tx, t.ProjectID)
	if err != nil {
		return err
	}
	if !followingOf(t, taskLookup{projects: known}, me).Can {
		return nil
	}

	return setFollowers(ctx, tx, t, append(slices.Clone(t.Followers), me))
}

func unfollow(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) error {
	t, err := lockFollowed(ctx, tx, id)
	if err != nil || !slices.Contains(t.Followers, tx.Person().MembershipID) {
		return err
	}

	return setFollowers(ctx, tx, t, without(t.Followers, []string{tx.Person().MembershipID}))
}

func lockFollowed(ctx context.Context, tx sdk.Tx, id string) (t task, err error) {
	return t, scanTask(tx.QueryRow(ctx, selectTasks+` WHERE t.id = $1 FOR UPDATE`, id), &t)
}

func setFollowers(ctx context.Context, tx sdk.Tx, t task, followers []string) error {
	var all changes
	all.addSet("followers", t.Followers, followers)
	if err := all.log(ctx, tx, ofTask(t.ID)); err != nil {
		return err
	}

	// Whoever stops may lose sight of the task with it, and may still go.
	return tx.WholeAgency(ctx, func() error {
		_, err := tx.Exec(ctx, `UPDATE mod_projects.tasks SET followers = $2::uuid[], updated_at = NOW(), updated_by = $3 WHERE id = $1`,
			t.ID, list(followers), tx.Person().UserID)

		return err
	})
}

// repeatingAmong says which of these records repeat.
func repeatingAmong(ctx context.Context, tx sdk.Tx, column string, ids []string) (map[string]bool, error) {
	found, err := idsIn(ctx, tx, `SELECT `+column+`::text FROM mod_projects.repeats WHERE `+column+` = ANY($1::uuid[])`, ids)
	repeats := map[string]bool{}
	for _, id := range found {
		repeats[id] = true
	}

	return repeats, err
}

var _ sdk.ChoreRunner = module{}
