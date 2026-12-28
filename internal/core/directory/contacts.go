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

const Contact = "contact"

// contact is a person and one of the clients that they speak for.
type contact struct {
	ID, Name, JobTitle, Email, Phone, Client string
}

// The contacts of archived clients are only on the pages of those clients.
const clientsOfContact = `
	core.party_relationships r
	JOIN core.parties k ON k.tenant_id = r.tenant_id AND k.id = r.target_party_id AND k.deleted_at IS NULL AND k.status = 'active'
	JOIN core.party_roles kr ON kr.tenant_id = k.tenant_id AND kr.party_id = k.id AND kr.role_type = 'client'`

// Someone who speaks for several clients is one line, with the first of those that the person sees.
const fromContacts = `
	FROM core.parties p
	JOIN LATERAL (
		SELECT r.job_title, k.id AS client_id FROM ` + clientsOfContact + `
		WHERE r.tenant_id = p.tenant_id AND r.source_party_id = p.id AND r.relation_type = 'contact_of'
		ORDER BY LOWER(k.display_name), k.id LIMIT 1) c ON true
	WHERE p.tenant_id = core.rls_tenant_id() AND p.deleted_at IS NULL`

const selectContacts = `
	SELECT p.id::text, p.display_name, COALESCE(c.job_title, ''), COALESCE(p.primary_email, ''), COALESCE(p.primary_phone, ''),
		c.client_id::text` + fromContacts

func scanContact(row sdk.Scanner, c *contact) error {
	return row.Scan(&c.ID, &c.Name, &c.JobTitle, &c.Email, &c.Phone, &c.Client)
}

func whichContacts(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.Where, error) {
	where := sdk.NewWhere()
	where.Narrow(q, "p.id", "")
	speaksFor := `EXISTS (SELECT 1 FROM ` + clientsOfContact + `
		WHERE r.tenant_id = p.tenant_id AND r.source_party_id = p.id AND r.relation_type = 'contact_of' AND `
	if chosen := q.Chosen("client"); len(chosen) > 0 {
		where.And(speaksFor+`k.id::text = ANY(?::text[]))`, chosen)
	}
	if err := withTags(ctx, tx, where, Contact, q); err != nil {
		return nil, err
	}
	if chosen := q.Chosen("missing"); len(chosen) > 0 {
		tagged, err := collect(ctx, tx, `SELECT p.id::text`+fromContacts)
		if err != nil {
			return nil, err
		}
		tags, err := tx.TagsOf(ctx, Contact, tagged...)
		if err != nil {
			return nil, err
		}
		tagged = slices.DeleteFunc(tagged, func(id string) bool { return len(tags[id]) == 0 })
		where.And(`'email' = ANY(?::text[]) AND p.primary_email IS NULL OR 'phone' = ANY(?::text[]) AND p.primary_phone IS NULL
			OR 'tag' = ANY(?::text[]) AND NOT p.id = ANY(?::uuid[])`, chosen, chosen, chosen, tagged)
	}
	if search := strings.TrimSpace(q.Search); search != "" {
		byTag, err := tx.FindByTag(ctx, Contact, search)
		if err != nil {
			return nil, err
		}
		where.And(`STRPOS(core.search_text(CONCAT_WS(E'\n', p.display_name, p.primary_email)), core.search_text(?)) > 0
			OR p.id = ANY(?::uuid[])
			OR `+speaksFor+`STRPOS(core.search_text(CONCAT_WS(E'\n', k.display_name, r.job_title)), core.search_text(?)) > 0)
			OR `+called, append([]any{search, byTag, search}, calledBy(search)...)...)
	}

	return where, nil
}

// called finds a contact by its phone, or by words that are all in its name, its e-mail, or its client, one of them
// at least in the first two: the name of a client alone finds the client.
const (
	reached = `core.search_text(CONCAT_WS(E'\n', p.display_name, p.primary_email))`
	called  = `? <> '' AND STRPOS(REGEXP_REPLACE(p.primary_phone, '[^0-9]', '', 'g'), ?) > 0
		OR EXISTS (SELECT 1 FROM UNNEST(?::text[]) w (word) WHERE STRPOS(` + reached + `, core.search_text(w.word)) > 0)
		AND NOT EXISTS (SELECT 1 FROM UNNEST(?::text[]) w (word) WHERE STRPOS(` + reached + ` || E'\n' || core.search_text((
			SELECT k.display_name FROM core.parties k WHERE k.tenant_id = p.tenant_id AND k.id = c.client_id)), core.search_text(w.word)) = 0)`
)

func calledBy(search string) []any {
	words, phone := sdk.Words(search), phoneIn(search)

	return []any{phone, phone, words, words}
}

// phoneIn returns the digits of a search that is a phone or a part of one, or nothing.
func phoneIn(search string) string {
	digits := strings.Builder{}
	for _, letter := range search {
		switch {
		case letter >= '0' && letter <= '9':
			digits.WriteRune(letter)
		case !strings.ContainsRune(" +-().", letter):
			return ""
		}
	}
	if digits.Len() < 4 {
		return ""
	}

	return digits.String()
}

