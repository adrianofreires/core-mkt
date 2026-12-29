package projects

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the workflows: the order between the subtasks of a task, whose turn it is, and what a delay does to
// the next ones. planting.go and templates.go have where they come from.

// theDoer stands for whoever does the task that starts with a workflow.
const theDoer = "doer"

// workflow is what a task gets from the library, with the steps that its template changed, if any.
type workflow struct {
	ID, Name string
	Dated    bool
	Steps    []sdk.FlowStep
	calendar sdk.WorkCalendar
}

// workdaysOf is how many days with work there are from one date to another, with both, and at least 1.
func workdaysOf(c sdk.WorkCalendar, from, to string) int {
	return max(1, len(c.Days(from, to, sdk.MaxFlowDays)))
}

// dates gives each step its own, one after the other.
func (w workflow) dates(start string) []sdk.FlowStep {
	steps := slices.Clone(w.Steps)
	day := w.calendar.Workday(start)
	for i := range steps {
		if w.Dated {
			steps[i].Start, steps[i].Due = day, w.calendar.Later(day, steps[i].Days-1)
			day = w.calendar.Later(steps[i].Due, 1)
		}
	}

	return steps
}

func (w workflow) minutes() (sum int64) {
	for _, s := range w.Steps {
		sum += s.Minutes
	}

	return sum
}

// follow returns the workflow that a template of a task names, or nil when someone deleted it.
func (l library) follow(f *flowChoice) *workflow {
	if f == nil {
		return nil
	}
	t := l.find(flowKind, f.ID)
	if t == nil {
		return nil
	}
	w := &workflow{ID: t.ID, Name: t.Name, Dated: t.Dated, Steps: t.Steps, calendar: t.calendar}
	if len(f.Steps) > 0 {
		w.Steps = f.Steps
	}

	return w
}

// flowFor returns the workflow that a person chose for a new task, as the template of the task has it.
func (l library) flowFor(id, templateID string) *workflow {
	if t := l.find(taskKind, templateID); t != nil && t.Flow != nil && t.Flow.ID == id {
		return l.follow(t.Flow)
	}

	return l.follow(&flowChoice{ID: id})
}

// preview has the steps that a task would get, with who would do each one. Whoever is not in its project does not.
func (w workflow) preview(ctx context.Context, tx sdk.Tx, whole task, start string) ([]sdk.FlowStep, error) {
	steps := w.dates(start)
	people, err := tx.Team(ctx)
	if err != nil {
		return nil, err
	}
	for i := range steps {
		one := task{ProjectID: whole.ProjectID, People: w.doer(i, whole)}
		if err := one.keepTeam(ctx, tx); err != nil {
			return nil, err
		}
		for _, person := range people {
			if slices.Contains(one.People, person.ID) {
				steps[i].Who = person.Name
			}
		}
	}

	return steps, nil
}

func (w workflow) doer(step int, whole task) []string {
	switch person := w.Steps[step].Person; {
	case person == theDoer && len(whole.People) > 0:
		return whole.People[:1]
	case person == "" || person == theDoer:
		return []string{}
	default:
		return []string{person}
	}
}

