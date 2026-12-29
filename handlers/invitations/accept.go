package invitations

import (
	"errors"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/signin"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// tokenKey names, in the encrypted session of the browser, the token of the link it opened.
const tokenKey = "core.invitation"

// Open receives the token that the browser took from the link.
func Open(r *web.Request) *web.Response {
	return form.KeepToken(r, tokenKey, middleware.EntryOf(r).Invitation)
}

// Show renders the invitation to whoever has the link.
func Show(r *web.Request) *web.Response {
	invitation, err := received(r)
	if err != nil && !errors.Is(err, auth.ErrLinkInvalid) {
		return web.Fail(err)
	}
	props := inertia.Props{"invitation": nil, "minCharacters": auth.MinPasswordCharacters}
	if err == nil {
		props["invitation"] = map[string]any{"email": invitation.Email, "known": invitation.Known, "client": invitation.Client, "hasPassword": invitation.HasPassword}
	}

	title := "core.invitations.join"
	if middleware.EntryOf(r).As == sdk.ActorClientUser {
		title = "core.portal.accept"
	}

	return page.Render(r, "AcceptInvitation", title, props).WithHeader("Cache-Control", "no-store")
}

// Accept adds the person to the team and sends them to sign in.
func Accept(r *web.Request) *web.Response {
	invitation, err := received(r)
	if errors.Is(err, auth.ErrLinkInvalid) {
		// The page explains that the link no longer works.
		return web.Redirect(middleware.EntryOf(r).Invitation)
	}
	if err != nil {
		return web.Fail(err)
	}

	var fields struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	entry := middleware.EntryOf(r)
	inPortal := entry.As == sdk.ActorClientUser
	rules := []validation.FieldRules{rule.Field(&fields.Name, rule.Max(120))}
	if !invitation.Known && !inPortal { // The agency already wrote the name of a contact.
		rules[0] = rule.Field(&fields.Name, rule.Required, rule.Max(120))
	}
	if !invitation.HasPassword {
		rules = append(rules, form.NewPassword(r, &fields.Password))
	}
	if err := r.ValidateInto(&fields, rules...); err != nil {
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
		As:        entry.As,
	})
	if errors.Is(err, auth.ErrLinkInvalid) {
		return web.Redirect(middleware.EntryOf(r).Invitation)
	}
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Forget(tokenKey)

	if !inPortal {
		return form.Done(r, entry.SignIn, "core.invitations.joined", nil)
	}
	if invitation.HasPassword {
		return form.Done(r, entry.SignIn, "core.portal.joined", map[string]any{"client": invitation.Client})
	}
	// They have just proved that the e-mail is theirs, and chosen the password.
	session, _, err := auth.NewSessionStore(db.From(r).Pool()).SignIn(r, auth.SignInParams{
		TenantID: tenant.TenantID, Hostname: tenant.Hostname, Email: invitation.Email, Password: fields.Password, IPAddress: r.IP(), UserAgent: r.UserAgent(), As: entry.As,
	})
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Regenerate()

	return web.Redirect(entry.Home).WithCookie(signin.Cookie(r, session, auth.SessionTTL))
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
	as := middleware.EntryOf(r).As
	invitation, err := auth.NewSessionStore(db.From(r).Pool()).ReadInvitation(r, tenant.TenantID, token, as)
	if err == nil && as == sdk.ActorClientUser && !services.From(r.Context()).Portal.Lets(invitation.Email) {
		return nil, auth.ErrLinkInvalid
	}

	return invitation, err
}
