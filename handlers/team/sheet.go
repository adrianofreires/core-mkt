package team

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/handlers/roles"
	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/staff"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// The page of a person has tabs, as that of a client (EM-83). Those of a module have the path of its records.
const (
	tabProfile = ""
	tabAccess  = "access"
	tabHours   = "hours"
	tabNotes   = "notes"
)

// tab is a part of the page of a person that whoever looks may open.
type tab struct {
	Name string `json:"name"`
	// Label and Group are keys of texts.
	Label string `json:"label"`
	Group string `json:"group"`
	// Count is how much is there, or nil.
	Count *int `json:"count,omitempty"`
}

// sheet is what every tab has, while the page is made.
type sheet struct {
	who      modules.Who
	member   member
	resource *modules.Resource
	props    inertia.Props
}

// Show has the first tab of a person.
func Show(r *web.Request) *web.Response {
	return show(r, tabProfile, func(s *sheet) (err error) {
		if s.props["custom"], err = customOf(r, s.who, s.member.ID); err != nil {
			return err
		}
		s.props["profile"], err = times(r).Profile(r.Context(), s.who, s.member.ID)

		return err
	})
}

// Tab has another tab of a person. It answers 404 for one that does not exist, and also for one that whoever looks may
// not see, or whose module the agency turned off.
func Tab(r *web.Request) *web.Response {
	name := r.PathValue("tab")

	return show(r, name, func(s *sheet) (err error) {
		switch id := s.member.ID; name {
		case tabAccess:
			return s.access(r)
		case tabHours:
			s.props["month"], err = times(r).Month(r.Context(), s.who, id, r.URL.Query().Get("day"))
		case tabNotes:
			all, err := files(r).Notes(r, s.who.Principal, id)
			s.props["notes"], s.props["longest"] = append([]staff.Note{}, all...), staff.LongestNote

			return err
		default:
			s.props["children"], err = records.ListOf(r, s.who, s.resource, records.OfPerson(id))
		}

		return err
	})
}

// show makes a tab: fill adds what only it has.
func show(r *web.Request, name string, fill func(*sheet) error) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	s := &sheet{who: who, props: inertia.Props{"tab": name}}
	err = s.head(r, name)
	if err == nil {
		err = fill(s)
	}
	if err != nil {
		return failure(r, err)
	}

	return page.Render(r, "Member", "core.member.title", s.props)
}

// head has what is above every tab, and finds the one that the address names.
func (s *sheet) head(r *web.Request, name string) (err error) {
	p := s.who.Principal
	if s.member, err = find(r, p); err != nil {
		return err
	}
	works := records.OfPeople(services.From(r.Context()).Modules, p)
	tabs, err := s.tabs(r, works)
	if err != nil {
		return err
	}
	known := false
	for _, one := range tabs {
		known = known || one.Name == name
	}
	if !known {
		return auth.ErrNotFound
	}
	for _, resource := range works {
		if resource.Path == name {
			s.resource = resource
		}
	}
	s.props["member"], s.props["tabs"] = s.member, tabs
	exposed, err := passwordsOf(r, s.who, s.member.ID, true)
	if exposed != nil {
		s.props["exposed"] = exposed
	}

	return err
}

// tabs are those that whoever looks may open, in groups. A module that is off, or that they may not read, has none.
func (s *sheet) tabs(r *web.Request, works []*modules.Resource) ([]tab, error) {
	const person, work, private = "core.member.group_person", "core.member.group_work", "core.member.group_private"
	all := []tab{
		{Name: tabProfile, Label: "core.member.tab_profile", Group: person},
		{Name: tabAccess, Label: "core.member.tab_access", Group: person},
	}
	for _, resource := range works {
		count, err := records.CountOf(r, s.who, resource, records.OfPerson(s.member.ID))
		if err != nil {
			return nil, err
		}
		all = append(all, tab{Name: resource.Path, Label: records.TitleOf(resource), Group: work, Count: &count})
	}
	if s.who.Principal.HasPermission(hours.Team) {
		all = append(all, tab{Name: tabHours, Label: "core.member.tab_hours", Group: work})
	}

	return append(all, tab{Name: tabNotes, Label: "core.member.tab_notes", Group: private}), nil
}

