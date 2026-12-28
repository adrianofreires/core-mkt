package staff

import (
	"cmp"
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Kind is the people of the team, as records.
const Kind = "member"

// InvitationsPath is the other page of the team.
const InvitationsPath = "/app/invitations"

const manage = "core.memberships.manage"

// The values of the filter of the situation, and of [sdk.Row.State].
const (
	active    = string(auth.MembershipActive)
	suspended = string(auth.MembershipSuspended)
)

// Pages are the list of the team and that of the invitations, which share a page of the menu.
func Pages() []modules.Page {
	return []modules.Page{{Path: Path, Label: "core.member.people"}, {Path: InvitationsPath, Label: "core.member.invitations"}}
}

// Resources returns the list of the team. Only whoever manages the team opens it, so its functions read as the system.
func Resources() []*modules.Resource {
	return []*modules.Resource{{
		Module: modules.CoreID, Allow: (*auth.Principal).CanManageTeam, Audits: true, Heading: "core.member.title", Registers: true,
		Pages: func(*auth.Principal) []modules.Page { return Pages() },
		Counts: func(ctx context.Context, tx sdk.Tx) (map[string]int, error) {
			raw, who := modules.Core(tx)
			var open int
			err := raw.QueryRowContext(ctx, `
				SELECT count(*) FROM core.invitations
				WHERE tenant_id = $1 AND actor_type = 'agency_member' AND accepted_at IS NULL AND revoked_at IS NULL`, who.Principal.TenantID).Scan(&open)

			return map[string]int{InvitationsPath: open}, err
		},
		Resource: sdk.Resource{
			Kind: Kind, Path: "team", Icon: sdk.IconPeople, Read: manage, Write: manage,
			List: list, Matching: matching, ExportMany: export, ExportHelp: "core.member.export_help", Briefs: briefs,
		},
	}}
}

const from = `
	FROM core.memberships m
	JOIN core.users u ON u.id = m.user_id
	JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id
	LEFT JOIN core.member_profiles p ON p.tenant_id = m.tenant_id AND p.membership_id = m.id
	WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member' AND m.status IN ('active', 'suspended') AND m.deleted_at IS NULL`

const byName = ` ORDER BY LOWER(u.full_name), m.id`

func which(tenant string, q sdk.ListQuery) *sdk.Where {
	where := sdk.NewWhere(tenant)
	where.Narrow(q, "m.id", "")
	if chosen := q.Chosen("status", active); len(chosen) > 0 {
		where.And(`m.status = ANY(?::text[])`, chosen)
	}
	if chosen := q.Chosen("role"); len(chosen) > 0 {
		where.And(`m.role_id::text = ANY(?::text[])`, chosen)
	}
	if search := strings.TrimSpace(q.Search); search != "" {
		// Every word in the name, the e-mail, or the job title, or else the digits of a phone.
		where.And(`NOT EXISTS (SELECT 1 FROM UNNEST(?::text[]) w (word)
				WHERE STRPOS(core.search_text(CONCAT_WS(E'\n', u.full_name, u.email, p.job_title)), core.search_text(w.word)) = 0)
			OR ? !~ '[^0-9 +().-]' AND LENGTH(REGEXP_REPLACE(?, '[^0-9]', '', 'g')) >= 4
				AND STRPOS(REGEXP_REPLACE(p.phone, '[^0-9]', '', 'g'), REGEXP_REPLACE(?, '[^0-9]', '', 'g')) > 0`, strings.Fields(search), search, search, search)
	}

	return where
}

// open runs fn as the system, for the person of a request who manages the team.
func open(ctx context.Context, tx sdk.Tx, fn func(raw *sql.Tx, p *auth.Principal) error) error {
	raw, who := modules.Core(tx)
	if !who.Principal.CanManageTeam() {
		return sdk.ErrNotFound
	}

	return rls.AsSystem(ctx, raw, func() error { return fn(raw, who.Principal) })
}

func idsOf(ctx context.Context, raw *sql.Tx, where *sdk.Where, limit int) ([]string, error) {
	rows, err := raw.QueryContext(ctx, `SELECT m.id::text`+from+where.String()+byName+` LIMIT `+where.Arg(limit), where.Args...)

	return sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
}

func matching(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) (ids []string, err error) {
	err = open(ctx, tx, func(raw *sql.Tx, p *auth.Principal) error {
		ids, err = idsOf(ctx, raw, which(p.TenantID, q), limit)

		return err
	})

	return ids, err
}

// people reads what a list or a file shows about these people, by name.
func people(ctx context.Context, raw *sql.Tx, p *auth.Principal, ids []string) ([]auth.Member, map[string]Profile, error) {
	members, err := auth.MembersIn(ctx, raw, p, ids...)
	if err != nil {
		return nil, nil, err
	}
	profiles, err := Profiles(ctx, raw, p.TenantID, ids...)

	return members, profiles, err
}

func list(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{
		Rows: []sdk.Row{}, Empty: "core.member.no_match",
		Columns: []sdk.Column{
			{Label: "core.invitations.role"}, {Label: "core.clients.phone", Wide: true}, {Label: "core.member.seen", Wide: true}, {Label: "core.member.active"},
		},
	}

	return page, open(ctx, tx, func(raw *sql.Tx, p *auth.Principal) error {
		where := which(p.TenantID, q)
		if err := raw.QueryRowContext(ctx, `SELECT count(*)`+from+where.String(), where.Args...).Scan(&page.Total); err != nil {
			return err
		}
		if q.After != "" {
			where.And(`(LOWER(u.full_name), m.id) > (
				SELECT LOWER(lu.full_name), l.id FROM core.memberships l JOIN core.users lu ON lu.id = l.user_id WHERE l.tenant_id = m.tenant_id AND l.id = ?::uuid)`, q.After)
		}
		ids, err := idsOf(ctx, raw, where, sdk.PageSize+1)
		if err != nil {
			return err
		}
		if len(ids) > sdk.PageSize {
			ids, page.More = ids[:sdk.PageSize], true
		}
		members, profiles, err := people(ctx, raw, p, ids)
		if err != nil {
			return err
		}
		zone, err := time.LoadLocation(p.Timezone)
		if err != nil {
			return err
		}
		for _, m := range members {
			page.Rows = append(page.Rows, row(m, profiles[m.ID], zone))
		}
		page.Filters, err = filters(ctx, raw, p, q)

		return err
	})
}

func row(m auth.Member, profile Profile, zone *time.Location) sdk.Row {
	face := sdk.PersonCell(sdk.Person{Name: m.Name})
	face.Image = profile.Photo
	role := sdk.TextCell(m.Role.CustomName)
	if m.Role.CustomName == "" {
		role = sdk.LabelCell(m.Role.NameKey)
	}
	if profile.JobTitle != "" {
		role.Mark = &sdk.Mark{Text: profile.JobTitle}
	}
	phone, seen, state := sdk.NoValue("core.contact.no_phone"), sdk.NoValue("core.member.never"), sdk.LabelCell("core.member.is_active")
	if profile.Phone != "" {
		phone = sdk.TextCell(profile.Phone)
	}
	if m.SeenAt != nil {
		seen = sdk.MomentCell(m.SeenAt.In(zone).Format("2006-01-02T15:04"))
	}
	if m.Status == auth.MembershipSuspended {
		state = sdk.LabelCell("core.member.is_inactive")
	}
	line := sdk.Row{
		ID: m.ID, Title: m.Name, Within: m.Email, Picture: &face, State: string(m.Status), Muted: m.Status == auth.MembershipSuspended, Own: m.Manageable,
		Cells: []sdk.Cell{role, phone, seen, state},
	}
	if m.Self {
		line.Marks = []sdk.Mark{{Label: "core.team.you"}}
	}

	return line
}

func filters(ctx context.Context, raw *sql.Tx, p *auth.Principal, q sdk.ListQuery) ([]sdk.Filter, error) {
	rows, err := raw.QueryContext(ctx, `
		SELECT r.id::text, CASE WHEN r.custom_name IS NULL THEN COALESCE(r.name_key, '') ELSE '' END, COALESCE(r.custom_name, '')
		FROM core.roles r WHERE r.tenant_id = $1 AND r.actor_scope = 'agency' AND r.deleted_at IS NULL
		ORDER BY r.is_system DESC, r.created_at, r.slug`, p.TenantID)
	roles, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *sdk.Option) error { return row.Scan(&one.Value, &one.Label, &one.Text) })

	return []sdk.Filter{
		{Name: "status", Label: "core.member.situation", Value: q.Chosen("status", active), Usual: []string{active}, Options: []sdk.Option{
			{Value: active, Label: "core.member.active_many"}, {Value: suspended, Label: "core.member.inactive_many"},
		}},
		{Name: "role", Label: "core.invitations.role", Options: roles, Value: q.Chosen("role")},
	}, err
}

