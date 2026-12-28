package projects

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	checklistKind    = "checklist"
	flowKind         = "flow"
	maxTemplates     = 500
	maxTemplateName  = 80
	maxTemplateItems = 200
	// theLead stands for whoever leads the project that starts with a template.
	theLead = "lead"
)

// template is a row of mod_projects.templates.
type template struct {
	ID, Kind, Name, About string
	// Version is when someone last changed it.
	Version string
	content
	calendar sdk.WorkCalendar
}

// content has what each kind needs. The rest is empty.
type content struct {
	// Of a checklist.
	Items []sdk.ChecklistItem `json:"items,omitempty"`
	On    []string            `json:"on,omitempty"`
	// Of a task. Days is how many it takes.
	Person  string `json:"person,omitempty"`
	Minutes int64  `json:"minutes,omitempty"`
	Days    int    `json:"days,omitempty"`
	work
	// Of a task and of a project: the IDs of templates of checklists.
	Checks []string `json:"checks,omitempty"`
	// Of a project.
	Weekend bool            `json:"weekend,omitempty"`
	Stages  []sdk.PlanStage `json:"stages,omitempty"`
	Tasks   []line          `json:"tasks,omitempty"`
	// Of a workflow.
	Dated bool           `json:"dated,omitempty"`
	Steps []sdk.FlowStep `json:"steps,omitempty"`
}

// work is what a task needs besides its name, its person, and its time.
type work struct {
	Description string  `json:"description,omitempty"`
	Priority    string  `json:"priority,omitempty"`
	Pieces      []piece `json:"pieces,omitempty"`
	Airs        *airing `json:"airs,omitempty"`
	// Parts are the subtasks, for a task without a workflow.
	Parts []step          `json:"parts,omitempty"`
	Lists []sdk.Checklist `json:"lists,omitempty"`
	Flow  *flowChoice     `json:"flow,omitempty"`
	// Custom are the custom fields, as [sdk.Tx.FieldsOf] returns them.
	Custom string `json:"custom,omitempty"`
	// flow is what Flow is today: only [library.workOf] fills it in.
	flow *workflow
}

// flowChoice is the workflow of a task. Steps are there only when the template changed them, and then it no longer
// follows the original.
type flowChoice struct {
	ID    string         `json:"id"`
	Steps []sdk.FlowStep `json:"steps,omitempty"`
}

// airing is when the work goes live, counted from the due date.
type airing struct {
	Days int    `json:"days"`
	Time string `json:"time"`
}

// step is a subtask.
type step struct {
	Title   string `json:"title"`
	Minutes int64  `json:"minutes,omitempty"`
}

// line is a task of the template of a project. Without a template of its own, it may have work that came from the
// project that someone saved.
type line struct {
	sdk.PlanTask
	Work *work `json:"work,omitempty"`
}

// library has the templates of the agency, by name.
type library []template

