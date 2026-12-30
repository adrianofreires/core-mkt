package projects

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has how a record starts with a template, and how one becomes a template.

// templateField offers the templates of a kind to a new record, or is nil when there are none.
func (l library) templateField(kind, blank, chosen string) *sdk.Field {
	field := &sdk.Field{Name: sdk.TemplateField, Kind: sdk.FieldSelect, Label: "projects.template.start_with", Options: []sdk.Option{{Label: blank}}, Value: []string{""}}
	for _, t := range l.of(kind) {
		field.Options = append(field.Options, sdk.Option{Value: t.ID, Text: t.Name})
	}
	if len(field.Options) == 1 && chosen == "" { // With one that someone deleted, the form has to refuse it.
		return nil
	}
	if l.find(kind, chosen) != nil {
		field.Value = []string{chosen}
	}

	return field
}

// dayAt is the date of a day of a template. The first day is 1.
func (t template) dayAt(start string, day int) string {
	if start == "" || day < 1 {
		return ""
	}
	date, _ := time.Parse(time.DateOnly, start) // The Core has checked it.
	found := date.AddDate(0, 0, day-1).Format(time.DateOnly)
	if t.Weekend {
		return t.calendar.Workday(found)
	}

	return found
}

// at is when the work goes live, with its due date.
func (a *airing) at(due string) string {
	if a == nil || due == "" {
		return ""
	}

	return later(due, a.Days) + "T" + a.Time
}

// stagesFrom has the stages of a template with the dates that they get.
func (t template) stagesFrom(start string) (stages []stage) {
	for _, s := range t.Stages {
		stages = append(stages, stage{ID: s.ID, Name: s.Name, About: s.About, Color: s.Color, StartsOn: t.dayAt(start, s.From), DueOn: t.dayAt(start, s.To)})
	}

	return stages
}

