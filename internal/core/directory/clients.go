package directory

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	active   = "active"
	archived = "inactive"
)

// client is a line of the list.
type client struct {
	ID, Name, Kind, LegalName, Country, Document, Email, Phone, Status, Since string
}

// Right after a large import, PostgreSQL does not know yet how many clients there are, and would compare each
// one with every other. LATERAL makes it look for one role at a time.
const fromClients = `
	FROM core.parties p
	JOIN LATERAL (
		SELECT r.created_at FROM core.party_roles r
		WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'client' LIMIT 1) pr ON true
	WHERE p.tenant_id = core.rls_tenant_id() AND p.deleted_at IS NULL`

// since is the civil date, for the agency, on which it added the client.
const since = `(pr.created_at AT TIME ZONE (SELECT t.default_timezone FROM core.tenants t WHERE t.id = p.tenant_id))::date`

const selectClients = `
	SELECT p.id::text, p.display_name, p.kind, COALESCE(p.legal_name, ''), COALESCE(p.country_code, ''),
		COALESCE((SELECT d.value FROM core.legal_identifiers d WHERE d.tenant_id = p.tenant_id AND d.party_id = p.id AND d.is_primary
			ORDER BY d.country_code = COALESCE(p.country_code, '') DESC, d.country_code LIMIT 1), ''),
		COALESCE(p.primary_email, ''), COALESCE(p.primary_phone, ''), p.status, ` + since + `::text` + fromClients

const byName = ` ORDER BY LOWER(p.display_name), p.id`

func scanClient(row sdk.Scanner, c *client) error {
	return row.Scan(&c.ID, &c.Name, &c.Kind, &c.LegalName, &c.Country, &c.Document, &c.Email, &c.Phone, &c.Status, &c.Since)
}

