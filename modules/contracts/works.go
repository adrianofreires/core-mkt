package contracts

import (
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The projects that deliver the services of a contract (EM-106). The contract keeps which one has each service, and the module
// of the projects has everything else. An amount never goes there.

const (
	projectKey = "projects.project"
	tabWorks   = "projects"
)

// job is a service that somebody of the agency has to deliver, with its project.
type job struct {
	sdk.DealLine
	// Gone says that the contract does not have it anymore.
	Gone    bool
	Project string
}

// jobs are the services of the agency from a day on, also those of a change that did not begin, and then those that left and
// still have a project. had has the project of each line.
func (c contract) jobs(today string, had map[string]string) (all []job) {
	put := func(lines []sdk.DealLine, gone bool) {
		for _, line := range lines {
			if line.Money != sdk.MoneyAgency || slices.ContainsFunc(all, func(one job) bool { return one.ID == line.ID }) || gone && had[line.ID] == "" {
				continue
			}
			all = append(all, job{line, gone, had[line.ID]})
		}
	}
	if s := c.situation(today); s != "closed" && !(s == "over" && c.Stops != "") {
		put(c.on(max(today, c.Start)).Lines, false)
		for _, t := range c.Terms {
			if t.Start > today && t.ID == c.lastID() {
				put(t.Lines, false)
			}
		}
	}
	put(c.Lines, true)
	for _, t := range c.Terms {
		put(t.Lines, true)
	}

	return all
}

// hasWorks reports whether the agency uses the projects at all.
func hasWorks(tx sdk.Tx) bool { return tx.Works(projectKey) != nil }

// worksOf returns the project of each line of some contracts. One that somebody deleted counts as none.
func worksOf(ctx context.Context, tx sdk.Tx, ids []string) (map[string]map[string]string, error) {
	works := tx.Works(projectKey)
	if works == nil || len(ids) == 0 {
		return nil, nil
	}
	type row struct{ contract, line, project string }
	rows, err := tx.Query(ctx, `SELECT contract_id::text, line_id::text, project_id::text FROM mod_contracts.works WHERE contract_id = ANY($1::uuid[])`, ids)
	found, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error { return s.Scan(&r.contract, &r.line, &r.project) })
	if err != nil {
		return nil, err
	}
	projects := []string{}
	for _, one := range found {
		if !slices.Contains(projects, one.project) {
			projects = append(projects, one.project)
		}
	}
	left, err := works.Exist(ctx, tx, projects)
	all := map[string]map[string]string{}
	for _, one := range found {
		if !slices.Contains(left, one.project) {
			continue
		}
		if all[one.contract] == nil {
			all[one.contract] = map[string]string{}
		}
		all[one.contract][one.line] = one.project
	}

	return all, err
}

func jobsOf(ctx context.Context, tx sdk.Tx, c contract, today string) ([]job, error) {
	had, err := worksOf(ctx, tx, []string{c.ID})

	return c.jobs(today, had[c.ID]), err
}

func loose(all []job) (some []job) {
	for _, one := range all {
		if one.Project == "" {
			some = append(some, one)
		}
	}

	return some
}

func placed(all []job) (some []job) {
	for _, one := range all {
		if one.Project != "" {
			some = append(some, one)
		}
	}

	return some
}

func namesOf(all []job) string {
	names := []string{}
	for _, one := range all {
		names = append(names, one.Name)
	}

	return strings.Join(names, ", ")
}

func statesOf(ctx context.Context, tx sdk.Tx, all []job) (map[string]sdk.WorkState, error) {
	ids := []string{}
	for _, one := range all {
		if one.Project != "" && !slices.Contains(ids, one.Project) {
			ids = append(ids, one.Project)
		}
	}

	return tx.Works(projectKey).States(ctx, tx, ids)
}

// open counts what is still open in a project for a service: the tasks that it brought or, when it brought none, all of them
// for a project that has nothing else of the contract.
func (one job) open(state sdk.WorkState, all []job) int {
	if n := state.Open[one.ID]; n > 0 {
		return n
	}
	if slices.ContainsFunc(all, func(other job) bool { return other.Project == one.Project && !other.Gone }) || len(state.Open) > 0 {
		return 0
	}

	return state.OpenAll
}

