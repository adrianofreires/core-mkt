// Package tags keeps the labels that the whole agency shares, and which records have them. Row-Level
// Security keeps agencies apart, but it does not know who sees each record: the caller reads and changes
// only the tags of records that the person sees.
package tags

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Of is a kind of record of an agency. Entity is the module and the kind, such as projects.task, so that
// two modules never share the tags of a record.
type Of struct{ Tenant, Entity string }

func scan(row sdk.Scanner, t *sdk.Tag) error { return row.Scan(&t.ID, &t.Name, &t.Color) }

func scanID(row sdk.Scanner, id *string) error { return row.Scan(id) }

// All lists the tags of an agency, by name.
func All(ctx context.Context, tx *sql.Tx, tenant string) ([]sdk.Tag, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, name, color_token FROM core.tags WHERE tenant_id = $1 ORDER BY LOWER(name)`, tenant)

	return sdk.Collect(rows, err, scan)
}

// Find returns the tags of each record.
func (of Of) Find(ctx context.Context, tx *sql.Tx, ids ...string) (map[string][]sdk.Tag, error) {
	type link struct {
		record string
		tag    sdk.Tag
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT l.entity_id::text, t.id::text, t.name, t.color_token
		FROM core.tag_links l JOIN core.tags t ON t.tenant_id = l.tenant_id AND t.id = l.tag_id
		WHERE l.tenant_id = $1 AND l.entity_type = $2 AND l.entity_id = ANY($3::uuid[])
		ORDER BY LOWER(t.name)`, of.Tenant, of.Entity, ids)
	links, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *link) error {
		return row.Scan(&l.record, &l.tag.ID, &l.tag.Name, &l.tag.Color)
	})
	found := map[string][]sdk.Tag{}
	for _, l := range links {
		found[l.record] = append(found[l.record], l.tag)
	}

	return found, err
}

// Set gives a record exactly these tags, and creates those that do not exist.
func (of Of) Set(ctx context.Context, tx *sql.Tx, userID, id string, names []string) error {
	if names == nil {
		names = []string{} // Nil would be NULL, and NOT IN would then remove nothing.
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM core.tag_links l WHERE l.tenant_id = $1 AND l.entity_type = $2 AND l.entity_id = $3 AND l.tag_id NOT IN (
			SELECT t.id FROM core.tags t JOIN UNNEST($4::text[]) n (name) ON LOWER(n.name) = LOWER(t.name) WHERE t.tenant_id = $1)`,
		of.Tenant, of.Entity, id, names); err != nil {
		return fmt.Errorf("tags: remove: %w", err)
	}

	return of.Add(ctx, tx, userID, map[string][]string{id: names})
}

// Add gives tags to records, by the ID of each one, beside those that they have. It creates those that do
// not exist.
func (of Of) Add(ctx context.Context, tx *sql.Tx, userID string, tags map[string][]string) error {
	ids, records, names := []string{}, []string{}, []string{}
	// In one order, so that a new tag takes the same writing every time.
	for _, record := range slices.Sorted(maps.Keys(tags)) {
		for _, name := range tags[record] {
			ids, records, names = append(ids, sdk.NewID()), append(records, record), append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.tags (id, tenant_id, name, created_by, updated_by)
		SELECT DISTINCT ON (LOWER(n.name)) n.id, $1, n.name, $4, $4 FROM UNNEST($2::uuid[], $3::text[]) n (id, name) ORDER BY LOWER(n.name), n.id
		ON CONFLICT (tenant_id, LOWER(name)) DO NOTHING`, of.Tenant, ids, names, userID); err != nil {
		return fmt.Errorf("tags: create: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.tag_links (tenant_id, tag_id, entity_type, entity_id, created_by)
		SELECT $1, t.id, $2, n.record, $5 FROM core.tags t JOIN UNNEST($3::uuid[], $4::text[]) n (record, name) ON LOWER(n.name) = LOWER(t.name)
		WHERE t.tenant_id = $1 ON CONFLICT DO NOTHING`, of.Tenant, of.Entity, records, names, userID); err != nil {
		return fmt.Errorf("tags: add: %w", err)
	}

	return nil
}

// Drop forgets the tags of records that no longer exist.
func (of Of) Drop(ctx context.Context, tx *sql.Tx, ids ...string) error {
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM core.tag_links WHERE tenant_id = $1 AND entity_type = $2 AND entity_id = ANY($3::uuid[])`,
		of.Tenant, of.Entity, ids); err != nil {
		return fmt.Errorf("tags: drop: %w", err)
	}

	return nil
}

// With returns the IDs of the records that have any of the tags.
func (of Of) With(ctx context.Context, tx *sql.Tx, tagIDs ...string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT entity_id::text FROM core.tag_links WHERE tenant_id = $1 AND entity_type = $2 AND tag_id::text = ANY($3::text[])`,
		of.Tenant, of.Entity, tagIDs)

	return sdk.Collect(rows, err, scanID)
}

// Named returns the IDs of the records with a tag whose name has a text.
func (of Of) Named(ctx context.Context, tx *sql.Tx, text string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT l.entity_id::text FROM core.tag_links l JOIN core.tags t ON t.tenant_id = l.tenant_id AND t.id = l.tag_id
		WHERE l.tenant_id = $1 AND l.entity_type = $2 AND STRPOS(core.search_text(t.name), core.search_text($3)) > 0`,
		of.Tenant, of.Entity, text)

	return sdk.Collect(rows, err, scanID)
}
