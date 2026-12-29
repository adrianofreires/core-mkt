// Package directory lists the clients and the contacts of an agency as any module lists its records, with
// the same filters and the same changes to many at once. Their other pages are in handlers/clients.
//
// The policies hide the clients that are not the person's, and their contacts (EM-41 / EM-52).
package directory

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	read  = "core.parties.read"
	write = "core.parties.write"

	nobody = "none"
)

// Names of the changes that other packages run.
const (
	Client  = "client"
	Archive = "archive"
	Restore = "restore"
)

// Resources returns the lists of clients and of contacts.
func Resources() []*modules.Resource {
	allow := (*auth.Principal).CanSeeClients
	may := func(p *auth.Principal, action string) bool {
		if action == "assign" {
			return p.CanAssignClients()
		}

		return p.CanEditClients()
	}

	pages := func(*auth.Principal) []modules.Page {
		return []modules.Page{{Path: "/app/clients", Label: "core.client.title"}, {Path: "/app/contacts", Label: "core.contact.title"}}
	}

	return []*modules.Resource{
		{Module: modules.CoreID, Allow: allow, May: may, Audits: true, Pages: pages, Heading: "core.client.title", Resource: sdk.Resource{
			Kind: Client, Path: "clients", Icon: sdk.IconPeople, Read: read, Write: write,
			List: listClients, Matching: matchingClients, Search: searchClients, Bulk: clientBulk(), ExportMany: exportClients, ExportHelp: "core.client.export_help",
			Import: importClients(), Briefs: clientBriefs, Topics: clients.Topics(), Talk: &sdk.Talk{Crowd: clientCrowd}, Files: &sdk.Files{Keeps: keepsClientFiles},
		}, Lacks: clientsLack},
		{Module: modules.CoreID, Allow: allow, May: may, Audits: true, Pages: pages, Heading: "core.client.title", StartsElsewhere: true, Resource: sdk.Resource{
			Kind: Contact, Path: "contacts", Icon: sdk.IconPerson, Read: read, Write: write,
			List: listContacts, Matching: matchingContacts, Search: searchContacts, Bulk: contactBulk(), ExportMany: exportContacts, ExportHelp: "core.contact.export_help",
			Import: importContacts(), Briefs: contactBriefs,
		}},
	}
}

// keepsClientFiles lets whoever changes clients change their files. The Core has checked that they see them.
func keepsClientFiles(_ context.Context, tx sdk.Tx, ids []string) ([]string, error) {
	if _, who := modules.Core(tx); !who.Principal.CanEditClients() {
		return nil, nil
	}

	return ids, nil
}

// change runs a change of the package clients on one record.
func change(tx sdk.Tx, fn func(tx *sql.Tx, who modules.Who) error) error {
	raw, who := modules.Core(tx)
	err := fn(raw, who)
	if errors.Is(err, auth.ErrNotFound) {
		return sdk.ErrNotFound
	}

	return err
}

// clientsLack applies the rules of the agency about its clients.
func clientsLack(ctx context.Context, tx sdk.Tx, ids ...string) (map[string][]string, error) {
	raw, who := modules.Core(tx)
	rules, err := clients.ReadRules(ctx, raw, who.Principal)
	if err != nil || len(rules.Required) == 0 {
		return nil, err
	}

	return rules.Missing(ctx, raw, who.Principal, ids...)
}

func collect(ctx context.Context, tx sdk.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, query, args...)

	return sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
}

// workers returns the memberships that work with each of these clients, which the person sees. The policies
// show whoever does not see every client only their own assignments.
func workers(ctx context.Context, tx sdk.Tx, clientIDs []string) (map[string][]string, error) {
	type link struct{ client, member string }
	raw, who := modules.Core(tx)
	found := map[string][]string{}
	err := rls.AsSystem(ctx, raw, func() error {
		rows, err := raw.QueryContext(ctx, `
			SELECT a.party_id::text, a.membership_id::text FROM core.party_assignments a
			JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.id = a.membership_id
			JOIN core.users u ON u.id = m.user_id
			WHERE a.tenant_id = $1 AND a.party_id = ANY($2::uuid[]) AND m.status = 'active' AND m.deleted_at IS NULL
			ORDER BY LOWER(u.full_name), m.id`, who.Principal.TenantID, clientIDs)
		links, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *link) error { return row.Scan(&l.client, &l.member) })
		for _, l := range links {
			found[l.client] = append(found[l.client], l.member)
		}

		return err
	})

	return found, err
}

