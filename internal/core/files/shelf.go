package files

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has every file that a client sees, on one page (EM-116). Nothing here decides who sees what: the caller finds, as
// the contact, the records that they reach and what each one shows, and [Store.OnShelf] only puts those files together.

// Place is a record that a client reaches, and where its files come from: the path of its kind in the portal.
type Place struct{ Source, Key, Record, Title string }

// Lent is a file that a client sees in another way than by shown_to, such as one of a version that they received. At is when
// they got it, or zero for the day of the file.
type Lent struct {
	Place
	ID string
	At time.Time
}

// ShelfQuery is what a page of the files asks for.
type ShelfQuery struct {
	// Search looks for words in the names of the files and of their records.
	Search, Source, Kind string
	// By is "client" for what a contact sent, and "agency" for the rest.
	By string
	// After continues after a file.
	After string
	Limit int
}

// OnShelf is a file with its record.
type OnShelf struct {
	File
	Place
}

// Shelf is a page of the files, the newest first.
type Shelf struct {
	Files []OnShelf
	More  bool
	// Sources and Kinds are those that some file has, without the choices of the query.
	Sources, Kinds []string
	// Mine and Ours report that there are files of the client, and of the agency.
	Mine, Ours bool
	// Pending is what the contact sent, and nobody else sees yet.
	Pending []OnShelf
}

// ShelfKinds are the kinds of files that the page tells apart, in its order.
var ShelfKinds = []string{"image", "media", "pdf", "document", "design", "archive"}

// shelfKind is the kind of a file in SQL, as kindOf says it. What only a player opens is one kind.
func shelfKind() string {
	groups := map[string][]string{}
	for ext, group := range extensions {
		groups[group] = append(groups[group], ext)
	}
	text := `CASE WHEN a.mime_type = 'application/pdf' THEN 'pdf' WHEN a.mime_type LIKE 'image/%' THEN 'image' WHEN a.mime_type LIKE 'video/%' OR a.mime_type LIKE 'audio/%' THEN 'media'`
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		slices.Sort(groups[group])
		text += fmt.Sprintf(` WHEN LOWER(SUBSTRING(a.name FROM '\.([^.]*)$')) = ANY('{%s}') THEN '%s'`, strings.Join(groups[group], ","), group)
	}

	return text + ` ELSE 'document' END`
}

