package modules

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/entity"
	"github.com/adrianofreires/core-mkt/internal/core/migrator"
	"github.com/adrianofreires/core-mkt/internal/core/outbox"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/tags"
	"github.com/adrianofreires/core-mkt/sdk"
)

// request implements sdk.Tx: a transaction as the person who asked, and what the Core answers in it.
type request struct {
	tx     *sql.Tx
	reg    *Registry
	module string
	who    Who
	// works are the answers of Works, which many records of one change ask for.
	works map[bool][]Work
	// calendar is the answer of Calendar, which nobody changes.
	calendar *sdk.WorkCalendar
	// told are the events of the transaction, which every request in it shares.
	told *[]Event
	// chore reports that nobody asked: the Core does what someone set up before (sdk.Chore).
	chore bool
	// custom are the custom fields of each kind of record, by its key, and team and parts what their forms ask for
	// more than once.
	custom map[string][]custom.Field
	team   []sdk.Person
	parts  map[string]bool
	// indices and known are the answers of Indices and IndexRun, which many records of one change ask for.
	indices []sdk.IndexAbout
	known   map[indexKey]*knownMonths
	*Outcome
}

// Row-Level Security trusts the settings of the transaction, and the role of a module is one of them. A module
// that changed one by mistake would lose its isolation, so the Core refuses the statement. It does not stop a
// module that means harm, whose code runs in the same program: that is up to the review before certification
// (ADR-03).
var controlRe = regexp.MustCompile(`(?is)\bset_config\b|(?:^|;)(?:\s|--[^\n]*\n|/\*.*?\*/)*` +
	`(set|reset|begin|start|commit|end|rollback|abort|savepoint|release|discard|do|call)\b`)

var errControl = errors.New("modules: a module does not control the transaction or its settings")

// enter makes the next statement run as the role of the module, which writes only in its own tables and reads
// little of the Core (EM-74), and returns what goes back to the role of the application. Go back after each
// statement: everything else in the transaction is of the Core. The lists of the Core also use sdk.Tx, and
// they stay as they are.
func (r *request) enter(ctx context.Context) (leave func() error, err error) {
	if r.module == CoreID {
		return func() error { return nil }, nil
	}
	m, ok := r.reg.find(r.module)
	if !ok {
		return nil, fmt.Errorf("modules: there is no module %q", r.module)
	}
	if _, err := r.tx.ExecContext(ctx, `SET LOCAL ROLE `+pgx.Identifier{migrator.Role(m.manifest.Schema())}.Sanitize()); err != nil {
		return nil, fmt.Errorf("modules: take the role of %s: %w", r.module, err)
	}

	return func() error {
		if _, err := r.tx.ExecContext(ctx, `SET LOCAL ROLE NONE`); err != nil {
			return fmt.Errorf("modules: leave the role of %s: %w", r.module, err)
		}

		return nil
	}, nil
}

func (r *request) Exec(ctx context.Context, query string, args ...any) (int64, error) {
	if controlRe.MatchString(query) {
		return 0, errControl
	}
	leave, err := r.enter(ctx)
	if err != nil {
		return 0, err
	}
	res, err := r.tx.ExecContext(ctx, query, args...)
	// After an error of the database this one fails too, and the ROLLBACK brings the role back.
	left := leave()
	if err != nil {
		return 0, explain(err)
	}
	if left != nil {
		return 0, left
	}

	return res.RowsAffected()
}

func (r *request) Query(ctx context.Context, query string, args ...any) (sdk.Rows, error) {
	if controlRe.MatchString(query) {
		return nil, errControl
	}
	leave, err := r.enter(ctx)
	if err != nil {
		return nil, err
	}
	found, err := r.tx.QueryContext(ctx, query, args...)
	if err != nil {
		_ = leave()

		return nil, explain(err)
	}

	return &rows{Rows: found, leave: leave}, nil
}

func (r *request) QueryRow(ctx context.Context, query string, args ...any) sdk.Scanner {
	return scanner(func(dest ...any) error {
		if controlRe.MatchString(query) {
			return errControl
		}
		leave, err := r.enter(ctx)
		if err != nil {
			return err
		}
		err = r.tx.QueryRowContext(ctx, query, args...).Scan(dest...)

		return cmp.Or(explain(err), leave())
	})
}

// rows leave the role of the module when they end: until then the connection is busy with them.
type rows struct {
	*sql.Rows
	leave func() error
	left  bool
	err   error
}

func (r *rows) Next() bool {
	if r.Rows.Next() {
		return true
	}
	_ = r.Close()

	return false
}

