package projects

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

func form(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	p := project{Status: "planned", StartsOn: today, LeadID: tx.Person().MembershipID, Team: []string{tx.Person().MembershipID}, Tabs: tabs}
	if target.Operation != sdk.Create {
		if p, err = find(ctx, tx, target.ID); err != nil {
			return nil, err
		}
	}
	var chooser *sdk.Field
	var planned []string
	if target.Operation == sdk.Create {
		if chooser, planned, err = growProject(ctx, tx, &p, target.With); err != nil {
			return nil, err
		}
	}
	if p.ClientID == "" && target.Operation == sdk.Create {
		p.ClientID = target.With["client"]
	}
	started := today
	known, err := lookUp(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	if target.Operation == sdk.Copy {
		if p.Name, err = copyName(tx, "projects.project.copy_name", p.Name); err != nil {
			return nil, err
		}
		p.Status = "planned"
		started = p.StartsOn
		p.StartsOn, p.DueOn = moved(p.StartsOn, p.DueOn, today)
	}

	clients, err := clientOptions(ctx, tx, known.clients[p.ClientID])
	if err != nil {
		return nil, err
	}
	leads, team, err := peopleOptions(ctx, tx, p, known.people, target.Operation)
	if err != nil {
		return nil, err
	}
	tags, names, err := tagOptions(ctx, tx, kind, p.ID)
	if err != nil {
		return nil, err
	}

	fields := []sdk.Field{
		{Name: "name", Kind: sdk.FieldText, Label: "projects.project.name", Required: true, Max: maxName, Value: []string{p.Name}},
		{Name: "client", Kind: sdk.FieldSelect, Label: "projects.project.client", Options: clients, Value: []string{p.ClientID}, Half: true},
		{Name: "status", Kind: sdk.FieldSelect, Label: "projects.project.status", Options: statusOptions(), Value: []string{p.Status}, Half: true},
		{Name: "start", Kind: sdk.FieldDate, Label: "projects.project.start", Value: []string{p.StartsOn}, Half: true},
		{Name: "due", Kind: sdk.FieldDate, Label: "projects.project.due", Hint: "projects.project.due_help", Value: []string{p.DueOn}, Half: true},
		{Name: "lead", Kind: sdk.FieldSelect, Label: "projects.project.lead", Options: leads, Value: []string{p.LeadID}, Half: true},
		{Name: "team", Kind: sdk.FieldPeople, Label: "projects.project.team", Options: team, Value: p.Team, Leader: "lead", Half: true},
		{Name: "hours", Kind: sdk.FieldHours, Label: "projects.project.hours", Value: []string{hours(p.Minutes)}, Half: true},
		{Name: "tags", Kind: sdk.FieldTags, Label: "projects.project.tags", Options: tags, Value: names, Half: true},
		{Name: "description", Kind: sdk.FieldRich, Label: "projects.project.about", Value: []string{p.Description}},
		sdk.CustomFields(kind, p.custom),
	}
	if chooser != nil {
		fields = slices.Insert(fields, 0, *chooser)
	}
	for i := range fields {
		fields[i].Section = "projects.project.one"
	}
	if target.Operation != sdk.Edit {
		first, err := firstTasks(ctx, tx, p, target, daysBetween(cmp.Or(started, today), today))
		if err != nil {
			return nil, err
		}
		first.Value = append(first.Value, planned...)
		fields = append(fields, first)
	}

	return append(fields, settings(p)...), nil
}

// settings are what the team of the project sees.
func settings(p project) []sdk.Field {
	const section = "projects.settings.title"
	check := func(on bool) []string {
		if on {
			return []string{"1"}
		}

		return nil
	}
	var fields []sdk.Field
	for _, tab := range tabs {
		field := sdk.Field{
			Name: "tab_" + tab, Kind: sdk.FieldCheck, Label: "projects.tabs." + tab, Value: check(p.has(tab)),
			Section: section, Group: "projects.settings.tabs", Half: true,
		}
		if tab == "tasks" {
			field.Hint = "projects.settings.tasks_help"
		}
		fields = append(fields, field)
	}

	return append(fields, sdk.Field{
		Name: "hides_tasks", Kind: sdk.FieldCheck, Label: "projects.settings.hides_tasks", Hint: "projects.settings.hides_tasks_help",
		Value: check(p.HidesTasks), Section: section, Group: "projects.settings.general",
	})
}

const maxFirstTasks = 300

// firstTasks creates tasks together with the project. A copy starts with those of the original, as many
// days later as the project.
func firstTasks(ctx context.Context, tx sdk.Tx, p project, target sdk.Target, days int) (sdk.Field, error) {
	people, err := tx.Team(ctx)
	if err != nil {
		return sdk.Field{}, err
	}
	doers := []sdk.Option{{Label: "projects.first_tasks.nobody"}}
	for _, person := range people {
		doers = append(doers, sdk.Option{Value: person.ID, Text: person.Name})
	}
	field := sdk.Field{
		Name: "tasks", Kind: sdk.FieldRows, Label: "projects.first_tasks.add", Hint: "projects.first_tasks.help", Section: "projects.tabs.tasks", Max: maxFirstTasks,
		Columns: []sdk.Field{
			{Name: "title", Kind: sdk.FieldText, Label: "projects.task.name", Max: maxName},
			{Name: "person", Kind: sdk.FieldSelect, Label: "projects.task.person", Options: doers, Within: "team"},
			{Name: "due", Kind: sdk.FieldDate, Label: "projects.project.due"},
			{Name: "from", Kind: sdk.FieldHidden, Max: 36},
		},
		Value: []string{},
	}
	if target.Operation != sdk.Copy {
		return field, nil
	}
	rows, err := tx.Query(ctx, selectTasks+` WHERE t.project_id = $1 AND t.parent_id IS NULL AND `+deliverable+` ORDER BY t.id LIMIT $2`, target.ID, maxFirstTasks)
	all, err := sdk.Collect(rows, err, scanTask)
	for _, t := range all {
		person := ""
		if len(t.People) > 0 && slices.ContainsFunc(doers, func(one sdk.Option) bool { return one.Value == t.People[0] }) {
			person = t.People[0]
		}
		field.Value = append(field.Value, sdk.EncodeRow(t.Title, person, later(t.DueOn, days), t.ID))
	}

	return field, err
}

// createFirstTasks saves the rows of firstTasks. days is how much later than the original a copy starts, and
// stages has those of the copy by those of the original.
func createFirstTasks(ctx context.Context, tx sdk.Tx, p project, original string, rows [][]string, days int, stages map[string]string) error {
	for _, row := range rows {
		title, person, due, from := row[0], row[1], row[2], row[3]
		if title == "" {
			continue
		}
		t := task{Title: title, ProjectID: p.ID, Status: todo, Priority: "normal", DueOn: due}
		if person != "" {
			t.People = []string{person}
		}
		if from == "" || original == "" {
			if err := insertTask(ctx, tx, &t, nil); err != nil {
				return err
			}
			continue
		}
		if !sdk.IsID(from) {
			return sdk.ErrNotFound
		}
		old, err := findTask(ctx, tx, from)
		if err != nil {
			return err
		}
		if old.ProjectID != original || old.ParentID != "" {
			return sdk.ErrNotFound
		}
		// The others who do it stay, unless the person chose someone else.
		if len(old.People) > 0 && (person == old.People[0] || person == "" && !slices.Contains(p.Team, old.People[0])) {
			t.People = old.People
		}
		t.StageID = stages[old.StageID]
		t.Description, t.Priority, t.Minutes, t.Followers, t.Everyone = old.Description, old.Priority, old.Minutes, old.Followers, old.Everyone
		t.Pieces, t.AirsAt = old.Pieces, laterMoment(old.AirsAt, days)
		t.FlowID, t.Flow, t.Dated = old.FlowID, old.Flow, old.Dated
		if old.DueOn != "" && due != "" { // It keeps its distance from the date that the person chose.
			t.AirsAt = laterMoment(old.AirsAt, daysBetween(old.DueOn, due))
		}
		if t.StartsOn = later(old.StartsOn, days); t.DueOn != "" && t.StartsOn > t.DueOn {
			t.StartsOn = t.DueOn
		}
		if t.ID, err = again(ctx, tx, from, t); err != nil {
			return err
		}
		if _, err := copyParts(ctx, tx, from, t, days); err != nil {
			return err
		}
	}

	return nil
}

func later(date string, days int) string {
	if date == "" {
		return ""
	}
	day, _ := time.Parse(time.DateOnly, date) // It comes from the database.

	return day.AddDate(0, 0, days).Format(time.DateOnly)
}

// copyName fits "Copy of ..." in a name.
func copyName(tx sdk.Tx, key, name string) (string, error) {
	copied, err := tx.Text(key, map[string]any{"name": name})
	if runes := []rune(copied); len(runes) > maxName {
		copied = string(runes[:maxName])
	}

	return copied, err
}

// tagOptions has the tags of the agency, and the names of those of a record.
func tagOptions(ctx context.Context, tx sdk.Tx, kind, id string) (options []sdk.Option, names []string, err error) {
	all, err := tx.Tags(ctx)
	if err != nil {
		return nil, nil, err
	}
	options, names = []sdk.Option{}, []string{}
	for _, tag := range all {
		options = append(options, sdk.Option{Value: tag.Name, Text: tag.Name, Color: tag.Color})
	}
	if id == "" {
		return options, names, nil
	}
	mine, err := tx.TagsOf(ctx, kind, id)

	return options, append(names, tagNames(mine[id])...), err
}

func personOption(person sdk.Person) sdk.Option {
	option := sdk.Option{Value: person.ID, Text: person.Name, Detail: person.RoleName}
	if !person.Active {
		option.Hint = "projects.project.left"
	}

	return option
}

const maxName = 160

// clientOptions has the clients of the person, and the current one, which someone who came through the
// team of the project may not see.
func clientOptions(ctx context.Context, tx sdk.Tx, current sdk.Client) ([]sdk.Option, error) {
	mine, err := tx.Clients(ctx)
	options := []sdk.Option{{Label: "projects.project.internal"}}
	if current.ID != "" && !slices.ContainsFunc(mine, func(c sdk.Client) bool { return c.ID == current.ID }) {
		mine = append(mine, current)
	}
	for _, c := range mine {
		options = append(options, sdk.Option{Value: c.ID, Text: c.Name})
	}

	return options, err
}

// peopleOptions has who can work now and, while editing, also who is in the project but left the agency.
func peopleOptions(ctx context.Context, tx sdk.Tx, p project, known map[string]sdk.Person, operation sdk.Operation) (leads, team []sdk.Option, err error) {
	people, err := tx.Team(ctx)
	if err != nil {
		return nil, nil, err
	}
	if operation == sdk.Edit {
		for _, id := range p.Team {
			if person, ok := known[id]; ok && !person.Active {
				people = append(people, person)
			}
		}
	}
	for _, person := range people {
		if person.Active || person.ID == p.LeadID {
			leads = append(leads, sdk.Option{Value: person.ID, Text: person.Name})
		}
		team = append(team, personOption(person))
	}

	return leads, team, nil
}

// moved makes a copy start today and last as long as the original.
func moved(start, due, today string) (string, string) {
	if due == "" {
		return today, ""
	}
	if start == "" {
		return today, ""
	}
	day, _ := time.Parse(time.DateOnly, today)

	return today, day.AddDate(0, 0, daysBetween(start, due)).Format(time.DateOnly)
}

func save(ctx context.Context, tx sdk.Tx, target sdk.Target, values sdk.Values) (string, error) {
	p := project{
		Name: values.Get("name"), ClientID: values.Get("client"), Status: values.Get("status"), StartsOn: values.Get("start"),
		DueOn: values.Get("due"), LeadID: values.Get("lead"), Description: values.Get("description"), Team: values["team"],
	}
	if p.StartsOn != "" && p.DueOn != "" && p.DueOn < p.StartsOn {
		return "", &sdk.FieldError{Field: "due", Key: "projects.errors.due_before_start"}
	}
	p.Minutes, _ = strconv.ParseInt(values.Get("hours"), 10, 64)

	for _, tab := range tabs {
		if values.Get("tab_"+tab) != "" {
			p.Tabs = append(p.Tabs, tab)
		}
	}
	p.HidesTasks = values.Get("hides_tasks") != ""

	if target.Operation == sdk.Edit {
		p.ID = target.ID

		return p.ID, update(ctx, tx, p, values["tags"])
	}
	p.ID = sdk.NewID()

	return p.ID, insert(ctx, tx, p, target, values)
}

func insert(ctx context.Context, tx sdk.Tx, p project, target sdk.Target, values sdk.Values) error {
	who := tx.Person()
	// Whoever does not see every project works on those that they create, or could not open them.
	if who.DataScope != sdk.DataScopeAll && who.DataScope != sdk.DataScopeOwnOnly && !slices.Contains(p.Team, who.MembershipID) {
		p.Team = append(p.Team, who.MembershipID)
	}
	action, details, days := "created", map[string]string(nil), 0
	var lists []sdk.Checklist
	if target.Operation == sdk.Copy {
		original, err := find(ctx, tx, target.ID)
		if err != nil {
			return err
		}
		today, err := tx.Today(ctx)
		if err != nil {
			return err
		}
		if original.StartsOn != "" {
			days = daysBetween(original.StartsOn, cmp.Or(p.StartsOn, today))
		}
		known, err := checklistsOf(ctx, tx, "project_id", target.ID)
		if err != nil {
			return err
		}
		if err := tx.CopyRate(ctx, kind, target.ID, p.ID); err != nil {
			return err
		}
		action, details, lists = "copied", map[string]string{"code": original.Code}, known[target.ID]
	}
	code, err := tx.NextCode(ctx, kind, "PRJ")
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.projects (id, tenant_id, code, name, description, client_id, status, starts_on, due_on,
			estimated_minutes, lead_id, team, tabs, hides_tasks, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::uuid, $7, NULLIF($8, '')::date, NULLIF($9, '')::date, $10, $11, $12::uuid[], $13::text[], $14, $15, $15)`,
		p.ID, who.TenantID, code, p.Name, p.Description, p.ClientID, p.Status, p.StartsOn, p.DueOn, p.Minutes, p.LeadID, p.Team,
		list(p.Tabs), p.HidesTasks, who.UserID); err != nil {
		return err
	}

	if err := publishAll(ctx, tx, kind, sdk.TopicCreated, p.ID); err != nil {
		return err
	}
	if err := log(ctx, tx, ofProject(p.ID), action, details); err != nil {
		return err
	}
	if err := tx.SetTags(ctx, kind, p.ID, values["tags"]); err != nil {
		return err
	}
	if err := addChecklists(ctx, tx, ofProject(p.ID), lists); err != nil {
		return err
	}

	stages := map[string]string{}
	if target.Operation == sdk.Copy {
		if stages, err = copyStages(ctx, tx, target.ID, p.ID, days); err != nil {
			return err
		}
	}

	tellTeam(tx, p.ID, nil, p.Team)

	if id := values.Get(sdk.TemplateField); id != "" && target.Operation == sdk.Create {
		return plantProject(ctx, tx, p, id, values.Rows("tasks"), sdk.OrderPart{})
	}

	return createFirstTasks(ctx, tx, p, target.ID, values.Rows("tasks"), days, stages)
}

func update(ctx context.Context, tx sdk.Tx, p project, tags []string) error {
	before, err := lock(ctx, tx, p.ID)
	if err != nil {
		return err
	}
	had, err := tx.TagsOf(ctx, kind, p.ID)
	if err != nil {
		return err
	}
	var all changes
	all.add("name", before.Name, p.Name)
	all.add("description", before.Description, p.Description)
	all.add("client", before.ClientID, p.ClientID)
	all.add("status", before.Status, p.Status)
	all.add("start", before.StartsOn, p.StartsOn)
	all.add("due", before.DueOn, p.DueOn)
	all.add("hours", strconv.FormatInt(before.Minutes, 10), strconv.FormatInt(p.Minutes, 10))
	all.add("lead", before.LeadID, p.LeadID)
	all.addSet("team", before.Team, p.Team)
	all.addTags(had[p.ID], tags)
	all.addSet("settings", before.shown(), p.shown())
	// The records go first, because the person may leave the project with this change.
	if err := all.log(ctx, tx, ofProject(p.ID)); err != nil {
		return err
	}
	if err := tx.SetTags(ctx, kind, p.ID, tags); err != nil {
		return err
	}
	if err := sayWhoLeft(ctx, tx, p.ID, p.Team, "projects.project.saved_alone"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE mod_projects.projects SET name = $2, description = $3, client_id = NULLIF($4, '')::uuid, status = $5,
			shown_to = CASE WHEN client_id::text IS NOT DISTINCT FROM NULLIF($4, '') THEN shown_to END,
			starts_on = NULLIF($6, '')::date, due_on = NULLIF($7, '')::date, estimated_minutes = $8, lead_id = $9, team = $10::uuid[],
			tabs = $11::text[], hides_tasks = $12, updated_at = NOW(), updated_by = $13
		WHERE id = $1`,
		p.ID, p.Name, p.Description, p.ClientID, p.Status, p.StartsOn, p.DueOn, p.Minutes, p.LeadID, p.Team,
		list(p.Tabs), p.HidesTasks, tx.Person().UserID)
	if err != nil {
		return stay(err, "team")
	}
	if p.ClientID != before.ClientID { // Nobody showed anything of it to the new one.
		if _, err := tx.Exec(ctx, `UPDATE mod_projects.tasks SET shown_to = NULL WHERE project_id = $1 AND shown_to IS NOT NULL`, p.ID); err != nil {
			return err
		}
	}
	tellTeam(tx, p.ID, before.Team, p.Team)
	if p.DueOn != before.DueOn {
		if err := tx.DueChanged(ctx, kind, p.ID, p.DueOn); err != nil {
			return err
		}
	}
	if p.Name != before.Name {
		if err := renameNext(ctx, tx, ofProject(p.ID), before.Name, p.Name); err != nil {
			return err
		}
	}
	if p.Status == "done" && before.Status != "done" {
		return bearNow(ctx, tx, ofProject(p.ID), true)
	}
	_, err = offerRepeat(ctx, tx, ofProject(p.ID), p.Name, before.StartsOn, p.StartsOn)

	return err
}

// shown lists the settings of the project for its history.
func (p project) shown() []string {
	if p.HidesTasks {
		return append(slices.Clone(p.Tabs), "hides_tasks")
	}

	return p.Tabs
}

// stay explains why someone cannot take themselves out of the only thing that shows them the project.
func stay(err error, field string) error {
	if errors.Is(err, sdk.ErrOutOfScope) {
		return &sdk.FieldError{Field: field, Key: "projects.errors.stay"}
	}

	return err
}

func stayInTask(err error) error {
	if errors.Is(err, sdk.ErrOutOfScope) {
		return &sdk.FieldError{Field: "people", Key: "projects.errors.stay_in_task"}
	}

	return err
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

func split(list string) []string {
	if list == "" {
		return nil
	}

	return strings.Split(list, ",")
}

func byName(clients map[string]sdk.Client) []sdk.Client {
	return slices.SortedFunc(maps.Values(clients), func(a, b sdk.Client) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}
