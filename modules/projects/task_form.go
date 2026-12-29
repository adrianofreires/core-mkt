package projects

import (
	"context"
	"slices"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

func taskForm(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
	editing := target.Operation == sdk.Edit
	t := task{Status: todo, Priority: "normal", People: []string{tx.Person().MembershipID}}
	var err error
	if editing {
		if t, err = findTask(ctx, tx, target.ID); err != nil {
			return nil, err
		}
		if !t.isFor(tx) {
			return nil, sdk.ErrNotFound
		}
	} else {
		if t.StartsOn, err = tx.Today(ctx); err != nil {
			return nil, err
		}
		if id := target.With["project"]; id != "" {
			t.ProjectID = id
			if err := t.keepTeam(ctx, tx); err != nil {
				return nil, err
			}
		}
		if id := target.With["client"]; id != "" && tx.Can(write) {
			t.relate("client:" + id)
		}
	}

	var chooser, flow *sdk.Field
	var lists []string
	if !editing && tx.Can(write) {
		if start := target.With["start"]; start != "" && isDate(start) {
			t.StartsOn = start // The template counts from it.
		}
		if relation, chosen := target.With["relation"]; chosen && (relation == "" || isRelation(relation)) {
			t.relate(relation)
		}
		if chooser, lists, err = growTask(ctx, tx, &t, target.With[sdk.TemplateField]); err != nil {
			return nil, err
		}
		if flow, err = growFlow(ctx, tx, &t, target.With); err != nil {
			return nil, err
		}
	}

	relations, stages, err := relationOptions(ctx, tx, t)
	if err != nil {
		return nil, err
	}
	people, err := workerOptions(ctx, tx, t, editing)
	if err != nil {
		return nil, err
	}
	tags, named, err := tagOptions(ctx, tx, taskKind, t.ID)
	if err != nil {
		return nil, err
	}
	statuses, err := statusesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	var ranks []sdk.Option
	for _, priority := range priorities {
		ranks = append(ranks, sdk.Option{Value: priority, Label: "projects.priority." + priority})
	}
	everyone := []string{}
	if t.Everyone {
		everyone = []string{"1"}
	}
	everyoneHint := "projects.task.everyone_help"
	if t.ProjectID != "" {
		everyoneHint = "projects.task.everyone_help_project"
	}

	var inside map[string][]task
	if editing && t.ParentID == "" {
		if inside, err = partsOf(ctx, tx, t.ID); err != nil {
			return nil, err
		}
	}
	after, err := ends(ctx, tx, t)
	if err != nil {
		return nil, err
	}
	if after == nil && editing {
		if after, err = dueBefore(ctx, tx, t); err != nil {
			return nil, err
		}
	}
	doers := sdk.Field{Name: "people", Kind: sdk.FieldPeople, Label: "projects.task.people", Hint: "projects.task.people_help", Options: people, Value: list(t.People), Within: "relation", Half: true}
	if t.ParentID != "" && !tx.Can(write) {
		known, err := tx.People(ctx, t.People...)
		if err != nil {
			return nil, err
		}
		cell := sdk.PeopleCell(namesOf(known, t.People))
		if len(t.People) == 0 {
			cell = sdk.NoValue("projects.task.nobody")
		}
		doers = sdk.Field{Name: "people", Kind: sdk.FieldShown, Label: "projects.task.people", Shown: &cell}
	}

	fields := []sdk.Field{{Name: "title", Kind: sdk.FieldText, Label: "projects.task.name", Required: true, Max: maxName, Value: []string{t.Title}}}
	// Whoever only does the task does not move it to another project, and a subtask is where its task is.
	if tx.Can(write) && t.ParentID == "" {
		fields = append(fields, sdk.Field{Name: "relation", Kind: sdk.FieldSelect, Label: "projects.task.relation", Options: relations, Value: []string{t.relation()}})
		if stages != nil {
			stages.Value = []string{t.StageID}
			fields = append(fields, *stages)
		}
	}
	published := []sdk.Field{}
	if t.ParentID == "" {
		channels, err := channelsOf(ctx, tx)
		if err != nil {
			return nil, err
		}
		published = append(published, piecesField(channels.options(t.Pieces), t.Pieces), airsField(t))
	}
	if flow != nil {
		fields = append(fields, *flow)
	}
	choices := statuses.options()
	if t.Status == cancelled {
		choices = append(choices, sdk.Option{Value: cancelled, Label: cancelledStatus.Label})
	}
	fields = append(fields,
		sdk.Field{Name: "status", Kind: sdk.FieldSelect, Label: "projects.task.status", Options: choices, Value: []string{t.Status}, Half: true},
		sdk.Field{Name: "priority", Kind: sdk.FieldSelect, Label: "projects.task.priority", Options: ranks, Value: []string{t.Priority}, Half: true},
		doers,
		sdk.Field{Name: "followers", Kind: sdk.FieldPeople, Label: "projects.task.followers", Hint: "projects.task.followers_help", Options: people, Value: list(t.Followers), Within: "relation", Except: "people", Half: true},
		sdk.Field{Name: "start", Kind: sdk.FieldDate, Label: "projects.project.start", Value: []string{t.StartsOn}, Half: true},
		sdk.Field{Name: "due", Kind: sdk.FieldDate, Label: "projects.project.due", Value: []string{t.DueOn}, Below: after, Half: true},
		hoursField(t, inside[t.ID]))
	fields = append(append(fields, published...),
		sdk.Field{Name: "tags", Kind: sdk.FieldTags, Label: "projects.project.tags", Options: tags, Value: named},
		sdk.Field{Name: "description", Kind: sdk.FieldRich, Label: "projects.project.about", Value: []string{t.Description}},
		sdk.CustomFields(taskKind, t.custom),
	)
	if !editing {
		fields = append(fields, sdk.Field{Name: "checklists", Kind: sdk.FieldChecklists, Label: "projects.tabs.checklist", Value: lists})
		if chooser != nil {
			fields = slices.Insert(fields, 0, *chooser)
		}
	}

	if t.ParentID != "" { // Whoever sees its task sees it.
		return fields, nil
	}

	return append(fields, sdk.Field{Name: "everyone", Kind: sdk.FieldCheck, Label: "projects.task.everyone", Hint: everyoneHint, Group: "projects.task.who_sees", Value: everyone}), nil
}

// relationOptions has the open projects and the clients that the person sees, and what the task belongs
// to now. The field of the stage exists for the projects that have stages, or is nil.
func relationOptions(ctx context.Context, tx sdk.Tx, t task) ([]sdk.Option, *sdk.Field, error) {
	rows, err := tx.Query(ctx, selectProjects+`
		WHERE p.tenant_id = core.rls_tenant_id() AND (p.id = NULLIF($1, '')::uuid OR p.status IN ('planned', 'active', 'paused') AND 'tasks' = ANY(p.tabs))
		ORDER BY LOWER(p.name), p.id`, t.ProjectID)
	open, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, nil, err
	}
	ids := []string{}
	for _, p := range open {
		ids = append(ids, p.ID)
	}
	stages, err := stagesOf(ctx, tx, ids...)
	if err != nil {
		return nil, nil, err
	}
	var field *sdk.Field
	if len(stages) > 0 {
		field = &sdk.Field{Name: sdk.StageField, Kind: sdk.FieldSelect, Label: "projects.task.stage", When: "relation", Within: "relation", Options: []sdk.Option{{Label: "projects.task.no_stage"}}}
	}
	options := []sdk.Option{{Label: "projects.task.internal"}}
	if t.ProjectID != "" && !slices.ContainsFunc(open, func(p project) bool { return p.ID == t.ProjectID }) {
		options = append(options, sdk.Option{Value: t.relation(), Label: "projects.task.other_project"})
	}
	for _, p := range open {
		option := sdk.Option{Value: "project:" + p.ID, Text: p.Name, Group: "projects.project.title", Members: slices.Clone(p.Team)}
		for _, s := range stages[p.ID] { // The choice limits the people and the stages.
			option.Members = append(option.Members, s.ID)
			field.Options = append(field.Options, sdk.Option{Value: s.ID, Text: s.Name})
		}
		if len(stages[p.ID]) > 0 {
			field.Is = append(field.Is, option.Value)
		}
		options = append(options, option)
	}
	known, err := tx.ClientsByID(ctx, split(t.ClientID)...)
	if err != nil {
		return nil, nil, err
	}
	clients, err := clientOptions(ctx, tx, known[t.ClientID])
	for _, client := range clients {
		if client.Value != "" {
			options = append(options, sdk.Option{Value: "client:" + client.Value, Text: client.Text, Group: "projects.task.clients"})
		}
	}

	return options, field, err
}