// Shown returns the records of a kind with some file that this client sees. The caller asks the module which of them the
// contact reaches.
func (s *Store) Shown(ctx context.Context, tx *sql.Tx, who modules.Who, key string) (ids []string, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT record_id::text FROM core.attachments
			WHERE tenant_id = $1 AND shown_to = $2 AND record_key = $3 AND deleted_at IS NULL AND kind = 'file'`,
			who.Principal.TenantID, who.Principal.PartyID, key)
		ids, err = sdk.Collect(rows, err, scanText)

		return err
	})

	return ids, err
}

// OnShelf returns the files that the client sees in these places, and those of lent.
func (s *Store) OnShelf(ctx context.Context, tx *sql.Tx, who modules.Who, places []Place, lent []Lent, q ShelfQuery) (*Shelf, error) {
	p, shelf := who.Principal, &Shelf{Files: []OnShelf{}, Pending: []OnShelf{}, Sources: []string{}, Kinds: []string{}}
	if len(places)+len(lent) == 0 {
		return shelf, nil
	}
	var in, out [4][]string
	add := func(to *[4][]string, one Place) {
		for i, text := range []string{one.Source, one.Key, one.Record, one.Title} {
			to[i] = append(to[i], text)
		}
	}
	for _, one := range places {
		add(&in, one)
	}
	ids, at := []string{}, []string{}
	for _, one := range lent {
		add(&out, one.Place)
		day := ""
		if !one.At.IsZero() {
			day = one.At.UTC().Format(time.RFC3339Nano)
		}
		ids, at = append(ids, one.ID), append(at, day)
	}
	args := []any{p.TenantID, p.PartyID, p.MembershipID}
	for _, list := range append(append(in[:], out[:]...), ids, at) {
		args = append(args, append([]string{}, list...))
	}
	// A file is there once, for the last time that the client got it.
	mine := `WITH mine AS MATERIALIZED (
		SELECT DISTINCT ON (f.id) f.* FROM (
			SELECT a.id, a.state, a.name, a.from_client, a.author_id, a.created_at AS at, ` + shelfKind() + ` AS shelf, r.source, r.title
			FROM core.attachments a JOIN UNNEST($4::text[], $5::text[], $6::uuid[], $7::text[]) r (source, key, record, title) ON r.key = a.record_key AND r.record = a.record_id
			WHERE a.tenant_id = $1 AND a.shown_to = $2 AND a.deleted_at IS NULL AND a.kind = 'file' AND (a.state = 'ready' OR a.author_id = $3 AND a.state IN ('checking', 'refused'))
			UNION ALL
			SELECT a.id, a.state, a.name, a.from_client, a.author_id, COALESCE(NULLIF(l.at, '')::timestamptz, a.created_at), ` + shelfKind() + `, l.source, l.title
			FROM core.attachments a JOIN UNNEST($8::text[], $9::text[], $10::uuid[], $11::text[], $12::uuid[], $13::text[]) l (source, key, record, title, id, at) ON l.id = a.id
			WHERE a.tenant_id = $1 AND a.deleted_at IS NULL AND a.kind = 'file' AND a.state = 'ready'
		) f ORDER BY f.id, f.at DESC
	) `
	err := rls.AsSystem(ctx, tx, func() error {
		if err := tx.QueryRowContext(ctx, mine+`
			SELECT ARRAY_TO_STRING(ARRAY(SELECT DISTINCT source FROM mine WHERE state = 'ready'), ','), ARRAY_TO_STRING(ARRAY(SELECT DISTINCT shelf FROM mine WHERE state = 'ready'), ','),
				EXISTS (SELECT 1 FROM mine WHERE state = 'ready' AND from_client), EXISTS (SELECT 1 FROM mine WHERE state = 'ready' AND NOT from_client)`,
			args...).Scan(&asList{&shelf.Sources}, &asList{&shelf.Kinds}, &shelf.Mine, &shelf.Ours); err != nil {
			return err
		}
		where := &sdk.Where{Args: args}
		if q.Search != "" {
			where.And(`STRPOS(core.search_text(m.name || ' ' || m.title), core.search_text(?)) > 0 OR `+sdk.InName(`m.name || ' ' || m.title`), q.Search, sdk.Words(q.Search))
		}
		if q.Source != "" {
			where.And(`m.source = ?`, q.Source)
		}
		if q.Kind != "" {
			where.And(`m.shelf = ?`, q.Kind)
		}
		if q.By != "" {
			where.And(`m.from_client = ?::boolean`, q.By == "client")
		}
		if q.After != "" {
			where.And(`(m.at, m.id) < (SELECT l.at, l.id FROM mine l WHERE l.id = ?::uuid)`, q.After)
		}
		read := func(state, order string) ([]OnShelf, error) {
			rows, err := tx.QueryContext(ctx, mine+`SELECT `+columns+`, m.at, m.source, m.title FROM mine m JOIN core.attachments a ON a.tenant_id = $1 AND a.id = m.id
				WHERE `+state+where.String()+` ORDER BY m.at DESC, m.id DESC`+order, where.Args...)
			var found []OnShelf
			found, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *OnShelf) error {
				var at time.Time
				if err := scan(more{row, []any{&at, &one.Source, &one.Title}}, &one.File); err != nil {
					return err
				}
				one.Key, one.Record, one.At = one.key, one.record, at.UTC().Format(time.RFC3339)

				return nil
			})
			if err != nil {
				return nil, err
			}
			list := make([]File, len(found))
			for i := range found {
				list[i] = found[i].File
			}
			if err := s.finish(ctx, tx, who, list); err != nil {
				return nil, err
			}
			for i := range found {
				found[i].File = list[i]
			}

			return append([]OnShelf{}, found...), nil
		}
		limit := where.Arg(cmp.Or(q.Limit, shown) + 1)
		var err error
		if shelf.Files, err = read(`m.state = 'ready'`, ` LIMIT `+limit); err != nil {
			return err
		}
		if shelf.More = len(shelf.Files) > q.Limit; shelf.More {
			shelf.Files = shelf.Files[:q.Limit]
		}
		where = &sdk.Where{Args: args}
		shelf.Pending, err = read(`m.state <> 'ready'`, ` LIMIT 20`)

		return err
	})

	return shelf, err
}

// asList reads a text with commas.
type asList struct{ to *[]string }

func (l *asList) Scan(value any) error {
	if text, _ := value.(string); text != "" {
		*l.to = strings.Split(text, ",")
	}

	return nil
}

// more reads the columns that a query adds after those of a file.
type more struct {
	sdk.Scanner
	last []any
}

func (m more) Scan(to ...any) error { return m.Scanner.Scan(append(to, m.last...)...) }