// searchContacts finds contacts from any page.
func searchContacts(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	where := sdk.NewWhere()
	where.And(called, calledBy(q.Text)...)
	order := ` ORDER BY STRPOS(core.search_text(p.display_name), core.search_text(` + where.Arg(q.Words()[0]) + `)) <> 1, LOWER(p.display_name), p.id`
	rows, err := tx.Query(ctx, selectContacts+where.String()+order+` LIMIT `+where.Arg(q.Limit+1), where.Args...)
	found, err := sdk.Collect(rows, err, scanContact)
	if err != nil {
		return nil, err
	}
	result := &sdk.SearchResult{Hits: []sdk.Hit{}}
	if len(found) > q.Limit {
		found = found[:q.Limit]
		all, err := whichContacts(ctx, tx, sdk.ListQuery{Search: q.Text})
		if err != nil {
			return nil, err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)`+fromContacts+all.String(), all.Args...).Scan(&result.Total); err != nil {
			return nil, err
		}
	}
	owners := []string{}
	for _, c := range found {
		owners = append(owners, c.Client)
	}
	known, err := tx.ClientsByID(ctx, owners...)
	if err != nil {
		return nil, err
	}
	for _, c := range found {
		about := slices.DeleteFunc([]string{c.JobTitle, known[c.Client].Name}, func(part string) bool { return part == "" })
		result.Hits = append(result.Hits, sdk.Hit{ID: c.ID, Title: c.Name, About: about, Href: pageOf(tx, c)})
	}

	return result, nil
}

// pageOf returns where a contact opens: its form, or the contacts of its client for whoever may not change it.
func pageOf(tx sdk.Tx, c contact) string {
	page := clients.Path + "/" + c.Client + "/contacts"
	if tx.Can(write) {
		page += "/" + c.ID
	}

	return page
}

func matchingContacts(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
	where, err := whichContacts(ctx, tx, q)
	if err != nil {
		return nil, err
	}

	return collect(ctx, tx, `SELECT p.id::text`+fromContacts+where.String()+byName+` LIMIT `+where.Arg(limit), where.Args...)
}

func listContacts(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{
		Rows: []sdk.Row{}, Empty: emptyText(q, "core.contact.empty", "core.contact.no_match"),
		Columns: []sdk.Column{{Label: "core.contact.client"}, {Label: "core.clients.email"}, {Label: "core.clients.phone", Wide: true}},
	}
	where, err := whichContacts(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*)`+fromContacts+where.String(), where.Args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	if q.After != "" {
		where.And(`(LOWER(p.display_name), p.id) > (
			SELECT LOWER(l.display_name), l.id FROM core.parties l WHERE l.tenant_id = p.tenant_id AND l.id = ?::uuid)`, q.After)
	}
	rows, err := tx.Query(ctx, selectContacts+where.String()+byName+` LIMIT `+where.Arg(sdk.PageSize+1), where.Args...)
	found, err := sdk.Collect(rows, err, scanContact)
	if err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}

	known, tags, err := lookUpContacts(ctx, tx, found)
	if err != nil {
		return nil, err
	}
	orMissing := func(text string) sdk.Cell {
		if text == "" {
			return sdk.NoValue("core.contact.missing_one")
		}

		return sdk.TextCell(text)
	}
	for _, c := range found {
		row := sdk.Row{ID: c.ID, Title: c.Name, Tags: tags[c.ID], Href: pageOf(tx, c), Cells: []sdk.Cell{
			sdk.ClientCell(known[c.Client]), orMissing(c.Email), orMissing(c.Phone),
		}}
		if c.JobTitle != "" {
			row.Marks = []sdk.Mark{{Text: c.JobTitle}}
		}
		page.Rows = append(page.Rows, row)
	}
	page.Filters, err = contactFilters(ctx, tx, q)

	return page, err
}

func lookUpContacts(ctx context.Context, tx sdk.Tx, found []contact) (map[string]sdk.Client, map[string][]sdk.Tag, error) {
	ids, owners := []string{}, []string{}
	for _, c := range found {
		ids, owners = append(ids, c.ID), append(owners, c.Client)
	}
	known, err := tx.ClientsByID(ctx, owners...)
	if err != nil {
		return nil, nil, err
	}
	tags, err := tx.TagsOf(ctx, Contact, ids...)

	return known, tags, err
}