// growProject fills the form of a new project with a template. It returns the field that chooses it, or nil, and
// the rows of the first tasks.
func growProject(ctx context.Context, tx sdk.Tx, p *project, with map[string]string) (*sdk.Field, []string, error) {
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	field := all.templateField(kind, "projects.project.blank", with[sdk.TemplateField])
	t := all.find(kind, with[sdk.TemplateField])
	if field == nil || t == nil {
		return field, nil, nil
	}
	active, err := inTeam(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	if start, sent := with["start"]; sent && isDate(start) {
		p.StartsOn = start
	}
	if active(with["lead"]) {
		p.LeadID, p.Team = with["lead"], []string{with["lead"]}
	}
	p.DueOn, p.custom = t.dayAt(p.StartsOn, t.length()), t.Custom
	rows, pieces, checklists := t.firstTasks(all, p, active)
	field.Below = &sdk.Notice{Key: "projects.template.brings", Values: map[string]any{"tasks": len(t.Tasks), "stages": len(t.Stages), "pieces": pieces, "checklists": checklists}}
	for _, s := range t.stagesFrom(p.StartsOn) {
		field.Stages = append(field.Stages, sdk.Stage{ID: s.ID, Name: s.Name, Color: s.Color, Start: s.StartsOn, Due: s.DueOn})
	}

	return field, rows, nil
}

// inTeam says who works in the agency now.
func inTeam(ctx context.Context, tx sdk.Tx) (func(string) bool, error) {
	team, err := tx.Team(ctx)

	return func(id string) bool {
		return slices.ContainsFunc(team, func(one sdk.Person) bool { return one.ID == id })
	}, err
}

// firstTasks are the rows of the first tasks of a project. Its team gets whoever does one, and it gets their hours.
func (t template) firstTasks(all library, p *project, active func(string) bool) (rows []string, pieces, checklists int) {
	rows, checklists = []string{}, len(all.lists(t.Checks))
	for _, one := range t.Tasks {
		person := one.Person
		if person == theLead {
			person = p.LeadID
		}
		if !active(person) {
			person = ""
		}
		if person != "" && !slices.Contains(p.Team, person) {
			p.Team = append(p.Team, person)
		}
		w, _ := all.workOf(one)
		if w.flow != nil {
			for _, s := range w.flow.Steps {
				if active(s.Person) && !slices.Contains(p.Team, s.Person) {
					p.Team = append(p.Team, s.Person)
				}
			}
		}
		if w.Airs != nil {
			pieces += totalOf(w.Pieces)
		}
		checklists += len(w.Lists)
		p.Minutes += one.Minutes
		rows = append(rows, sdk.EncodeRow(one.Title, person, t.dayAt(p.StartsOn, one.Due), one.ID))
	}

	return rows, pieces, checklists
}

// plantProject gives a new project what its template has. rows are those of the first tasks, which the person may
// have changed, and part is the service that they deliver, if any.
func plantProject(ctx context.Context, tx sdk.Tx, p project, id string, rows [][]string, part sdk.OrderPart) error {
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return err
	}
	t := all.find(kind, id)
	if t == nil {
		return &sdk.FieldError{Field: sdk.TemplateField, Key: "projects.errors.template_gone"}
	}
	if err := addChecklists(ctx, tx, ofProject(p.ID), all.lists(t.Checks)); err != nil {
		return err
	}
	start := p.StartsOn
	if start == "" {
		if start, err = tx.Today(ctx); err != nil {
			return err
		}
	}
	// Another service may have brought a stage with the same name: both share it.
	known, err := stagesOf(ctx, tx, p.ID)
	if err != nil {
		return err
	}
	has, made := known[p.ID], map[string]stage{}
	for _, s := range t.stagesFrom(start) {
		from := s.ID
		if at := slices.IndexFunc(has, func(one stage) bool { return strings.EqualFold(one.Name, s.Name) }); at >= 0 {
			same := has[at]
			same.StartsOn, same.DueOn = min(same.StartsOn, s.StartsOn), max(same.DueOn, s.DueOn)
			if _, err := tx.Exec(ctx, `UPDATE mod_projects.stages SET starts_on = NULLIF($2, '')::date, due_on = NULLIF($3, '')::date WHERE id = $1`, same.ID, same.StartsOn, same.DueOn); err != nil {
				return err
			}
			has[at] = same
			made[from] = stage{ID: same.ID, StartsOn: s.StartsOn}

			continue
		}
		if len(has) >= maxStages {
			return &sdk.Refusal{Key: "projects.errors.too_many_stages"}
		}
		s.ID, s.ProjectID = sdk.NewID(), p.ID
		if err := putStage(ctx, tx, s, len(has)+1); err != nil {
			return err
		}
		has, made[from] = append(has, s), s
	}
	for _, row := range rows {
		title, person, due, from := row[0], row[1], row[2], row[3]
		if title == "" {
			continue
		}
		one := task{Title: title, ProjectID: p.ID, Status: todo, Priority: "normal", DueOn: due, ServiceID: part.ID, Service: part.Name}
		if person != "" {
			one.People = []string{person}
		}
		var w work
		if from != "" {
			at := slices.IndexFunc(t.Tasks, func(other line) bool { return other.ID == from })
			if at < 0 { // Someone changed the template meanwhile.
				return &sdk.FieldError{Field: sdk.TemplateField, Key: "projects.errors.template_changed"}
			}
			planned := t.Tasks[at]
			var days int
			w, days = all.workOf(planned)
			one.Minutes, one.StageID = planned.Minutes, made[planned.Stage].ID
			if w.flow != nil { // The hours are those of the steps.
				one.Minutes = 0
			}
			// It starts with its stage, or as many days before the due date as its template takes.
			one.StartsOn = cmp.Or(made[planned.Stage].StartsOn, start)
			if days > 0 && due != "" {
				first := later(due, -days)
				if w.flow != nil && w.flow.Dated { // Holidays take longer than weekends alone.
					first = min(first, w.flow.calendar.Earlier(due, w.flow.days()-1))
				}
				one.StartsOn = max(one.StartsOn, first)
			}
			if due != "" {
				one.StartsOn = min(one.StartsOn, due)
			}
		}
		if err := plantTask(ctx, tx, &one, w, nil); err != nil {
			return err
		}
	}

	return nil
}