func (r *rows) Close() error {
	err := r.Rows.Close()
	if !r.left {
		r.left = true
		if left := r.leave(); r.Rows.Err() == nil {
			r.err = left
		}
	}

	return cmp.Or(err, r.err)
}

func (r *rows) Err() error { return cmp.Or(explain(r.Rows.Err()), r.err) }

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

func (r *request) Offer(offer sdk.Offer) { r.Outcome.Offer = &offer }

func (r *request) Tell(event sdk.Event) {
	if len(event.To) > 0 {
		*r.told = append(*r.told, Event{Module: r.module, Event: event})
	}
}

func (r *request) Publish(ctx context.Context, facts ...sdk.Happening) error {
	all := make([]outbox.Fact, len(facts))
	for i, fact := range facts {
		res := r.reg.byKey(r.entity(fact.Kind))
		if res == nil {
			return fmt.Errorf("modules: %s published about %q, which is not a kind of record", r.module, fact.Kind)
		}
		topic, ok := res.topic(fact.Topic)
		if !ok || !sdk.IsID(fact.ID) {
			return fmt.Errorf("modules: %s published %q about %q, which is not one of its topics", r.module, fact.Topic, fact.Kind)
		}
		for name := range fact.Details {
			if !slices.Contains(topic.Details, name) {
				return fmt.Errorf("modules: the topic %q of %s has no %q", fact.Topic, res.ListKey(), name)
			}
		}
		all[i] = outbox.Fact{Event: topic.EventName(res.ListKey()), ID: fact.ID, Details: fact.Details}
	}

	if err := outbox.Publish(ctx, r.tx, r.tenant(), r.actor(), r.module, all...); err != nil {
		return err
	}
	for _, fact := range facts {
		if res := r.reg.byKey(r.entity(fact.Kind)); fact.Topic == sdk.TopicFinished && res.Portal != nil && !res.Portal.Papers {
			if err := res.tellClient(ctx, r, portal.EventDone, fact.ID); err != nil {
				return err
			}
		}
	}

	return nil
}