func whichClients(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.Where, error) {
	where := sdk.NewWhere()
	if chosen := q.Chosen("status", active); len(chosen) > 0 {
		where.And(`p.status = ANY(?::text[])`, chosen)
	}
	if chosen := q.Chosen("team"); len(chosen) > 0 {
		ids, err := collect(ctx, tx, `SELECT p.id::text`+fromClients)
		if err != nil {
			return nil, err
		}
		found, err := workers(ctx, tx, ids)
		if err != nil {
			return nil, err
		}
		ids = slices.DeleteFunc(ids, func(id string) bool {
			team := found[id]

			return !(len(team) == 0 && slices.Contains(chosen, nobody)) &&
				!slices.ContainsFunc(team, func(person string) bool { return slices.Contains(chosen, person) })
		})
		where.And(`p.id = ANY(?::uuid[])`, ids)
	}
	if chosen := q.Chosen("group"); len(chosen) > 0 {
		const link = `EXISTS (SELECT 1 FROM core.client_group_links l WHERE l.tenant_id = p.tenant_id AND l.party_id = p.id`
		where.And(link+` AND l.group_id::text = ANY(?::text[])) OR ?::boolean AND NOT `+link+`)`, chosen, slices.Contains(chosen, nobody))
	}
	where.Narrow(q, "p.id", "")
	works, err := shownWorks(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, work := range works {
		chosen := q.Chosen(work.Module)
		with, without := slices.Contains(chosen, "with"), slices.Contains(chosen, "without")
		if with != without {
			ids := []string{}
			for id := range work.Count {
				ids = append(ids, id)
			}
			where.And(`(p.id = ANY(?::uuid[])) = ?::boolean`, ids, with)
		}
	}
	if err := withTags(ctx, tx, where, Client, q); err != nil {
		return nil, err
	}
	if choice := sdk.DayChoice(q.Filters["since"]); choice != "" {
		today, err := tx.Today(ctx)
		if err != nil {
			return nil, err
		}
		where.Day(since, choice, today, "false")
	}
	if search := strings.TrimSpace(q.Search); search != "" {
		byTag, err := tx.FindByTag(ctx, Client, search)
		if err != nil {
			return nil, err
		}
		document := clients.DocumentKey(search)
		words, documents := wordsOf(search)
		where.And(`STRPOS(core.search_text(CONCAT_WS(E'\n', p.display_name, p.legal_name, p.primary_email)), core.search_text(?)) > 0
			OR (? <> '' AND EXISTS (
				SELECT 1 FROM core.legal_identifiers i
				WHERE i.tenant_id = p.tenant_id AND i.party_id = p.id AND STARTS_WITH(i.value_normalized, ?)))
			OR EXISTS (
				SELECT 1 FROM core.party_relationships r JOIN core.parties c ON c.tenant_id = r.tenant_id AND c.id = r.source_party_id
				WHERE r.tenant_id = p.tenant_id AND r.target_party_id = p.id AND r.relation_type = 'contact_of' AND c.deleted_at IS NULL
				  AND STRPOS(core.search_text(CONCAT_WS(E'\n', c.display_name, c.primary_email)), core.search_text(?)) > 0)
			OR p.id = ANY(?::uuid[]) OR `+byWords, search, document, document, search, byTag, words, documents)
	}

	return where, nil
}

// byWords finds each word, in any order, in a name of the client or at the start of a document.
const byWords = `NOT EXISTS (
		SELECT 1 FROM UNNEST(?::text[], ?::text[]) w (word, document)
		WHERE STRPOS(core.search_text(CONCAT_WS(E'\n', p.display_name, p.legal_name)), core.search_text(w.word)) = 0
		  AND NOT (w.document <> '' AND EXISTS (
			SELECT 1 FROM core.legal_identifiers i
			WHERE i.tenant_id = p.tenant_id AND i.party_id = p.id AND STARTS_WITH(i.value_normalized, w.document))))`

// wordsOf returns the words of a search, and each one as a document.
func wordsOf(search string) (words, documents []string) {
	words, documents = sdk.Words(search), []string{}
	for _, word := range words {
		documents = append(documents, clients.DocumentKey(word))
	}

	return words, documents
}

// searchClients finds clients from any page.
func searchClients(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	words, documents := wordsOf(q.Text)
	where := sdk.NewWhere()
	where.And(byWords, words, documents)
	order := ` ORDER BY p.status <> '` + active + `', STRPOS(core.search_text(p.display_name), core.search_text(` + where.Arg(words[0]) + `)) <> 1, LOWER(p.display_name), p.id`
	rows, err := tx.Query(ctx, selectClients+where.String()+order+` LIMIT `+where.Arg(q.Limit+1), where.Args...)
	found, err := sdk.Collect(rows, err, scanClient)
	if err != nil {
		return nil, err
	}
	result := &sdk.SearchResult{Hits: []sdk.Hit{}}
	if len(found) > q.Limit {
		found = found[:q.Limit]
		all, err := whichClients(ctx, tx, sdk.ListQuery{Search: q.Text, Filters: map[string][]string{"status": {}}})
		if err != nil {
			return nil, err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)`+fromClients+all.String(), all.Args...).Scan(&result.Total); err != nil {
			return nil, err
		}
	}
	ids := []string{}
	for _, c := range found {
		ids = append(ids, c.ID)
	}
	known, err := tx.ClientsByID(ctx, ids...)
	if err != nil {
		return nil, err
	}
	for _, c := range found {
		hit := sdk.Hit{ID: c.ID, Title: c.Name, Logo: known[c.ID].Logo}
		if c.Document != "" {
			hit.About = []string{c.Document}
		}
		if c.Status == archived {
			hit.Muted, hit.Status = true, &sdk.Status{Value: archived, Label: "core.client.archived_one"}
		}
		result.Hits = append(result.Hits, hit)
	}

	return result, nil
}

// shownWorks are the works whose numbers the person may read.
func shownWorks(ctx context.Context, tx sdk.Tx) ([]modules.Work, error) {
	works, err := modules.Works(ctx, tx, false)

	return slices.DeleteFunc(slices.Clone(works), func(work modules.Work) bool { return !tx.Can(work.Permission) }), err
}

func matchingClients(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
	where, err := whichClients(ctx, tx, q)
	if err != nil {
		return nil, err
	}

	return collect(ctx, tx, `SELECT p.id::text`+fromClients+where.String()+byName+` LIMIT `+where.Arg(limit), where.Args...)
}

func listClients(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	limited := tx.Person().DataScope != sdk.DataScopeAll
	page := &sdk.List{Rows: []sdk.Row{}, Columns: []sdk.Column{
		{Label: "core.client.main_contact", Wide: true}, {Label: "core.client.groups", Wide: true}, {Label: "core.client.team", Wide: true},
	}}
	page.Empty = emptyText(q, "core.clients.empty", "core.client.no_match")
	if limited {
		page.Description = "core.clients.description_limited"
		page.Empty = emptyText(q, "core.clients.empty_limited", "core.client.no_match")
	}

	where, err := whichClients(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*)`+fromClients+where.String(), where.Args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	if q.After != "" {
		where.And(`(LOWER(p.display_name), p.id) > (
			SELECT LOWER(l.display_name), l.id FROM core.parties l WHERE l.tenant_id = p.tenant_id AND l.id = ?::uuid)`, q.After)
	}
	rows, err := tx.Query(ctx, selectClients+where.String()+byName+` LIMIT `+where.Arg(sdk.PageSize+1), where.Args...)
	found, err := sdk.Collect(rows, err, scanClient)
	if err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}

	show, err := lookUpClients(ctx, tx, found)
	if err != nil {
		return nil, err
	}
	works, err := shownWorks(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, work := range works {
		page.Columns = append(page.Columns, sdk.Column{Label: work.Column, Wide: true})
	}
	page.Columns = append(page.Columns, sdk.Column{Label: "core.client.since", Wide: true, Extra: true})
	for _, c := range found {
		picture := sdk.ClientCell(show.known[c.ID])
		main, groups := sdk.NoValue("core.records.none"), sdk.NoValue("core.records.none")
		if person, ok := show.main[c.ID]; ok {
			main = sdk.Cell{Kind: "contact", Text: person.Name, Image: person.Face}
		}
		if names := groupNames(show.groups[c.ID]); len(names) > 0 {
			groups = sdk.TextCell(strings.Join(names, ", "))
		}
		row := sdk.Row{
			ID: c.ID, Title: c.Name, Picture: &picture, Tags: show.tags[c.ID], State: c.Status, Muted: c.Status == archived,
			Cells: []sdk.Cell{main, groups, sdk.PeopleCell(namesOf(show.people, show.team[c.ID]))},
		}
		if c.Email != "" {
			row.Marks = append(row.Marks, sdk.Mark{Text: c.Email})
		}
		if c.Status == archived {
			row.Marks = append(row.Marks, sdk.Mark{Label: "core.client.archived_one"})
		}
		for _, work := range works {
			if n := work.Count[c.ID]; n > 0 {
				row.Cells = append(row.Cells, sdk.NumberCell(int64(n)))
			} else {
				row.Cells = append(row.Cells, sdk.NoValue("core.records.none"))
			}
		}
		row.Cells = append(row.Cells, sdk.DateCell(c.Since))
		page.Rows = append(page.Rows, row)
	}
	page.Filters, err = clientFilters(ctx, tx, q, works)

	return page, err
}

type clientLookup struct {
	known  map[string]sdk.Client
	team   map[string][]string
	people map[string]sdk.Person
	tags   map[string][]sdk.Tag
	groups map[string][]clients.Group
	main   map[string]clients.Contact
}

func groupNames(groups []clients.Group) []string {
	names := []string{}
	for _, group := range groups {
		names = append(names, group.Name)
	}

	return names
}

func lookUpClients(ctx context.Context, tx sdk.Tx, found []client) (show clientLookup, err error) {
	ids := []string{}
	for _, c := range found {
		ids = append(ids, c.ID)
	}
	if show.known, err = tx.ClientsByID(ctx, ids...); err != nil {
		return show, err
	}
	if show.team, err = workers(ctx, tx, ids); err != nil {
		return show, err
	}
	members := []string{}
	for _, team := range show.team {
		members = append(members, team...)
	}
	if show.people, err = tx.People(ctx, members...); err != nil {
		return show, err
	}
	raw, who := modules.Core(tx)
	if show.groups, err = clients.GroupsOf(ctx, raw, who.Principal, ids...); err != nil {
		return show, err
	}
	if show.main, err = clients.MainContacts(ctx, raw, who.Principal, ids...); err != nil {
		return show, err
	}
	show.tags, err = tx.TagsOf(ctx, Client, ids...)

	return show, err
}

func clientFilters(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, works []modules.Work) ([]sdk.Filter, error) {
	ids, err := collect(ctx, tx, `SELECT p.id::text`+fromClients)
	if err != nil {
		return nil, err
	}
	teams, err := workers(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	members := []string{}
	for _, team := range teams {
		members = append(members, team...)
	}
	known, err := tx.People(ctx, members...)
	if err != nil {
		return nil, err
	}
	people := []sdk.Option{}
	for _, person := range known {
		people = append(people, sdk.PersonOption(person))
	}
	slices.SortFunc(people, byText)

	filters := []sdk.Filter{
		{Name: "status", Label: "core.client.status", Value: q.Chosen("status", active), Usual: []string{active}, Options: []sdk.Option{
			{Value: active, Label: "core.client.active"}, {Value: archived, Label: "core.client.archived"},
		}},
		{Name: "team", Label: "core.client.team", Value: q.Chosen("team"), Options: append(people, sdk.Option{Value: nobody, Label: "core.records.nobody"})},
	}
	raw, who := modules.Core(tx)
	groups, err := clients.AllGroups(ctx, raw, who.Principal)
	if err != nil {
		return nil, err
	}
	if len(groups) > 0 {
		filters = append(filters, sdk.Filter{
			Name: "group", Label: "core.client.groups", Value: q.Chosen("group"),
			Options: append(groupOptions(groups), sdk.Option{Value: nobody, Label: "core.client.no_group"}),
		})
	}
	for _, work := range works {
		filters = append(filters, sdk.Filter{Name: work.Module, Label: work.Label, Value: q.Chosen(work.Module), Options: []sdk.Option{
			{Value: "with", Label: work.With}, {Value: "without", Label: work.Without},
		}})
	}
	tags, err := tagFilter(ctx, tx, q)
	day := sdk.Filter{Name: "since", Label: "core.client.since", Dates: true, Options: []sdk.Option{}}
	if choice := sdk.DayChoice(q.Filters["since"]); choice != "" {
		day.Value = []string{choice}
	}

	return append(filters, tags, day), err
}

func groupOptions(groups []clients.Group) []sdk.Option {
	options := []sdk.Option{}
	for _, group := range groups {
		options = append(options, sdk.Option{Value: group.ID, Text: group.Name})
	}

	return options
}

// groupFields offers every group to put clients in, and only those that some of the clients have to take them out.
func groupFields(ctx context.Context, tx sdk.Tx, ids []string) ([]sdk.Field, error) {
	raw, who := modules.Core(tx)
	all, err := clients.AllGroups(ctx, raw, who.Principal)
	if err != nil {
		return nil, err
	}
	used, err := clients.GroupsOf(ctx, raw, who.Principal, ids...)
	if err != nil {
		return nil, err
	}
	some := slices.DeleteFunc(slices.Clone(all), func(group clients.Group) bool {
		for _, has := range used {
			if slices.ContainsFunc(has, func(one clients.Group) bool { return one.ID == group.ID }) {
				return false
			}
		}

		return true
	})
	hint := ""
	if len(all) == 0 {
		hint = "core.client.groups_none"
	}

	return []sdk.Field{
		{Name: "mode", Kind: sdk.FieldSelect, Label: "core.bulk.mode", Required: true, Value: []string{"add"}, Options: []sdk.Option{
			{Value: "add", Label: "core.client.groups_add"}, {Value: "remove", Label: "core.client.groups_remove"},
		}},
		{Name: "added", Kind: sdk.FieldChoices, Label: "core.client.groups", Hint: hint, Required: true, Options: groupOptions(all), When: "mode", Is: []string{"add"}},
		{Name: "removed", Kind: sdk.FieldChoices, Label: "core.client.groups", Required: true, Options: groupOptions(some), When: "mode", Is: []string{"remove"}},
	}, nil
}

func clientName(ctx context.Context, tx sdk.Tx, id string) (name string, err error) {
	err = tx.QueryRow(ctx, `SELECT p.display_name`+fromClients+` AND p.id = $1`, id).Scan(&name)

	return name, err
}

func clientBulk() []sdk.Bulk {
	setArchived := func(to bool) func(context.Context, sdk.Tx, string, sdk.Values) (string, error) {
		return func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
			name, err := clientName(ctx, tx, id)
			if err != nil {
				return "", err
			}
			if to {
				// Work of the client that this person does not see also counts.
				works, err := modules.Works(ctx, tx, true)
				if err != nil {
					return name, err
				}
				for _, work := range works {
					if work.Count[id] > 0 {
						return name, &sdk.Refusal{Key: work.Refusal}
					}
				}
			}

			return name, change(tx, func(raw *sql.Tx, who modules.Who) error {
				return clients.SetArchived(ctx, raw, who.Principal, id, to, who.IP)
			})
		}
	}

	return []sdk.Bulk{
		{
			Name: "assign", Version: 1, Label: "core.client.assign", Title: "core.client.assign_title", Help: "core.client.assign_help", Icon: sdk.IconPeople,
			Fields: assignFields, Done: said("core.client.assign_done"),
			Each: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
				name, err := clientName(ctx, tx, id)
				if err != nil {
					return "", err
				}

				return name, change(tx, func(raw *sql.Tx, who modules.Who) error {
					return clients.Assign(ctx, raw, who.Principal, id, func(member string, assigned bool) bool {
						chosen := slices.Contains(values["people"], member)
						switch values.Get("mode") {
						case "add":
							return assigned || chosen
						case "remove":
							return assigned && !chosen
						}

						return chosen
					}, who.IP)
				})
			},
		},
		{
			Name: "groups", Label: "core.client.groups", Title: "core.client.groups_title", Help: "core.client.groups_help", Icon: sdk.IconFolder, Fields: groupFields,
			Each: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
				name, err := clientName(ctx, tx, id)
				if err != nil {
					return "", err
				}

				return name, change(tx, func(raw *sql.Tx, who modules.Who) error {
					before, err := clients.GroupsOf(ctx, raw, who.Principal, id)
					if err != nil {
						return err
					}
					in := func(group string) bool {
						return slices.ContainsFunc(before[id], func(one clients.Group) bool { return one.ID == group })
					}
					if !slices.ContainsFunc(values["added"], func(group string) bool { return !in(group) }) && !slices.ContainsFunc(values["removed"], in) {
						return sdk.ErrUnchanged
					}

					return clients.ChangeGroups(ctx, raw, who.Principal, id, values["added"], values["removed"], who.IP)
				})
			},
			Done: func(_ context.Context, _ sdk.Tx, values sdk.Values) (sdk.Notice, error) {
				return sdk.Notice{Key: "core.client.groups_done_" + values.Get("mode")}, nil
			},
		},
		tagBulk(Client, fromClients, func(ctx context.Context, tx sdk.Tx, id string, names []string) error {
			return change(tx, func(raw *sql.Tx, who modules.Who) error {
				return clients.SetTags(ctx, raw, who.Principal, id, names, who.IP)
			})
		}, clientName),
		{
			Name: Archive, Version: 1, Label: "core.bulk.archive_label", Title: "core.client.archive_title", Help: "core.client.archive_help", Button: "core.bulk.archive",
			Icon: sdk.IconArchive, Only: active, Each: setArchived(true), Done: said("core.bulk.archived"),
		},
		{
			Name: Restore, Version: 1, Label: "core.bulk.restore_label", Title: "core.client.restore_title", Button: "core.bulk.restore",
			Icon: sdk.IconRestore, Only: archived, Each: setArchived(false), Done: said("core.bulk.restored"),
		},
	}
}

