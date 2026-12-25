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

const contactKind = "contact"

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
	speaksFor := `EXISTS (SELECT 1 FROM ` + clientsOfContact + `
		WHERE r.tenant_id = p.tenant_id AND r.source_party_id = p.id AND r.relation_type = 'contact_of' AND `
	if chosen := q.Chosen("client"); len(chosen) > 0 {
		where.And(speaksFor+`k.id::text = ANY(?::text[]))`, chosen)
	}
	if err := withTags(ctx, tx, where, contactKind, q); err != nil {
		return nil, err
	}
	if chosen := q.Chosen("missing"); len(chosen) > 0 {
		tagged, err := collect(ctx, tx, `SELECT p.id::text`+fromContacts)
		if err != nil {
			return nil, err
		}
		tags, err := tx.TagsOf(ctx, contactKind, tagged...)
		if err != nil {
			return nil, err
		}
		tagged = slices.DeleteFunc(tagged, func(id string) bool { return len(tags[id]) == 0 })
		where.And(`'email' = ANY(?::text[]) AND p.primary_email IS NULL OR 'phone' = ANY(?::text[]) AND p.primary_phone IS NULL
			OR 'tag' = ANY(?::text[]) AND NOT p.id = ANY(?::uuid[])`, chosen, chosen, chosen, tagged)
	}
	if search := strings.TrimSpace(q.Search); search != "" {
		byTag, err := tx.FindByTag(ctx, contactKind, search)
		if err != nil {
			return nil, err
		}
		where.And(`STRPOS(core.search_text(CONCAT_WS(E'\n', p.display_name, p.primary_email)), core.search_text(?)) > 0
			OR p.id = ANY(?::uuid[])
			OR `+speaksFor+`STRPOS(core.search_text(CONCAT_WS(E'\n', k.display_name, r.job_title)), core.search_text(?)) > 0)`, search, byTag, search)
	}

	return where, nil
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
		row := sdk.Row{ID: c.ID, Title: c.Name, Tags: tags[c.ID], Href: clients.Path + "/" + c.Client, Cells: []sdk.Cell{
			sdk.ClientCell(known[c.Client]), orMissing(c.Email), orMissing(c.Phone),
		}}
		if tx.Can(write) {
			row.Href += "/contacts/" + c.ID
		}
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
	tags, err := tx.TagsOf(ctx, contactKind, ids...)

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
		tagBulk(contactKind, fromContacts, func(ctx context.Context, tx sdk.Tx, id string, names []string) error {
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
		table.Rows = append(table.Rows, []string{c.Name, owner, c.JobTitle, c.Email, c.Phone, tags})
		if paper {
			doc.Parts = append(doc.Parts, sdk.DocumentPart{Title: c.Name, Facts: say.facts(
				"core.contact.client", owner, "core.contacts.job_title", c.JobTitle, "core.clients.email", c.Email, "core.clients.phone", c.Phone, "core.bulk.tags", tags)})
		}
	}
	if paper {
		return &sdk.Exported{Document: doc}, say.err
	}

	return &sdk.Exported{Tables: []sdk.Table{table}}, say.err
}
