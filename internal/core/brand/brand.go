// Package brand keeps the identity of each client: logos, colors, fonts, photos, and voice (EM-87).
//
// The policies show core.client_brands to nobody, because who works on a task of a client reads its brand without seeing
// the client. So the caller first asks: [Store.Sees] for the page of the client, or the module of the task. Only then
// the functions here read or write as the system. Every change is one section, and says which revision it replaces.
package brand

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Kind is the kind of record. Its ID is that of the client, and its key is [clients.BrandKey].
const Kind = "brand"

// Resource gives the brands their custom fields and their files, and nothing else: they are a part of the client.
func Resource() *modules.Resource {
	return &modules.Resource{
		Module: modules.CoreID, Registers: true, Unlisted: true, Allow: (*auth.Principal).CanSeeClients,
		Resource: sdk.Resource{
			Kind: Kind, Path: "clients", Icon: sdk.IconPeople, Read: "core.parties.read", Write: "core.parties.write",
			// The brand is as visible as its client. Who sees it from a task goes through the handler of the task.
			Briefs: func(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
				raw, reg, who := modules.Inside(tx)

				return reg.Briefs(ctx, raw, who, clients.ClientTags, ids)
			},
			Files: &sdk.Files{
				Keeps: func(_ context.Context, tx sdk.Tx, ids []string) ([]string, error) {
					if _, who := modules.Core(tx); !who.Principal.CanEditClients() {
						return nil, nil
					}

					return ids, nil
				},
				// The tab of the files has what the team sent there, and the brand has a tab of its own.
				OfClient: func(context.Context, sdk.Tx, string) ([]string, error) { return nil, nil },
				Clients: func(_ context.Context, _ sdk.Tx, ids []string) (map[string]string, error) {
					same := map[string]string{}
					for _, id := range ids {
						same[id] = id
					}

					return same, nil
				},
			},
			// Only so that no custom field takes the name of one of these.
			Form: func(context.Context, sdk.Tx, sdk.Target) (fields []sdk.Field, err error) {
				for _, name := range []string{"logos", "rules", "colors", "fonts", "style", "voice", "guide"} {
					fields = append(fields, sdk.Field{Name: name, Label: "core.client_brand." + name})
				}

				return fields, nil
			},
		},
	}
}

// Brand is what the pages show.
type Brand struct {
	Sections map[Section]part `json:"sections"`
	// Revisions are those that the person saw, and 0 for what nobody wrote.
	Revisions map[Section]int `json:"revisions"`
	Last      *Last           `json:"last"`
}

// Last is the last change.
type Last struct {
	Section Section   `json:"section"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
}

// all are the sections, in the order of the page.
var all = []Section{Logos, Rule, Colors, Fonts, Styles, Voices, Others}

// Store works inside a transaction of the person.
type Store struct {
	raw *sql.Tx
	who modules.Who
}

// In returns the brands for a transaction of [modules.Registry].
func In(tx sdk.Tx) *Store {
	raw, who := modules.Core(tx)

	return &Store{raw, who}
}

func (s *Store) tenant() string { return s.who.Principal.TenantID }

// Sees returns sdk.ErrNotFound for a client that the person does not see.
func (s *Store) Sees(ctx context.Context, client string) error {
	if !sdk.IsID(client) {
		return sdk.ErrNotFound
	}
	var sees bool
	if err := s.raw.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM core.parties p JOIN core.party_roles r ON r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'client'
			WHERE p.tenant_id = $1 AND p.id = $2 AND p.deleted_at IS NULL)`, s.tenant(), client).Scan(&sees); err != nil {
		return err
	}
	if !sees {
		return sdk.ErrNotFound
	}

	return nil
}

// Read returns the brand of a client. The caller has checked that the person may see it.
func (s *Store) Read(ctx context.Context, client string) (*Brand, error) {
	shown := &Brand{Sections: map[Section]part{}, Revisions: map[Section]int{}}
	for _, one := range all {
		shown.Sections[one], shown.Revisions[one] = empty(one), 0
	}
	type row struct {
		section Section
		content []byte
		by      string
		at      time.Time
		number  int
	}
	var rows []row
	if err := rls.AsSystem(ctx, s.raw, func() error {
		found, err := s.raw.QueryContext(ctx, `
			SELECT section, content, COALESCE(updated_by::text, ''), updated_at, revision FROM core.client_brands
			WHERE tenant_id = $1 AND party_id = $2 ORDER BY updated_at`, s.tenant(), client)
		rows, err = sdk.Collect(found, err, func(from sdk.Scanner, r *row) error {
			return from.Scan(&r.section, &r.content, &r.by, &r.at, &r.number)
		})

		return err
	}); err != nil {
		return nil, fmt.Errorf("brand: read: %w", err)
	}
	for _, r := range rows {
		into := empty(r.section)
		if err := json.Unmarshal(r.content, into); err != nil {
			return nil, fmt.Errorf("brand: read %s: %w", r.section, err)
		}
		shown.Sections[r.section], shown.Revisions[r.section] = into, r.number
		shown.Last = &Last{Section: r.section, By: r.by, At: r.at}
	}
	if shown.Last != nil {
		names, err := notices.NamesOf(ctx, s.raw, s.tenant(), []string{shown.Last.By})
		if err != nil {
			return nil, err
		}
		shown.Last.By = names[shown.Last.By]
	}

	return shown, nil
}

// empty is a section that nobody wrote, whose lists are not null.
func empty(s Section) part {
	p := newPart(s)
	if p != nil {
		if list, ok := p.(interface{ start() }); ok {
			list.start()
		}
		_ = p.check(nil) // Nothing is wrong with nothing.
	}

	return p
}