// plantTask creates a task with its work, checklists, and subtasks.
func plantTask(ctx context.Context, tx sdk.Tx, t *task, w work, tags []string) error {
	t.Description, t.Priority = w.Description, cmp.Or(w.Priority, "normal")
	set, err := channelsOf(ctx, tx)
	if err != nil {
		return err
	}
	t.Pieces = slices.DeleteFunc(slices.Clone(w.Pieces), func(p piece) bool { return set.at(p.Channel) < 0 })
	if w.flow != nil && w.flow.Dated {
		start := t.StartsOn
		if start == "" {
			if start, err = tx.Today(ctx); err != nil {
				return err
			}
		}
		steps := w.flow.dates(start)
		t.DueOn = max(t.DueOn, steps[len(steps)-1].Due)
	}
	t.AirsAt = w.Airs.at(t.DueOn)
	if err := insertTask(ctx, tx, t, tags); err != nil {
		return err
	}
	if err := addChecklists(ctx, tx, ofTask(t.ID), w.Lists); err != nil {
		return err
	}
	if w.Custom != "" {
		if err := tx.SetFields(ctx, taskKind, map[string]string{t.ID: w.Custom}); err != nil {
			return err
		}
	}

	if w.flow != nil {
		_, err := plantFlow(ctx, tx, *t, *w.flow)

		return err
	}

	return plantParts(ctx, tx, *t, w.Parts)
}

func plantParts(ctx context.Context, tx sdk.Tx, whole task, parts []step) error {
	for _, part := range parts {
		if err := insertPart(ctx, tx, whole, &task{Title: part.Title, Minutes: part.Minutes, People: slices.Clone(whole.People)}); err != nil {
			return err
		}
	}

	return nil
}

// growTask fills the form of a new task with a template. It returns the field that chooses it, or nil, and the
// value of the field of the checklists.
func growTask(ctx context.Context, tx sdk.Tx, t *task, id string) (*sdk.Field, []string, error) {
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	field, from := all.templateField(taskKind, "projects.task.blank", id), all.find(taskKind, id)
	if field == nil || from == nil {
		return field, nil, nil
	}
	set, err := channelsOf(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	t.Title, t.Description, t.Minutes, t.Priority, t.People = from.Name, from.About, from.Minutes, from.Priority, []string{}
	if from.Person != "" {
		t.People = []string{from.Person}
	}
	t.DueOn, t.custom = later(t.StartsOn, from.Days), from.Custom
	t.Pieces = slices.DeleteFunc(slices.Clone(from.Pieces), func(p piece) bool { return set.at(p.Channel) < 0 })
	t.AirsAt = from.Airs.at(t.DueOn)
	if len(from.Parts) > 0 {
		notice := counted("brings_parts", len(from.Parts))
		field.Below = &notice
	}
	lists := all.lists(from.Checks)
	if len(lists) == 0 {
		return field, nil, nil
	}
	for i := range lists {
		lists[i].Items = slices.Clone(lists[i].Items)
		for j := range lists[i].Items {
			lists[i].Items[j].ID = sdk.NewID()
		}
	}
	value, err := json.Marshal(lists)

	return field, []string{string(value)}, err
}

// growFlow offers the workflows to the form of a new task, and fills in its due date. It returns nil while there are
// none.
func growFlow(ctx context.Context, tx sdk.Tx, t *task, with map[string]string) (*sdk.Field, error) {
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	flows := all.of(flowKind)
	if len(flows) == 0 {
		return nil, nil
	}
	field := &sdk.Field{Name: "flow", Kind: sdk.FieldSelect, Label: "projects.flow.one", Options: []sdk.Option{{Label: "projects.flow.none"}}, Value: []string{""}, Follows: sdk.TemplateField}
	for _, one := range flows {
		field.Options = append(field.Options, sdk.Option{Value: one.ID, Text: one.Name})
	}
	from := all.find(taskKind, with[sdk.TemplateField])
	id, chosen := with["flow"]
	if !chosen && from != nil && from.Flow != nil {
		id = from.Flow.ID
	}
	w := all.flowFor(id, with[sdk.TemplateField])
	if w == nil {
		return field, nil
	}
	start := t.StartsOn
	if start == "" {
		if start, err = tx.Today(ctx); err != nil {
			return nil, err
		}
	}
	field.Value, t.Minutes = []string{w.ID}, 0
	if field.Steps, err = w.preview(ctx, tx, *t, start); err != nil {
		return nil, err
	}
	below := counted("brings_steps", len(field.Steps))
	field.Below = &below
	if w.Dated {
		t.DueOn = field.Steps[len(field.Steps)-1].Due
		if from != nil {
			t.AirsAt = from.Airs.at(t.DueOn)
		}
	}

	return field, nil
}

// partsFrom gives a new task the steps of its workflow, or else the subtasks of its template.
func partsFrom(ctx context.Context, tx sdk.Tx, t task, id, flow string) error {
	if flow != "" {
		all, err := libraryOf(ctx, tx)
		if err != nil {
			return err
		}
		w := all.flowFor(flow, id)
		if w == nil {
			return &sdk.FieldError{Field: "flow", Key: "projects.errors.template_gone"}
		}
		_, err = plantFlow(ctx, tx, t, *w)

		return err
	}
	if id == "" {
		return nil
	}
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return err
	}
	from := all.find(taskKind, id)
	if from == nil {
		return &sdk.FieldError{Field: sdk.TemplateField, Key: "projects.errors.template_gone"}
	}

	return plantParts(ctx, tx, t, from.Parts)
}