func (r *request) DueChanged(ctx context.Context, kind, id, due string) error {
	if due == "" {
		return nil
	}

	return rls.AsSystem(ctx, r.tx, func() error {
		_, err := r.tx.ExecContext(ctx, `
			UPDATE core.reminders SET day = $4::date - before_days
			WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND before_days IS NOT NULL AND sent_at IS NULL`,
			r.tenant(), r.entity(kind), id, due)

		return err
	})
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

func (r *request) InPortal(ctx context.Context, area string) (open bool, err error) {
	if r.reg.noPortal || !slices.Contains(auth.PortalAreas, area) {
		return false, nil
	}
	err = rls.AsSystem(ctx, r.tx, func() error {
		return r.tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM core.portal_policy_values WHERE tenant_id = $1 AND policy_key = $2 AND party_id IS NULL AND enabled)`,
			r.tenant(), auth.PortalPolicy(area)).Scan(&open)
	})

	return open, err
}

func (r *request) Calendar(ctx context.Context) (c sdk.WorkCalendar, err error) {
	if r.calendar == nil {
		if c, err = r.reg.Calendar(ctx, r.tx, r.tenant(), r.who.Locale); err != nil {
			return c, err
		}
		r.calendar = &c
	}

	return *r.calendar, nil
}

func (r *request) WholeAgency(ctx context.Context, fn func() error) error {
	return rls.AsSystem(ctx, r.tx, fn)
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
	SELECT m.id::text, m.user_id::text, u.full_name, m.status = 'active' AND m.deleted_at IS NULL,
		COALESCE(r.name_key, ''), COALESCE(r.custom_name, '')
	FROM core.memberships m
	JOIN core.users u ON u.id = m.user_id
	JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id
	WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member'`

func (r *request) scanPerson(row sdk.Scanner, p *sdk.Person) error {
	var key string
	if err := row.Scan(&p.ID, &p.UserID, &p.Name, &p.Active, &key, &p.RoleName); err != nil || p.RoleName != "" {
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

// isClient is LATERAL because, right after a large import, PostgreSQL does not know yet how many clients there
// are, and would compare each one with every other.
//
// It also finds a lead, who is not a client yet (EM-104).
const isClient = `
	JOIN LATERAL (
		SELECT r.role_type = 'lead' AS lead FROM core.party_roles r
		WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type IN ('client', 'lead') ORDER BY r.role_type LIMIT 1) pr ON true`

const selectClients = `
	SELECT p.id::text, p.display_name, COALESCE(l.checksum, ''), pr.lead, COALESCE(p.default_currency, ''), p.status <> 'active'
	FROM core.parties p` + isClient + `
	LEFT JOIN core.party_logos l ON l.tenant_id = p.tenant_id AND l.party_id = p.id
	WHERE p.tenant_id = $1 AND p.deleted_at IS NULL`

func scanClient(row sdk.Scanner, c *sdk.Client) error {
	var checksum string
	err := row.Scan(&c.ID, &c.Name, &checksum, &c.Lead, &c.Currency, &c.Archived)
	c.Logo = clients.LogoPath(c.ID, checksum)

	return err
}

func (r *request) Clients(ctx context.Context) ([]sdk.Client, error) {
	if !r.who.Principal.CanSeeClients() {
		return nil, nil
	}
	rows, err := r.tx.QueryContext(ctx, selectClients+` AND p.status = 'active' AND NOT pr.lead ORDER BY LOWER(p.display_name), p.id`, r.tenant())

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
			if seen[client.ID] && !client.Lead {
				client.Href = clients.Path + "/" + client.ID
			}
			if !seen[client.ID] {
				client.Currency = ""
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
			SELECT p.id::text FROM core.parties p`+isClient+`
			WHERE p.tenant_id = $1 AND STRPOS(core.search_text(p.display_name), core.search_text($2)) > 0`, r.tenant(), text)
		ids, err = sdk.Collect(rows, err, scanID)

		return err
	})

	return ids, err
}

func (r *request) Tags(ctx context.Context) ([]sdk.Tag, error) {
	return tags.All(ctx, r.tx, r.tenant())
}

func (r *request) TagsOf(ctx context.Context, kind string, ids ...string) (map[string][]sdk.Tag, error) {
	return r.tagged(kind).Find(ctx, r.tx, ids...)
}

func (r *request) SetTags(ctx context.Context, kind, id string, names []string) error {
	return explain(r.tagged(kind).Set(ctx, r.tx, r.who.Principal.UserID, id, names))
}

func (r *request) AddTags(ctx context.Context, kind string, names map[string][]string) error {
	return explain(r.tagged(kind).Add(ctx, r.tx, r.who.Principal.UserID, names))
}

func (r *request) CountFiles(ctx context.Context, kind, mime string, ids ...string) (map[string]int, error) {
	type count struct {
		id    string
		files int
	}
	counts := map[string]int{}
	err := rls.AsSystem(ctx, r.tx, func() error {
		rows, err := r.tx.QueryContext(ctx, `
			SELECT record_id::text, count(*) FROM core.attachments
			WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[]) AND mime_type = $4 AND kind = 'file' AND state = 'ready' AND deleted_at IS NULL GROUP BY record_id`,
			r.tenant(), r.entity(kind), append([]string{}, ids...), mime)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.files) })
		for _, one := range found {
			counts[one.id] = one.files
		}

		return err
	})

	return counts, err
}

func (r *request) Kept(ctx context.Context, kind string, ids ...string) ([]string, error) {
	return entity.Kept(ctx, r.tx, r.tenant(), r.entity(kind), ids...)
}

func (r *request) Forget(ctx context.Context, kind string, ids ...string) error {
	if res := r.reg.byKey(r.entity(kind)); res != nil {
		if _, tells := res.topic(sdk.TopicDeleted); tells {
			gone := make([]sdk.Happening, len(ids))
			for i, id := range ids {
				gone[i] = sdk.Happening{Kind: kind, ID: id, Topic: sdk.TopicDeleted}
			}
			if err := r.Publish(ctx, gone...); err != nil {
				return err
			}
		}
	}

	return entity.Forget(ctx, r.tx, r.tenant(), r.entity(kind), ids...)
}

func (r *request) WithTag(ctx context.Context, kind string, tagIDs ...string) ([]string, error) {
	return r.tagged(kind).With(ctx, r.tx, tagIDs...)
}

func (r *request) FindByTag(ctx context.Context, kind, text string) ([]string, error) {
	return r.tagged(kind).Named(ctx, r.tx, text)
}

func (r *request) tagged(kind string) tags.Of {
	return tags.Of{Tenant: r.tenant(), Entity: r.entity(kind)}
}

func scanID(row sdk.Scanner, id *string) error { return row.Scan(id) }

func (r *request) tenant() string { return r.who.Principal.TenantID }

// entity names a kind of record of this module, so that two modules never share codes or tags.
func (r *request) entity(kind string) string { return r.module + "." + kind }
