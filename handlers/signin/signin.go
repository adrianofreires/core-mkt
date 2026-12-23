// Package signin lets the team in and out of its agency.
package signin

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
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

// Store opens a session for whoever knows the password.
func Store(r *web.Request) *web.Response {
	var form struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.Email, rule.Required, rule.Max(254)),
		rule.Field(&form.Password, rule.Required, rule.Max(auth.MaxPasswordBytes)),
	); err != nil {
		return web.Fail(err)
	}
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	account := attemptKey(tenant.TenantID, strings.ToLower(strings.TrimSpace(form.Email)))
	accountNetwork := attemptKey(account, r.IPNetwork())
	for _, limit := range []struct {
		key   string
		limit rate.Limit
	}{
		{attemptKey(tenant.TenantID, r.IPNetwork()), perNetwork},
		{accountNetwork, perAccountNetwork},
		{account, perAccount},
	} {
		if _, err := rate.Attempt(r, limit.key, limit.limit); err != nil {
			if refused, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
				return refuse(r, "core.auth.too_many_attempts", map[string]any{"minutes": minutes(refused.RetryAfter)})
			}

			return web.Fail(err)
		}
	}

	token, _, err := auth.NewSessionStore(db.From(r).Pool()).SignIn(r, auth.SignInParams{
		TenantID:  tenant.TenantID,
		Hostname:  tenant.Hostname,
		Email:     form.Email,
		Password:  form.Password,
		IPAddress: r.IP(),
		UserAgent: r.UserAgent(),
	})
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return refuse(r, "core.auth.invalid_credentials", nil)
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

// Destroy ends the current session.
func Destroy(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	err = auth.NewSessionStore(db.From(r).Pool()).EndSession(r, principal, principal.SessionID)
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

// refuse returns to the form with a message above its fields.
func refuse(r *web.Request, key string, values map[string]any) *web.Response {
	message, err := i18n.Core().Translate(middleware.CurrentLocale(r.Context()), key, values)
	if err != nil {
		return web.Fail(err)
	}

	return web.Invalid("form", message)
}

// attemptKey hides the e-mail and the address, which the cache would otherwise keep.
func attemptKey(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))

	return "sign-in:" + hex.EncodeToString(sum[:])
}

func minutes(wait time.Duration) int { return max(1, int(math.Ceil(wait.Minutes()))) }
