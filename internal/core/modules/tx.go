package modules

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// request implements sdk.Tx: a transaction as the person who asked, and what the Core answers in it.
type request struct {
	tx     *sql.Tx
	reg    *Registry
	module string
	who    Who
	*Outcome
}

// Row-Level Security trusts the settings of the transaction. A module that changed one by mistake would
// lose its isolation, so the Core refuses the statement. It does not stop a module that means harm, whose
// code runs in the same program: that is up to the review before certification (ADR-03).
var controlRe = regexp.MustCompile(`(?i)\bset_config\b|^\s*(set|reset|begin|start|commit|end|rollback|abort|savepoint|release|discard)\b`)

var errControl = errors.New("modules: a module does not control the transaction or its settings")

func (r *request) Exec(ctx context.Context, query string, args ...any) (int64, error) {
	if controlRe.MatchString(query) {
		return 0, errControl
	}
	res, err := r.tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, explain(err)
	}

	return res.RowsAffected()
}

func (r *request) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if controlRe.MatchString(query) {
		return nil, errControl
	}
	rows, err := r.tx.QueryContext(ctx, query, args...)

	return rows, explain(err)
}

func (r *request) QueryRow(ctx context.Context, query string, args ...any) sdk.Scanner {
	if controlRe.MatchString(query) {
		return scanner(func(...any) error { return errControl })
	}
	row := r.tx.QueryRowContext(ctx, query, args...)

	return scanner(func(dest ...any) error { return explain(row.Scan(dest...)) })
}

type scanner func(dest ...any) error

func (s scanner) Scan(dest ...any) error { return s(dest...) }

// explain names the two errors that a module handles.
func explain(err error) error {
	var state interface{ SQLState() string }
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return sdk.ErrNotFound
	case errors.As(err, &state) && state.SQLState() == "42501": // insufficient_privilege
		return fmt.Errorf("%w: %w", sdk.ErrOutOfScope, err)
	}

	return err
}

func (r *request) Person() sdk.TenantContext { return r.who.Principal.ToTenantContext() }

func (r *request) Can(permission string) bool { return r.who.Principal.HasPermission(permission) }

func (r *request) Text(key string, values map[string]any) (string, error) {
	return r.reg.texts.Translate(r.who.Locale, key, values)
}

func (r *request) Say(key string, values map[string]any) {
	r.Outcome.Key, r.Outcome.Values = key, values
}

func (r *request) Date(day string) (string, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return "", err
	}

	return r.Text("core.format.date", map[string]any{"year": date.Format("2006"), "month": date.Format("01"), "day": date.Format("02")})
}

func (r *request) Moments(ctx context.Context, at ...string) ([]string, error) {
	// PostgreSQL has every time zone, whatever the machine has.
	type local struct{ day, clock string }
	rows, err := r.tx.QueryContext(ctx, `
		SELECT to_char(m.at AT TIME ZONE t.default_timezone, 'YYYY-MM-DD'), to_char(m.at AT TIME ZONE t.default_timezone, 'HH24:MI')
		FROM core.tenants t, UNNEST($2::timestamptz[]) WITH ORDINALITY m (at, n) WHERE t.id = $1 ORDER BY m.n`, r.tenant(), at)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *local) error { return row.Scan(&l.day, &l.clock) })
	texts := []string{}
	for _, one := range found {
		date, err := r.Date(one.day)
		if err != nil {
			return nil, err
		}
		text, err := r.Text("core.format.moment", map[string]any{"date": date, "time": one.clock})
		if err != nil {
			return nil, err
		}
		texts = append(texts, text)
	}

	return texts, err
}

func (r *request) Today(ctx context.Context) (day string, err error) {
	err = r.tx.QueryRowContext(ctx, `
		SELECT (NOW() AT TIME ZONE default_timezone)::date::text FROM core.tenants WHERE id = $1`, r.tenant()).Scan(&day)

	return day, err
}

func (r *request) NextCode(ctx context.Context, kind, prefix string) (string, error) {
	today, err := r.Today(ctx)
	if err != nil {
		return "", err
	}
	period := today[:4]
	var template string
	var number int64
	var padding int
	if err := r.tx.QueryRowContext(ctx, `
		INSERT INTO core.sequences AS s (tenant_id, scope_key, period_key, prefix_template, next_value)
		VALUES ($1, $2, $3, $4, 2)
		ON CONFLICT (tenant_id, scope_key, period_key) DO UPDATE SET next_value = s.next_value + 1, updated_at = NOW()
		RETURNING prefix_template, next_value - 1, padding`,
		r.tenant(), r.entity(kind), period, prefix+"-{period}-").Scan(&template, &number, &padding); err != nil {
		return "", fmt.Errorf("modules: take the next code: %w", err)
	}

	return strings.ReplaceAll(template, "{period}", period) + fmt.Sprintf("%0*d", padding, number), nil
}