// plantFlow gives a task without subtasks the steps of a workflow, and returns the last due date.
func plantFlow(ctx context.Context, tx sdk.Tx, whole task, w workflow) (last string, err error) {
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.tasks SET flow_id = $2, flow_name = $3, flow_dated = $4, updated_at = NOW(), updated_by = $5 WHERE id = $1`,
		whole.ID, w.ID, w.Name, w.Dated, tx.Person().UserID); err != nil {
		return "", err
	}
	whole.FlowID, whole.Flow, whole.Dated = w.ID, w.Name, w.Dated
	start := whole.StartsOn
	if start == "" {
		if start, err = tx.Today(ctx); err != nil {
			return "", err
		}
	}
	for i, s := range w.dates(start) {
		people, err := active(ctx, tx, w.doer(i, whole))
		if err != nil {
			return "", err
		}
		part := task{Title: s.Title, Minutes: s.Minutes, People: people, StartsOn: s.Start, DueOn: s.Due}
		if err := insertPart(ctx, tx, whole, &part); err != nil {
			return "", err
		}
		last = max(last, s.Due)
	}

	return last, nil
}

// useFlow is the action that gives a workflow to a task that exists.
func useFlow(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	t, err := lockWhole(ctx, tx, id)
	if err != nil {
		return err
	}
	parts, err := lockParts(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(parts) > 0 || !isOpen(t) {
		return sdk.ErrNotFound
	}
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return err
	}
	w := all.flowFor(values.Get("flow"), "")
	if w == nil {
		return &sdk.FieldError{Field: "flow", Key: "projects.errors.template_gone"}
	}
	planned := t
	if planned.StartsOn, err = startOfFlow(ctx, tx, t); err != nil {
		return err
	}
	last, err := plantFlow(ctx, tx, planned, *w)
	if err != nil {
		return err
	}
	if err := log(ctx, tx, ofTask(id), "flow_used", map[string]string{"name": w.Name}); err != nil {
		return err
	}
	tx.Say("projects.step.used", map[string]any{"count": len(w.Steps)})
	if t.DueOn == "" || last > t.DueOn {
		next := t
		next.DueOn = cmp.Or(last, t.DueOn)

		return updateTask(ctx, tx, t, next, nil)
	}

	return nil
}

// startOfFlow is when the first step of a task that exists would start: never in the past.
func startOfFlow(ctx context.Context, tx sdk.Tx, t task) (string, error) {
	today, err := tx.Today(ctx)

	return max(today, t.StartsOn), err
}

// offeredFlows are those that the panel of a task without subtasks offers.
func offeredFlows(ctx context.Context, tx sdk.Tx, t task) ([]sdk.FlowOption, error) {
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	start, err := startOfFlow(ctx, tx, t)
	if err != nil {
		return nil, err
	}
	var options []sdk.FlowOption
	for _, one := range all.of(flowKind) {
		w := all.flowFor(one.ID, "")
		option := sdk.FlowOption{ID: w.ID, Name: w.Name, Dated: w.Dated}
		if option.Steps, err = w.preview(ctx, tx, t, start); err != nil {
			return nil, err
		}
		if last := option.Steps[len(option.Steps)-1].Due; t.DueOn != "" && last > t.DueOn {
			option.Ends = last
		}
		options = append(options, option)
	}

	return options, nil
}

// lastOpen is the subtask that a new one waits for, in a task with a workflow.
func lastOpen(ctx context.Context, tx sdk.Tx, whole string) (id string, err error) {
	return id, tx.QueryRow(ctx, `
		SELECT COALESCE((SELECT p.id::text FROM mod_projects.tasks m JOIN mod_projects.tasks p ON p.parent_id = m.id
			WHERE m.id = $1 AND m.flow_id IS NOT NULL AND p.done_at IS NULL ORDER BY p.place DESC, p.id DESC LIMIT 1), '')`, whole).Scan(&id)
}

// flowOf locks a task with its steps, whoever sees them. Without a workflow, it has no steps. It needs WholeAgency.
func flowOf(ctx context.Context, tx sdk.Tx, id string) (whole task, steps []task, err error) {
	if err := scanTask(tx.QueryRow(ctx, selectTasks+` WHERE t.id = $1 FOR UPDATE OF t`, id), &whole); err != nil || whole.FlowID == "" {
		return whole, nil, err
	}
	steps, err = lockParts(ctx, tx, id)

	return whole, steps, err
}

// settle makes each open step wait for the open one before it, after a change to any of them, and tells who has to
// work now. What waits goes back to the first status. gone is a step that is about to leave, or empty.
func settle(ctx context.Context, tx sdk.Tx, id, gone string) error {
	return tx.WholeAgency(ctx, func() error {
		whole, steps, err := flowOf(ctx, tx, id)
		if err != nil {
			return err
		}
		if gone != "" && whole.SlipStep == gone {
			if err := slip(ctx, tx, &whole, nil, gone, ""); err != nil {
				return err
			}
		}
		var open, finished *task
		for i := range steps {
			s := &steps[i]
			if s.ID == gone {
				continue
			}
			if !isOpen(*s) {
				if s.Status == done {
					finished = s
				}

				continue
			}
			before := ""
			if open != nil && !s.Freed {
				before = open.ID
			}
			open = s
			if before == s.WaitsOn {
				continue
			}
			if before != "" && s.Status != todo {
				if err := (changes{{"task_status", s.Status, todo}}).log(ctx, tx, ofTask(s.ID)); err != nil {
					return err
				}
				if err := tx.StopTimer(ctx, taskKind, s.ID); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `
				UPDATE mod_projects.tasks SET waits_on = NULLIF($2, '')::uuid, status = CASE WHEN $2 = '' THEN status ELSE 'todo' END,
					updated_at = NOW(), updated_by = $3 WHERE id = $1`, s.ID, before, tx.Person().UserID); err != nil {
				return err
			}
			if before == "" {
				change := &sdk.Change{Label: "projects.notice.turn"}
				if finished != nil && !s.Freed {
					change = &sdk.Change{Label: "projects.notice.turn_after", From: finished.Title}
				}
				tx.Tell(sdk.Event{Notice: sdk.NoticeAssigned, Kind: taskKind, ID: s.ID, To: s.People, Change: change})
			}
		}

		return nil
	})
}

// replanned are the steps after one that ends on a day, with the dates that they need so that none starts before the one
// before it ends. A gap between two of them takes the delay.
func replanned(c sdk.WorkCalendar, steps []task, step, day string) (all []task) {
	at := slices.IndexFunc(steps, func(s task) bool { return s.ID == step })
	if at < 0 || day == "" {
		return nil
	}
	for _, s := range steps[at+1:] {
		if !isOpen(s) || s.Freed || s.DueOn == "" {
			continue
		}
		from := cmp.Or(s.StartsOn, s.DueOn)
		if from > day {
			break
		}
		length := workdaysOf(c, from, s.DueOn)
		next := s
		if next.DueOn = c.Later(c.Later(day, 1), length-1); s.StartsOn != "" {
			next.StartsOn = c.Later(day, 1)
		}
		all, day = append(all, next), next.DueOn
	}

	return all
}

// movesOf is what the page shows before anyone moves the steps, or nil.
func movesOf(c sdk.WorkCalendar, whole task, steps []task) *sdk.Moves {
	next := replanned(c, steps, whole.SlipStep, whole.SlipDay)
	if len(next) == 0 {
		return nil
	}
	at := slices.IndexFunc(steps, func(s task) bool { return s.ID == whole.SlipStep })
	moves := &sdk.Moves{Step: steps[at].Title, Day: whole.SlipDay, Done: !isOpen(steps[at]), Due: whole.DueOn}
	seen := []string{whole.SlipStep, whole.SlipDay, whole.DueOn}
	for _, s := range next {
		was := steps[slices.IndexFunc(steps, func(one task) bool { return one.ID == s.ID })]
		moves.List = append(moves.List, sdk.DateMove{Title: s.Title, From: was.DueOn, To: s.DueOn})
		if whole.DueOn != "" && s.DueOn > whole.DueOn {
			moves.Ends = s.DueOn
		}
		seen = append(seen, s.ID, was.DueOn, s.DueOn)
	}
	moves.Seen = sdk.EncodeRow(seen...)

	return moves
}

// offerMoves shows the new dates to the person, who answers with what they saw.
func offerMoves(ctx context.Context, tx sdk.Tx, whole task, steps []task) error {
	calendar, err := tx.Calendar(ctx)
	if err != nil {
		return err
	}
	if moves := movesOf(calendar, whole, steps); moves != nil {
		tx.Offer(sdk.Offer{Label: "projects.step.move", ID: whole.ID, Action: sdk.DatesMove, Values: sdk.Values{"seen": {moves.Seen}}, Moves: moves})
	}

	return nil
}

// decideMoves locks the task and its steps for someone's answer about the new dates. When these are not the ones
// that they saw, it shows those of now instead, and fresh is false.
func decideMoves(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (whole task, steps []task, fresh bool, err error) {
	if whole, err = lockWhole(ctx, tx, id); err != nil {
		return whole, nil, false, err
	}
	if steps, err = lockParts(ctx, tx, id); err != nil {
		return whole, nil, false, err
	}
	calendar, err := tx.Calendar(ctx)
	if err != nil {
		return whole, nil, false, err
	}
	if moves := movesOf(calendar, whole, steps); moves == nil || moves.Seen != values.Get("seen") {
		tx.Say("projects.step.moves_changed", nil)

		return whole, steps, false, offerMoves(ctx, tx, whole, steps)
	}

	return whole, steps, true, nil
}

// slip remembers that a step ends later than the next one starts, or forgets it. It needs WholeAgency.
func slip(ctx context.Context, tx sdk.Tx, whole *task, steps []task, step, day string) error {
	calendar, err := tx.Calendar(ctx)
	if err != nil {
		return err
	}
	if len(replanned(calendar, steps, step, day)) == 0 {
		if whole.SlipStep != step {
			return nil
		}
		step, day = "", ""
	}
	whole.SlipStep, whole.SlipDay = step, day
	_, err = tx.Exec(ctx, `
		UPDATE mod_projects.tasks SET slip_step = NULLIF($2, '')::uuid, slip_day = NULLIF($3, '')::date WHERE id = $1`, whole.ID, step, day)

	return err
}

// measure finds out whether a step that changed ends too late for the next one, and returns its task with every step.
func measure(ctx context.Context, tx sdk.Tx, before, t task) (whole task, steps []task, err error) {
	if t.ParentID == "" || isOpen(before) == isOpen(t) && before.DueOn == t.DueOn {
		return whole, nil, nil
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return whole, nil, err
	}
	err = tx.WholeAgency(ctx, func() (err error) {
		if whole, steps, err = flowOf(ctx, tx, t.ParentID); err != nil || !whole.Dated {
			return err
		}
		day := t.DueOn
		if !isOpen(t) {
			if day = max(today, t.StartsOn); t.Status == cancelled || t.DueOn != "" && today <= t.DueOn {
				day = "" // It ended in time, or nobody waits for it.
			}
		}

		return slip(ctx, tx, &whole, steps, t.ID, day)
	})

	return whole, steps, err
}

// afterStep says what a change to a subtask did to its task: the turn of the next step, a delay, or the end. The
// person decides about the dates, and whoever may not move them tells who does the main task.
func afterStep(ctx context.Context, tx sdk.Tx, before, t task) error {
	whole, steps, err := measure(ctx, tx, before, t)
	if err != nil {
		return err
	}
	if err := offerWhole(ctx, tx, before, t); err != nil || whole.FlowID == "" {
		return err
	}
	if whole.SlipStep == t.ID {
		said := "projects.step.due_changed"
		if !isOpen(t) {
			said = "projects.step.done"
		}
		tx.Say(said, map[string]any{"step": t.Title})
		if t.SeesParent && whole.isFor(tx) {
			if err := offerMoves(ctx, tx, whole, steps); err != nil {
				return err
			}
		} else {
			tx.Tell(sdk.Event{Notice: sdk.NoticeDue, Kind: taskKind, ID: whole.ID, To: whole.People, Change: &sdk.Change{Label: "projects.notice.step_late", From: t.Title}})
		}
	}
	if isOpen(t) || !isOpen(before) || !t.SeesParent {
		return nil
	}
	at := slices.IndexFunc(steps, isOpen)
	if at < 0 {
		return nil
	}
	next := steps[at]
	if next.Freed || slices.IndexFunc(steps, func(s task) bool { return s.ID == t.ID }) > at {
		return nil
	}
	people, err := tx.People(ctx, next.People...)
	if err != nil {
		return err
	}
	names := namesOf(people, next.People)
	tx.Say("projects.step.next", map[string]any{"step": t.Title, "next": next.Title, "count": len(names), "names": strings.Join(names, ", ")})
	if whole.SlipStep != t.ID {
		tx.Offer(sdk.Offer{Label: "projects.step.undo", ID: t.ID, Action: reopen})
	}

	return nil
}

// moveDates is the action that accepts the new dates of the next steps.
func moveDates(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	whole, steps, fresh, err := decideMoves(ctx, tx, id, values)
	if err != nil || !fresh {
		return err
	}
	calendar, err := tx.Calendar(ctx)
	if err != nil {
		return err
	}
	next := replanned(calendar, steps, whole.SlipStep, whole.SlipDay)
	last := whole.DueOn
	for _, s := range next {
		at := slices.IndexFunc(steps, func(one task) bool { return one.ID == s.ID })
		if err := updateTask(ctx, tx, steps[at], s, nil); err != nil {
			return err
		}
		last = max(last, s.DueOn)
	}
	if whole.DueOn != "" && last > whole.DueOn {
		longer := whole
		longer.DueOn = last
		if err := updateTask(ctx, tx, whole, longer, nil); err != nil {
			return err
		}
	}
	tx.Say("projects.step.moved", map[string]any{"count": len(next)})

	return slip(ctx, tx, &whole, nil, whole.SlipStep, "")
}

func keepDates(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	whole, _, fresh, err := decideMoves(ctx, tx, id, values)
	if err != nil || !fresh {
		return err
	}

	return slip(ctx, tx, &whole, nil, whole.SlipStep, "")
}

// freeStep lets a step start before its turn.
func freeStep(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) error {
	t, err := lockTask(ctx, tx, id)
	if err != nil {
		return err
	}
	if t.WaitsOn == "" {
		return nil // Its turn has come meanwhile.
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mod_projects.tasks SET freed = true, waits_on = NULL, updated_at = NOW(), updated_by = $2 WHERE id = $1`, id, tx.Person().UserID); err != nil {
		return err
	}
	tx.Tell(sdk.Event{Notice: sdk.NoticeAssigned, Kind: taskKind, ID: id, To: t.People, Change: &sdk.Change{Label: "projects.notice.turn"}})
	tx.Say("projects.step.freed", map[string]any{"name": t.Title})
	if err := log(ctx, tx, ofTask(id), "step_freed", map[string]string{"title": t.Title}); err != nil {
		return err
	}

	return settle(ctx, tx, t.ParentID, "")
}

