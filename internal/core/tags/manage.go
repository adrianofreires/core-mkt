package tags

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Suggested are colors that go well together. Any other works too.
var Suggested = []string{"#737373", "#2563EB", "#0D9488", "#16A34A", "#D97706", "#EA580C", "#E11D48", "#8B5E3C"}

var colorRe = regexp.MustCompile(`^#[0-9A-F]{6}$`)

// Used is a tag and how many records have it, also those that the person does not see.
type Used struct {
	sdk.Tag
	Records int `json:"records"`
}

// Store changes the tags of the whole agency. The caller checks CanManageAgency.
type Store struct{ db *sql.DB }

// NewStore returns a store that logs in as erp_app.
func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) asMember(ctx context.Context, p *auth.Principal, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, nil, fn)
}

// List returns every tag of the agency, by name.
func (s *Store) List(ctx context.Context, p *auth.Principal) (all []Used, err error) {
	err = s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT t.id::text, t.name, t.color, (SELECT count(*) FROM core.tag_links l WHERE l.tenant_id = t.tenant_id AND l.tag_id = t.id)
			FROM core.tags t WHERE t.tenant_id = $1 ORDER BY LOWER(t.name)`, p.TenantID)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, u *Used) error { return row.Scan(&u.ID, &u.Name, &u.Color, &u.Records) })

		return err
	})

	return all, err
}

// Change is what someone chose for a tag.
type Change struct {
	Name  string
	Color string
	// Join reports that the person knows that another tag has the name, and wants the two to be one. Nobody
	// can separate them later.
	Join bool
}

func (c *Change) check() error {
	c.Name, c.Color = strings.Join(strings.Fields(c.Name), " "), strings.ToUpper(c.Color)
	switch {
	case c.Name == "":
		return &sdk.FieldError{Field: "name", Key: "core.form.required"}
	case !colorRe.MatchString(c.Color):
		return &sdk.FieldError{Field: "color", Key: "core.brand.color_invalid"}
	}

	return nil
}

var errTaken = &sdk.FieldError{Field: "name", Key: "core.tags.name_taken"}

// Create adds a tag, which no record has yet.
func (s *Store) Create(ctx context.Context, p *auth.Principal, c Change, ip string) error {
	if err := c.check(); err != nil {
		return err
	}

	return s.change(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		id := sdk.NewID()
		added, err := affected(tx.ExecContext(ctx, `
			INSERT INTO core.tags (id, tenant_id, name, color, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $5)
			ON CONFLICT (tenant_id, LOWER(name)) DO NOTHING`, id, p.TenantID, c.Name, c.Color, p.UserID))
		if err != nil {
			return err
		}
		if added == 0 {
			return errTaken
		}

		return auth.AuditChange(ctx, tx, p, "core.tags.created", "tag", id, ip, map[string]any{"name": c.Name, "color": c.Color})
	})
}

// Update renames and paints a tag in every record that has it. With [Change.Join], one that takes the name
// of another becomes part of that one, which keeps its color. It returns auth.ErrNotFound.
func (s *Store) Update(ctx context.Context, p *auth.Principal, id string, c Change, ip string) error {
	if err := c.check(); err != nil {
		return err
	}

	return s.change(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		before, err := find(ctx, tx, p, id)
		if err != nil {
			return err
		}
		var twin sdk.Tag
		err = scan(tx.QueryRowContext(ctx, `
			SELECT id::text, name, color FROM core.tags WHERE tenant_id = $1 AND LOWER(name) = LOWER($2) AND id <> $3 FOR UPDATE`,
			p.TenantID, c.Name, id), &twin)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if _, err := tx.ExecContext(ctx, `
				UPDATE core.tags SET name = $3, color = $4, updated_at = NOW(), updated_by = $5 WHERE tenant_id = $1 AND id = $2`,
				p.TenantID, id, c.Name, c.Color, p.UserID); err != nil {
				return err
			}

			return auth.AuditChange(ctx, tx, p, "core.tags.changed", "tag", id, ip, map[string]any{
				"name": auth.Change{From: before.Name, To: c.Name}, "color": auth.Change{From: before.Color, To: c.Color},
			})
		case err != nil:
			return err
		case !c.Join:
			return errTaken
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.tag_links (tenant_id, tag_id, entity_type, entity_id, created_by)
			SELECT tenant_id, $3, entity_type, entity_id, created_by FROM core.tag_links WHERE tenant_id = $1 AND tag_id = $2
			ON CONFLICT DO NOTHING`, p.TenantID, id, twin.ID); err != nil {
			return fmt.Errorf("tags: join: %w", err)
		}
		if err := remove(ctx, tx, p, id, twin.ID); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.tags.joined", "tag", twin.ID, ip, map[string]any{"name": auth.Change{From: before.Name, To: twin.Name}})
	})
}