const selectTeam = `
	SELECT m.id::text, u.full_name, m.status = 'active' AND m.deleted_at IS NULL,
		COALESCE(r.name_key, ''), COALESCE(r.custom_name, '')
	FROM core.memberships m
	JOIN core.users u ON u.id = m.user_id
	JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id
	WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member'`

func (r *request) scanPerson(row sdk.Scanner, p *sdk.Person) error {
	var key string
	if err := row.Scan(&p.ID, &p.Name, &p.Active, &key, &p.RoleName); err != nil || p.RoleName != "" {
		return err
	}
	var err error
	p.RoleName, err = r.Text(key, nil)

	return err
}

func (r *request) Team(ctx context.Context) ([]sdk.Person, error) {
	rows, err := r.tx.QueryContext(ctx, selectTeam+`
		AND m.status = 'active' AND m.deleted_at IS NULL ORDER BY LOWER(u.full_name), m.id`, r.tenant())

	return sdk.Collect(rows, err, r.scanPerson)
}

// People also finds who left the team, whom the policies hide.
func (r *request) People(ctx context.Context, ids ...string) (map[string]sdk.Person, error) {
	found := map[string]sdk.Person{}
	err := rls.AsSystem(ctx, r.tx, func() error {
		rows, err := r.tx.QueryContext(ctx, selectTeam+` AND m.id = ANY($2::uuid[])`, r.tenant(), ids)
		people, err := sdk.Collect(rows, err, r.scanPerson)
		for _, person := range people {
			found[person.ID] = person
		}

		return err
	})

	return found, err
}

const selectClients = `
	SELECT p.id::text, p.display_name, COALESCE(l.checksum, '')
	FROM core.parties p
	JOIN core.party_roles pr ON pr.tenant_id = p.tenant_id AND pr.party_id = p.id AND pr.role_type = 'client'
	LEFT JOIN core.party_logos l ON l.tenant_id = p.tenant_id AND l.party_id = p.id
	WHERE p.tenant_id = $1 AND p.deleted_at IS NULL`

func scanClient(row sdk.Scanner, c *sdk.Client) error {
	var checksum string
	err := row.Scan(&c.ID, &c.Name, &checksum)
	c.Logo = clients.LogoPath(c.ID, checksum)

	return err
}

func (r *request) Clients(ctx context.Context) ([]sdk.Client, error) {
	if !r.who.Principal.CanSeeClients() {
		return nil, nil
	}
	rows, err := r.tx.QueryContext(ctx, selectClients+` AND p.status = 'active' ORDER BY LOWER(p.display_name), p.id`, r.tenant())

	return sdk.Collect(rows, err, scanClient)
}

// ClientsByID also names the clients that the person does not see, because someone on the team of a
// project knows for whom it is. Only those that they do see have an address.
func (r *request) ClientsByID(ctx context.Context, ids ...string) (map[string]sdk.Client, error) {
	found, seen := map[string]sdk.Client{}, map[string]bool{}
	if r.who.Principal.CanSeeClients() {
		rows, err := r.tx.QueryContext(ctx, `SELECT id::text FROM core.parties WHERE tenant_id = $1 AND id = ANY($2::uuid[])`, r.tenant(), ids)
		visible, err := sdk.Collect(rows, err, scanID)
		if err != nil {
			return nil, err
		}
		for _, id := range visible {
			seen[id] = true
		}
	}
	err := rls.AsSystem(ctx, r.tx, func() error {
		rows, err := r.tx.QueryContext(ctx, selectClients+` AND p.id = ANY($2::uuid[])`, r.tenant(), ids)
		all, err := sdk.Collect(rows, err, scanClient)
		for _, client := range all {
			if seen[client.ID] {
				client.Href = clients.Path + "/" + client.ID
			}
			found[client.ID] = client
		}

		return err
	})

	return found, err
}

func (r *request) FindClients(ctx context.Context, text string) (ids []string, err error) {
	err = rls.AsSystem(ctx, r.tx, func() error {
		rows, err := r.tx.QueryContext(ctx, `
			SELECT p.id::text FROM core.parties p
			JOIN core.party_roles pr ON pr.tenant_id = p.tenant_id AND pr.party_id = p.id AND pr.role_type = 'client'
			WHERE p.tenant_id = $1 AND STRPOS(core.search_text(p.display_name), core.search_text($2)) > 0`, r.tenant(), text)
		ids, err = sdk.Collect(rows, err, scanID)

		return err
	})

	return ids, err
}

func scanTag(row sdk.Scanner, t *sdk.Tag) error { return row.Scan(&t.ID, &t.Name, &t.Color) }