func namesOf(people map[string]sdk.Person, ids []string) []string {
	names := []string{}
	for _, id := range ids {
		names = append(names, people[id].Name)
	}

	return names
}

func tagNames(tags []sdk.Tag) []string {
	names := []string{}
	for _, tag := range tags {
		names = append(names, tag.Name)
	}

	return names
}

func byText(a, b sdk.Option) int {
	return cmp.Or(strings.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text)), strings.Compare(a.Value, b.Value))
}

func tagFilter(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (sdk.Filter, error) {
	tags, err := tx.Tags(ctx)
	options := []sdk.Option{}
	for _, tag := range tags {
		options = append(options, sdk.TagOption(tag))
	}

	return sdk.Filter{Name: "tag", Label: "core.directory.tag", Options: options, Value: q.Chosen("tag")}, err
}

func withTags(ctx context.Context, tx sdk.Tx, where *sdk.Where, kind string, q sdk.ListQuery) error {
	if len(q.Filters["tag"]) == 0 {
		return nil
	}
	ids, err := tx.WithTag(ctx, kind, q.Filters["tag"]...)
	where.And("p.id = ANY(?::uuid[])", ids)

	return err
}

// emptyText is why a page has no records.
func emptyText(q sdk.ListQuery, none, noMatch string) string {
	if q.Search != "" || len(q.Filters) > 0 {
		return noMatch
	}

	return none
}

// tagBulk changes the tags of the records that from has, which are those that the person sees.
func tagBulk(kind, from string, save func(ctx context.Context, tx sdk.Tx, id string, names []string) error, name func(ctx context.Context, tx sdk.Tx, id string) (string, error)) sdk.Bulk {
	return sdk.Bulk{
		Name: "tags", Label: "core.bulk.tags", Title: "core.bulk.tags_title", Icon: sdk.IconTag,
		Fields: func(ctx context.Context, tx sdk.Tx, ids []string) ([]sdk.Field, error) {
			seen, err := collect(ctx, tx, `SELECT p.id::text`+from+` AND p.id = ANY($1::uuid[])`, ids)
			if err != nil {
				return nil, err
			}

			return sdk.TagFields(ctx, tx, kind, seen)
		},
		Each: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
			title, err := name(ctx, tx, id)
			if err != nil {
				return "", err
			}
			names, err := sdk.ChangedTags(ctx, tx, kind, id, values)
			if err != nil {
				return title, err
			}

			return title, save(ctx, tx, id, names)
		},
		Done: func(_ context.Context, _ sdk.Tx, values sdk.Values) (sdk.Notice, error) {
			return sdk.Notice{Key: "core.bulk.tags_done_" + values.Get("mode")}, nil
		},
	}
}

func said(key string) func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
	return func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) { return sdk.Notice{Key: key}, nil }
}

// texts translates the names of the values of a document, and keeps the first error.
type texts struct {
	tx  sdk.Tx
	err error
}

func (t *texts) of(key string) string {
	text, err := t.tx.Text(key, nil)
	t.err = cmp.Or(t.err, err)

	return text
}

// facts leaves out what is empty.
func (t *texts) facts(pairs ...string) []sdk.DocumentFact {
	var facts []sdk.DocumentFact
	for pair := range slices.Chunk(pairs, 2) {
		if pair[1] != "" {
			facts = append(facts, sdk.DocumentFact{Name: t.of(pair[0]), Value: pair[1]})
		}
	}

	return facts
}