// sendBack gives the work back to a step that is done. The person does one step, and may not see the others: then it only goes back
// to the one just before.
func sendBack(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	t, err := lockTask(ctx, tx, id)
	if err != nil {
		return err
	}
	why, due := strings.TrimSpace(values.Get("why")), values.Get("due")
	if why == "" || utf8.RuneCountInString(why) > sdk.MaxStepWhy {
		return &sdk.FieldError{Field: "why", Key: "projects.errors.step_why"}
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	if t.ParentID == "" || !isOpen(t) || t.WaitsOn != "" {
		return sdk.ErrNotFound
	}
	var target task
	err = tx.WholeAgency(ctx, func() error {
		whole, steps, err := flowOf(ctx, tx, t.ParentID)
		if err != nil {
			return err
		}
		to := slices.IndexFunc(steps, func(s task) bool { return s.ID == values.Get("to") })
		at := slices.IndexFunc(steps, func(s task) bool { return s.ID == id })
		if to < 0 || to >= at || steps[to].Status != done || !t.SeesParent && to != stepBefore(steps, at) {
			return sdk.ErrNotFound
		}
		if whole.Dated && (due == "" || !isDate(due) || due < today) {
			return &sdk.FieldError{Field: "due", Key: "projects.errors.step_due"}
		}
		// The last one first, so that none has its turn on the way.
		for i := at; i >= to; i-- {
			s := steps[i]
			if s.ID != id && s.Status != done { // Nobody brings back what somebody cancelled.
				continue
			}
			next := s
			next.Status = todo
			if i == to && whole.Dated {
				next.StartsOn, next.DueOn = min(today, due), due
			}
			if err := updateTask(ctx, tx, s, next, nil); err != nil {
				return err
			}
			steps[i] = next
		}
		target = steps[to]
		if _, err := tx.Exec(ctx, `
			UPDATE mod_projects.tasks SET back_by = $2, back_why = $3 WHERE id = $1`, target.ID, tx.Person().MembershipID, why); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mod_projects.tasks SET freed = false WHERE id = $1`, id); err != nil {
			return err
		}
		if err := settle(ctx, tx, whole.ID, ""); err != nil {
			return err
		}
		for _, of := range []string{whole.ID, target.ID} {
			if err := log(ctx, tx, ofTask(of), "step_back", map[string]string{"title": t.Title, "into": target.Title, "why": why}); err != nil {
				return err
			}
		}
		if whole.Dated {
			if whole, steps, err = flowOf(ctx, tx, whole.ID); err != nil {
				return err
			}
			if err := slip(ctx, tx, &whole, steps, target.ID, due); err != nil {
				return err
			}
		}
		if whole.SlipStep == target.ID && t.SeesParent && whole.isFor(tx) {
			if err := offerMoves(ctx, tx, whole, steps); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}
	tx.Tell(sdk.Event{Notice: sdk.NoticeAssigned, Kind: taskKind, ID: target.ID, To: target.People, Change: &sdk.Change{Label: "projects.notice.step_back", From: cut(why, 140)}})
	tx.Say("projects.step.back_done", map[string]any{"name": target.Title})

	return nil
}

// waiting is the open step before one, as whoever does the one after it learns it.
type waiting struct {
	title  string
	people []string
}

// waitedFor finds the steps that others wait for, also those that the person does not see. It gives away only their
// names and who does them.
func waitedFor(ctx context.Context, tx sdk.Tx, tasks []task) (found map[string]waiting, err error) {
	ids := []string{}
	for _, t := range tasks {
		if t.WaitsOn != "" {
			ids = append(ids, t.WaitsOn)
		}
	}
	found = map[string]waiting{}
	if len(ids) == 0 {
		return found, nil
	}

	return found, tx.WholeAgency(ctx, func() error {
		steps, err := tasksIn(ctx, tx, selectTasks+` WHERE t.id = ANY($1::uuid[])`, ids)
		for _, s := range steps {
			found[s.ID] = waiting{s.Title, s.People}
		}

		return err
	})
}

func (l taskLookup) waits(t task) *sdk.Waits {
	before, ok := l.before[t.WaitsOn]
	if !ok {
		return nil
	}

	return &sdk.Waits{Title: before.title, People: namesOf(l.people, before.people)}
}

// stepOf is what a subtask says of its place in the workflow, or nil. steps are all of them.
func (l taskLookup) stepOf(tx sdk.Tx, t task, dated bool, steps []task) *sdk.Step {
	step := &sdk.Step{Waits: l.waits(t), Freed: t.Freed, Dated: dated, Frees: t.WaitsOn != "" && tx.Can(write)}
	if t.BackBy != "" {
		step.Back = &sdk.Return{Person: l.people[t.BackBy].Name, Why: t.BackWhy}
	}
	at := slices.IndexFunc(steps, func(s task) bool { return s.ID == t.ID })
	if t.Freed && isOpen(t) {
		for _, s := range steps[:max(0, at)] {
			if isOpen(s) {
				step.Waits = &sdk.Waits{Title: s.Title, People: namesOf(l.people, s.People)}
			}
		}
	}
	if !isOpen(t) || t.WaitsOn != "" || !t.isFor(tx) {
		return step
	}
	for i, s := range slices.Backward(steps[:max(0, at)]) {
		// Whoever sees only their step knows of the one before it, and of no other.
		if s.Status != done || !t.SeesParent && i != stepBefore(steps, at) {
			continue
		}
		option := sdk.Option{Value: s.ID, Text: s.Title}
		if names := namesOf(l.people, s.People); len(names) > 0 {
			option.Text += ", " + strings.Join(names, ", ")
		}
		step.Before = append(step.Before, option)
	}

	return step
}

// stepBefore is the place of the step before the one at a place, without those that someone cancelled, or -1.
func stepBefore(steps []task, at int) int {
	for i := at - 1; i >= 0; i-- {
		if steps[i].Status != cancelled {
			return i
		}
	}

	return -1
}

// placeOf is stepOf for the page of a subtask, whose main task the person may not see.
func placeOf(ctx context.Context, tx sdk.Tx, l taskLookup, t task) (step *sdk.Step, err error) {
	if t.ParentID == "" {
		return nil, nil
	}
	var steps []task
	dated := false
	err = tx.WholeAgency(ctx, func() error {
		if err := tx.QueryRow(ctx, `SELECT flow_dated FROM mod_projects.tasks WHERE id = $1 AND flow_id IS NOT NULL`, t.ParentID).Scan(&dated); err != nil {
			return err
		}
		inside, err := partsOf(ctx, tx, t.ParentID)
		steps = inside[t.ParentID]

		return err
	})
	if err != nil {
		if err == sdk.ErrNotFound {
			err = nil
		}

		return nil, err
	}
	people := []string{t.BackBy}
	for _, s := range steps {
		people = append(people, s.People...)
	}
	if l.people, err = tx.People(ctx, slices.DeleteFunc(people, func(id string) bool { return id == "" })...); err != nil {
		return nil, err
	}

	return l.stepOf(tx, t, dated, steps), nil
}

// flowFields are those of the template of a workflow.
func flowFields(ctx context.Context, tx sdk.Tx, t template) ([]sdk.Field, error) {
	people, err := doers(ctx, tx)
	if err != nil {
		return nil, err
	}
	people = slices.Insert(people, 1, sdk.Option{Value: theDoer, Label: "projects.flow.doer"})
	steps := slices.Clone(t.Steps)
	for i := range steps {
		steps[i].Person = offered(people, steps[i].Person)
	}

	return []sdk.Field{{
		Name: "steps", Kind: sdk.FieldFlow, Label: "projects.flow.steps", Options: people, Section: "projects.template.dates",
		Value: []string{sdk.EncodeFlow(sdk.Flow{Dated: t.Dated, Steps: list0(steps)})},
	}}, nil
}

func list0(steps []sdk.FlowStep) []sdk.FlowStep {
	if steps == nil {
		return []sdk.FlowStep{}
	}

	return steps
}

// flowField lets the template of a task follow a workflow, or is nil while there are none.
func (l library) flowField(f *flowChoice, people []sdk.Option, section string) *sdk.Field {
	flows := l.of(flowKind)
	if len(flows) == 0 {
		return nil
	}
	people = slices.Insert(slices.Clone(people), 1, sdk.Option{Value: theDoer, Label: "projects.flow.doer"})
	clean := func(steps []sdk.FlowStep) []sdk.FlowStep {
		steps = slices.Clone(steps)
		for i := range steps {
			steps[i].Person = offered(people, steps[i].Person)
		}

		return list0(steps)
	}
	field := &sdk.Field{Name: "flow", Kind: sdk.FieldFlow, Label: "projects.flow.one", Hint: "projects.flow.help", Options: people, Section: section, Value: []string{}}
	for _, one := range flows {
		field.Flows = append(field.Flows, sdk.FlowOption{ID: one.ID, Name: one.Name, Dated: one.Dated, Steps: clean(one.Steps)})
	}
	if w := l.follow(f); w != nil {
		field.Value = []string{sdk.EncodeFlow(sdk.Flow{From: w.ID, Dated: w.Dated, Steps: clean(f.Steps)})}
	}

	return field
}

// chosenFlow reads what the template of a task says of its workflow.
func (l library) chosenFlow(values sdk.Values) (*flowChoice, error) {
	sent, err := values.Flow("flow")
	if err != nil || sent.From == "" {
		return nil, err
	}
	f := &flowChoice{ID: sent.From, Steps: sent.Steps}
	if original := l.find(flowKind, f.ID); original != nil && slices.Equal(original.Steps, f.Steps) {
		f.Steps = nil
	}

	return f, nil
}

// keepFlow is the workflow of a task that becomes a template. One that someone deleted comes back to the library.
func (l *library) keepFlow(ctx context.Context, tx sdk.Tx, t task, parts []task, people bool) (*flowChoice, error) {
	if t.FlowID == "" || len(parts) < 2 {
		return nil, nil
	}
	calendar, err := tx.Calendar(ctx)
	if err != nil {
		return nil, err
	}
	steps := []sdk.FlowStep{}
	for _, part := range parts {
		s := sdk.FlowStep{Title: part.Title, Minutes: part.Minutes, Days: workdaysOf(calendar, cmp.Or(part.StartsOn, part.DueOn), part.DueOn)}
		if people && len(part.People) > 0 {
			if s.Person = part.People[0]; len(t.People) > 0 && s.Person == t.People[0] {
				s.Person = theDoer
			}
		}
		steps = append(steps, s)
	}
	original := l.find(flowKind, t.FlowID)
	if original == nil {
		made := template{ID: sdk.NewID(), Kind: flowKind, Name: l.free(flowKind, t.Flow), content: content{Dated: t.Dated, Steps: steps}}
		if err := l.put(ctx, tx, made); err != nil {
			return nil, err
		}
		*l = append(*l, made)

		return &flowChoice{ID: made.ID}, nil
	}
	for i := range steps { // What the task has by chance is no change to the workflow.
		if len(steps) != len(original.Steps) {
			break
		}
		was := original.Steps[i]
		if !original.Dated {
			steps[i].Days = was.Days
		}
		if len(t.People) == 0 || steps[i].Person == theDoer && was.Person == t.People[0] || !people {
			steps[i].Person = was.Person
		}
	}
	if slices.Equal(steps, original.Steps) {
		steps = nil
	}

	return &flowChoice{ID: original.ID, Steps: steps}, nil
}
