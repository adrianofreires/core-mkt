package announcements

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/entity"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Whom an announcement is for, on each side.
const (
	Everybody = "all"
	Roles     = "roles"
	People    = "people"
	Groups    = "groups"
	Clients   = "clients"
)

// For is whom it is for on one side: everybody, or some of them. IDs are of what By says.
type For struct {
	By  string   `json:"by"`
	IDs []string `json:"ids"`
}

// State is what there is of an announcement now.
type State string

// The states, in the order of the page.
const (
	On     State = "on"
	Next   State = "next"
	Drafts State = "draft"
	Over   State = "over"
)

// Row is an announcement for who takes care of them.
type Row struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	HTML  string `json:"html"`
	State State  `json:"state"`
	// Team and Clients are nil when it is for nobody of that side.
	Team    *For `json:"team"`
	Clients *For `json:"clients"`
	// From is a moment on the clock of the agency, and Until the last day. A draft may have no start.
	From  string `json:"from"`
	Until string `json:"until"`
	// Ended is when somebody ended it before, on that clock, or empty.
	Ended    string `json:"ended"`
	Loud     bool   `json:"loud"`
	Confirms bool   `json:"confirms"`
	ByMail   bool   `json:"byMail"`
	Revision int    `json:"revision"`
	// Confirmed and Reached count people, for one that asks them to confirm.
	Confirmed int `json:"confirmed"`
	Reached   int `json:"reached"`

	Custom []sdk.CustomValue `json:"custom"`
}

// Desk is where somebody takes care of the announcements, inside a transaction of [modules.Registry].
type Desk struct {
	tx   sdk.Tx
	raw  *sql.Tx
	who  modules.Who
	reg  *modules.Registry
	door portal.Door
}

// In opens it. The caller has checked CanManageAnnouncements.
func In(tx sdk.Tx, reg *modules.Registry, door portal.Door) *Desk {
	raw, who := modules.Core(tx)

	return &Desk{tx, raw, who, reg, door}
}

func (d *Desk) p() *auth.Principal { return d.who.Principal }

func (d *Desk) asSystem(ctx context.Context, fn func() error) error {
	return rls.AsSystem(ctx, d.raw, fn)
}

// Whoever does not see every client learns nothing of what goes to them, not even that it exists.
func (d *Desk) theirs() string {
	if d.p().CanAnnounceToClients() {
		return ""
	}

	return ` AND a.for_clients IS NULL`
}

const (
	clock  = "2006-01-02T15:04"
	fields = `a.id::text, a.title, a.html, COALESCE(a.for_team, ''), ARRAY_TO_JSON(CASE a.for_team WHEN 'roles' THEN a.team_roles WHEN 'people' THEN a.team_people ELSE '{}' END)::text,
		COALESCE(a.for_clients, ''), ARRAY_TO_JSON(CASE a.for_clients WHEN 'groups' THEN a.client_groups WHEN 'clients' THEN a.client_ids ELSE '{}' END)::text,
		a.starts_at, a.ends_at, a.ended_at, a.draft, a.loud, a.confirms, a.by_mail, a.revision`
	isOver = `(NOT a.draft AND (a.ended_at IS NOT NULL OR a.ends_at IS NOT NULL AND a.ends_at <= NOW()))`
)