func libraryOf(ctx context.Context, tx sdk.Tx) (library, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, kind, name, about, content::text, updated_at::text FROM mod_projects.templates
		WHERE tenant_id = core.rls_tenant_id() ORDER BY LOWER(name), id`)

	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, t *template) error {
		var raw string
		if err := row.Scan(&t.ID, &t.Kind, &t.Name, &t.About, &raw, &t.Version); err != nil {
			return err
		}

		return json.Unmarshal([]byte(raw), &t.content)
	})
	if err != nil {
		return nil, err
	}
	calendar, err := tx.Calendar(ctx)
	for i := range all {
		all[i].calendar = calendar
	}

	return all, err
}

func (l library) of(kind string) (all []template) {
	for _, t := range l {
		if t.Kind == kind {
			all = append(all, t)
		}
	}

	return all
}

// find returns the template of a kind, or nil.
func (l library) find(kind, id string) *template {
	at := slices.IndexFunc(l, func(t template) bool { return t.Kind == kind && t.ID == id })
	if at < 0 {
		return nil
	}

	return &l[at]
}

// lists are the checklists of some templates, with nothing done.
func (l library) lists(ids []string) (lists []sdk.Checklist) {
	for _, id := range ids {
		if t := l.find(checklistKind, id); t != nil {
			lists = append(lists, sdk.Checklist{ID: sdk.NewID(), Name: t.Name, Items: t.Items})
		}
	}

	return lists
}

// workOf is what a task of a project gets, with all its checklists, and how many days it takes, if anyone said.
func (l library) workOf(one line) (w work, days int) {
	if t := l.find(taskKind, one.Template); t != nil {
		w = t.work
		w.Description, w.Lists, w.flow = t.About, l.lists(t.Checks), l.follow(t.Flow)

		return w, w.lasts(t.Days)
	}
	if one.Work != nil {
		w = *one.Work
		w.flow = l.follow(w.Flow)
	}

	return w, w.lasts(0)
}

// lasts is how many days a task with this work takes. A workflow counts its own, with the days without work of each
// week between them.
func (w work) lasts(days int) int {
	if w.flow != nil && w.flow.Dated {
		week := w.flow.calendar.WeekDays()

		return (w.flow.days()*7 + week - 1) / week
	}

	return days
}

// users are the names of the templates that have another one inside.
func (l library) users(id string) (names []string) {
	for _, t := range l {
		if slices.Contains(t.Checks, id) || t.Flow != nil && t.Flow.ID == id || slices.ContainsFunc(t.Tasks, func(one line) bool {
			return one.Template == id || one.Work != nil && one.Work.Flow != nil && one.Work.Flow.ID == id
		}) {
			names = append(names, t.Name)
		}
	}

	return names
}

func counted(key string, count int) sdk.Notice {
	return sdk.Notice{Key: "projects.template." + key, Values: map[string]any{"count": count}}
}

// some leaves out what there is none of.
func some(notices ...sdk.Notice) (all []sdk.Notice) {
	for _, n := range notices {
		if n.Values["count"] != 0 {
			all = append(all, n)
		}
	}

	return all
}

func (w work) details() []sdk.Notice {
	steps := counted("steps", 0)
	if w.flow != nil {
		steps = counted("steps", len(w.flow.Steps))
		steps.Values["name"] = w.flow.Name
	}

	return some(counted("pieces", totalOf(w.Pieces)), counted("parts", len(w.Parts)), steps, counted("checklists", len(w.Lists)))
}

func (l library) details(t template) []sdk.Notice {
	switch t.Kind {
	case kind:
		return some(counted("stages", len(t.Stages)), counted("tasks", len(t.Tasks)), counted("days", t.length()))
	case taskKind:
		w := t.work
		w.Lists, w.flow = l.lists(t.Checks), l.follow(t.Flow)
		all := some(counted("due", t.daysOf(w.flow)))
		if minutes := t.minutesOf(w.flow); minutes > 0 {
			all = slices.Insert(all, 0, hoursNotice(minutes))
		}
		all = append(all, w.details()...)
		if w.flow != nil && len(t.Flow.Steps) > 0 {
			all = append(all, sdk.Notice{Key: "projects.template.flow_changed"})
		}

		return all
	case flowKind:
		w := workflow{Dated: t.Dated, Steps: t.Steps}
		all := []sdk.Notice{counted("steps_count", len(t.Steps)), hoursNotice(w.minutes())}
		if !t.Dated {
			return append(all, sdk.Notice{Key: "projects.template.undated"})
		}

		return append(all, counted("workdays", w.days()))
	}

	return some(counted("items", len(t.Items)))
}

func hoursNotice(minutes int64) sdk.Notice {
	return sdk.Notice{Key: "projects.template.hours", Values: map[string]any{"hours": asHours(minutes)}}
}

func (w workflow) days() (sum int) {
	for _, s := range w.Steps {
		sum += s.Days
	}

	return sum
}

// daysOf is how many days the task takes, or 0 when its workflow counts them.
func (t template) daysOf(w *workflow) int {
	if w != nil && w.Dated {
		return 0
	}

	return t.Days
}

func (t template) minutesOf(w *workflow) int64 {
	if w != nil {
		return w.minutes()
	}

	return t.Minutes
}

// length is how many days the project takes.
func (t template) length() (days int) {
	for _, s := range t.Stages {
		days = max(days, s.To)
	}
	for _, one := range t.Tasks {
		days = max(days, one.Due)
	}

	return days
}

func templates() *sdk.Library {
	return &sdk.Library{
		Icon: sdk.IconTemplate, Permission: configure,
		Shelves: []sdk.Shelf{
			{Name: "projects", Icon: sdk.IconFolder, Kind: kind},
			{Name: "tasks", Icon: sdk.IconTasks, Kind: taskKind},
			{Name: "flows", Icon: sdk.IconFlow},
			{Name: "checklists", Icon: sdk.IconChecklist},
		},
		List: listTemplates, Form: templateForm, Save: saveTemplate, Copy: copyTemplate, Delete: deleteTemplate,
	}
}

func kindOf(shelf string) string { return strings.TrimSuffix(shelf, "s") }

func listTemplates(ctx context.Context, tx sdk.Tx, shelf string) ([]sdk.Template, error) {
	all, err := libraryOf(ctx, tx)
	list := []sdk.Template{}
	for _, t := range all.of(kindOf(shelf)) {
		one := sdk.Template{ID: t.ID, Name: t.Name, Details: all.details(t), Users: all.users(t.ID)}
		for _, s := range t.Stages {
			one.Colors = append(one.Colors, s.Color)
		}
		list = append(list, one)
	}

	return list, err
}

// lockLibrary makes the changes to the templates of an agency wait for each other.
func lockLibrary(ctx context.Context, tx sdk.Tx) (library, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mod_projects.templates:' || core.rls_tenant_id()::text, 0))`); err != nil {
		return nil, err
	}

	return libraryOf(ctx, tx)
}