// deliveries is the tab with who does each service.
func (l lookup) deliveries(ctx context.Context, tx sdk.Tx, c contract) ([]sdk.Panel, error) {
	all, err := jobsOf(ctx, tx, c, l.today)
	if err != nil {
		return nil, err
	}
	states, err := statesOf(ctx, tx, all)
	if err != nil {
		return nil, err
	}
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.works.title", Hint: "contracts.works.hint", Empty: "contracts.works.none", Table: &sdk.Grid{
		Columns: []sdk.Column{{Label: "contracts.contract.service"}, {Label: "contracts.works.project"}, {Label: "contracts.works.progress"}, {Label: "contracts.works.lead"}}, Rows: []sdk.GridLine{},
	}}
	for _, one := range all {
		name, nothing := sdk.TextCell(one.Name), sdk.TextCell("")
		row := sdk.GridLine{Cells: []sdk.Cell{name, nothing, nothing, nothing}}
		if one.Gone {
			row.Cells[0].Mark = &sdk.Mark{Label: "contracts.works.gone", Tone: sdk.ToneWarning}
		}
		state, seen := states[one.Project]
		switch {
		case one.Project == "" && !c.counts():
			row.Cells[1] = sdk.NoValue("contracts.works.later")
		case one.Project == "":
			row.Cells[1] = sdk.NoValue("contracts.works.nobody")
			row.Cells[1].Mark = &sdk.Mark{Label: "contracts.works.nobody_about", Tone: sdk.ToneWarning}
		case !seen:
			row.Cells[1] = sdk.NoValue("contracts.works.hidden")
		default:
			row.Cells[1], row.Cells[3] = sdk.RecordCell(state.Title, state.Href), sdk.PersonCell(state.Lead)
			row.Cells[1].Mark = &sdk.Mark{Label: state.Status.Label}
			row.Cells[2] = sdk.Cell{Kind: "text", Label: "contracts.works.no_tasks"}
			if state.Total > 0 {
				row.Cells[2] = sdk.Cell{Kind: "text", Label: "contracts.works.done", Values: map[string]any{"done": state.Done, "total": state.Total}}
			}
			if n := one.open(state, all); one.Gone && n > 0 {
				row.Cells[2].Mark = &sdk.Mark{Label: "contracts.works.open", Count: n, Tone: sdk.ToneWarning}
			}
		}
		panel.Table.Rows = append(panel.Table.Rows, row)
	}
	if tx.Can(write) && c.inForce() {
		if len(loose(all)) > 0 {
			if tx.Works(projectKey).Place != nil {
				panel.Turns = append(panel.Turns, sdk.Turn{Ask: "project_new", Label: "contracts.contract.ask_project_new_run"})
			}
			panel.Turns = append(panel.Turns, sdk.Turn{Ask: "project_link", Label: "contracts.contract.ask_project_link"})
		}
		if len(placed(all)) > 0 {
			panel.Turns = append(panel.Turns, sdk.Turn{Ask: "project_unlink", Label: "contracts.contract.ask_project_unlink"})
		}
	}

	return []sdk.Panel{panel}, nil
}

// choose is the field with some services, and which.
func choose(all []job, on bool) sdk.Field {
	field := sdk.Field{Name: "services", Kind: sdk.FieldChoices, Label: "contracts.works.services", Required: true, Options: []sdk.Option{}, Value: []string{}}
	for _, one := range all {
		field.Options = append(field.Options, sdk.Option{Value: one.ID, Text: one.Name})
		if on {
			field.Value = append(field.Value, one.ID)
		}
	}

	return field
}

func chosen(all []job, sent sdk.Values) (some []job) {
	for _, one := range all {
		if slices.Contains(sent["services"], one.ID) {
			some = append(some, one)
		}
	}

	return some
}

// waiting are the services without a project, for a form. It answers sdk.ErrNotFound without any.
func waiting(ctx context.Context, tx sdk.Tx, c contract) ([]job, string, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, "", err
	}
	if !hasWorks(tx) {
		return nil, "", sdk.ErrNotFound
	}
	all, err := jobsOf(ctx, tx, c, today)
	if all = loose(all); err == nil && len(all) == 0 {
		err = sdk.ErrNotFound
	}

	return all, today, err
}

