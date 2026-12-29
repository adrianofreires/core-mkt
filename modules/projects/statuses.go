package projects

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Every agency has these two: a new task starts in the first one, and whoever finishes a task puts it in
// the last one. The database marks as done only the tasks of the last one.
const (
	todo = "todo"
	done = "done"
)

const (
	maxStatuses   = 12
	maxStatusName = 40
)

// taskStatuses are those of an agency that never changed them.
var taskStatuses = []sdk.Status{
	statusOf(todo, todo, "projects.task_status.todo"),
	statusOf("doing", "doing", "projects.task_status.doing"),
	statusOf("review", "review", "projects.task_status.review"),
	statusOf("client", "client", "projects.task_status.client"),
	statusOf(done, "finished", "projects.task_status.done"),
}

// statusKinds are what a status between the first and the last may mean. Each one has its icon.
func statusKinds() []sdk.Option {
	kinds := []sdk.Option{}
	for _, kind := range []string{"todo", "doing", "review", "client", "finished"} {
		look := statusOf("", kind, "projects.status_kind."+kind)
		kinds = append(kinds, sdk.Option{Value: kind, Label: look.Label, Icon: look.Icon, Tone: look.Tone})
	}

	return kinds
}

func statusOf(value, kind, label string) sdk.Status {
	status := sdk.Status{Value: value, Kind: kind, Label: label}
	switch kind {
	case "todo":
		status.Icon = sdk.IconTodo
	case "doing":
		status.Icon = sdk.IconActive
	case "review":
		status.Icon = sdk.IconReview
	case "client":
		status.Icon, status.Tone = sdk.IconWaiting, sdk.ToneWarning
	case "finished":
		status.Icon, status.Tone, status.Final = sdk.IconDone, sdk.TonePositive, true
	}

	return status
}

// statusSet has the statuses of an agency, in order, and those that it no longer uses.
type statusSet struct{ now, gone []sdk.Status }

func statusesOf(ctx context.Context, tx sdk.Tx) (set statusSet, err error) {
	type row struct {
		sdk.Status
		gone bool
	}
	rows, err := tx.Query(ctx, `
		SELECT id, COALESCE(name, ''), kind, removed_at IS NOT NULL FROM mod_projects.task_statuses
		WHERE tenant_id = core.rls_tenant_id() ORDER BY position, id`)
	found, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error {
		var id, name, kind string
		if err := s.Scan(&id, &name, &kind, &r.gone); err != nil {
			return err
		}
		label := ""
		if name == "" {
			label = "projects.task_status." + id
		}
		r.Status = statusOf(id, kind, label)
		r.Text = name

		return nil
	})
	if err != nil {
		return set, err
	}
	for _, one := range found {
		if one.gone {
			set.gone = append(set.gone, one.Status)
		} else {
			set.now = append(set.now, one.Status)
		}
	}
	if len(set.now) == 0 {
		set.now = taskStatuses
	}

	return set, nil
}

func (s statusSet) find(value string) (status sdk.Status, inUse bool) {
	is := func(one sdk.Status) bool { return one.Value == value }
	if at := slices.IndexFunc(s.now, is); at >= 0 {
		return s.now[at], true
	}
	if at := slices.IndexFunc(s.gone, is); at >= 0 {
		return s.gone[at], false
	}

	if value == cancelled {
		return cancelledStatus, false
	}

	return sdk.Status{Value: value}, false
}

// name is what people call a status, for a text that becomes data.
func (s statusSet) name(tx sdk.Tx, value string) (string, error) {
	status, _ := s.find(value)
	if status.Text != "" || status.Label == "" {
		return status.Text, nil
	}

	return tx.Text(status.Label, nil)
}

// all also has the one that no agency changes.
func (s statusSet) all() []sdk.Status { return append(slices.Clone(s.now), cancelledStatus) }