func contactFilters(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) ([]sdk.Filter, error) {
	ids, err := collect(ctx, tx, `
		SELECT DISTINCT k.id::text FROM `+clientsOfContact+` WHERE r.tenant_id = core.rls_tenant_id() AND r.relation_type = 'contact_of'`)
	if err != nil {
		return nil, err
	}
	known, err := tx.ClientsByID(ctx, ids...)
	if err != nil {
		return nil, err
	}
	owners := []sdk.Option{}
	for _, owner := range known {
		owners = append(owners, sdk.ClientOption(owner))
	}
	slices.SortFunc(owners, byText)
	tags, err := tagFilter(ctx, tx, q)

	return []sdk.Filter{
		{Name: "client", Label: "core.contact.client", Options: owners, Value: q.Chosen("client")},
		tags,
		{Name: "missing", Label: "core.contact.missing", Value: q.Chosen("missing"), Options: []sdk.Option{
			{Value: "email", Label: "core.contact.no_email"}, {Value: "phone", Label: "core.contact.no_phone"}, {Value: "tag", Label: "core.contact.no_tag"},
		}},
	}, err
}

// contactOf returns the name of a contact and one of its clients.
func contactOf(ctx context.Context, tx sdk.Tx, id string) (c contact, err error) {
	err = scanContact(tx.QueryRow(ctx, selectContacts+` AND p.id = $1`, id), &c)

	return c, err
}

func contactBulk() []sdk.Bulk {
	return []sdk.Bulk{
		tagBulk(Contact, fromContacts, func(ctx context.Context, tx sdk.Tx, id string, names []string) error {
			c, err := contactOf(ctx, tx, id)
			if err != nil {
				return err
			}

			return change(tx, func(raw *sql.Tx, who modules.Who) error {
				return clients.SetContactTags(ctx, raw, who.Principal, c.Client, id, names, who.IP)
			})
		}, func(ctx context.Context, tx sdk.Tx, id string) (string, error) {
			c, err := contactOf(ctx, tx, id)

			return c.Name, err
		}),
		{
			Name: "delete", Label: "core.records.delete", Title: "core.contact.delete_title", Help: "core.contact.delete_help", Button: "core.bulk.delete",
			Icon: sdk.IconDelete, Danger: true, Done: said("core.bulk.deleted"),
			Each: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
				c, err := contactOf(ctx, tx, id)
				if err != nil {
					return "", err
				}
				owners, err := collect(ctx, tx, `
					SELECT k.id::text FROM core.party_relationships r
					JOIN core.parties k ON k.tenant_id = r.tenant_id AND k.id = r.target_party_id AND k.deleted_at IS NULL
					JOIN core.party_roles kr ON kr.tenant_id = k.tenant_id AND kr.party_id = k.id AND kr.role_type = 'client'
					WHERE r.tenant_id = core.rls_tenant_id() AND r.source_party_id = $1 AND r.relation_type = 'contact_of'`, id)
				if err != nil {
					return c.Name, err
				}

				return c.Name, change(tx, func(raw *sql.Tx, who modules.Who) error {
					return clients.RemoveContact(ctx, raw, who.Principal, id, owners, who.IP)
				})
			},
		},
	}
}

func exportContacts(ctx context.Context, tx sdk.Tx, ids []string, paper bool) (*sdk.Exported, error) {
	rows, err := tx.Query(ctx, selectContacts+` AND p.id = ANY($1::uuid[])`+byName, ids)
	found, err := sdk.Collect(rows, err, scanContact)
	if err != nil || len(found) == 0 {
		return &sdk.Exported{}, err
	}
	known, allTags, err := lookUpContacts(ctx, tx, found)
	if err != nil {
		return nil, err
	}
	say := &texts{tx: tx}
	table := sdk.Table{Name: "contacts", Columns: []string{"name", "client", "job_title", "email", "phone", "tags"}}
	doc := &sdk.Document{Title: say.of("core.contact.title")}
	for _, c := range found {
		owner, tags := known[c.Client].Name, strings.Join(tagNames(allTags[c.ID]), ", ")
		table.IDs = append(table.IDs, c.ID)
		table.Rows = append(table.Rows, []string{c.Name, owner, c.JobTitle, c.Email, c.Phone, tags})
		if paper {
			doc.Parts = append(doc.Parts, sdk.DocumentPart{ID: c.ID, Title: c.Name, Facts: say.facts(
				"core.contact.client", owner, "core.contacts.job_title", c.JobTitle, "core.clients.email", c.Email, "core.clients.phone", c.Phone, "core.bulk.tags", tags)})
		}
	}
	if paper {
		return &sdk.Exported{Document: doc}, say.err
	}

	return &sdk.Exported{Tables: []sdk.Table{table}}, say.err
}

// contactBriefs names contacts, each one with its client.
func contactBriefs(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
	rows, err := tx.Query(ctx, selectContacts+` AND p.id = ANY($1::uuid[])`, ids)
	found, err := sdk.Collect(rows, err, scanContact)
	if err != nil {
		return nil, err
	}
	known, _, err := lookUpContacts(ctx, tx, found)
	briefs := map[string]sdk.Brief{}
	for _, c := range found {
		briefs[c.ID] = sdk.Brief{Title: c.Name, Place: known[c.Client].Name}
	}

	return briefs, err
}