// airingOf is the opposite of [airing.at].
func airingOf(at, due string) *airing {
	if at == "" || due == "" {
		return nil
	}

	return &airing{Days: max(0, daysBetween(due, at[:len(due)])), Time: at[len(due)+1:]}
}

// bare are checklists as they were before anyone did anything.
func bare(lists []sdk.Checklist) (all []sdk.Checklist) {
	for _, one := range lists {
		next := sdk.Checklist{Name: one.Name}
		for _, item := range one.Items {
			next.Items = append(next.Items, sdk.ChecklistItem{Text: item.Text, About: item.About})
		}
		if len(next.Items) > 0 {
			all = append(all, next)
		}
	}

	return all
}

func stepsOf(parts []task) (steps []step) {
	for _, part := range parts {
		steps = append(steps, step{part.Title, part.Minutes})
	}

	return steps
}

// checksOf finds the templates of checklists that are the same as these, and creates those that are missing.
func (l *library) checksOf(ctx context.Context, tx sdk.Tx, on, name string, lists []sdk.Checklist) (ids []string, err error) {
	usual, err := tx.Text("projects.tabs.checklist", nil)
	if err != nil {
		return nil, err
	}
	for _, one := range bare(lists) {
		at := slices.IndexFunc(*l, func(t template) bool { return t.Kind == checklistKind && slices.Equal(t.Items, one.Items) })
		if at < 0 {
			if one.Name == usual { // Every template would have the same name.
				one.Name = usual + ": " + name
			}
			made := template{ID: sdk.NewID(), Kind: checklistKind, Name: l.free(checklistKind, one.Name), content: content{Items: one.Items, On: []string{on}}}
			if err := l.put(ctx, tx, made); err != nil {
				return nil, err
			}
			*l, at = append(*l, made), len(*l)
		}
		if id := (*l)[at].ID; !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}

	return ids, nil
}

// keepTask is the action that saves a task as a template.
func keepTask(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	t, err := findTask(ctx, tx, id)
	if err != nil {
		return err
	}
	if t.ParentID != "" {
		return sdk.ErrNotFound
	}
	all, err := lockLibrary(ctx, tx)
	if err != nil {
		return err
	}
	parts, err := partsOf(ctx, tx, id)
	if err != nil {
		return err
	}
	lists, err := checklistsOf(ctx, tx, "task_id", id)
	if err != nil {
		return err
	}
	custom, err := tx.FieldsOf(ctx, taskKind, id)
	if err != nil {
		return err
	}
	made := template{ID: sdk.NewID(), Kind: taskKind, Name: values.Get("name"), About: t.Description, content: content{
		Minutes: t.Minutes, Days: 3, work: work{Priority: t.Priority, Pieces: t.Pieces, Airs: airingOf(t.AirsAt, t.DueOn), Parts: stepsOf(going(parts[id])), Custom: custom[id]},
	}}
	if made.Minutes == 0 {
		made.Minutes = sumOf(going(parts[id]))
	}
	if made.Flow, err = all.keepFlow(ctx, tx, t, going(parts[id]), true); err != nil {
		return err
	}
	if made.Flow != nil {
		made.Parts = nil
	}
	if len(t.People) > 0 {
		made.Person = t.People[0]
	}
	if t.StartsOn != "" && t.DueOn != "" {
		made.Days = min(365, max(0, daysBetween(t.StartsOn, t.DueOn)))
	}
	if made.Checks, err = all.checksOf(ctx, tx, taskKind, made.Name, lists[id]); err != nil {
		return err
	}

	return all.put(ctx, tx, made)
}

