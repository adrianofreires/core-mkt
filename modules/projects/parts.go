package projects

import (
	"cmp"
	"context"
	"errors"
	"html"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

// maxParts is how many subtasks a task has.
const maxParts = 50

// Actions of a task besides those that the SDK names.
const (
	reopen   = "reopen"
	shift    = "shift_parts"
	keepSum  = "keep_sum"
	maxShift = 3650
)

const orderOfParts = ` ORDER BY t.parent_id, t.place, t.id`

// partsOf returns the subtasks of some tasks, by task and in their order. Whoever sees a task sees all of
// them.
func partsOf(ctx context.Context, tx sdk.Tx, ids ...string) (map[string][]task, error) {
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.parent_id = ANY($1::uuid[])`+orderOfParts, list(ids))
	all, err := sdk.Collect(rows, err, scanTask)
	parts := map[string][]task{}
	for _, part := range all {
		parts[part.ParentID] = append(parts[part.ParentID], part)
	}

	return parts, err
}

// lockParts is partsOf for a change. The caller has locked the main task, and always does so first.
func lockParts(ctx context.Context, tx sdk.Tx, id string) ([]task, error) {
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.parent_id = $1`+orderOfParts+` FOR UPDATE`, id)

	return sdk.Collect(rows, err, scanTask)
}

// lockWhole locks a task that may have subtasks.
func lockWhole(ctx context.Context, tx sdk.Tx, id string) (task, error) {
	t, err := lockTask(ctx, tx, id)
	if err == nil && t.ParentID != "" {
		err = sdk.ErrNotFound
	}

	return t, err
}

// lockPart locks a task after its main one, if the person sees it, for a change that both record.
func lockPart(ctx context.Context, tx sdk.Tx, id string) (t task, err error) {
	if t, err = findTask(ctx, tx, id); err != nil {
		return t, err
	}
	if t.SeesParent {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM mod_projects.tasks WHERE id = $1 FOR UPDATE`, t.ParentID); err != nil {
			return t, err
		}
	}

	return lockTask(ctx, tx, id)
}

// isOpen reports that somebody still has to work on it: it is neither done nor cancelled.
func isOpen(t task) bool { return t.Status != done && t.Status != cancelled }

func sumOf(parts []task) (minutes int64) {
	for _, part := range parts {
		minutes += part.Minutes
	}

	return minutes
}

// insertPart creates a subtask, which belongs to what the main task belongs to.
func insertPart(ctx context.Context, tx sdk.Tx, whole task, part *task) error {
	part.join(whole)
	if part.Status == "" {
		part.Status = todo
	}
	if part.Priority == "" {
		part.Priority = "normal"
	}
	// Whoever may not choose who does it keeps it.
	if !tx.Can(write) {
		part.People = []string{tx.Person().MembershipID}
	}

	if isOpen(*part) && whole.FlowID != "" {
		var err error
		if part.WaitsOn, err = lastOpen(ctx, tx, whole.ID); err != nil {
			return err
		}
	}

	return insertTask(ctx, tx, part, nil)
}

// join makes t a part of another task.
func (t *task) join(whole task) {
	t.ParentID, t.ParentTitle, t.Everyone = whole.ID, whole.Title, false
	t.relate(whole.relation())
	t.StageID, t.Pieces, t.AirsAt = "", nil, ""
}

func room(ctx context.Context, tx sdk.Tx, id string, more int) error {
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mod_projects.tasks WHERE parent_id = $1`, id).Scan(&count); err != nil {
		return err
	}
	if count+more > maxParts {
		return &sdk.FieldError{Field: "titles", Key: "projects.errors.too_many_parts"}
	}

	return nil
}