func (d *Desk) read(ctx context.Context, where string, args ...any) (all []Row, err error) {
	err = d.asSystem(ctx, func() error {
		zone, err := zoneOf(ctx, d.raw, d.p().TenantID)
		if err != nil {
			return err
		}
		now := time.Now()
		rows, err := d.raw.QueryContext(ctx, `SELECT `+fields+` FROM core.announcements a WHERE a.tenant_id = $1`+d.theirs()+where, append([]any{d.p().TenantID}, args...)...)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *Row) error {
			var team, teamIDs, theirs, theirIDs string
			var from, until, ended sql.NullTime
			var draft bool
			if err := row.Scan(&one.ID, &one.Title, &one.HTML, &team, &teamIDs, &theirs, &theirIDs, &from, &until, &ended, &draft, &one.Loud, &one.Confirms, &one.ByMail, &one.Revision); err != nil {
				return err
			}
			for _, side := range []struct {
				by, ids string
				to      **For
			}{{team, teamIDs, &one.Team}, {theirs, theirIDs, &one.Clients}} {
				if side.by == "" {
					continue
				}
				*side.to = &For{By: side.by}
				if err := json.Unmarshal([]byte(side.ids), &(*side.to).IDs); err != nil {
					return err
				}
			}
			if from.Valid {
				one.From = from.Time.In(zone).Format(clock)
			}
			if until.Valid {
				one.Until = lastDay(until.Time, zone)
			}
			if ended.Valid {
				one.Ended = ended.Time.In(zone).Format(clock)
			}
			switch {
			case draft:
				one.State = Drafts
			case ended.Valid || until.Valid && !until.Time.After(now):
				one.State = Over
			case from.Time.After(now):
				one.State = Next
			default:
				one.State = On
			}
			one.Custom = []sdk.CustomValue{}

			return nil
		})

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("announcements: read: %w", err)
	}

	return all, nil
}

// All returns every announcement that the person takes care of, and only the latest of those that ended. more reports that
// there are older ones.
func (d *Desk) All(ctx context.Context) (all []Row, more bool, err error) {
	if all, err = d.read(ctx, ` AND NOT `+isOver+` ORDER BY a.starts_at DESC NULLS LAST, a.created_at DESC, a.id`); err != nil {
		return nil, false, err
	}
	over, err := d.read(ctx, ` AND `+isOver+` ORDER BY COALESCE(a.ended_at, a.ends_at) DESC, a.id LIMIT $2`, mostOver+1)
	if err != nil {
		return nil, false, err
	}
	if more = len(over) > mostOver; more {
		over = over[:mostOver]
	}
	all = append(append([]Row{}, all...), over...)
	asking := []string{}
	for _, one := range all {
		if one.Confirms && (one.State == On || one.State == Over) {
			asking = append(asking, one.ID)
		}
	}
	people, err := d.audience(ctx, asking...)
	if err != nil {
		return nil, false, err
	}
	for i := range all {
		for _, person := range people[all[i].ID] {
			all[i].Reached++
			if person.read.Valid {
				all[i].Confirmed++
			}
		}
		values, _, err := modules.CustomValues(ctx, d.tx, d.reg.Core(Kind), all[i].ID)
		if err != nil {
			return nil, false, err
		}
		all[i].Custom = append(all[i].Custom, slices.DeleteFunc(values, func(value sdk.CustomValue) bool { return value.Cell.Label == "core.fields.no_value" })...)
	}

	return all, more, nil
}

// Find returns one that the person takes care of, or sdk.ErrNotFound.
func (d *Desk) Find(ctx context.Context, id string) (*Row, error) {
	return d.find(ctx, id, "")
}

func (d *Desk) find(ctx context.Context, id, lock string) (*Row, error) {
	if !sdk.IsID(id) {
		return nil, sdk.ErrNotFound
	}
	all, err := d.read(ctx, ` AND a.id = $2`+lock, id)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, sdk.ErrNotFound
	}

	return &all[0], nil
}

// person is somebody whom an announcement reaches now. client and contact are of who enters the portal.
type person struct {
	announcement, member, user, name, email, locale string
	roleKey, roleName                               string
	client, clientName, contact                     string
	read                                            sql.NullTime
}