func (s statusSet) options() []sdk.Option {
	options := []sdk.Option{}
	for _, status := range s.now {
		options = append(options, sdk.Option{Value: status.Value, Label: status.Label, Text: status.Text})
	}

	return options
}

func currentStatuses(ctx context.Context, tx sdk.Tx) ([]sdk.Status, error) {
	set, err := statusesOf(ctx, tx)

	return set.all(), err
}

// holdStatuses keeps the statuses of the agency as they are until the transaction ends. Many people hold
// them at once, and whoever changes them waits.
func holdStatuses(ctx context.Context, tx sdk.Tx, alone bool) error {
	lock := "pg_advisory_xact_lock_shared"
	if alone {
		lock = "pg_advisory_xact_lock"
	}
	_, err := tx.Exec(ctx, `SELECT `+lock+`(hashtextextended('mod_projects.task_statuses:' || core.rls_tenant_id()::text, 0))`)

	return err
}

// takeStatus refuses to put a task in a status that someone has just taken away.
func takeStatus(ctx context.Context, tx sdk.Tx, value string) error {
	if value == todo || value == done {
		return nil
	}
	if value == cancelled {
		if !tx.Can(write) { // Who only does the task does not decide that nobody will.
			return sdk.ErrNotFound
		}

		return nil
	}
	if err := holdStatuses(ctx, tx, false); err != nil {
		return err
	}
	set, err := statusesOf(ctx, tx)
	if err != nil {
		return err
	}
	if _, ok := set.find(value); !ok {
		return &sdk.FieldError{Field: "status", Key: "projects.errors.status_gone"}
	}

	return nil
}

func statusEditor() *sdk.StatusEditor {
	return &sdk.StatusEditor{Permission: configure, Kinds: statusKinds(), Max: maxStatuses, Used: usedStatuses, Save: saveStatuses}
}

func usedStatuses(ctx context.Context, tx sdk.Tx) (map[string]int, error) {
	used := map[string]int{}
	err := tx.WholeAgency(ctx, func() error {
		type count struct {
			status string
			tasks  int
		}
		rows, err := tx.Query(ctx, `
			SELECT status, count(*) FROM mod_projects.tasks WHERE tenant_id = core.rls_tenant_id() GROUP BY status`)
		counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.status, &c.tasks) })
		for _, one := range counts {
			used[one.status] = one.tasks
		}

		return err
	})

	return used, err
}

func saveStatuses(ctx context.Context, tx sdk.Tx, change sdk.StatusChange) error {
	if err := holdStatuses(ctx, tx, true); err != nil {
		return err
	}
	set, err := statusesOf(ctx, tx)
	if err != nil {
		return err
	}
	was := []string{}
	for _, status := range set.now {
		was = append(was, status.Value)
	}
	if !slices.Equal(was, change.Seen) {
		return &sdk.FieldError{Field: "statuses", Key: "projects.errors.statuses_changed"}
	}
	next, renamed, err := checkStatuses(tx, set, change)
	if err != nil {
		return err
	}
	used, err := usedStatuses(ctx, tx)
	if err != nil {
		return err
	}

	kept := []string{}
	for at, status := range next {
		kept = append(kept, status.Value)
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_projects.task_statuses (tenant_id, id, name, kind, position, updated_by) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6)
			ON CONFLICT (tenant_id, id) DO UPDATE SET name = EXCLUDED.name, kind = EXCLUDED.kind, position = EXCLUDED.position,
				updated_at = NOW(), updated_by = EXCLUDED.updated_by`,
			tx.Person().TenantID, status.Value, status.Text, status.Kind, at, tx.Person().UserID); err != nil {
			return err
		}
	}
	for _, status := range set.now {
		if slices.Contains(kept, status.Value) {
			continue
		}
		if used[status.Value] > 0 {
			to := change.Moves[status.Value]
			if id, ok := renamed[to]; ok {
				to = id
			}
			if !slices.Contains(kept, to) {
				return &sdk.FieldError{Field: "statuses", Key: "projects.errors.status_in_use"}
			}
			if err := moveTasks(ctx, tx, status.Value, to); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_projects.task_statuses (tenant_id, id, name, kind, position, removed_at, updated_by)
			VALUES ($1, $2, NULLIF($3, ''), $4, 0, NOW(), $5)
			ON CONFLICT (tenant_id, id) DO UPDATE SET removed_at = NOW(), updated_at = NOW(), updated_by = EXCLUDED.updated_by`,
			tx.Person().TenantID, status.Value, status.Text, status.Kind, tx.Person().UserID); err != nil {
			return err
		}
	}

	return nil
}