func addParts(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	whole, err := lockWhole(ctx, tx, id)
	if err != nil {
		return err
	}
	titles := []string{}
	for _, title := range values["titles"] {
		if title = strings.TrimSpace(title); utf8.RuneCountInString(title) > maxName {
			return &sdk.FieldError{Field: "titles", Key: "projects.errors.task_name"}
		}
		if title != "" {
			titles = append(titles, title)
		}
	}
	if len(titles) == 0 {
		return &sdk.FieldError{Field: "titles", Key: "projects.errors.task_name"}
	}
	if err := room(ctx, tx, id, len(titles)); err != nil {
		return err
	}
	made := task{}
	for _, title := range titles {
		made = task{Title: title}
		if len(titles) == 1 {
			made.Description = sdk.Rich(values.Get("text"))
		}
		if err := insertPart(ctx, tx, whole, &made); err != nil {
			return err
		}
	}
	if made.Description != "" { // It came from somewhere else than the list of parts, such as a comment.
		tx.Say("projects.task.part_from_text", nil)
		tx.Offer(sdk.Offer{Label: "projects.task.part_open", ID: made.ID})
	}
	if len(titles) == 1 {
		return log(ctx, tx, ofTask(id), "part_added", map[string]string{"title": titles[0]})
	}
	tx.Say("projects.task.parts_added", map[string]any{"count": len(titles)})

	return log(ctx, tx, ofTask(id), "parts_added", map[string]string{"count": strconv.Itoa(len(titles))})
}

