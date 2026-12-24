package projects

import (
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
	p := project{Status: "planned", StartsOn: today, LeadID: tx.Person().MembershipID, Team: []string{tx.Person().MembershipID}}
	if target.Operation != sdk.Create {
		if p, err = find(ctx, tx, target.ID); err != nil {
			return nil, err
		}
	}
	known, err := lookUp(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	if target.Operation == sdk.Copy {
		if p.Name, err = tx.Text("projects.project.copy_name", map[string]any{"name": p.Name}); err != nil {
			return nil, err
		}
		if runes := []rune(p.Name); len(runes) > maxName {
			p.Name = string(runes[:maxName])
		}
		p.Status = "planned"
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
	all, err := tx.Tags(ctx)
	if err != nil {
		return nil, err
	}
	tags := []sdk.Option{}
	for _, tag := range all {
		tags = append(tags, sdk.Option{Value: tag.Name, Text: tag.Name})
	}
	names := []string{}
	for _, tag := range known.tags[p.ID] {
		names = append(names, tag.Name)
	}
	hours := ""
	if p.Minutes > 0 {
		hours = strconv.FormatFloat(float64(p.Minutes)/60, 'f', -1, 64)
	}

	return []sdk.Field{
		{Name: "name", Kind: sdk.FieldText, Label: "projects.project.name", Required: true, Max: maxName, Value: []string{p.Name}},
		{Name: "client", Kind: sdk.FieldSelect, Label: "projects.project.client", Options: clients, Value: []string{p.ClientID}, Half: true},
		{Name: "status", Kind: sdk.FieldSelect, Label: "projects.project.status", Options: statusOptions(), Value: []string{p.Status}, Half: true},
		{Name: "start", Kind: sdk.FieldDate, Label: "projects.project.start", Value: []string{p.StartsOn}, Half: true},
		{Name: "due", Kind: sdk.FieldDate, Label: "projects.project.due", Hint: "projects.project.due_help", Value: []string{p.DueOn}, Half: true},
		{Name: "lead", Kind: sdk.FieldSelect, Label: "projects.project.lead", Options: leads, Value: []string{p.LeadID}, Half: true},
		{Name: "team", Kind: sdk.FieldPeople, Label: "projects.project.team", Options: team, Value: p.Team, Leader: "lead", Half: true},
		{Name: "hours", Kind: sdk.FieldHours, Label: "projects.project.hours", Value: []string{hours}, Half: true},
		{Name: "tags", Kind: sdk.FieldTags, Label: "projects.project.tags", Options: tags, Value: names, Half: true},
		{Name: "description", Kind: sdk.FieldTextArea, Label: "projects.project.about", Value: []string{p.Description}},
	}, nil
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
		option := sdk.Option{Value: person.ID, Text: person.Name, Detail: person.RoleName}
		if !person.Active {
			option.Hint = "projects.project.left"
		}
		team = append(team, option)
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

	var err error
	if target.Operation == sdk.Edit {
		p.ID = target.ID
		err = update(ctx, tx, p, values["tags"])
	} else {
		p.ID = sdk.NewID()
		err = insert(ctx, tx, p, target)
	}
	if err != nil {
		return "", err
	}

	return p.ID, tx.SetTags(ctx, kind, p.ID, values["tags"])
}

func insert(ctx context.Context, tx sdk.Tx, p project, target sdk.Target) error {
	who := tx.Person()
	// Whoever does not see every project works on those that they create, or could not open them.
	if who.DataScope != sdk.DataScopeAll && who.DataScope != sdk.DataScopeOwnOnly && !slices.Contains(p.Team, who.MembershipID) {
		p.Team = append(p.Team, who.MembershipID)
	}
	action, details := "created", map[string]string(nil)
	if target.Operation == sdk.Copy {
		original, err := find(ctx, tx, target.ID)
		if err != nil {
			return err
		}
		action, details = "copied", map[string]string{"code": original.Code}
	}
	code, err := tx.NextCode(ctx, kind, "PRJ")
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.projects (id, tenant_id, code, name, description, client_id, status, starts_on, due_on,
			estimated_minutes, lead_id, team, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::uuid, $7, NULLIF($8, '')::date, NULLIF($9, '')::date, $10, $11, $12::uuid[], $13, $13)`,
		p.ID, who.TenantID, code, p.Name, p.Description, p.ClientID, p.Status, p.StartsOn, p.DueOn, p.Minutes, p.LeadID, p.Team, who.UserID); err != nil {
		return err
	}

	return log(ctx, tx, p.ID, action, details)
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
	// The records go first, because the person may leave the project with this change.
	if p.Status != before.Status {
		if err := log(ctx, tx, p.ID, "status_changed", map[string]string{"status": p.Status}); err != nil {
			return err
		}
	}
	if !sameSet(p.Team, before.Team) {
		if err := log(ctx, tx, p.ID, "team_changed", nil); err != nil {
			return err
		}
	}
	names := []string{}
	for _, tag := range had[p.ID] {
		names = append(names, strings.ToLower(tag.Name))
	}
	wanted := []string{}
	for _, tag := range tags {
		wanted = append(wanted, strings.ToLower(tag))
	}
	if p.Name != before.Name || p.Description != before.Description || p.ClientID != before.ClientID || p.StartsOn != before.StartsOn ||
		p.DueOn != before.DueOn || p.Minutes != before.Minutes || p.LeadID != before.LeadID || !sameSet(names, wanted) {
		if err := log(ctx, tx, p.ID, "edited", nil); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE mod_projects.projects SET name = $2, description = $3, client_id = NULLIF($4, '')::uuid, status = $5,
			starts_on = NULLIF($6, '')::date, due_on = NULLIF($7, '')::date, estimated_minutes = $8, lead_id = $9, team = $10::uuid[],
			updated_at = NOW(), updated_by = $11
		WHERE id = $1`,
		p.ID, p.Name, p.Description, p.ClientID, p.Status, p.StartsOn, p.DueOn, p.Minutes, p.LeadID, p.Team, tx.Person().UserID)

	return stay(err, "team")
}

// stay explains why someone cannot take themselves out of the only thing that shows them the project.
func stay(err error, field string) error {
	if errors.Is(err, sdk.ErrOutOfScope) {
		return &sdk.FieldError{Field: field, Key: "projects.errors.stay"}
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