// checkStatuses returns the statuses to save. Each new one gets its ID, which renamed has by the value that
// the person sent.
func checkStatuses(tx sdk.Tx, set statusSet, change sdk.StatusChange) (next []sdk.Status, renamed map[string]string, err error) {
	refuse := func(key string) ([]sdk.Status, map[string]string, error) {
		return nil, nil, &sdk.FieldError{Field: "statuses", Key: "projects.errors." + key}
	}
	sent, names := change.Statuses, map[string]bool{}
	if len(sent) < 2 || sent[0].Value != todo || sent[len(sent)-1].Value != done {
		return refuse("status_ends")
	}
	if len(sent) > maxStatuses {
		return refuse("too_many_statuses")
	}
	renamed = map[string]string{}
	taken := map[string]bool{}
	for at, status := range sent {
		if taken[status.Value] {
			return refuse("status_name_taken")
		}
		taken[status.Value] = true
		status.Text = strings.Join(strings.Fields(status.Text), " ")
		if status.Text == "" || utf8.RuneCountInString(status.Text) > maxStatusName {
			return refuse("status_name")
		}
		if name := strings.ToLower(status.Text); names[name] {
			return refuse("status_name_taken")
		} else {
			names[name] = true
		}
		switch {
		case at == 0:
			status.Kind = "todo"
		case at == len(sent)-1:
			status.Kind = "finished"
		case !slices.Contains([]string{"todo", "doing", "review", "client"}, status.Kind):
			return refuse("status_kind")
		}
		if known, ok := set.find(status.Value); !ok {
			id := sdk.NewID()
			renamed[status.Value], status.Value = id, id
		} else if known.Label != "" {
			// While nobody renames it, each person reads it in their own language.
			name, err := tx.Text(known.Label, nil)
			if err != nil {
				return nil, nil, err
			}
			if name == status.Text {
				status.Text = ""
			}
		}
		next = append(next, status)
	}

	return next, renamed, nil
}

// moveTasks takes every task of the agency out of a status, and tells the history of each one.
func moveTasks(ctx context.Context, tx sdk.Tx, from, to string) error {
	return tx.WholeAgency(ctx, func() error {
		ids, err := idsIn(ctx, tx, `
			SELECT id::text FROM mod_projects.tasks WHERE tenant_id = core.rls_tenant_id() AND status = $1 ORDER BY id FOR UPDATE`, from)
		if err != nil {
			return err
		}
		moved := changes{{"task_status", from, to}}
		for _, id := range ids {
			if err := moved.log(ctx, tx, ofTask(id)); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE mod_projects.tasks SET status = $2, done_at = CASE WHEN $2 = 'done' THEN NOW() END, updated_at = NOW(), updated_by = $3
			WHERE id = ANY($1::uuid[])`, ids, to, tx.Person().UserID)
		if err != nil || to != done {
			return err
		}
		wholes, err := idsIn(ctx, tx, `
			SELECT DISTINCT p.parent_id::text FROM mod_projects.tasks p JOIN mod_projects.tasks m ON m.id = p.parent_id AND m.flow_id IS NOT NULL
			WHERE p.id = ANY($1::uuid[]) ORDER BY 1`, ids)
		for _, whole := range wholes {
			if err := settle(ctx, tx, whole, ""); err != nil {
				return err
			}
		}

		return err
	})
}
