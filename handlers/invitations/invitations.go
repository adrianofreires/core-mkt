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
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
)

// Path is the page where the team sees its open invitations.
const Path = "/app/invitations"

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

// RequireManager hides the invitations from whoever may not manage the team.
type RequireManager struct{}

func (RequireManager) Handle(r *web.Request, next web.Next) *web.Response {
	if p, ok := auth.PrincipalFromContext(r.Context()); !ok || !p.CanManageTeam() {
		return web.Abort(http.StatusForbidden)
	}

	return next(r)
}

// Index lists the open invitations, with the form for a new one.
func Index(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	store := auth.NewSessionStore(db.From(r).Pool())
	assignable, err := store.AssignableRoles(r, principal)
	if err != nil {
		return web.Fail(err)
	}
	open, err := store.OpenInvitations(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	roles := make([]role, len(assignable))
	for i, a := range assignable {
		roles[i].ID = a.ID
		if roles[i].Name, err = roleName(r, a); err != nil {
			return web.Fail(err)
		}
	}
	entries := make([]entry, len(open))
	for i, o := range open {
		name, err := roleName(r, o.Role)
		if err != nil {
			return web.Fail(err)
		}
		entries[i] = entry{o.ID, o.Email, name, o.SentAt != nil, !o.ExpiresAt.After(time.Now()), o.ExpiresAt}
	}

	return page.Render(r, "Invitations", "core.nav.invitations", inertia.Props{
		"available": mails.Configured(config.From(r)), "roles": roles, "invitations": entries,
	})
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
	case errors.Is(err, auth.ErrAlreadyInvited):
		return form.RefuseField(r, "email", "core.invitations.already_invited", nil)
	case errors.Is(err, auth.ErrNotFound):
		return form.RefuseField(r, "role", "core.invitations.role_unavailable", nil)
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

	return web.Redirect(Path)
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

	return web.Redirect(Path)
}

func roleName(r *web.Request, role auth.Role) (string, error) {
	if role.CustomName != "" {
		return role.CustomName, nil
	}

	return form.Text(r, role.NameKey, nil)
}