// movePart puts a subtask before another one, or at the end, and numbers them again.
func movePart(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	if _, err := lockWhole(ctx, tx, id); err != nil {
		return err
	}
	parts, err := lockParts(ctx, tx, id)
	if err != nil {
		return err
	}
	order := []string{}
	for _, part := range parts {
		order = append(order, part.ID)
	}
	moved, before := values.Get("part"), values.Get("before")
	if !slices.Contains(order, moved) {
		return sdk.ErrNotFound
	}
	order = slices.DeleteFunc(order, func(one string) bool { return one == moved })
	at := slices.Index(order, before)
	if at < 0 { // Someone may have taken the other one away meanwhile.
		at = len(order)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.tasks t SET place = o.at FROM UNNEST($1::uuid[]) WITH ORDINALITY o (id, at) WHERE t.id = o.id AND t.place <> o.at`,
		slices.Insert(order, at, moved)); err != nil {
		return err
	}

	return settle(ctx, tx, id, "")
}

// partFrom makes a subtask of an item of a checklist, which leaves the checklist.
func partFrom(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	whole, err := lockWhole(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := room(ctx, tx, id, 1); err != nil {
		return err
	}
	item := values.Get("item")
	if !sdk.IsID(item) {
		return sdk.ErrNotFound
	}
	var text, about string
	var finished bool
	if err := tx.QueryRow(ctx, `
		UPDATE mod_projects.checklist_items SET removed_at = NOW()
		WHERE id = $1 AND removed_at IS NULL AND checklist_id IN (SELECT id FROM mod_projects.checklists WHERE task_id = $2 AND removed_at IS NULL)
		RETURNING text, about, done_at IS NOT NULL`, item, id).Scan(&text, &about, &finished); err != nil {
		return err
	}
	part := task{Title: text}
	if name := []rune(text); len(name) > maxName { // An item may be longer than a name.
		part.Title = strings.TrimSpace(string(name[:maxName-1])) + "…"
		about = strings.TrimSpace(text + "\n" + about)
	}
	if about != "" {
		part.Description = sdk.Rich("<p>" + strings.ReplaceAll(html.EscapeString(about), "\n", "<br>") + "</p>")
	}
	if finished {
		part.Status = done
	}
	if err := insertPart(ctx, tx, whole, &part); err != nil {
		return err
	}
	said := "projects.task.part_from_done"
	if !tx.Can(write) {
		said = "projects.task.part_from_mine"
	}
	tx.Say(said, map[string]any{"name": part.Title})

	return log(ctx, tx, ofTask(id), "part_from", map[string]string{"title": part.Title})
}

// partOut makes a subtask a task like any other.
func partOut(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) error {
	t, err := lockPart(ctx, tx, id)
	if err != nil {
		return err
	}
	if t.ParentID == "" {
		return sdk.ErrNotFound
	}
	if err := log(ctx, tx, ofTask(id), "part_out", map[string]string{"title": t.ParentTitle}); err != nil {
		return err
	}
	if t.SeesParent {
		if err := log(ctx, tx, ofTask(t.ParentID), "part_left", map[string]string{"title": t.Title}); err != nil {
			return err
		}
	}
	// It charged as its main task.
	if err := tx.CopyRate(ctx, taskKind, t.ParentID, id); err != nil {
		return err
	}
	if err := settle(ctx, tx, t.ParentID, id); err != nil {
		return err
	}
	tx.Say("projects.task.part_out_done", map[string]any{"name": t.Title})
	_, err = tx.Exec(ctx, `
		UPDATE mod_projects.tasks SET parent_id = NULL, parent_title = NULL, place = 0, stage_id = NULLIF($3, '')::uuid,
			waits_on = NULL, freed = false, back_by = NULL, back_why = NULL, updated_at = NOW(), updated_by = $2 WHERE id = $1`,
		id, tx.Person().UserID, t.ParentStage)

	return stayInTask(err)
}

// partInto puts a task inside another one, and in its project or its client.
func partInto(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	into := values.Get("whole")
	if !sdk.IsID(into) || into == id {
		return sdk.ErrNotFound
	}
	// In one order, for two people who put each task in the other.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM mod_projects.tasks WHERE id IN ($1, $2) ORDER BY id FOR UPDATE`, id, into); err != nil {
		return err
	}
	t, err := lockWhole(ctx, tx, id)
	if err != nil {
		return err
	}
	whole, err := lockWhole(ctx, tx, into)
	if err != nil {
		return err
	}
	inside, err := lockParts(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(inside) > 0 || !isOpen(whole) {
		return sdk.ErrNotFound
	}
	if len(t.Pieces) > 0 || t.AirsAt != "" { // Nobody loses them without knowing.
		return &sdk.FieldError{Field: "whole", Key: "projects.errors.part_published"}
	}
	if err := room(ctx, tx, into, 1); err != nil {
		return err
	}
	if out, err := outsiders(ctx, tx, whole.ProjectID, t.People); err != nil || out != nil {
		if err == nil {
			err = &sdk.FieldError{Field: "whole", Key: "projects.errors.part_people"}
		}

		return err
	}

	next := t
	next.join(whole)
	if err := updateTask(ctx, tx, t, next, nil); err != nil {
		return stayInTask(err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.tasks SET parent_id = $2, parent_title = $3, flow_id = NULL, flow_name = NULL, flow_dated = false, slip_step = NULL, slip_day = NULL, shown_to = NULL,
			place = 1 + COALESCE((SELECT MAX(p.place) FROM mod_projects.tasks p WHERE p.parent_id = $2), 0) WHERE id = $1`,
		id, into, whole.Title); err != nil {
		return err
	}
	if err := settle(ctx, tx, into, ""); err != nil {
		return err
	}
	tx.Say("projects.task.part_into_done", map[string]any{"name": t.Title, "whole": whole.Title})
	if err := log(ctx, tx, ofTask(id), "part_into", map[string]string{"title": whole.Title}); err != nil {
		return err
	}

	return log(ctx, tx, ofTask(into), "part_joined", map[string]string{"title": t.Title})
}

// outsiders says which of these people are not in the team of a project, or returns nil. The project may be
// one that the person does not see.
func outsiders(ctx context.Context, tx sdk.Tx, projectID string, people []string) (*sdk.Refusal, error) {
	known, err := projectsByID(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	p, ok := known[projectID]
	if !ok {
		return nil, nil
	}
	strangers := slices.DeleteFunc(slices.Clone(people), func(id string) bool { return slices.Contains(p.Team, id) })
	if len(strangers) == 0 {
		return nil, nil
	}
	named, err := tx.People(ctx, strangers...)

	return &sdk.Refusal{Key: "projects.bulk.not_in_project", Values: map[string]any{
		"count": len(strangers), "names": strings.Join(namesOf(named, strangers), ", "),
	}}, err
}

// findWholes finds the open tasks that may take one inside, those of the same project first.
func findWholes(ctx context.Context, tx sdk.Tx, id, search string) ([]sdk.WholeOption, error) {
	t, err := findTask(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if !tx.Can(write) || t.ParentID != "" {
		return nil, sdk.ErrNotFound
	}
	rows, err := tx.Query(ctx, selectTasks+`
		WHERE t.tenant_id = core.rls_tenant_id() AND t.id <> $1 AND t.parent_id IS NULL AND t.done_at IS NULL
			AND (SELECT count(*) FROM mod_projects.tasks p WHERE p.parent_id = t.id) < $2
			AND STRPOS(core.search_text(CONCAT_WS(' ', t.title, (SELECT p.name FROM mod_projects.projects p WHERE p.id = t.project_id))), core.search_text($3)) > 0
		ORDER BY t.project_id IS DISTINCT FROM NULLIF($4, '')::uuid OR t.client_id IS DISTINCT FROM NULLIF($5, '')::uuid, LOWER(t.title), t.id LIMIT 30`,
		id, maxParts, strings.TrimSpace(search), t.ProjectID, t.ClientID)
	found, err := sdk.Collect(rows, err, scanTask)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	show, err := lookUpTasks(ctx, tx, today, found...)
	if err != nil {
		return nil, err
	}
	options := []sdk.WholeOption{}
	for _, one := range found {
		option := sdk.WholeOption{Whole: sdk.Whole{ID: one.ID, Title: one.Title}, Moves: one.relation() != t.relation()}
		if option.Detail = show.projects[one.ProjectID].Name; option.Detail == "" {
			client := show.forWhom(one)
			option.Detail, option.DetailLabel = client.Text, client.Label
		}
		if option.Why, err = outsiders(ctx, tx, one.ProjectID, t.People); err != nil {
			return nil, err
		}
		options = append(options, option)
	}

	return options, nil
}

// finish puts a task in the last status, and with the value "parts" its open subtasks too.
func finish(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	before, err := lockWhole(ctx, tx, id)
	if err != nil {
		return err
	}
	t := before
	t.Status = done
	if err := notSeen(ctx, tx, before, t, sdk.Values{"status": {seenOr(values, before.Status)}}); err != nil {
		return err
	}
	count := 0
	if values.Get("parts") != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE mod_projects.tasks SET freed = true, waits_on = NULL WHERE parent_id = $1 AND waits_on IS NOT NULL`, id); err != nil {
			return err
		}
		parts, err := lockParts(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, part := range parts {
			if !isOpen(part) {
				continue
			}
			next := part
			next.Status = done
			if err := updateTask(ctx, tx, part, next, nil); err != nil {
				return err
			}
			count++
		}
	}
	tx.Say("projects.task.finished", map[string]any{"name": t.Title, "count": count})

	return updateTask(ctx, tx, before, t, nil)
}

func seenOr(values sdk.Values, now string) string {
	if seen := values.Get("seen"); seen != "" {
		return seen
	}

	return now
}

// reopenTask puts a finished task back where people work on it.
func reopenTask(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) error {
	before, err := lockTask(ctx, tx, id)
	if err != nil || isOpen(before) {
		return err
	}
	statuses, err := statusesOf(ctx, tx)
	if err != nil {
		return err
	}
	t := before
	t.Status = todo
	if at := slices.IndexFunc(statuses.now, func(status sdk.Status) bool { return status.Kind == "doing" }); at >= 0 {
		t.Status = statuses.now[at].Value
	}
	name, err := statuses.name(tx, t.Status)
	if err != nil {
		return err
	}
	tx.Say("core.records.status_saved", map[string]any{"name": t.Title, "status": name})
	if err := updateTask(ctx, tx, before, t, nil); err != nil {
		return err
	}
	_, _, err = measure(ctx, tx, before, t)

	return err
}

// offerWhole offers to finish the main task after its last subtask, or to open it again with one. Nobody
// does that without asking.
func offerWhole(ctx context.Context, tx sdk.Tx, before, t task) error {
	if !t.SeesParent || isOpen(before) == isOpen(t) {
		return nil
	}
	whole, err := findTask(ctx, tx, t.ParentID)
	if err != nil || !whole.isFor(tx) {
		return err
	}
	if isOpen(t) {
		if !isOpen(whole) {
			tx.Say("projects.task.whole_stays", map[string]any{"name": whole.Title})
			tx.Offer(sdk.Offer{Label: "projects.task.reopen_whole", ID: whole.ID, Action: reopen})
		}

		return nil
	}
	var open bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM mod_projects.tasks WHERE parent_id = $1 AND done_at IS NULL)`, whole.ID).Scan(&open); err != nil {
		return err
	}
	if !open && isOpen(whole) {
		tx.Say("projects.task.last_part", map[string]any{"name": whole.Title})
		tx.Offer(sdk.Offer{Label: "projects.task.finish_whole", ID: whole.ID, Action: sdk.FinishAll})
	}

	return nil
}

// offerShift offers to move the open subtasks as much as the due date of their task moved.
func offerShift(ctx context.Context, tx sdk.Tx, before, t task) error {
	if t.ParentID != "" || before.DueOn == t.DueOn {
		return nil
	}
	if offered, err := offerRepeat(ctx, tx, ofTask(t.ID), t.Title, before.DueOn, t.DueOn); err != nil || offered || before.DueOn == "" || t.DueOn == "" {
		return err
	}
	var count int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM mod_projects.tasks WHERE parent_id = $1 AND done_at IS NULL AND due_on IS NOT NULL`, t.ID).Scan(&count); err != nil || count == 0 {
		return err
	}
	days := daysBetween(before.DueOn, t.DueOn)
	date, err := tx.Date(t.DueOn)
	if err != nil {
		return err
	}
	label := "projects.task.parts_later"
	if days < 0 {
		label = "projects.task.parts_earlier"
	}
	tx.Say("projects.task.parts_stay", map[string]any{"name": t.Title, "date": date})
	tx.Offer(sdk.Offer{
		Label: label, LabelValues: map[string]any{"count": count, "days": max(days, -days)},
		ID: t.ID, Action: shift, Values: sdk.Values{"days": {strconv.Itoa(days)}},
	})

	return nil
}

