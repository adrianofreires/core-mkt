// Package team shows the people of the agency and changes their access.
package team

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/staff"
	"github.com/adrianofreires/core-mkt/internal/core/twofactor"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is the list of the team, which is a list of records: see the package staff. Each person has a page below it.
const Path = staff.Path

// removed is the message about someone who left.
const removed = "core.team.removed"

type member struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	RoleID          string     `json:"roleId"`
	Role            string     `json:"role"`
	DataScope       string     `json:"dataScope"`
	Suspended       bool       `json:"suspended"`
	HasSecondFactor bool       `json:"hasSecondFactor"`
	Self            bool       `json:"self"`
	Manageable      bool       `json:"manageable"`
	JoinedAt        time.Time  `json:"joinedAt"`
	SeenAt          *time.Time `json:"seenAt"`
	staff.Profile
}

type role struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	DataScope string `json:"dataScope"`
	// Owner roles always see everything.
	Owner bool `json:"owner"`
}

// SaveAccess changes someone's role and data scope.
func SaveAccess(r *web.Request) *web.Response {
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
	return setStatus(r, auth.MembershipDeactivated, removed)
}

// ResetSecondFactor helps someone who lost the app and the recovery codes.
func ResetSecondFactor(r *web.Request) *web.Response {
	return change(r, "core.team.second_factor_reset", func(p *auth.Principal, id string) error {
		err := twofactor.NewStore(db.From(r).Pool(), services.From(r).VaultKeys).ResetMember(r, p, id, r.IP())
		if errors.Is(err, twofactor.ErrNotSet) {
			return nil // Someone else was faster.
		}
		if err == nil {
			jobs.Warn(r, jobs.SendAccountWarning{TenantID: p.TenantID, Person: id, What: mails.SecondFactorOff})
		}

		return err
	})
}

func setStatus(r *web.Request, status auth.MembershipStatus, done string) *web.Response {
	return change(r, done, func(p *auth.Principal, id string) error {
		return store(r).SetMemberStatus(r, p, id, status, r.IP())
	})
}

// change runs fn on the person of the route, and goes back with the message done. Someone who left has no page.
func change(r *web.Request, done string, fn func(p *auth.Principal, id string) error) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if err := fn(principal, r.PathValue("member")); err != nil {
		return failure(r, err)
	}
	if done == removed {
		return form.Done(r, Path, done, nil)
	}
	message, err := form.Text(r, done, nil)
	if err != nil {
		return web.Fail(err)
	}

	return web.Back().With("status", message)
}

func failure(r *web.Request, err error) *web.Response {
	switch {
	case errors.Is(err, auth.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, auth.ErrForbidden):
		return form.Refuse(r, "core.team.out_of_reach", nil)
	case errors.Is(err, auth.ErrRoleUnavailable):
		return form.RefuseField(r, "role", "core.invitations.role_unavailable", nil)
	case errors.Is(err, auth.ErrSecondFactorFirst):
		return form.RefuseField(r, "role", "core.team.second_factor_first", nil)
	case errors.Is(err, picture.ErrInvalid):
		return form.RefusePhoto(r)
	}
	if refused, ok := errors.AsType[*hours.Refused](err); ok {
		return form.RefuseField(r, refused.Field, refused.Key, refused.Values)
	}

	return records.Failure(r, err)
}

func store(r *web.Request) *auth.SessionStore { return auth.NewSessionStore(db.From(r).Pool()) }

func files(r *web.Request) *staff.Store { return staff.NewStore(db.From(r).Pool()) }