// put saves a template, new or not.
func (l library) put(ctx context.Context, tx sdk.Tx, t template) error {
	if name := strings.Join(strings.Fields(t.Name), " "); name == "" || utf8.RuneCountInString(name) > maxTemplateName {
		return &sdk.FieldError{Field: "name", Key: "projects.errors.template_name"}
	} else {
		t.Name = name
	}
	if slices.ContainsFunc(l, func(other template) bool {
		return other.Kind == t.Kind && other.ID != t.ID && strings.EqualFold(other.Name, t.Name)
	}) {
		return &sdk.FieldError{Field: "name", Key: "projects.errors.template_name_taken"}
	}
	if len(l) >= maxTemplates && l.find(t.Kind, t.ID) == nil {
		return &sdk.FieldError{Field: "name", Key: "projects.errors.too_many_templates"}
	}
	if err := takeChannels(ctx, tx, t.Pieces); err != nil {
		return err
	}
	raw, err := json.Marshal(t.content)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO mod_projects.templates (id, tenant_id, kind, name, about, content, updated_by) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, about = EXCLUDED.about, content = EXCLUDED.content,
			updated_at = clock_timestamp(), updated_by = EXCLUDED.updated_by`,
		t.ID, tx.Person().TenantID, t.Kind, t.Name, t.About, string(raw), tx.Person().UserID)

	return err
}

// free returns a name that no other template of the kind has.
func (l library) free(kind, name string) string {
	name = cut(strings.Join(strings.Fields(name), " "), maxTemplateName)
	taken := func(name string) bool {
		return slices.ContainsFunc(l, func(t template) bool { return t.Kind == kind && strings.EqualFold(t.Name, name) })
	}
	next := name
	for n := 2; taken(next); n++ {
		suffix := " (" + strconv.Itoa(n) + ")"
		next = cut(name, maxTemplateName-len(suffix)) + suffix
	}

	return next
}

func cut(text string, longest int) string {
	if runes := []rune(text); len(runes) > longest {
		return strings.TrimSpace(string(runes[:longest]))
	}

	return text
}

func copyTemplate(ctx context.Context, tx sdk.Tx, shelf, id string) (string, error) {
	all, err := lockLibrary(ctx, tx)
	if err != nil {
		return "", err
	}
	original := all.find(kindOf(shelf), id)
	if original == nil {
		return "", sdk.ErrNotFound
	}
	t := *original
	name, err := tx.Text("projects.template.copy_name", map[string]any{"name": t.Name})
	if err != nil {
		return "", err
	}
	t.ID, t.Name = sdk.NewID(), all.free(t.Kind, name)

	return t.Name, all.put(ctx, tx, t)
}

func deleteTemplate(ctx context.Context, tx sdk.Tx, shelf, id string) (name string, err error) {
	// Without the lock, someone who is saving it would bring it back.
	if _, err := lockLibrary(ctx, tx); err != nil {
		return "", err
	}

	return name, tx.QueryRow(ctx, `
		DELETE FROM mod_projects.templates WHERE tenant_id = core.rls_tenant_id() AND kind = $1 AND id = $2 RETURNING name`, kindOf(shelf), id).Scan(&name)
}

func templateForm(ctx context.Context, tx sdk.Tx, shelf, id string) (string, []sdk.Field, error) {
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return "", nil, err
	}
	t := template{Kind: kindOf(shelf), content: content{On: []string{taskKind}, Days: 3, Dated: true, work: work{Priority: "normal"}, Weekend: true}}
	if id != "" {
		known := all.find(t.Kind, id)
		if known == nil {
			return "", nil, sdk.ErrNotFound
		}
		t = *known
	}
	about := sdk.Field{Name: "about", Kind: sdk.FieldTextArea, Label: "projects.template.about", Max: 500, Value: []string{t.About}}
	if t.Kind == taskKind {
		about.Kind, about.Label, about.Max = sdk.FieldRich, "projects.project.about", 0
	}
	fields := []sdk.Field{
		{Name: "name", Kind: sdk.FieldText, Label: "projects.template.name", Required: true, Max: maxTemplateName, Value: []string{t.Name}},
		about, {Name: "version", Kind: sdk.FieldHidden, Max: 60, Value: []string{t.Version}},
	}
	for i := range fields {
		fields[i].Section = "projects.template.one"
	}
	var more []sdk.Field
	switch t.Kind {
	case checklistKind:
		more = checklistFields(t)
	case flowKind:
		more, err = flowFields(ctx, tx, t)
	case taskKind:
		more, err = taskFields(ctx, tx, all, t)
		more = append(more, sdk.CustomFields(taskKind, t.Custom))
	default:
		more, err = projectFields(ctx, tx, all, t)
		more = append(more, sdk.CustomFields(kind, t.Custom))
	}

	return t.Name, append(fields, more...), err
}

func checklistFields(t template) []sdk.Field {
	items := []string{}
	for _, item := range t.Items {
		items = append(items, sdk.EncodeRow(item.Text, item.About))
	}

	return []sdk.Field{
		{
			Name: "items", Kind: sdk.FieldRows, Label: "projects.template.item_add", Hint: "projects.template.items_help", Section: "projects.template.items_title",
			Max: maxTemplateItems, Value: items, Columns: []sdk.Field{
				{Name: "text", Kind: sdk.FieldText, Label: "projects.template.item", Max: 200},
				{Name: "about", Kind: sdk.FieldText, Label: "projects.template.item_about", Max: 2000},
			},
		},
		{
			Name: "on", Kind: sdk.FieldChoices, Label: "projects.template.on", Required: true, Section: "projects.template.on_title", Value: t.On,
			Options: []sdk.Option{{Value: taskKind, Label: "projects.tabs.tasks"}, {Value: kind, Label: "projects.project.title"}},
		},
	}
}

// checksField links templates of checklists.
func (l library) checksField(on string, checks []string, section string) sdk.Field {
	options := []sdk.Option{{Label: "projects.template.check_choose"}}
	for _, t := range l.of(checklistKind) {
		if slices.Contains(t.On, on) || slices.Contains(checks, t.ID) {
			options = append(options, sdk.Option{Value: t.ID, Text: t.Name})
		}
	}
	rows := []string{}
	for _, id := range checks {
		if l.find(checklistKind, id) != nil {
			rows = append(rows, sdk.EncodeRow(id))
		}
	}

	return sdk.Field{
		Name: "checks", Kind: sdk.FieldRows, Label: "projects.template.check_add", Hint: "projects.template.checks_help", Section: section, Max: maxListsOfTemplate, Value: rows,
		Columns: []sdk.Field{{Name: "check", Kind: sdk.FieldSelect, Label: "projects.template.check", Options: options}},
	}
}

const maxListsOfTemplate = 20

// doers are who may do a task, and nobody. Someone who left the agency is not there any more.
func doers(ctx context.Context, tx sdk.Tx) ([]sdk.Option, error) {
	people, err := tx.Team(ctx)
	options := []sdk.Option{{Label: "projects.first_tasks.nobody"}}
	for _, person := range people {
		options = append(options, sdk.Option{Value: person.ID, Text: person.Name})
	}

	return options, err
}

func offered(options []sdk.Option, value string) string {
	if slices.ContainsFunc(options, func(one sdk.Option) bool { return one.Value == value }) {
		return value
	}

	return ""
}

func taskFields(ctx context.Context, tx sdk.Tx, all library, t template) ([]sdk.Field, error) {
	people, err := doers(ctx, tx)
	if err != nil {
		return nil, err
	}
	set, err := channelsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	var ranks []sdk.Option
	for _, priority := range priorities {
		ranks = append(ranks, sdk.Option{Value: priority, Label: "projects.priority." + priority})
	}
	airs, days, at := "", 1, "09:00"
	if t.Airs != nil {
		airs, days, at = "1", t.Airs.Days, t.Airs.Time
	}
	parts := []string{}
	for _, part := range t.Parts {
		parts = append(parts, sdk.EncodeRow(part.Title, hours(part.Minutes)))
	}
	const about, published = "projects.task.one", "projects.template.published"
	pieces := piecesField(set.options(t.Pieces), t.Pieces)
	pieces.Section = published
	when := []string{"1"}
	flow := all.flowField(t.Flow, people, "projects.flow.one")

	fields := []sdk.Field{
		{Name: "person", Kind: sdk.FieldSelect, Label: "projects.task.person", Options: people, Value: []string{offered(people, t.Person)}, Section: about, Half: true},
		{Name: "priority", Kind: sdk.FieldSelect, Label: "projects.task.priority", Options: ranks, Value: []string{t.Priority}, Section: about, Half: true},
		{Name: "hours", Kind: sdk.FieldHours, Label: "projects.project.hours", Value: []string{hours(t.Minutes)}, Section: about, Half: true},
		{Name: "days", Kind: sdk.FieldNumber, Label: "projects.template.days_field", Hint: "projects.template.days_help", Max: 365, Value: []string{strconv.Itoa(t.Days)}, Section: about, Half: true},
		pieces,
		{Name: "airs", Kind: sdk.FieldSelect, Label: "projects.task.airs", Section: published, Value: []string{airs}, Options: []sdk.Option{
			{Label: "projects.template.airs_never"}, {Value: "1", Label: "projects.template.airs_after"},
		}},
		{Name: "airs_days", Kind: sdk.FieldNumber, Label: "projects.template.airs_days", Max: 365, Value: []string{strconv.Itoa(days)}, When: "airs", Is: when, Section: published, Half: true},
		{Name: "airs_time", Kind: sdk.FieldTime, Label: "projects.template.airs_time", Value: []string{at}, When: "airs", Is: when, Section: published, Half: true},
		{
			Name: "parts", Kind: sdk.FieldRows, Label: "projects.template.part_add", Hint: "projects.template.parts_help", Section: "projects.task.parts", Max: maxParts, Value: parts,
			Columns: []sdk.Field{
				{Name: "title", Kind: sdk.FieldText, Label: "projects.task.name", Max: maxName},
				{Name: "hours", Kind: sdk.FieldHours, Label: "projects.template.part_hours"},
			},
		},
		all.checksField(taskKind, t.Checks, "projects.export.checklists"),
	}
	if flow == nil {
		return fields, nil
	}
	undated := []string{""}
	for _, one := range flow.Flows {
		if !one.Dated {
			undated = append(undated, one.ID)
		}
	}
	for i := range fields { // The steps take the place of the hours and the parts, and their dates that of the days.
		switch fields[i].Name {
		case "hours", "parts":
			fields[i].When, fields[i].Is = "flow", []string{""}
		case "days":
			fields[i].When, fields[i].Is = "flow", undated
		}
	}

	return slices.Insert(fields, slices.IndexFunc(fields, func(one sdk.Field) bool { return one.Name == "parts" }), *flow), nil
}

func projectFields(ctx context.Context, tx sdk.Tx, all library, t template) ([]sdk.Field, error) {
	people, err := doers(ctx, tx)
	if err != nil {
		return nil, err
	}
	people = slices.Insert(people, 1, sdk.Option{Value: theLead, Label: "projects.template.lead"})
	weekend := []string{}
	if t.Weekend {
		weekend = []string{"1"}
	}
	plan := sdk.Plan{Stages: t.Stages}
	for _, one := range t.Tasks {
		if all.find(taskKind, one.Template) == nil {
			one.Template = ""
		}
		w, _ := all.workOf(one)
		one.Person, one.Details = offered(people, one.Person), w.details()
		plan.Tasks = append(plan.Tasks, one.PlanTask)
	}
	field := sdk.Field{Name: "plan", Kind: sdk.FieldPlan, Label: "projects.template.plan", Options: people, Value: []string{sdk.EncodePlan(plan)}, Section: "projects.template.plan"}
	for _, one := range all.of(taskKind) {
		w, _ := all.workOf(line{PlanTask: sdk.PlanTask{Template: one.ID}})
		field.Templates = append(field.Templates, sdk.PlanTask{
			Template: one.ID, Title: one.Name, Person: offered(people, one.Person), Minutes: one.minutesOf(w.flow), Details: w.details(),
		})
	}

	return []sdk.Field{
		all.checksField(kind, t.Checks, "projects.export.checklists"),
		{Name: "weekend", Kind: sdk.FieldCheck, Label: "projects.template.weekend", Hint: "projects.template.weekend_help", Value: weekend, Section: "projects.template.dates"},
		field,
	}, nil
}

func saveTemplate(ctx context.Context, tx sdk.Tx, shelf, id string, values sdk.Values) (string, error) {
	all, err := lockLibrary(ctx, tx)
	if err != nil {
		return "", err
	}
	t, before := template{ID: cmp.Or(id, sdk.NewID()), Kind: kindOf(shelf), Name: values.Get("name"), About: values.Get("about")}, template{}
	if id != "" {
		known := all.find(t.Kind, id)
		if known == nil {
			return "", sdk.ErrNotFound
		}
		if before = *known; values.Get("version") != before.Version {
			return "", &sdk.FieldError{Field: "form", Key: "projects.errors.template_changed"}
		}
	}
	t.Custom = values.Get(sdk.CustomFieldsName)
	for _, row := range values.Rows("checks") {
		if row[0] != "" && !slices.Contains(t.Checks, row[0]) {
			t.Checks = append(t.Checks, row[0])
		}
	}
	switch t.Kind {
	case checklistKind:
		for _, row := range values.Rows("items") {
			if row[0] != "" {
				t.Items = append(t.Items, sdk.ChecklistItem{Text: row[0], About: row[1]})
			}
		}
		if len(t.Items) == 0 {
			return "", &sdk.FieldError{Field: "items", Key: "projects.errors.template_empty"}
		}
		t.On = values["on"]
	case flowKind:
		w, err := values.Flow("steps")
		if err != nil {
			return "", err
		}
		t.Dated, t.Steps = w.Dated, w.Steps
	case taskKind:
		t.Person, t.Priority, t.Minutes, t.Days = values.Get("person"), values.Get("priority"), number(values.Get("hours")), int(number(values.Get("days")))
		t.Pieces = piecesOf(values, "pieces")
		if values.Get("airs") != "" {
			t.Airs = &airing{int(number(values.Get("airs_days"))), cmp.Or(values.Get("airs_time"), "09:00")}
		}
		if t.Flow, err = all.chosenFlow(values); err != nil {
			return "", err
		}
		for _, row := range values.Rows("parts") {
			if row[0] != "" {
				t.Parts = append(t.Parts, step{row[0], number(row[1])})
			}
		}
	default:
		plan, err := values.Plan("plan")
		if err != nil {
			return "", err
		}
		t.Weekend, t.Stages = values.Get("weekend") != "", plan.Stages
		for _, one := range plan.Tasks {
			next := line{PlanTask: one}
			// What the screen only counts stays as it was.
			if at := slices.IndexFunc(before.Tasks, func(old line) bool { return old.ID == one.ID }); at >= 0 && one.Template == "" {
				next.Work = before.Tasks[at].Work
			}
			t.Tasks = append(t.Tasks, next)
		}
	}

	return t.Name, all.put(ctx, tx, t)
}
