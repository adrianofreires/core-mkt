// Package passwords lets someone of the team, or a contact of a client, who forgot the password choose a new one.
package passwords

import (
	"errors"
	"strings"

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
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
)

// tokenKey names, in the encrypted session of the browser, the token of the link it opened.
const tokenKey = "core.password_reset"

// Requests are counted per network and per address, whether or not it belongs to someone.
var (
	perNetwork = rate.PerMinute(10)
	perAddress = rate.PerHour(5)
)

// Request renders the form that asks for a link.
func Request(r *web.Request) *web.Response {
	return page.Render(r, "ForgotPassword", "core.auth.forgot_password", inertia.Props{
		"available": mails.Configured(config.From(r)),
	})
}

// Send asks the worker for the e-mail. The answer is always the same.
func Send(r *web.Request) *web.Response {
	var fields struct {
		Email string `json:"email"`
	}
	if err := r.ValidateInto(&fields, rule.Field(&fields.Email, rule.Required, rule.Email, rule.Max(254))); err != nil {
		return web.Fail(err)
	}

	entry, asked := middleware.EntryOf(r), "core.auth.reset_requested"
	if entry.As == sdk.ActorClientUser {
		asked = "core.portal.reset_requested"
	}

	return SendTo(r, strings.ToLower(strings.TrimSpace(fields.Email)), entry.Forgot, asked)
}

// SendTo asks the worker for the e-mail to an address, and goes to a page with the message done.
func SendTo(r *web.Request, email, path, done string) *web.Response {
	if !mails.Configured(config.From(r)) {
		return form.Refuse(r, "core.auth.mail_unavailable", nil)
	}
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if refusal := form.Throttle(r,
		form.Limit{Key: form.Key("password-reset", tenant.TenantID, r.IPNetwork()), Per: perNetwork},
		form.Limit{Key: form.Key("password-reset", string(middleware.EntryOf(r).As), tenant.TenantID, email), Per: perAddress},
	); refusal != nil {
		return refusal
	}

	// In the portal the address is already that of the portal.
	if _, err := queue.Dispatch(r, jobs.SendPasswordReset{
		TenantID: tenant.TenantID, Email: email, URL: r.Root(), Portal: middleware.EntryOf(r).As == sdk.ActorClientUser,
	}); err != nil {
		return web.Fail(err)
	}

	return form.Done(r, path, done, map[string]any{
		"email": email, "minutes": int(auth.PasswordResetTTL.Minutes()),
	})
}

// Open receives the token that the browser took from the link, so that no address ever holds it.
func Open(r *web.Request) *web.Response {
	return form.KeepToken(r, tokenKey, middleware.EntryOf(r).Reset)
}

// Edit renders the form for the new password.
func Edit(r *web.Request) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	valid := false
	if token, ok := r.Session().Value[string](tokenKey); ok {
		err := auth.NewSessionStore(db.From(r).Pool()).CheckPasswordReset(r, tenant.TenantID, token, middleware.EntryOf(r).As)
		if err != nil && !errors.Is(err, auth.ErrLinkInvalid) {
			return web.Fail(err)
		}
		valid = err == nil
	}

	return page.Render(r, "ResetPassword", "core.auth.new_password", inertia.Props{
		"valid": valid, "minCharacters": auth.MinPasswordCharacters,
	}).WithHeader("Cache-Control", "no-store")
}

// Update sets the new password and sends the person to sign in with it.
func Update(r *web.Request) *web.Response {
	var fields struct {
		Password string `json:"password"`
	}
	if err := r.ValidateInto(&fields, form.NewPassword(r, &fields.Password)); err != nil {
		return web.Fail(err)
	}
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	token, _ := r.Session().Value[string](tokenKey)
	err = auth.NewSessionStore(db.From(r).Pool()).ResetPassword(r, tenant.TenantID, token, fields.Password, r.IP(), middleware.EntryOf(r).As)
	if errors.Is(err, auth.ErrLinkInvalid) {
		// The page explains that the link no longer works.
		return web.Redirect(middleware.EntryOf(r).Reset)
	}
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Forget(tokenKey)

	return form.Done(r, middleware.EntryOf(r).SignIn, "core.auth.password_changed", nil)
}