func (l *logoList) start()  { *l = logoList{} }
func (l *colorList) start() { *l = colorList{} }
func (l *fontList) start()  { *l = fontList{} }

// Files are the IDs of those that the page shows. Others may wait for a form that somebody still has open.
func (b *Brand) Files() []string {
	ids := []string{}
	for _, one := range b.Sections {
		ids = append(ids, one.uses()...)
	}

	return ids
}

// Places says in which section each file is, by its ID.
func (b *Brand) Places() map[string]Section {
	places := map[string]Section{}
	for section, one := range b.Sections {
		for _, id := range one.uses() {
			places[id] = section
		}
	}

	return places
}

// Any reports whether a client has something in its brand that everyone may read. The caller has checked that the person
// may see it.
func (s *Store) Any(ctx context.Context, client string) (some bool, err error) {
	sections, nothing := []string{}, []string{}
	for _, one := range all {
		content, err := json.Marshal(empty(one))
		if err != nil {
			return false, err
		}
		sections, nothing = append(sections, string(one)), append(nothing, string(content))
	}
	err = rls.AsSystem(ctx, s.raw, func() error {
		return s.raw.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM core.client_brands b JOIN UNNEST($3::text[], $4::text[]) n (section, content) ON n.section = b.section
				WHERE b.tenant_id = $1 AND b.party_id = $2 AND b.content <> n.content::jsonb
			) OR EXISTS (
				SELECT 1 FROM core.custom_values v JOIN core.custom_fields f ON f.tenant_id = v.tenant_id AND f.id = v.field_id
				WHERE v.tenant_id = $1 AND v.record_key = $5 AND v.record_id = $2 AND NOT f.restricted)`,
			s.tenant(), client, sections, nothing, clients.BrandKey).Scan(&some)
	})

	return some, err
}

// Save replaces a section, unless somebody else changed it after the person saw it. The caller checks CanEditClients.
// It returns the new revision.
func (s *Store) Save(ctx context.Context, client string, section Section, seen int, content json.RawMessage) (int, error) {
	return s.change(ctx, client, section, seen, func(_, _ json.RawMessage) (part, error) {
		known, err := files.Names(ctx, s.raw, s.tenant(), clients.BrandKey, client)
		if err != nil {
			return nil, err
		}

		return read(section, content, known)
	})
}

// Undo takes back the change that made this revision. The files that it took away come back too.
func (s *Store) Undo(ctx context.Context, client string, section Section, seen int) error {
	_, err := s.change(ctx, client, section, seen, func(_, before json.RawMessage) (part, error) {
		p := empty(section)
		if before != nil {
			if err := json.Unmarshal(before, p); err != nil {
				return nil, err
			}
		}

		return p, nil
	})

	return err
}

func (s *Store) change(ctx context.Context, client string, section Section, seen int, next func(now, before json.RawMessage) (part, error)) (int, error) {
	if !slices.Contains(all, section) {
		return 0, sdk.ErrNotFound
	}
	if err := s.Sees(ctx, client); err != nil {
		return 0, err
	}
	err := rls.AsSystem(ctx, s.raw, func() error {
		if _, err := s.raw.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.client_brands:' || $1::text, 0))`, client); err != nil {
			return err
		}
		var now, before []byte
		var revision int
		if err := s.raw.QueryRowContext(ctx, `
			SELECT content, before, revision FROM core.client_brands WHERE tenant_id = $1 AND party_id = $2 AND section = $3`, s.tenant(), client, section).
			Scan(&now, &before, &revision); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if revision != seen {
			return wrong("form", "core.client_brand.changed_meanwhile")
		}
		had := empty(section)
		if now != nil {
			if err := json.Unmarshal(now, had); err != nil {
				return err
			}
		}
		to, err := next(now, before)
		if err != nil {
			return err
		}
		content, err := json.Marshal(to)
		if err != nil {
			return err
		}
		old, err := json.Marshal(had)
		if err != nil {
			return err
		}
		if _, err := s.raw.ExecContext(ctx, `
			INSERT INTO core.client_brands (tenant_id, party_id, section, content, before, revision, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (tenant_id, party_id, section) DO UPDATE SET content = EXCLUDED.content, before = EXCLUDED.before, revision = EXCLUDED.revision,
				updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
			s.tenant(), client, section, string(content), string(old), seen+1, s.who.Principal.MembershipID); err != nil {
			return err
		}
		used, err := s.uses(ctx, client)
		if err != nil {
			return err
		}

		return files.Swap(ctx, s.raw, s.who, clients.BrandKey, client, without(had.uses(), used), used)
	})
	if err != nil {
		return 0, err
	}
	// The trail outlives the client, so it only says which part (EM-67).
	if err := auth.AuditChange(ctx, s.raw, s.who.Principal, "core.brand."+string(section)+"_changed", "party", client, s.who.IP, map[string]any{"revision": seen + 1}); err != nil {
		return 0, err
	}

	return seen + 1, live.Tell(ctx, s.raw, s.tenant(), modules.CoreID)
}

// uses returns the files of every section.
func (s *Store) uses(ctx context.Context, client string) (ids []string, err error) {
	shown, err := s.Read(ctx, client)
	if err != nil {
		return nil, err
	}

	return shown.Files(), nil
}

func without(list, others []string) []string {
	left := []string{}
	for _, one := range list {
		if !slices.Contains(others, one) {
			left = append(left, one)
		}
	}

	return left
}