// Delete takes a tag away from every record. It returns auth.ErrNotFound.
func (s *Store) Delete(ctx context.Context, p *auth.Principal, id, ip string) error {
	return s.change(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		before, err := find(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if err := remove(ctx, tx, p, id, ""); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.tags.deleted", "tag", id, ip, map[string]any{"name": before.Name})
	})
}

func (s *Store) change(ctx context.Context, p *auth.Principal, fn rls.TxFunc) error {
	return s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}

		return fn(ctx, tx)
	})
}

func find(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) (t sdk.Tag, err error) {
	// Nobody gives the tag to a record between here and the end.
	err = scan(tx.QueryRowContext(ctx, `
		SELECT id::text, name, color FROM core.tags WHERE tenant_id = $1 AND id::text = $2 FOR UPDATE`, p.TenantID, id), &t)
	if errors.Is(err, sql.ErrNoRows) {
		err = auth.ErrNotFound
	}

	return t, err
}

// remove deletes a tag. The filters that people saved use next in its place, or stop using it.
func remove(ctx context.Context, tx *sql.Tx, p *auth.Principal, id, next string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM core.tags WHERE tenant_id = $1 AND id = $2`, p.TenantID, id); err != nil {
		return fmt.Errorf("tags: delete: %w", err)
	}

	return Unsave(ctx, tx, p.TenantID, id, next)
}

// Unsave writes next in place of an ID that no longer exists in the filters that anyone saved, or takes it away
// when next is empty.
func Unsave(ctx context.Context, tx *sql.Tx, tenantID, id, next string) error {
	type saved struct {
		id     string
		values map[string][]string
	}

	return rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, filters::text FROM core.saved_filters WHERE tenant_id = $1 AND STRPOS(filters::text, $2) > 0 FOR UPDATE`, tenantID, id)
		filters, err := sdk.Collect(rows, err, func(row sdk.Scanner, f *saved) error {
			var text string
			if err := row.Scan(&f.id, &text); err != nil {
				return err
			}

			return json.Unmarshal([]byte(text), &f.values)
		})
		if err != nil {
			return err
		}
		for _, f := range filters {
			for name, values := range f.values {
				f.values[name] = replace(values, id, next)
				if len(f.values[name]) == 0 {
					delete(f.values, name)
				}
			}
			// Without anything left it would show every record under a name that promises something else.
			if len(f.values) == 0 {
				if _, err := tx.ExecContext(ctx, `DELETE FROM core.saved_filters WHERE tenant_id = $1 AND id = $2`, tenantID, f.id); err != nil {
					return err
				}

				continue
			}
			text, err := json.Marshal(f.values)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE core.saved_filters SET filters = $3 WHERE tenant_id = $1 AND id = $2`, tenantID, f.id, string(text)); err != nil {
				return err
			}
		}

		return nil
	})
}

// replace writes next in place of old, once, or takes old away when next is empty.
func replace(values []string, old, next string) (kept []string) {
	for _, value := range values {
		if value == old {
			value = next
			if next == "" {
				continue
			}
		}
		if !slices.Contains(kept, value) {
			kept = append(kept, value)
		}
	}

	return kept
}

func affected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}

	return res.RowsAffected()
}