func assignFields(ctx context.Context, tx sdk.Tx, _ []string) ([]sdk.Field, error) {
	team, err := tx.Team(ctx)
	options := []sdk.Option{}
	for _, person := range team {
		option := sdk.PersonOption(person)
		option.Text += ", " + person.RoleName
		options = append(options, option)
	}

	return []sdk.Field{
		{Name: "mode", Kind: sdk.FieldSelect, Label: "core.bulk.mode", Required: true, Value: []string{"add"}, Options: []sdk.Option{
			{Value: "add", Label: "core.client.assign_add"}, {Value: "replace", Label: "core.client.assign_replace"}, {Value: "remove", Label: "core.client.assign_remove"},
		}},
		{Name: "people", Kind: sdk.FieldChoices, Label: "core.client.people", Required: true, Options: options},
	}, err
}

func exportClients(ctx context.Context, tx sdk.Tx, ids []string, paper bool) (*sdk.Exported, error) {
	rows, err := tx.Query(ctx, selectClients+` AND p.id = ANY($1::uuid[])`+byName, ids)
	found, err := sdk.Collect(rows, err, scanClient)
	if err != nil || len(found) == 0 {
		return &sdk.Exported{}, err
	}
	show, err := lookUpClients(ctx, tx, found)
	if err != nil {
		return nil, err
	}
	raw, who := modules.Core(tx)
	details, err := clients.Details(ctx, raw, who.Principal, ids...)
	if err != nil {
		return nil, err
	}
	say := &texts{tx: tx}
	table := sdk.Table{Name: "clients", Columns: []string{
		"name", "type", "legal_name", "document", "email", "phone", "website", "groups", "main_contact", "main_contact_email", "main_contact_phone",
		"country", "postal_code", "street", "number", "extra", "district", "city", "region", "language", "currency", "time_zone",
		"status", "since", "team", "tags",
	}}
	doc := &sdk.Document{Title: say.of("core.client.title")}
	for _, c := range found {
		kind, status := say.of("core.clients.kind_"+c.Kind), say.of("core.client.active_one")
		if c.Status == archived {
			status = say.of("core.client.archived_one")
		}
		team, tags := strings.Join(namesOf(show.people, show.team[c.ID]), ", "), strings.Join(tagNames(show.tags[c.ID]), ", ")
		table.IDs = append(table.IDs, c.ID)
		more, main := details[c.ID], show.main[c.ID]
		at, groups := more.Address, strings.Join(groupNames(show.groups[c.ID]), ", ")
		table.Rows = append(table.Rows, []string{
			c.Name, kind, c.LegalName, c.Document, c.Email, c.Phone, more.Website, groups, main.Name, main.Email, main.Phone,
			c.Country, at.PostalCode, at.Street, at.Number, at.Extra, at.District, at.City, at.Region, more.Locale, more.Currency, more.TimeZone,
			status, c.Since, team, tags,
		})
		if !paper {
			continue
		}
		day, err := tx.Date(c.Since)
		if err != nil {
			return nil, err
		}
		doc.Parts = append(doc.Parts, sdk.DocumentPart{ID: c.ID, Title: c.Name, Facts: say.facts(
			"core.clients.kind", kind, "core.clients.legal_name", c.LegalName, "core.clients.document", c.Document, "core.clients.email", c.Email,
			"core.clients.phone", c.Phone, "core.clients.website", more.Website, "core.clients.address", at.Line(), "core.client.groups", groups,
			"core.client.main_contact", main.Name, "core.client.status", status, "core.client.since", day, "core.client.team", team, "core.bulk.tags", tags)})
	}
	if paper {
		return &sdk.Exported{Document: doc}, say.err
	}

	return &sdk.Exported{Tables: []sdk.Table{table}}, say.err
}

// clientBriefs names clients, also those that are archived.
func clientBriefs(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
	type named struct{ id, name string }
	rows, err := tx.Query(ctx, `SELECT p.id::text, p.display_name`+fromClients+` AND p.id = ANY($1::uuid[])`, ids)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, n *named) error { return row.Scan(&n.id, &n.name) })
	briefs := map[string]sdk.Brief{}
	for _, one := range found {
		briefs[one.id] = sdk.Brief{Title: one.name}
	}

	return briefs, err
}

// clientCrowd has who works with a client. Nobody hears of every comment on it, because it has no owner.
func clientCrowd(ctx context.Context, tx sdk.Tx, id string) (sdk.Crowd, error) {
	people, err := workers(ctx, tx, []string{id})

	return sdk.Crowd{All: people[id]}, err
}