// workerOptions has who may take part in a task: the team of its project, or of the agency. While
// editing, whoever is in it but left the agency is there too.
func workerOptions(ctx context.Context, tx sdk.Tx, t task, editing bool) ([]sdk.Option, error) {
	people, err := tx.Team(ctx)
	if err != nil {
		return nil, err
	}
	if editing {
		now := slices.Concat(t.People, t.Followers)
		if t.ProjectID != "" {
			known, err := projectsByID(ctx, tx, t.ProjectID)
			if err != nil {
				return nil, err
			}
			p, ok := known[t.ProjectID]
			people = slices.DeleteFunc(people, func(one sdk.Person) bool {
				// Whoever does not see the project does not learn who works on it either.
				return !slices.Contains(p.Team, one.ID) && (ok || !slices.Contains(now, one.ID))
			})
		}
		known, err := tx.People(ctx, now...)
		if err != nil {
			return nil, err
		}
		for _, id := range now {
			if person, ok := known[id]; ok && !person.Active {
				people = append(people, person)
			}
		}
	}
	options := []sdk.Option{}
	for _, person := range people {
		options = append(options, personOption(person))
	}

	return options, nil
}

func saveTask(ctx context.Context, tx sdk.Tx, target sdk.Target, values sdk.Values) (string, error) {
	t := task{}
	if target.Operation == sdk.Edit {
		var err error
		if t, err = lockTask(ctx, tx, target.ID); err != nil {
			return "", err
		}
	}
	before, seen := t, target.Seen
	for name, value := range map[string]*string{
		"title": &t.Title, "description": &t.Description, "status": &t.Status, "priority": &t.Priority, "start": &t.StartsOn, "due": &t.DueOn,
		"airs": &t.AirsAt,
	} {
		if values.Has(name) {
			*value = values.Get(name)
		}
	}
	if values.Has("relation") {
		t.relate(values.Get("relation"))
	}
	if values.Has(sdk.StageField) {
		t.StageID = values.Get(sdk.StageField)
	}
	if values.Has("hours") {
		t.Minutes = number(values.Get("hours"))
	}
	if values.Has("pieces") {
		t.Pieces = piecesOf(values, "pieces")
	}
	if values.Has("people") {
		t.People = values["people"]
		if seen.Has("people") {
			t.People = merge(before.People, t.People, seen["people"])
		}
	}
	if values.Has("followers") {
		t.Followers = values["followers"]
		if seen.Has("followers") {
			t.Followers = merge(before.Followers, t.Followers, seen["followers"])
		}
	}
	if values.Has("everyone") {
		t.Everyone = values.Get("everyone") != ""
	}
	if target.Operation == sdk.Edit {
		if err := notSeen(ctx, tx, before, t, seen); err != nil {
			return "", err
		}
	}
	if t.StartsOn != "" && t.DueOn != "" && t.DueOn < t.StartsOn {
		field := "due"
		if !values.Has("due") {
			field = "start"
		}

		return "", &sdk.FieldError{Field: field, Key: "projects.errors.due_before_start"}
	}

	if target.Operation == sdk.Edit {
		var tags *[]string
		if named, ok := values["tags"]; ok {
			if seen.Has("tags") {
				had, err := tx.TagsOf(ctx, taskKind, t.ID)
				if err != nil {
					return "", err
				}
				named = merge(tagNames(had[t.ID]), named, seen["tags"])
			}
			tags = &named
		}

		if err := updateTask(ctx, tx, before, t, tags); err != nil {
			return "", stayInTask(err)
		}
		if err := afterStep(ctx, tx, before, t); err != nil {
			return "", err
		}

		return t.ID, offerShift(ctx, tx, before, t)
	}
	lists, err := values.Checklists("checklists")
	if err != nil {
		return "", err
	}
	if err := insertTask(ctx, tx, &t, values["tags"]); err != nil {
		return "", err
	}

	if err := addChecklists(ctx, tx, ofTask(t.ID), lists); err != nil {
		return "", err
	}

	return t.ID, partsFrom(ctx, tx, t, values.Get(sdk.TemplateField), values.Get("flow"))
}

