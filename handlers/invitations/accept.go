package invitations

import (
	"errors"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/middleware"
)

// tokenKey names, in the encrypted session of the browser, the token of the link it opened.
const tokenKey = "core.invitation"

// Open receives the token that the browser took from the link.
func Open(r *web.Request) *web.Response {
	return form.KeepToken(r, tokenKey, mails.InvitationPath)
}

// Show renders the invitation to whoever has the link.
func Show(r *web.Request) *web.Response {
	invitation, err := received(r)
	if err != nil && !errors.Is(err, auth.ErrLinkInvalid) {
		return web.Fail(err)
	}
	props := inertia.Props{"invitation": nil, "minCharacters": auth.MinPasswordCharacters}
	if err == nil {
		props["invitation"] = map[string]any{"email": invitation.Email, "known": invitation.Known}
	}

	return page.Render(r, "AcceptInvitation", "core.invitations.join", props).WithHeader("Cache-Control", "no-store")
}

// Accept adds the person to the team and sends them to sign in.
func Accept(r *web.Request) *web.Response {
	invitation, err := received(r)
	if errors.Is(err, auth.ErrLinkInvalid) {
		// The page explains that the link no longer works.
		return web.Redirect(mails.InvitationPath)
	}
	if err != nil {
		return web.Fail(err)
	}

	var fields struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	name := rule.Field(&fields.Name, rule.Max(120))
	if !invitation.Known {
		name = rule.Field(&fields.Name, rule.Required, rule.Max(120))
	}
	if err := r.ValidateInto(&fields, name, form.NewPassword(r, &fields.Password)); err != nil {
		return web.Fail(err)
	}

	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	token, _ := r.Session().Value[string](tokenKey)
	err = auth.NewSessionStore(db.From(r).Pool()).AcceptInvitation(r, auth.AcceptInvitationParams{
		TenantID:  tenant.TenantID,
		Token:     token,
		Name:      strings.TrimSpace(fields.Name),
		Password:  fields.Password,
		Locale:    middleware.CurrentLocale(r.Context()),
		Timezone:  tenant.DefaultTimezone,
		IPAddress: r.IP(),
	})
	if errors.Is(err, auth.ErrLinkInvalid) {
		return web.Redirect(mails.InvitationPath)
	}
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Forget(tokenKey)

	return form.Done(r, middleware.SignInPath, "core.invitations.joined", nil)
}

func received(r *web.Request) (*auth.ReceivedInvitation, error) {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return nil, err
	}
	token, ok := r.Session().Value[string](tokenKey)
	if !ok {
		return nil, auth.ErrLinkInvalid
	}

	return auth.NewSessionStore(db.From(r).Pool()).ReadInvitation(r, tenant.TenantID, token)
}