// templatesFor returns the template of each service of the catalog.
func templatesFor(ctx context.Context, tx sdk.Tx) (map[string]string, error) {
	all, err := tx.Services(ctx)
	templates := map[string]string{}
	for _, one := range all {
		templates[one.ID] = one.Template
	}

	return templates, err
}

const (
	splitNone = "one"
	splitEach = "each"
)

func projectForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	all, today, err := waiting(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	works := tx.Works(projectKey)
	if works.Place == nil {
		return nil, sdk.ErrNotFound
	}
	templates, err := templatesFor(ctx, tx)
	if err != nil {
		return nil, err
	}
	known, err := works.Templates(ctx, tx)
	if err != nil {
		return nil, err
	}
	clients, err := tx.ClientsByID(ctx, c.ClientID)
	if err != nil {
		return nil, err
	}
	team, err := tx.Team(ctx)
	if err != nil {
		return nil, err
	}
	asked := &sdk.AskForm{About: []sdk.Notice{{Key: "contracts.works.about"}}}
	for _, one := range all {
		at := slices.IndexFunc(known, func(t sdk.Option) bool { return t.Value == templates[one.Service] })
		if at < 0 {
			asked.About = append(asked.About, sdk.Notice{Key: "contracts.works.brings_one", Values: map[string]any{"name": one.Name}})
		} else {
			asked.About = append(asked.About, sdk.Notice{Key: "contracts.works.brings", Values: map[string]any{"name": one.Name, "template": known[at].Text}})
		}
	}
	name := c.Title
	if len(all) == 1 {
		name = all[0].Name
	}
	leads, lead := []sdk.Option{}, tx.Person().MembershipID
	for _, person := range team {
		leads = append(leads, sdk.PersonOption(person))
		if person.ID == c.OwnerID {
			lead = person.ID
		}
	}
	start, due := max(today, c.Start), c.End
	if due != "" && due < start {
		due = ""
	}
	naming := sdk.Field{Name: "name", Kind: sdk.FieldText, Label: "contracts.works.name", Required: true, Max: maxTitle, Value: []string{projectName(name, clients[c.ClientID].Name)}}
	asked.Fields = []sdk.Field{choose(all, true)}
	if len(all) > 1 {
		naming.When, naming.Is = "split", []string{splitNone}
		asked.Fields = append(asked.Fields, sdk.Field{Name: "split", Kind: sdk.FieldSelect, Label: "contracts.works.split", Required: true, Options: []sdk.Option{
			{Value: splitNone, Label: "contracts.works.split_one"}, {Value: splitEach, Label: "contracts.works.split_each"},
		}, Value: []string{splitNone}})
	}
	asked.Fields = append(asked.Fields, naming,
		sdk.Field{Name: "start", Kind: sdk.FieldDate, Label: "contracts.works.start", Required: true, Value: []string{start}, Half: true},
		sdk.Field{Name: "due", Kind: sdk.FieldDate, Label: "contracts.works.due", Value: []string{due}, Half: true},
		sdk.Field{Name: "lead", Kind: sdk.FieldSelect, Label: "contracts.works.lead", Required: true, Options: leads, Value: []string{lead}},
	)

	return asked, nil
}

func projectName(name, client string) string {
	runes := []rune(name + ", " + client)

	return strings.TrimSpace(string(runes[:min(len(runes), maxTitle)]))
}