// addQuickly creates a task of a project from a name, in the stage that the person sees it in.
func addQuickly(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	p, err := find(ctx, tx, id)
	if err != nil {
		return err
	}
	fields, err := taskForm(ctx, tx, sdk.Target{Operation: sdk.Create, With: map[string]string{"project": p.ID}})
	if err != nil {
		return err
	}
	name := []rune(values.Get("name"))
	if len(name) == 0 || len(name) > maxName {
		return &sdk.FieldError{Field: "name", Key: "projects.errors.task_name"}
	}
	filled := sdk.Values{}
	for _, field := range fields {
		filled[field.Name] = field.Value
	}
	filled["title"], filled["hours"] = []string{string(name)}, nil
	if id := values.Get(sdk.StageField); id != "" {
		stages, err := stagesOf(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		at := findStage(stages[p.ID], id)
		if at < 0 {
			return sdk.ErrNotFound
		}
		filled[sdk.StageField] = []string{id}
		if due := stages[p.ID][at].DueOn; due >= sdk.Values(filled).Get("start") {
			filled["due"] = []string{due}
		}
	}
	_, err = saveTask(ctx, tx, sdk.Target{Operation: sdk.Create}, filled)

	return err
}

func hours(minutes int64) string {
	if minutes == 0 {
		return ""
	}

	return strconv.FormatFloat(float64(minutes)/60, 'f', -1, 64)
}