func shiftParts(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	days, err := strconv.Atoi(values.Get("days"))
	if err != nil || max(days, -days) > maxShift {
		return sdk.ErrNotFound
	}
	if _, err := lockWhole(ctx, tx, id); err != nil {
		return err
	}
	parts, err := lockParts(ctx, tx, id)
	if err != nil {
		return err
	}
	count := 0
	for _, part := range parts {
		if !isOpen(part) || part.DueOn == "" {
			continue
		}
		next := part
		next.StartsOn, next.DueOn = later(part.StartsOn, days), later(part.DueOn, days)
		if err := updateTask(ctx, tx, part, next, nil); err != nil {
			return err
		}
		count++
	}
	tx.Say("projects.task.parts_moved", map[string]any{"count": count})

	return nil
}

// forgetOwnHours leaves only the sum of the subtasks as the hours of a task.
func forgetOwnHours(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) error {
	t, err := lockWhole(ctx, tx, id)
	if err != nil {
		return err
	}
	parts, err := partsOf(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(parts[id]) == 0 || t.Minutes == 0 {
		return nil
	}
	var all changes
	all.add("hours", strconv.FormatInt(t.Minutes, 10), strconv.FormatInt(sumOf(parts[id]), 10))
	if err := all.log(ctx, tx, ofTask(id)); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE mod_projects.tasks SET estimated_minutes = 0, updated_at = NOW(), updated_by = $2 WHERE id = $1`, id, tx.Person().UserID)

	return err
}

// followWhole gives the subtasks what they share with their task, after it changed.
func followWhole(ctx context.Context, tx sdk.Tx, before, t task) error {
	if t.Title != before.Title {
		if _, err := tx.Exec(ctx, `UPDATE mod_projects.tasks SET parent_title = $2 WHERE parent_id = $1`, t.ID, t.Title); err != nil {
			return err
		}
	}
	if t.relation() == before.relation() {
		return nil
	}
	parts, err := lockParts(ctx, tx, t.ID)
	for _, part := range parts {
		next := part
		next.relate(t.relation())
		if err := updateTask(ctx, tx, part, next, nil); err != nil {
			return err
		}
	}

	return err
}

// copyParts gives a copy of a task the subtasks of the original, not started and days later.
func copyParts(ctx context.Context, tx sdk.Tx, original string, whole task, days int) (int, error) {
	parts, err := partsOf(ctx, tx, original)
	if err != nil {
		return 0, err
	}
	calendar, err := tx.Calendar(ctx)
	if err != nil {
		return 0, err
	}
	last, day := "", ""
	all := going(parts[original]) // What somebody gave up is not work for the copy.
	for _, part := range all {
		from := part.ID
		part.join(whole)
		part.Born, part.WaitsOn = whole.Born, last
		start := later(part.StartsOn, days)
		if whole.Dated && part.DueOn != "" { // Each step keeps its working days, wherever the weekends are now.
			long := workdaysOf(calendar, cmp.Or(part.StartsOn, part.DueOn), part.DueOn)
			first := max(day, calendar.Workday(later(cmp.Or(part.StartsOn, part.DueOn), days)))
			part.DueOn = calendar.Later(first, long-1)
			day = calendar.Later(part.DueOn, 1)
			if start != "" {
				start = first
			}
		} else {
			part.DueOn = later(part.DueOn, days)
		}
		part.StartsOn = start
		made, err := again(ctx, tx, from, part)
		if err != nil {
			return 0, err
		}
		if whole.FlowID != "" {
			last = made
		}
	}

	return len(all), nil
}

// partsFirst are the subtasks among some tasks.
func partsFirst(ctx context.Context, tx sdk.Tx, ids []string) ([]string, error) {
	return idsIn(ctx, tx, `SELECT id::text FROM mod_projects.tasks WHERE id = ANY($1::uuid[]) AND parent_id IS NOT NULL`, ids)
}

// partsPanel is on the page of a task. known has the parts already.
func partsPanel(ctx context.Context, tx sdk.Tx, known taskLookup, t task) (sdk.Panel, error) {
	inside := known.inside[t.ID]
	parts := &sdk.Parts{List: []sdk.Part{}, Minutes: sumOf(inside), Due: t.DueOn, Max: maxParts}
	cards := known.partsIn(tx, t, idsOf(inside))
	if t.FlowID != "" && len(inside) > 0 {
		parts.Flow = &sdk.PartsFlow{Name: t.Flow, Dated: t.Dated}
		if t.isFor(tx) {
			calendar, err := tx.Calendar(ctx)
			if err != nil {
				return sdk.Panel{}, err
			}
			parts.Flow.Moves = movesOf(calendar, t, inside)
		}
	} else if len(inside) == 0 && isOpen(t) && tx.Can(write) {
		var err error
		if parts.Flows, err = offeredFlows(ctx, tx, t); err != nil {
			return sdk.Panel{}, err
		}
	}
	for i, part := range inside {
		if t.DueOn != "" && part.DueOn > t.DueOn && isOpen(part) {
			parts.Late++
		}
		parts.List = append(parts.List, sdk.Part{Card: cards[i], Members: list(part.People), Minutes: part.Minutes})
		if parts.Flow != nil {
			parts.List[i].Step = known.stepOf(tx, part, t.Dated, inside)
		}
	}
	panel := sdk.Panel{Kind: sdk.PanelParts, Label: "projects.task.parts", Parts: parts}
	if t.isFor(tx) {
		panel.Add = sdk.PartAdd
	}
	if !tx.Can(write) {
		return panel, nil
	}
	now := []string{}
	for _, part := range inside {
		now = append(now, part.People...)
	}
	slices.Sort(now)
	var err error
	parts.People, err = workerOptions(ctx, tx, task{ProjectID: t.ProjectID, People: slices.Compact(now)}, true)
	if t.ProjectID != "" {
		parts.PeopleHint = "projects.task.only_team"
	}

	return panel, err
}

// wholeOf is what a subtask says of its main task.
func (t task) wholeOf() *sdk.Whole {
	if t.ParentID == "" {
		return nil
	}
	whole := &sdk.Whole{Title: t.ParentTitle}
	if t.SeesParent {
		whole.ID = t.ParentID
	}

	return whole
}

// hoursField has the sum of the subtasks, which nobody changes there. What the task had before someone
// divided it stays only to compare.
func hoursField(t task, inside []task) sdk.Field {
	field := sdk.Field{Name: "hours", Kind: sdk.FieldHours, Label: "projects.project.hours", Value: []string{hours(t.Minutes)}, Half: true}
	if t.ParentID != "" {
		field.Hint = "projects.task.hours_in_sum"
	}
	if len(inside) == 0 {
		return field
	}
	sum := sumOf(inside)
	cell := sdk.HoursCell(sum)
	cell.Mark = &sdk.Mark{Label: "projects.task.hours_sum"}
	field.Kind, field.Value, field.Half, field.Shown = sdk.FieldShown, []string{}, false, &cell
	if t.Minutes > 0 && t.Minutes != sum {
		field.Below = &sdk.Notice{Key: "projects.task.hours_missing", Values: map[string]any{"own": asHours(t.Minutes), "rest": asHours(t.Minutes - sum)}}
		if sum > t.Minutes {
			field.Below = &sdk.Notice{Key: "projects.task.hours_over", Values: map[string]any{"own": asHours(t.Minutes), "rest": asHours(sum - t.Minutes)}}
		}
		field.Button = &sdk.Button{Label: "projects.task.hours_keep", Action: keepSum}
	}

	return field
}

func asHours(minutes int64) float64 { return float64(minutes) / 60 }

// ends says that a subtask ends after its main task.
func ends(ctx context.Context, tx sdk.Tx, t task) (*sdk.Notice, error) {
	if !t.SeesParent || t.DueOn == "" {
		return nil, nil
	}
	whole, err := findTask(ctx, tx, t.ParentID)
	if err != nil || whole.DueOn == "" || t.DueOn <= whole.DueOn {
		if errors.Is(err, sdk.ErrNotFound) {
			err = nil
		}

		return nil, err
	}
	date, err := tx.Date(whole.DueOn)

	return &sdk.Notice{Key: "projects.task.ends_after", Values: map[string]any{"date": date}}, err
}

// arrange puts each subtask right after its main task, when both are there.
func arrange(tasks []task) []task {
	inside := map[string][]task{}
	here := map[string]bool{}
	for _, t := range tasks {
		here[t.ID] = true
	}
	for _, t := range tasks {
		if here[t.ParentID] {
			inside[t.ParentID] = append(inside[t.ParentID], t)
		}
	}
	all := []task{}
	for _, t := range tasks {
		if !here[t.ParentID] {
			all = append(append(all, t), inside[t.ID]...)
		}
	}

	return all
}