func createProjects(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	all, _, err := waiting(ctx, tx, *c)
	if err != nil {
		return nil, err
	}
	works, templates := tx.Works(projectKey), map[string]string{}
	if works.Place == nil {
		return nil, sdk.ErrNotFound
	}
	if all = chosen(all, sent); len(all) == 0 {
		return nil, &sdk.FieldError{Field: "services", Key: "contracts.errors.no_service"}
	}
	if templates, err = templatesFor(ctx, tx); err != nil {
		return nil, err
	}
	clients, err := tx.ClientsByID(ctx, c.ClientID)
	if err != nil {
		return nil, err
	}
	groups := [][]job{all}
	if sent.Get("split") == splitEach {
		groups = slices.Collect(slices.Chunk(all, 1))
	}
	ids := []string{}
	for _, group := range groups {
		order := sdk.Order{Name: sent.Get("name"), ClientID: c.ClientID, LeadID: sent.Get("lead"), Start: sent.Get("start"), Due: sent.Get("due")}
		if sent.Get("split") == splitEach {
			order.Name = projectName(group[0].Name, clients[c.ClientID].Name)
		}
		for _, one := range group {
			order.Parts = append(order.Parts, sdk.OrderPart{ID: one.ID, Name: one.Name, Template: templates[one.Service]})
		}
		id, err := works.Place(ctx, tx, order)
		if err != nil {
			return nil, err
		}
		if err := c.link(ctx, tx, group, id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	states, err := works.States(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	var tasks int64
	for _, one := range states {
		tasks += one.Total
	}
	tx.Say("contracts.works.made", map[string]any{"projects": len(ids), "tasks": tasks})

	return &sdk.Goes{ID: c.ID, Tab: tabWorks}, c.decided(ctx, tx, change{"works_made", "", namesOf(all)})
}

func (c contract) link(ctx context.Context, tx sdk.Tx, all []job, project string) error {
	who := tx.Person()
	for _, one := range all { // There may be a row of a project that somebody deleted.
		if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.works WHERE contract_id = $1 AND line_id = $2`, c.ID, one.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mod_contracts.works (tenant_id, contract_id, line_id, project_id, author_id) VALUES ($1, $2, $3, $4, $5)`,
			who.TenantID, c.ID, one.ID, project, who.MembershipID); err != nil {
			return err
		}
	}

	return nil
}

func linkForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	all, _, err := waiting(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	projects, err := tx.Works(projectKey).OfClient(ctx, tx, c.ClientID)
	if err != nil {
		return nil, err
	}
	if len(projects) == 0 {
		return &sdk.AskForm{About: []sdk.Notice{{Key: "contracts.works.no_project"}}, Fields: []sdk.Field{
			{Name: "project", Kind: sdk.FieldSelect, Label: "contracts.works.project", Required: true, Options: []sdk.Option{{Label: "contracts.works.choose"}}, Value: []string{""}},
		}}, nil
	}

	return &sdk.AskForm{About: []sdk.Notice{{Key: "contracts.works.link_about"}}, Fields: []sdk.Field{
		choose(all, true),
		{Name: "project", Kind: sdk.FieldSelect, Label: "contracts.works.project", Required: true, Options: append([]sdk.Option{{Label: "contracts.works.choose"}}, projects...), Value: []string{""}},
	}}, nil
}

func linkProject(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	all, _, err := waiting(ctx, tx, *c)
	if err != nil {
		return nil, err
	}
	if all = chosen(all, sent); len(all) == 0 {
		return nil, &sdk.FieldError{Field: "services", Key: "contracts.errors.no_service"}
	}
	if err := c.link(ctx, tx, all, sent.Get("project")); err != nil {
		return nil, err
	}

	return &sdk.Goes{ID: c.ID, Tab: tabWorks}, c.decided(ctx, tx, change{"works_linked", "", namesOf(all)})
}

func linked(ctx context.Context, tx sdk.Tx, c contract) ([]job, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	all, err := jobsOf(ctx, tx, c, today)
	if all = placed(all); err == nil && len(all) == 0 {
		err = sdk.ErrNotFound
	}

	return all, err
}

func unlinkForm(ctx context.Context, tx sdk.Tx, c contract) (*sdk.AskForm, error) {
	all, err := linked(ctx, tx, c)

	return &sdk.AskForm{About: []sdk.Notice{{Key: "contracts.works.unlink_about"}}, Fields: []sdk.Field{choose(all, false)}}, err
}

func unlinkProject(ctx context.Context, tx sdk.Tx, c *contract, sent sdk.Values) (*sdk.Goes, error) {
	all, err := linked(ctx, tx, *c)
	if err != nil {
		return nil, err
	}
	if all = chosen(all, sent); len(all) == 0 {
		return nil, &sdk.FieldError{Field: "services", Key: "contracts.errors.no_service"}
	}
	for _, one := range all {
		if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.works WHERE contract_id = $1 AND line_id = $2`, c.ID, one.ID); err != nil {
			return nil, err
		}
	}

	return &sdk.Goes{ID: c.ID, Tab: tabWorks}, c.decided(ctx, tx, change{"works_unlinked", "", namesOf(all)})
}

// leftOpen warns about the tasks that stay open when a contract ends. Nothing closes them.
func (c contract) leftOpen(ctx context.Context, tx sdk.Tx, today string) (notes []sdk.Note, err error) {
	if !hasWorks(tx) {
		return nil, nil
	}
	all, err := jobsOf(ctx, tx, c, today)
	if err != nil {
		return nil, err
	}
	states, err := statesOf(ctx, tx, all)
	for i := range all {
		all[i].Gone = true
	}
	for id, state := range states {
		count := 0
		for _, one := range all {
			if one.Project == id {
				count = max(count+state.Open[one.ID], one.open(state, all))
			}
		}
		if count > 0 {
			notes = append(notes, sdk.Note{Notice: sdk.Notice{Key: "contracts.works.stays_open", Values: map[string]any{"count": count, "project": state.Title}}, Tone: sdk.ToneWarning})
		}
	}
	slices.SortFunc(notes, func(a, b sdk.Note) int {
		return strings.Compare(a.Values["project"].(string), b.Values["project"].(string))
	})

	return notes, err
}

func telling() []sdk.Telling {
	return []sdk.Telling{{Of: projectKey, Read: agreedFor}, {Of: taskKey, Read: contractsOf}}
}

// agreedFor says to everybody of a project what the contract has about its services, and never what they cost. Only who sees
// the contract gets its name.
func agreedFor(ctx context.Context, tx sdk.Tx, project string) ([]sdk.Panel, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	var found []contract
	lines := map[string][]string{}
	if err := tx.WholeAgency(ctx, func() error {
		type row struct{ contract, line string }
		rows, err := tx.Query(ctx, `SELECT contract_id::text, line_id::text FROM mod_contracts.works WHERE project_id = $1`, project)
		all, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error { return s.Scan(&r.contract, &r.line) })
		if err != nil || len(all) == 0 {
			return err
		}
		ids := []string{}
		for _, one := range all {
			ids = append(ids, one.contract)
			lines[one.contract] = append(lines[one.contract], one.line)
		}
		if found, err = some(ctx, tx, ids); err != nil {
			return err
		}

		return load(ctx, tx, found, false)
	}); err != nil || len(found) == 0 {
		return nil, err
	}
	mine := map[string]bool{}
	if tx.Can(read) {
		ids := []string{}
		for _, c := range found {
			ids = append(ids, c.ID)
		}
		seen, err := some(ctx, tx, ids)
		if err != nil {
			return nil, err
		}
		for _, c := range seen {
			mine[c.ID] = true
		}
	}
	channels, err := channelsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "contracts.told.title", Hint: "contracts.told.hint", Table: &sdk.Grid{Columns: []sdk.Column{{Label: "contracts.contract.service"}}, Rows: []sdk.GridLine{}, Open: true}}
	for _, c := range found {
		had := map[string]string{}
		for _, line := range lines[c.ID] {
			had[line] = project
		}
		for _, one := range placed(c.jobs(today, had)) {
			row := sdk.GridLine{Cells: []sdk.Cell{sdk.TextCell(one.Name)}}
			if one.Gone {
				row.Cells[0].Mark = &sdk.Mark{Label: "contracts.works.gone", Tone: sdk.ToneWarning}
			}
			row.Details = scopeOf(one.DealLine, channels)
			if mine[c.ID] {
				row.Details = append(row.Details, sdk.Fact{Label: "contracts.contract.one", Cell: sdk.RecordCell(c.Title, "/app/contracts/"+c.ID)})
			}
			panel.Table.Rows = append(panel.Table.Rows, row)
		}
	}
	if len(panel.Table.Rows) == 0 {
		return nil, nil
	}

	return []sdk.Panel{panel}, nil
}

// scopeOf is what a service has, in the words of the contract, without anything about money.
func scopeOf(line sdk.DealLine, channels map[string]string) (facts []sdk.Fact) {
	for _, part := range []struct{ label, text string }{{"includes", line.Includes}, {"excludes", line.Excludes}, {"term", line.Term}, {"needs", line.Needs}} {
		if part.text != "" {
			facts = append(facts, sdk.Fact{Label: "contracts.scope." + part.label, Cell: sdk.TextCell(part.text)})
		}
	}
	if len(line.Pieces) > 0 {
		label := "contracts.scope.pieces"
		if line.Bill == sdk.BillOnce {
			label = "contracts.scope.pieces_once"
		}
		facts = append(facts, sdk.Fact{Label: label, Cell: piecesCell(line.Pieces, channels)})
	}

	return facts
}
