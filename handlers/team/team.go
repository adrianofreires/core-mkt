// Package team shows the people of the agency and changes their access.
package team

import (
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/invitations"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/twofactor"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is the list of the team. Each person has a page below it.
const Path = page.TeamPath

type member struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Email           string `json:"email"`
	RoleID          string `json:"roleId"`
	Role            string `json:"role"`
	DataScope       string `json:"dataScope"`
	Suspended       bool   `json:"suspended"`
	HasSecondFactor bool   `json:"hasSecondFactor"`
	Self            bool   `json:"self"`
	Manageable      bool   `json:"manageable"`
	// Week are the minutes that they work, and Rate what the agency charges for an hour, for whoever sees it.
	Week int64  `json:"week"`
	Rate *int64 `json:"rate,omitempty"`
}

type role struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	DataScope string `json:"dataScope"`
	// Owner roles always see everything.
	Owner bool `json:"owner"`
}

// Index lists the team and who was invited to it.
func Index(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	people, err := store(r).Team(r, principal)
	if err != nil {
		return web.Fail(err)
	}
	members := make([]member, len(people))
	for i := range people {
		if members[i], err = present(r, &people[i]); err != nil {
			return web.Fail(err)
		}
	}
	if err := addTerms(r, principal, members); err != nil {
		return web.Fail(err)
	}

	invited, err := invitations.Listed(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "Team", "core.settings.team", inertia.Props{"members": members}, invited)
}

// Show has the forms that change someone's access.
func Show(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	person, err := store(r).TeamMember(r, principal, r.PathValue("member"))
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	shown, err := present(r, person)
	if err != nil {
		return web.Fail(err)
	}
	assignable, err := store(r).AssignableRoles(r, principal)
	if err != nil {
		return web.Fail(err)
	}
	roles := make([]role, len(assignable))
	for i, a := range assignable {
		name, err := form.RoleName(r, a)
		if err != nil {
			return web.Fail(err)
		}
		roles[i] = role{a.ID, name, string(a.DataScope), a.System}
	}

	return page.Settings(r, "TeamMember", "core.team.access", inertia.Props{"member": shown, "roles": roles, "dataScopes": auth.DataScopes})
}

// Update changes someone's role and data scope.
func Update(r *web.Request) *web.Response {
	var fields struct {
		Role      string `json:"role"`
		DataScope string `json:"dataScope"`
	}
	if err := r.ValidateInto(&fields,
		rule.Field(&fields.Role, rule.Required),
		rule.Field(&fields.DataScope, rule.Required, form.DataScope),
	); err != nil {
		return web.Fail(err)
	}

	return change(r, "core.team.changed", func(p *auth.Principal, id string) error {
		return store(r).UpdateMember(r, p, id, fields.Role, auth.DataScope(fields.DataScope), r.IP())
	})
}

// Suspend keeps someone out until they are reactivated.
func Suspend(r *web.Request) *web.Response {
	return setStatus(r, auth.MembershipSuspended, "core.team.suspended_done")
}

// Reactivate lets a suspended person back in.
func Reactivate(r *web.Request) *web.Response {
	return setStatus(r, auth.MembershipActive, "core.team.reactivated")
}

// Destroy removes someone from the team.
func Destroy(r *web.Request) *web.Response {
	return setStatus(r, auth.MembershipDeactivated, "core.team.removed")
}

// ResetSecondFactor helps someone who lost the app and the recovery codes.
func ResetSecondFactor(r *web.Request) *web.Response {
	return change(r, "core.team.second_factor_reset", func(p *auth.Principal, id string) error {
		err := twofactor.NewStore(db.From(r).Pool(), services.From(r).VaultKeys).ResetMember(r, p, id, r.IP())
		if errors.Is(err, twofactor.ErrNotSet) {
			return nil // Someone else was faster.
		}

		return err
	})
}

func setStatus(r *web.Request, status auth.MembershipStatus, done string) *web.Response {
	return change(r, done, func(p *auth.Principal, id string) error {
		return store(r).SetMemberStatus(r, p, id, status, r.IP())
	})
}

// change runs fn on the person of the route and goes back to the list with the message done.
func change(r *web.Request, done string, fn func(p *auth.Principal, id string) error) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	err = fn(principal, r.PathValue("member"))
	switch {
	case errors.Is(err, auth.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, auth.ErrForbidden):
		return form.Refuse(r, "core.team.out_of_reach", nil)
	case errors.Is(err, auth.ErrRoleUnavailable):
		return form.RefuseField(r, "role", "core.invitations.role_unavailable", nil)
	case err != nil:
		return web.Fail(err)
	}

	return form.Done(r, Path, done, nil)
}

func present(r *web.Request, m *auth.Member) (member, error) {
	name, err := form.RoleName(r, m.Role)

	return member{
		ID: m.ID, Name: m.Name, Email: m.Email, RoleID: m.Role.ID, Role: name, DataScope: string(m.DataScope),
		Suspended: m.Status == auth.MembershipSuspended, HasSecondFactor: m.HasSecondFactor,
		Self: m.Self, Manageable: m.Manageable,
	}, err
}

func store(r *web.Request) *auth.SessionStore { return auth.NewSessionStore(db.From(r).Pool()) }