func (r *request) Tags(ctx context.Context) ([]sdk.Tag, error) {
	rows, err := r.tx.QueryContext(ctx, `
		SELECT id::text, name, color_token FROM core.tags WHERE tenant_id = $1 ORDER BY LOWER(name)`, r.tenant())

	return sdk.Collect(rows, err, scanTag)
}

func (r *request) TagsOf(ctx context.Context, kind string, ids ...string) (map[string][]sdk.Tag, error) {
	type link struct {
		record string
		tag    sdk.Tag
	}
	rows, err := r.tx.QueryContext(ctx, `
		SELECT l.entity_id::text, t.id::text, t.name, t.color_token
		FROM core.tag_links l JOIN core.tags t ON t.tenant_id = l.tenant_id AND t.id = l.tag_id
		WHERE l.tenant_id = $1 AND l.entity_type = $2 AND l.entity_id = ANY($3::uuid[])
		ORDER BY LOWER(t.name)`, r.tenant(), r.entity(kind), ids)
	links, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *link) error {
		return row.Scan(&l.record, &l.tag.ID, &l.tag.Name, &l.tag.Color)
	})
	found := map[string][]sdk.Tag{}
	for _, l := range links {
		found[l.record] = append(found[l.record], l.tag)
	}

	return found, err
}

func (r *request) SetTags(ctx context.Context, kind, id string, names []string) error {
	ids := make([]string, len(names))
	for i := range names {
		ids[i] = sdk.NewID()
	}
	if _, err := r.tx.ExecContext(ctx, `
		INSERT INTO core.tags (id, tenant_id, name, created_by, updated_by)
		SELECT n.id, $1, n.name, $4, $4 FROM UNNEST($2::uuid[], $3::text[]) n (id, name)
		ON CONFLICT (tenant_id, LOWER(name)) DO NOTHING`, r.tenant(), ids, names, r.who.Principal.UserID); err != nil {
		return fmt.Errorf("modules: create tags: %w", explain(err))
	}
	if _, err := r.tx.ExecContext(ctx, `
		DELETE FROM core.tag_links l WHERE l.tenant_id = $1 AND l.entity_type = $2 AND l.entity_id = $3 AND l.tag_id NOT IN (
			SELECT t.id FROM core.tags t JOIN UNNEST($4::text[]) n (name) ON LOWER(n.name) = LOWER(t.name) WHERE t.tenant_id = $1)`,
		r.tenant(), r.entity(kind), id, names); err != nil {
		return fmt.Errorf("modules: remove tags: %w", explain(err))
	}
	if _, err := r.tx.ExecContext(ctx, `
		INSERT INTO core.tag_links (tenant_id, tag_id, entity_type, entity_id, created_by)
		SELECT $1, t.id, $2, $3, $5 FROM core.tags t JOIN UNNEST($4::text[]) n (name) ON LOWER(n.name) = LOWER(t.name) WHERE t.tenant_id = $1
		ON CONFLICT DO NOTHING`, r.tenant(), r.entity(kind), id, names, r.who.Principal.UserID); err != nil {
		return fmt.Errorf("modules: add tags: %w", explain(err))
	}

	return nil
}

func (r *request) DropTags(ctx context.Context, kind string, ids ...string) error {
	if _, err := r.tx.ExecContext(ctx, `
		DELETE FROM core.tag_links WHERE tenant_id = $1 AND entity_type = $2 AND entity_id = ANY($3::uuid[])`,
		r.tenant(), r.entity(kind), ids); err != nil {
		return fmt.Errorf("modules: drop tags: %w", explain(err))
	}

	return nil
}

func (r *request) WithTag(ctx context.Context, kind, tagID string) ([]string, error) {
	if !sdk.IsID(tagID) {
		return nil, nil
	}
	rows, err := r.tx.QueryContext(ctx, `
		SELECT entity_id::text FROM core.tag_links WHERE tenant_id = $1 AND entity_type = $2 AND tag_id = $3`,
		r.tenant(), r.entity(kind), tagID)

	return sdk.Collect(rows, err, scanID)
}

func (r *request) FindByTag(ctx context.Context, kind, text string) ([]string, error) {
	rows, err := r.tx.QueryContext(ctx, `
		SELECT DISTINCT l.entity_id::text FROM core.tag_links l JOIN core.tags t ON t.tenant_id = l.tenant_id AND t.id = l.tag_id
		WHERE l.tenant_id = $1 AND l.entity_type = $2 AND STRPOS(core.search_text(t.name), core.search_text($3)) > 0`,
		r.tenant(), r.entity(kind), text)

	return sdk.Collect(rows, err, scanID)
}

func scanID(row sdk.Scanner, id *string) error { return row.Scan(id) }

func (r *request) tenant() string { return r.who.Principal.TenantID }

// entity names a kind of record of this module, so that two modules never share codes or tags.
func (r *request) entity(kind string) string { return r.module + "." + kind }