func export(ctx context.Context, tx sdk.Tx, ids []string, paper bool) (*sdk.Exported, error) {
	table := sdk.Table{Name: "team", Columns: []string{"name", "email", "role", "job_title", "phone", "links", "clients", "status", "since", "last_access"}}
	var members []auth.Member
	var profiles map[string]Profile
	var zone *time.Location
	if err := open(ctx, tx, func(raw *sql.Tx, p *auth.Principal) (err error) {
		if zone, err = time.LoadLocation(p.Timezone); err != nil {
			return err
		}
		members, profiles, err = people(ctx, raw, p, ids)

		return err
	}); err != nil || len(members) == 0 {
		return &sdk.Exported{}, err
	}
	var failed error
	say := func(key string) string {
		text, err := tx.Text(key, nil)
		failed = cmp.Or(failed, err)

		return text
	}
	doc := &sdk.Document{Title: say("core.member.title")}
	for _, m := range members {
		profile, role := profiles[m.ID], m.Role.CustomName
		if role == "" {
			role = say(m.Role.NameKey)
		}
		scope, state := say("core.data_scope."+string(m.DataScope)), say("core.member.is_active")
		if m.Status == auth.MembershipSuspended {
			state = say("core.member.is_inactive")
		}
		links, since, seen := strings.Join(profile.Links, " "), m.JoinedAt.In(zone).Format(time.DateOnly), ""
		if m.SeenAt != nil {
			seen = m.SeenAt.In(zone).Format("2006-01-02 15:04")
		}
		table.IDs = append(table.IDs, m.ID)
		table.Rows = append(table.Rows, []string{m.Name, m.Email, role, profile.JobTitle, profile.Phone, links, scope, state, since, seen})
		if !paper {
			continue
		}
		joined, err := tx.Date(since)
		if err != nil {
			return nil, err
		}
		part := sdk.DocumentPart{ID: m.ID, Title: m.Name}
		for _, fact := range [][2]string{
			{"core.clients.email", m.Email}, {"core.invitations.role", role}, {"core.member.job_title", profile.JobTitle}, {"core.clients.phone", profile.Phone},
			{"core.member.links", links}, {"core.team.data_scope", scope}, {"core.member.situation", state}, {"core.member.since", joined},
		} {
			if fact[1] != "" {
				part.Facts = append(part.Facts, sdk.DocumentFact{Name: say(fact[0]), Value: fact[1]})
			}
		}
		doc.Parts = append(doc.Parts, part)
	}
	if paper {
		return &sdk.Exported{Document: doc}, failed
	}

	return &sdk.Exported{Tables: []sdk.Table{table}}, failed
}

// briefs names people, for the messages about their custom fields.
func briefs(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
	found := map[string]sdk.Brief{}

	return found, open(ctx, tx, func(raw *sql.Tx, p *auth.Principal) error {
		members, err := auth.MembersIn(ctx, raw, p, ids...)
		for _, m := range members {
			found[m.ID] = sdk.Brief{Title: m.Name}
		}

		return err
	})
}