// audience is who these announcements reach, by the ID of each one, in the order of the names. It has the rules of
// forThem, for everybody at once. tx is of the system.
func audience(ctx context.Context, tx *sql.Tx, door portal.Door, tenant, member string, ids ...string) (map[string][]person, error) {
	if len(ids) == 0 {
		return map[string][]person{}, nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT f.*, w.read_at FROM (
			SELECT a.id::text AS announcement, m.id::text AS member, u.id::text AS person, u.full_name AS name, u.email, COALESCE(u.preferred_locale, t.default_locale) AS locale,
				COALESCE(r.name_key, ''), COALESCE(r.custom_name, ''), '' AS client, '', ''
			FROM core.announcements a JOIN core.tenants t ON t.id = a.tenant_id
			JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL
			JOIN core.users u ON u.id = m.user_id AND u.status = 'active' AND u.deleted_at IS NULL
			JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id
			WHERE a.tenant_id = $1 AND a.id = ANY($2::uuid[]) AND ($3 = '' OR m.id::text = $3) AND `+forTeam+`
			UNION ALL
			SELECT a.id::text, m.id::text, u.id::text, k.display_name, u.email, COALESCE(u.preferred_locale, k.locale, t.default_locale), '', '', c.id::text, c.display_name, k.id::text
			FROM core.announcements a JOIN core.tenants t ON t.id = a.tenant_id
			JOIN core.portal_accesses x ON x.tenant_id = a.tenant_id
			JOIN core.parties c ON c.tenant_id = x.tenant_id AND c.id = x.party_id AND c.status = 'active' AND c.deleted_at IS NULL
			JOIN core.parties k ON k.tenant_id = x.tenant_id AND k.id = x.contact_id AND k.deleted_at IS NULL
			JOIN core.memberships m ON m.tenant_id = x.tenant_id AND m.id = x.membership_id AND m.status = 'active' AND m.deleted_at IS NULL
			JOIN core.users u ON u.id = m.user_id AND u.status = 'active' AND u.deleted_at IS NULL
			WHERE a.tenant_id = $1 AND a.id = ANY($2::uuid[]) AND ($3 = '' OR m.id::text = $3) AND `+forClient+`
		) f LEFT JOIN core.announcement_people w ON w.tenant_id = $1 AND w.announcement_id::text = f.announcement AND w.membership_id::text = f.member
		ORDER BY LOWER(f.name), f.client <> '', f.member`, tenant, ids, member)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, p *person) error {
		return row.Scan(&p.announcement, &p.member, &p.user, &p.name, &p.email, &p.locale, &p.roleKey, &p.roleName, &p.client, &p.clientName, &p.contact, &p.read)
	})
	if err != nil {
		return nil, fmt.Errorf("announcements: find whom they reach: %w", err)
	}
	found := map[string][]person{}
	for _, p := range all {
		if p.client == "" || door.Lets(p.email) {
			found[p.announcement] = append(found[p.announcement], p)
		}
	}

	return found, nil
}

func (d *Desk) audience(ctx context.Context, ids ...string) (found map[string][]person, err error) {
	err = d.asSystem(ctx, func() error {
		found, err = audience(ctx, d.raw, d.door, d.p().TenantID, "", ids...)

		return err
	})

	return found, err
}

// Choice is one of what somebody may choose in the form.
type Choice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Role is of a person, and the others of a client: its groups, and how many contacts enter the portal.
	Role     string   `json:"role,omitempty"`
	Groups   []string `json:"groups,omitempty"`
	Contacts int      `json:"contacts,omitzero"`
}

// Choices are for whom one may be.
type Choices struct {
	Roles  []Choice `json:"roles"`
	People []Choice `json:"people"`
	// ToClients is why the person may not write to the clients: off, scope, or empty when they may.
	ToClients string   `json:"toClients"`
	Groups    []Choice `json:"groups"`
	Clients   []Choice `json:"clients"`
	// Now is the time on the clock of the agency, and Usual the last day that a new one starts with.
	Now   string `json:"now"`
	Usual string `json:"usual"`
}

// Choices returns them. Whoever does not see every client gets none of them.
func (d *Desk) Choices(ctx context.Context) (all Choices, err error) {
	all = Choices{Roles: []Choice{}, People: []Choice{}, Groups: []Choice{}, Clients: []Choice{}}
	tenant := d.p().TenantID
	err = d.asSystem(ctx, func() error {
		zone, err := zoneOf(ctx, d.raw, tenant)
		if err != nil {
			return err
		}
		now := time.Now().In(zone)
		all.Now, all.Usual = now.Format(clock), now.AddDate(0, 0, UsualDays).Format(time.DateOnly)
		rows, err := d.raw.QueryContext(ctx, `
			SELECT r.id::text, COALESCE(r.name_key, ''), COALESCE(r.custom_name, '') FROM core.roles r
			WHERE r.tenant_id = $1 AND r.actor_scope = 'agency' AND r.deleted_at IS NULL ORDER BY r.is_system DESC, r.created_at, r.slug`, tenant)
		if all.Roles, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *Choice) error {
			var key, name string
			if err := row.Scan(&one.ID, &key, &name); err != nil {
				return err
			}
			one.Name, err = d.nameOf(key, name)

			return err
		}); err != nil {
			return err
		}
		rows, err = d.raw.QueryContext(ctx, `
			SELECT m.id::text, u.full_name, m.role_id::text FROM core.memberships m JOIN core.users u ON u.id = m.user_id AND u.status = 'active' AND u.deleted_at IS NULL
			WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL ORDER BY LOWER(u.full_name), m.id`, tenant)
		if all.People, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *Choice) error { return row.Scan(&one.ID, &one.Name, &one.Role) }); err != nil {
			return err
		}
		if !d.p().CanAnnounceToClients() {
			all.ToClients = "scope"

			return nil
		}
		on, err := d.opened(ctx)
		if !on {
			all.ToClients = "off"
		}
		if err != nil {
			return err
		}
		groups, err := clients.AllGroups(ctx, d.raw, d.p())
		for _, one := range groups {
			all.Groups = append(all.Groups, Choice{ID: one.ID, Name: one.Name})
		}
		if err != nil {
			return err
		}

		return d.clients(ctx, &all)
	})
	all.Roles, all.People = append([]Choice{}, all.Roles...), append([]Choice{}, all.People...)

	return all, err
}

func (d *Desk) clients(ctx context.Context, all *Choices) error {
	rows, err := d.raw.QueryContext(ctx, `
		SELECT c.id::text, c.display_name,
			ARRAY_TO_JSON(ARRAY(SELECT g.group_id::text FROM core.client_group_links g WHERE g.tenant_id = c.tenant_id AND g.party_id = c.id))::text,
			ARRAY_TO_JSON(ARRAY(SELECT u.email FROM core.portal_accesses x JOIN core.memberships m ON m.tenant_id = x.tenant_id AND m.id = x.membership_id AND m.status = 'active' AND m.deleted_at IS NULL
				JOIN core.users u ON u.id = m.user_id AND u.status = 'active' AND u.deleted_at IS NULL
				JOIN core.parties k ON k.tenant_id = x.tenant_id AND k.id = x.contact_id AND k.deleted_at IS NULL
				WHERE x.tenant_id = c.tenant_id AND x.party_id = c.id))::text
		FROM core.parties c JOIN core.party_roles r ON r.tenant_id = c.tenant_id AND r.party_id = c.id AND r.role_type = 'client'
		WHERE c.tenant_id = $1 AND c.status = 'active' AND c.deleted_at IS NULL ORDER BY core.search_text(c.display_name), c.id`, d.p().TenantID)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *Choice) error {
		var groups, emails string
		if err := row.Scan(&one.ID, &one.Name, &groups, &emails); err != nil {
			return err
		}
		var some []string
		if err := errors.Join(json.Unmarshal([]byte(groups), &one.Groups), json.Unmarshal([]byte(emails), &some)); err != nil {
			return err
		}
		one.Contacts = len(slices.DeleteFunc(some, func(email string) bool { return !d.door.Lets(email) }))

		return nil
	})
	all.Clients = append(all.Clients, found...)

	return err
}

// nameOf is the name of a role: one of the system has a key.
func (d *Desk) nameOf(key, name string) (string, error) {
	if key == "" || name != "" {
		return name, nil
	}

	return d.reg.Texts().Translate(d.who.Locale, key, nil)
}

// opened reports whether the clients see announcements at all. The transaction is of the system.
func (d *Desk) opened(ctx context.Context) (on bool, err error) {
	if !d.door.Exists() {
		return false, nil
	}

	return portal.ShowsAnnouncements(ctx, d.raw, d.p().TenantID)
}

// Params are what the form sent.
type Params struct {
	Title, HTML   string
	Team, Clients *For
	// From is empty for now, and Until for until somebody ends it.
	From, Until            string
	Loud, Confirms, ByMail bool
	// Draft keeps it without publishing.
	Draft bool
	// Again shows it to who has read it, too.
	Again bool
	// Revision is that of what the person had on their screen.
	Revision int

	starts, ends sql.NullTime
}

func problem(field, name string, values map[string]any) modules.Invalid {
	return modules.Invalid{Field: field, Key: "core.announcements." + name, Values: values}
}

// Check locks the announcement, unless id is empty, prepares what the person sent, and says what is wrong with it.
func (d *Desk) Check(ctx context.Context, id string, params *Params) (wrong []modules.Invalid, err error) {
	var old *Row
	if id != "" {
		if old, err = d.find(ctx, id, ` FOR UPDATE`); err != nil {
			return nil, err
		}
		if old.State == Over || old.State == On && params.Draft {
			return nil, sdk.ErrNotFound
		}
		if old.Revision != params.Revision {
			return nil, &sdk.Changed{Key: "core.announcements.changed"}
		}
	}
	if params.Clients != nil && !d.p().CanAnnounceToClients() {
		return nil, sdk.ErrNotFound
	}
	params.Title, params.HTML = strings.Join(strings.Fields(params.Title), " "), sdk.Rich(params.HTML)
	if params.Title == "" {
		wrong = append(wrong, problem("title", "needs_title", nil))
	} else if utf8.RuneCountInString(params.Title) > MaxTitle {
		wrong = append(wrong, problem("title", "long_title", map[string]any{"max": MaxTitle}))
	}
	if params.HTML == "" && !params.Draft {
		wrong = append(wrong, problem("html", "needs_text", nil))
	} else if len(params.HTML) > sdk.MaxRich {
		wrong = append(wrong, problem("html", "long_text", nil))
	}
	whom, err := d.checkWhom(ctx, old, params)
	if err != nil {
		return nil, err
	}
	when, err := d.checkWhen(ctx, old, params)

	return slices.Concat(wrong, whom, when), err
}

func (d *Desk) checkWhom(ctx context.Context, old *Row, params *Params) (wrong []modules.Invalid, err error) {
	if params.Team == nil && params.Clients == nil {
		if params.Draft {
			return nil, nil
		}

		return []modules.Invalid{problem("whom", "needs_whom", nil)}, nil
	}
	if params.Clients != nil && (old == nil || old.Clients == nil) {
		var on bool
		if err := d.asSystem(ctx, func() error {
			on, err = d.opened(ctx)

			return err
		}); err != nil {
			return nil, err
		}
		if !on {
			return []modules.Invalid{problem("whom", "portal_off", nil)}, nil
		}
	}
	for side, of := range map[*For]map[string]string{
		params.Team: {
			Roles:  `SELECT id::text FROM core.roles WHERE tenant_id = $1 AND actor_scope = 'agency' AND deleted_at IS NULL AND id = ANY($2::uuid[])`,
			People: `SELECT id::text FROM core.memberships WHERE tenant_id = $1 AND actor_type = 'agency_member' AND status = 'active' AND deleted_at IS NULL AND id = ANY($2::uuid[])`,
		},
		params.Clients: {
			Groups: `SELECT id::text FROM core.client_groups WHERE tenant_id = $1 AND id = ANY($2::uuid[])`,
			Clients: `SELECT c.id::text FROM core.parties c JOIN core.party_roles r ON r.tenant_id = c.tenant_id AND r.party_id = c.id AND r.role_type = 'client'
				WHERE c.tenant_id = $1 AND c.status = 'active' AND c.deleted_at IS NULL AND c.id = ANY($2::uuid[])`,
		},
	} {
		if side == nil {
			continue
		}
		if side.By == Everybody {
			side.IDs = nil

			continue
		}
		query, known := of[side.By]
		if !known {
			return nil, sdk.ErrNotFound
		}
		// Somebody may have left, or a group may be gone, since the form opened.
		if err := d.asSystem(ctx, func() error {
			rows, err := d.raw.QueryContext(ctx, query, d.p().TenantID, slices.DeleteFunc(append([]string{}, side.IDs...), func(id string) bool { return !sdk.IsID(id) }))
			side.IDs, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

			return err
		}); err != nil {
			return nil, err
		}
		if len(side.IDs) == 0 && !params.Draft && len(wrong) == 0 {
			wrong = append(wrong, problem("whom", "needs_some", nil))
		}
	}

	return wrong, nil
}

func (d *Desk) checkWhen(ctx context.Context, old *Row, params *Params) (wrong []modules.Invalid, err error) {
	var zone *time.Location
	if err := d.asSystem(ctx, func() error {
		zone, err = zoneOf(ctx, d.raw, d.p().TenantID)

		return err
	}); err != nil {
		return nil, err
	}
	now := time.Now()
	start := now
	switch {
	case old != nil && old.State == On: // It has already started.
	case params.From != "":
		at, err := time.ParseInLocation(clock, params.From, zone)
		if err != nil {
			return []modules.Invalid{problem("from", "wrong_date", nil)}, nil
		}
		if !at.After(now) && !params.Draft {
			return []modules.Invalid{problem("from", "past", nil)}, nil
		}
		params.starts, start = sql.NullTime{Time: at, Valid: true}, at
	case !params.Draft:
		params.starts = sql.NullTime{Time: now, Valid: true}
	}
	if params.Until != "" {
		day, err := time.ParseInLocation(time.DateOnly, params.Until, zone)
		if err != nil {
			return []modules.Invalid{problem("until", "wrong_date", nil)}, nil
		}
		params.ends = sql.NullTime{Time: day.AddDate(0, 0, 1), Valid: true}
		if !params.Draft && !params.ends.Time.After(start) {
			return []modules.Invalid{problem("until", "ends_before", nil)}, nil
		}
	}

	return nil, nil
}

// Save keeps what Check accepted, and returns the ID of the announcement and what became of it.
func (d *Desk) Save(ctx context.Context, id string, params *Params) (string, State, error) {
	args := []any{d.p().TenantID, cmp.Or(id, sdk.NewID()), params.Title, params.HTML, params.Loud, params.Confirms, params.ByMail, params.Draft, params.starts, params.ends}
	for _, side := range []struct {
		to   *For
		some [2]string
	}{{params.Team, [2]string{Roles, People}}, {params.Clients, [2]string{Groups, Clients}}} {
		by, first, second := sql.NullString{}, []string{}, []string{}
		if side.to != nil {
			by = sql.NullString{String: side.to.By, Valid: true}
			switch side.to.By {
			case side.some[0]:
				first = append(first, side.to.IDs...)
			case side.some[1]:
				second = append(second, side.to.IDs...)
			}
		}
		args = append(args, by, first, second)
	}
	state := On
	err := d.asSystem(ctx, func() error {
		if id == "" {
			id = args[1].(string)
			if _, err := d.raw.ExecContext(ctx, `
				INSERT INTO core.announcements (tenant_id, id, title, html, loud, confirms, by_mail, draft, starts_at, ends_at,
					for_team, team_roles, team_people, for_clients, client_groups, client_ids, author_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::uuid[], $13::uuid[], $14, $15::uuid[], $16::uuid[], $17)`, append(args, d.p().MembershipID)...); err != nil {
				return err
			}
		} else if _, err := d.raw.ExecContext(ctx, `
			UPDATE core.announcements SET title = $3, html = $4, loud = $5, confirms = $6, ends_at = $10,
				-- Once it is out, its start and its e-mail are what they were.
				by_mail = CASE WHEN NOT draft AND starts_at <= NOW() THEN by_mail ELSE $7 END,
				starts_at = CASE WHEN NOT draft AND starts_at <= NOW() THEN starts_at ELSE $9::timestamptz END, draft = $8,
				for_team = $11, team_roles = $12::uuid[], team_people = $13::uuid[], for_clients = $14, client_groups = $15::uuid[], client_ids = $16::uuid[],
				reminded_on = CASE WHEN $17 THEN NULL ELSE reminded_on END, revision = revision + 1, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2`, append(args, params.Again)...); err != nil {
			return err
		}
		if params.Again {
			if _, err := d.raw.ExecContext(ctx, `UPDATE core.announcement_people SET read_at = NULL, reminded_at = NULL WHERE tenant_id = $1 AND announcement_id = $2`, d.p().TenantID, id); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return "", "", fmt.Errorf("announcements: save: %w", err)
	}
	if params.Draft {
		return id, Drafts, nil
	}
	if params.starts.Valid && params.starts.Time.After(time.Now()) {
		state = Next
	}
	reached, err := d.audience(ctx, id)
	if err == nil && len(reached[id]) == 0 {
		err = &sdk.FieldError{Field: "whom", Key: "core.announcements.nobody"}
	}
	if err != nil {
		return "", "", err
	}

	return id, state, d.tell(ctx)
}

// tell refreshes the pages that the team has open. Those of the portal look every 30 seconds.
func (d *Desk) tell(ctx context.Context) error {
	return live.Tell(ctx, d.raw, d.p().TenantID, modules.CoreID)
}

func (d *Desk) change(ctx context.Context, id string, may func(*Row) bool, query string, args ...any) error {
	one, err := d.find(ctx, id, ` FOR UPDATE`)
	if err != nil {
		return err
	}
	if !may(one) {
		return sdk.ErrNotFound
	}
	if err := d.asSystem(ctx, func() error {
		changed, err := d.raw.ExecContext(ctx, query, append([]any{d.p().TenantID, id}, args...)...)
		if err != nil {
			return err
		}
		if count, err := changed.RowsAffected(); err != nil || count > 0 {
			return err
		}

		return sdk.ErrNotFound
	}); err != nil {
		return err
	}

	return d.tell(ctx)
}

// End takes one away from everybody now.
func (d *Desk) End(ctx context.Context, id string) error {
	return d.change(ctx, id, func(one *Row) bool { return one.State == On },
		`UPDATE core.announcements SET ended_at = NOW(), revision = revision + 1, updated_at = NOW() WHERE tenant_id = $1 AND id = $2`)
}

// Resume brings back one that somebody has just ended.
func (d *Desk) Resume(ctx context.Context, id string) error {
	return d.change(ctx, id, func(one *Row) bool { return one.Ended != "" },
		`UPDATE core.announcements SET ended_at = NULL, revision = revision + 1, updated_at = NOW() WHERE tenant_id = $1 AND id = $2 AND ended_at > NOW() - make_interval(secs => $3)`,
		undoFor.Seconds())
}

// Delete erases one, with who read it.
func (d *Desk) Delete(ctx context.Context, id string) error {
	if err := d.change(ctx, id, func(*Row) bool { return true }, `DELETE FROM core.announcements WHERE tenant_id = $1 AND id = $2`); err != nil {
		return err
	}

	return entity.Forget(ctx, d.raw, d.p().TenantID, d.reg.Core(Kind).ListKey(), id)
}

// Reader is somebody whom an announcement reaches, with their role or their client.
type Reader struct {
	Name  string `json:"name"`
	About string `json:"about"`
	// Read is when they confirmed, or empty.
	Read string `json:"read"`
}

// Readers are who confirmed one and who is missing.
type Readers struct {
	Missing   []Reader `json:"missing"`
	Confirmed []Reader `json:"confirmed"`
	// Reminds says that somebody may remind them now: it is on, and nobody has reminded today.
	Reminds bool `json:"reminds"`
}

// Readers returns them for one that asks people to confirm.
func (d *Desk) Readers(ctx context.Context, id string) (all Readers, err error) {
	all = Readers{Missing: []Reader{}, Confirmed: []Reader{}}
	one, err := d.Find(ctx, id)
	if err != nil {
		return all, err
	}
	if !one.Confirms || one.State != On && one.State != Over {
		return all, sdk.ErrNotFound
	}
	people, err := d.audience(ctx, id)
	if err != nil {
		return all, err
	}
	for _, p := range people[id] {
		reader := Reader{Name: p.name, About: p.clientName}
		if p.client == "" {
			if reader.About, err = d.nameOf(p.roleKey, p.roleName); err != nil {
				return all, err
			}
		}
		if p.read.Valid {
			reader.Read = p.read.Time.UTC().Format(time.RFC3339)
			all.Confirmed = append(all.Confirmed, reader)
		} else {
			all.Missing = append(all.Missing, reader)
		}
	}
	reminded, _, err := d.reminded(ctx, id)
	all.Reminds = one.State == On && !reminded && len(all.Missing) > 0

	return all, err
}

func (d *Desk) reminded(ctx context.Context, id string) (today bool, on string, err error) {
	err = d.asSystem(ctx, func() error {
		zone, err := zoneOf(ctx, d.raw, d.p().TenantID)
		if err != nil {
			return err
		}
		on = time.Now().In(zone).Format(time.DateOnly)

		return d.raw.QueryRowContext(ctx, `SELECT reminded_on IS NOT NULL AND reminded_on >= $3::date FROM core.announcements WHERE tenant_id = $1 AND id = $2`, d.p().TenantID, id, on).Scan(&today)
	})

	return today, on, err
}

// Remind puts one above every page of who has not confirmed it, and in an e-mail for who receives them. It goes once a
// day, and returns how many people it reaches.
func (d *Desk) Remind(ctx context.Context, id string) (count int, err error) {
	one, err := d.find(ctx, id, ` FOR UPDATE`)
	if err != nil {
		return 0, err
	}
	reminded, today, err := d.reminded(ctx, id)
	if err != nil {
		return 0, err
	}
	if !one.Confirms || one.State != On {
		return 0, sdk.ErrNotFound
	}
	if reminded {
		return 0, &sdk.FieldError{Field: "form", Key: "core.announcements.reminded_today"}
	}
	people, err := d.audience(ctx, id)
	if err != nil {
		return 0, err
	}
	missing := slices.DeleteFunc(people[id], func(p person) bool { return p.read.Valid })
	if len(missing) == 0 {
		return 0, sdk.ErrNotFound
	}

	return len(missing), errors.Join(d.asSystem(ctx, func() error {
		if _, err := d.raw.ExecContext(ctx, `UPDATE core.announcements SET reminded_on = $3::date WHERE tenant_id = $1 AND id = $2`, d.p().TenantID, id, today); err != nil {
			return err
		}

		return enqueue(ctx, d.raw, d.p().TenantID, id, missing, true)
	}), d.tell(ctx))
}
