// Package signin lets the team in and out of its agency.
package signin

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/middleware"
)

// Attempts at a password are counted per network, per account from one network, and per account from
// anywhere. The last one stops an attack from many networks, but lets whoever runs it delay the real
// owner, so it is much higher than what a person needs.
var (
	perNetwork        = rate.PerMinute(30)
	perAccountNetwork = rate.PerMinute(5)
	perAccount        = rate.PerHour(50)
)

// Show renders the sign-in page.
func Show(r *web.Request) *web.Response {
	if _, ok := auth.PrincipalFromContext(r.Context()); ok {
		return web.Redirect("/app")
	}
	// The back button must not bring back pages of a session that ended.
	inertia.ClearHistory(r)

	return page.Render(r, "SignIn", "core.auth.sign_in").WithHeader("Cache-Control", "no-store")
}

// Store opens a session for whoever knows the password. [middleware.RequireSignIn] then asks for the
// second factor.
func Store(r *web.Request) *web.Response {
	var fields struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := r.ValidateInto(&fields,
		rule.Field(&fields.Email, rule.Required, rule.Max(254)),
		rule.Field(&fields.Password, rule.Required, rule.Max(auth.MaxPasswordBytes)),
	); err != nil {
		return web.Fail(err)
	}
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	account := form.Key("sign-in", tenant.TenantID, strings.ToLower(strings.TrimSpace(fields.Email)))
	accountNetwork := form.Key(account, r.IPNetwork())
	if refusal := form.Throttle(r,
		form.Limit{Key: form.Key("sign-in", tenant.TenantID, r.IPNetwork()), Per: perNetwork},
		form.Limit{Key: accountNetwork, Per: perAccountNetwork},
		form.Limit{Key: account, Per: perAccount},
	); refusal != nil {
		return refusal
	}

	token, _, err := auth.NewSessionStore(db.From(r).Pool()).SignIn(r, auth.SignInParams{
		TenantID:  tenant.TenantID,
		Hostname:  tenant.Hostname,
		Email:     fields.Email,
		Password:  fields.Password,
		IPAddress: r.IP(),
		UserAgent: r.UserAgent(),
	})
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return form.Refuse(r, "core.auth.invalid_credentials", nil)
	}
	if err != nil {
		return web.Fail(err)
	}
	if err := rate.Clear(r, accountNetwork); err != nil {
		r.Report(err)
	}

	next, ok := r.Session().Pull[string](middleware.IntendedKey)
	if !ok {
		next = "/app"
	}
	r.Session().Regenerate()

	return web.Redirect(next).WithCookie(sessionCookie(r, token, auth.SessionTTL))
}

// Destroy ends the current session, also one that still owes the second factor.
func Destroy(r *web.Request) *web.Response {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		if principal, ok = auth.PendingPrincipalFromContext(r.Context()); !ok {
			return web.Redirect(middleware.SignInPath)
		}
	}
	err := auth.NewSessionStore(db.From(r).Pool()).EndSession(r, principal, principal.SessionID)
	if err != nil && !errors.Is(err, auth.ErrNotFound) {
		return web.Fail(err)
	}
	r.Session().Invalidate()

	return web.Redirect(middleware.SignInPath).WithCookie(sessionCookie(r, "", -time.Second))
}

func sessionCookie(r *web.Request, token string, lifetime time.Duration) *http.Cookie {
	return &http.Cookie{
		Name:     auth.SessionCookieName(r.IsSecure()),
		Value:    token,
		Path:     "/",
		MaxAge:   int(lifetime / time.Second),
		Secure:   r.IsSecure(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}