// access has the forms that change what someone may do, and what each role allows.
func (s *sheet) access(r *web.Request) error {
	p := s.who.Principal
	assignable, err := store(r).AssignableRoles(r, p)
	if err != nil {
		return err
	}
	all, ids := make([]role, len(assignable)), []string{s.member.RoleID}
	for i, a := range assignable {
		name, err := form.RoleName(r, a)
		if err != nil {
			return err
		}
		all[i], ids = role{a.ID, name, string(a.DataScope), a.System}, append(ids, a.ID)
	}
	allows, err := roles.Allowed(r, p, ids...)
	if err != nil {
		return err
	}
	s.props["roles"], s.props["dataScopes"], s.props["allows"], s.props["canDuplicate"] = all, auth.DataScopes, allows, p.CanManageRoles()

	return nil
}

// find returns the person of the route.
func find(r *web.Request, p *auth.Principal) (member, error) {
	m, err := store(r).TeamMember(r, p, r.PathValue("member"))
	if err != nil {
		return member{}, err
	}
	name, err := form.RoleName(r, m.Role)
	if err != nil {
		return member{}, err
	}
	profile, err := files(r).Of(r, p, m.ID)

	return member{
		ID: m.ID, Name: m.Name, Email: m.Email, RoleID: m.Role.ID, Role: name, DataScope: string(m.DataScope),
		Suspended: m.Status == auth.MembershipSuspended, HasSecondFactor: m.HasSecondFactor,
		Self: m.Self, Manageable: m.Manageable, JoinedAt: m.JoinedAt, SeenAt: m.SeenAt, Profile: profile,
	}, err
}

func whoOf(r *web.Request) (modules.Who, error) {
	principal, err := auth.MustPrincipalFromContext(r.Context())

	return modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}, err
}

func times(r *web.Request) *hours.Store {
	return &hours.Store{DB: db.From(r).Pool(), Reg: services.From(r.Context()).Modules}
}

func customOf(r *web.Request, who modules.Who, id string) (values []sdk.CustomValue, err error) {
	registry := services.From(r.Context()).Modules
	err = registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) (err error) {
		values, _, err = modules.CustomValues(ctx, tx, registry.Core(staff.Kind), id)

		return err
	})

	return append([]sdk.CustomValue{}, values...), err
}

// Work says how much open work someone has, before they are turned off.
func Work(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	person, err := find(r, who.Principal)
	if err != nil {
		return failure(r, err)
	}
	type line struct {
		Label string `json:"label"`
		Count int    `json:"count"`
		Path  string `json:"path"`
	}
	open := []line{}
	for _, resource := range records.OfPeople(services.From(r.Context()).Modules, who.Principal) {
		count, err := records.CountOf(r, who, resource, records.OfPerson(person.ID))
		if err != nil {
			return web.Fail(err)
		}
		if count > 0 {
			open = append(open, line{records.TitleOf(resource), count, Path + "/" + person.ID + "/" + resource.Path})
		}
	}

	passwords, err := passwordsOf(r, who, person.ID, false)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"open": open, "passwords": passwords}).WithHeader("Cache-Control", "no-store")
}

// passwords are those of clients that a person knows. Known has only those that whoever looks may see, and Count all.
type passwords struct {
	Known []accesses.Known `json:"known"`
	Count int              `json:"count"`
	// Path has all of them, for whoever may change them.
	Path string `json:"path,omitempty"`
}

// passwordsOf returns the passwords that a person knows, or with gone only those that they may no longer see. It is nil
// when there is none, so that nobody hears of it.
func passwordsOf(r *web.Request, who modules.Who, member string, gone bool) (*passwords, error) {
	all, found := services.From(r.Context()), &passwords{}
	if !all.ClientVault {
		return nil, nil
	}
	err := all.Modules.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) (err error) {
		found.Known, found.Count, err = accesses.In(tx, all.Modules, nil).KnownBy(ctx, member, gone)

		return err
	})
	if err != nil || found.Count == 0 {
		return nil, err
	}
	if who.Principal.CanKeepAccesses() {
		found.Path = page.AccessesPath
	}

	return found, nil
}
