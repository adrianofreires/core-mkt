// Package invitations lets the team invite people, and lets those people join it.
package invitations

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/rate"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/staff"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
)

// Path lists the invitations, beside the people of the team.
const Path = staff.InvitationsPath

// perAgency keeps an agency from using the installation to send unwanted e-mail.
var perAgency = rate.PerHour(50)

type role struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type entry struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	Sent      bool      `json:"sent"`
	Expired   bool      `json:"expired"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Index lists the open invitations, with the form for another.
func Index(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	props, err := listed(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "Invitations", "core.member.invitations", props)
}

func listed(r *web.Request, principal *auth.Principal) (inertia.Props, error) {
	store := auth.NewSessionStore(db.From(r).Pool())
	assignable, err := store.AssignableRoles(r, principal)
	if err != nil {
		return nil, err
	}
	open, err := store.OpenInvitations(r, principal)
	if err != nil {
		return nil, err
	}

	roles := make([]role, len(assignable))
	for i, a := range assignable {
		roles[i].ID = a.ID
		if roles[i].Name, err = form.RoleName(r, a); err != nil {
			return nil, err
		}
	}
	entries := make([]entry, len(open))
	for i, o := range open {
		name, err := form.RoleName(r, o.Role)
		if err != nil {
			return nil, err
		}
		entries[i] = entry{o.ID, o.Email, name, o.SentAt != nil, !o.ExpiresAt.After(time.Now()), o.ExpiresAt}
	}

	pages, count := staff.Pages(), len(entries)
	pages[1].Count = &count

	return inertia.Props{"pages": pages, "available": mails.Configured(config.From(r)), "roles": roles, "invitations": entries}, nil
}

// Store invites someone.
func Store(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := r.ValidateInto(&fields,
		rule.Field(&fields.Email, rule.Required, rule.Email, rule.Max(254)),
		rule.Field(&fields.Role, rule.Required),
	); err != nil {
		return web.Fail(err)
	}
	if refusal := maySend(r, principal); refusal != nil {
		return refusal
	}

	id, err := auth.NewSessionStore(db.From(r).Pool()).Invite(r, principal, fields.Email, fields.Role)
	switch {
	case errors.Is(err, auth.ErrAlreadyMember):
		return form.RefuseField(r, "email", "core.invitations.already_member", nil)
	case errors.Is(err, auth.ErrIsContact):
		return form.RefuseField(r, "email", "core.invitations.is_contact", nil)
	case errors.Is(err, auth.ErrAlreadyInvited):
		return form.RefuseField(r, "email", "core.invitations.already_invited", nil)
	case errors.Is(err, auth.ErrRoleUnavailable):
		return form.RefuseField(r, "role", "core.invitations.role_unavailable", nil)
	case errors.Is(err, auth.ErrForbidden):
		return web.Abort(http.StatusForbidden)
	case err != nil:
		return web.Fail(err)
	}

	return send(r, principal, id)
}

// Resend sends a new link, and the one before stops working.
func Resend(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if refusal := maySend(r, principal); refusal != nil {
		return refusal
	}
	id := r.PathValue("invitation")
	err = auth.NewSessionStore(db.From(r).Pool()).RenewInvitation(r, principal, id)
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return send(r, principal, id)
}

// Destroy revokes an invitation, and its link stops working at once.
func Destroy(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	err = auth.NewSessionStore(db.From(r).Pool()).RevokeInvitation(r, principal, r.PathValue("invitation"))
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return form.Done(r, Path, "core.invitations.revoked", nil)
}

func maySend(r *web.Request, p *auth.Principal) *web.Response {
	if !mails.Configured(config.From(r)) {
		return form.Refuse(r, "core.auth.mail_unavailable", nil)
	}

	return form.Throttle(r, form.Limit{Key: form.Key("invitation", p.TenantID), Per: perAgency})
}

func send(r *web.Request, p *auth.Principal, id string) *web.Response {
	if _, err := queue.Dispatch(r, jobs.SendInvitation{TenantID: p.TenantID, InvitationID: id, URL: r.Root()}); err != nil {
		return web.Fail(err)
	}

	return form.Done(r, Path, "core.invitations.sent", nil)
}