// keepProject is the action that saves a project as a template, with days in place of dates.
func keepProject(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	p, err := find(ctx, tx, id)
	if err != nil {
		return err
	}
	all, err := lockLibrary(ctx, tx)
	if err != nil {
		return err
	}
	stages, err := stagesOf(ctx, tx, id)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.project_id = $1 AND t.parent_id IS NULL AND `+deliverable+` ORDER BY t.due_on NULLS LAST, t.id LIMIT $2`, id, sdk.MaxPlanTasks+1)
	tasks, err := sdk.Collect(rows, err, scanTask)
	if err != nil {
		return err
	}
	if len(tasks) > sdk.MaxPlanTasks {
		return &sdk.FieldError{Field: "name", Key: "projects.errors.template_too_large"}
	}
	parts, err := partsOf(ctx, tx, idsOf(tasks)...)
	if err != nil {
		return err
	}
	lists, err := checklistsOf(ctx, tx, "task_id", idsOf(tasks)...)
	if err != nil {
		return err
	}
	own, err := checklistsOf(ctx, tx, "project_id", id)
	if err != nil {
		return err
	}

	custom, err := tx.FieldsOf(ctx, taskKind, idsOf(tasks)...)
	if err != nil {
		return err
	}
	ofIt, err := tx.FieldsOf(ctx, kind, id)
	if err != nil {
		return err
	}

	// Without a start, the first date is the first day.
	first := p.StartsOn
	for _, date := range append(datesOf(stages[id]), datesOf(tasks)...) {
		if p.StartsOn == "" && date != "" && (first == "" || date < first) {
			first = date
		}
	}
	day := func(date string) int {
		if date == "" {
			return 0
		}

		return min(sdk.MaxPlanDays, max(1, daysBetween(first, date)+1))
	}
	made := template{ID: sdk.NewID(), Kind: kind, Name: values.Get("name"), content: content{Weekend: true, work: work{Custom: ofIt[id]}}}
	for _, s := range stages[id] {
		next := sdk.PlanStage{ID: s.ID, Name: s.Name, About: s.About, Color: s.Color, From: day(s.StartsOn), To: day(s.DueOn)}
		for _, t := range tasks { // A stage without dates takes those of its tasks.
			if t.StageID == s.ID && s.DueOn == "" {
				next.To = max(next.To, day(t.DueOn))
			}
		}
		next.From = max(1, next.From)
		next.To = max(next.From, next.To)
		made.Stages = append(made.Stages, next)
	}
	for _, t := range tasks {
		next := line{PlanTask: sdk.PlanTask{ID: t.ID, Title: t.Title, Stage: t.StageID, Minutes: t.Minutes, Due: day(t.DueOn)}, Work: &work{
			Description: t.Description, Priority: t.Priority, Pieces: t.Pieces, Airs: airingOf(t.AirsAt, t.DueOn), Parts: stepsOf(going(parts[t.ID])), Lists: bare(lists[t.ID]), Custom: custom[t.ID],
		}}
		if next.Minutes == 0 {
			next.Minutes = sumOf(going(parts[t.ID]))
		}
		if next.Work.Flow, err = all.keepFlow(ctx, tx, t, going(parts[t.ID]), values.Get("people") != ""); err != nil {
			return err
		}
		if next.Work.Flow != nil {
			next.Work.Parts = nil
		}
		if len(t.People) > 0 && values.Get("people") != "" {
			if next.Person = t.People[0]; next.Person == p.LeadID {
				next.Person = theLead
			}
		}
		made.Tasks = append(made.Tasks, next)
	}
	if made.Checks, err = all.checksOf(ctx, tx, kind, made.Name, own[id]); err != nil {
		return err
	}

	return all.put(ctx, tx, made)
}

func (s stage) dates() []string { return []string{s.StartsOn, s.DueOn} }
func (t task) dates() []string  { return []string{t.StartsOn, t.DueOn} }

func datesOf[T interface{ dates() []string }](all []T) (dates []string) {
	for _, one := range all {
		dates = append(dates, one.dates()...)
	}

	return dates
}

// keepChecklist saves a checklist of a record as a template.
func keepChecklist(ctx context.Context, tx sdk.Tx, of owner, on string, values sdk.Values) error {
	known, err := checklistsOf(ctx, tx, of.column, of.id)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(known[of.id], func(one sdk.Checklist) bool { return one.ID == values.Get("list") })
	if at < 0 {
		return sdk.ErrNotFound
	}
	lists := bare(known[of.id][at : at+1])
	if len(lists) == 0 {
		return &sdk.FieldError{Field: "name", Key: "projects.errors.template_empty"}
	}
	all, err := lockLibrary(ctx, tx)
	if err != nil {
		return err
	}

	return all.put(ctx, tx, template{ID: sdk.NewID(), Kind: checklistKind, Name: values.Get("name"), content: content{Items: lists[0].Items, On: []string{on}}})
}

// checklistFrom adds a checklist to a record that the caller has locked.
func checklistFrom(ctx context.Context, tx sdk.Tx, of owner, values sdk.Values) error {
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return err
	}
	lists := all.lists([]string{values.Get(sdk.TemplateField)})
	if len(lists) == 0 {
		return &sdk.FieldError{Field: "list", Key: "projects.errors.template_gone"}
	}
	var has, items int
	if err := tx.QueryRow(ctx, `
		SELECT count(DISTINCT c.id), count(i.id) FROM mod_projects.checklists c
		LEFT JOIN mod_projects.checklist_items i ON i.checklist_id = c.id WHERE c.`+of.column+` = $1`, of.id).Scan(&has, &items); err != nil {
		return err
	}
	if has >= maxLists || items+len(lists[0].Items) > maxItems {
		return sdk.ErrChecklist
	}
	if err := addChecklists(ctx, tx, of, lists); err != nil {
		return err
	}

	return log(ctx, tx, of, string(sdk.ListAdd), map[string]string{"name": lists[0].Name})
}

// shelve offers the templates of checklists in a panel.
func shelve(ctx context.Context, tx sdk.Tx, on string, panel *sdk.Panel) error {
	panel.Keeps = tx.Can(configure)
	if panel.Add == "" {
		return nil
	}
	all, err := libraryOf(ctx, tx)
	for _, t := range all.of(checklistKind) {
		if slices.Contains(t.On, on) {
			panel.Templates = append(panel.Templates, sdk.Template{ID: t.ID, Name: t.Name, Details: all.details(t)})
		}
	}

	return err
}

// templateActions are those of a kind of record. locked finds it for whoever may change its checklists.
func templateActions(on string, keep func(context.Context, sdk.Tx, string, sdk.Values) error, seen, locked func(context.Context, sdk.Tx, string) error) []sdk.Action {
	of := func(id string) owner {
		if on == taskKind {
			return ofTask(id)
		}

		return ofProject(id)
	}

	return []sdk.Action{
		{Name: sdk.TemplateKeep, Permission: configure, Run: keep},
		{Name: sdk.ChecklistKeep, Permission: configure, Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
			if err := seen(ctx, tx, id); err != nil {
				return err
			}

			return keepChecklist(ctx, tx, of(id), on, values)
		}},
		{Name: sdk.ChecklistFrom, Quiet: true, Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
			if err := locked(ctx, tx, id); err != nil {
				return err
			}

			return checklistFrom(ctx, tx, of(id), values)
		}},
	}
}
