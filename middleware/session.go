package middleware

import (
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

const (
	SignInPath = "/auth/agency/login"
	// IntendedKey names the page, in the framework's session, that a visitor asked for before
	// signing in.
	IntendedKey = "core.intended"
	// SecondFactorPath asks for the second factor, or for its setup.
	SecondFactorPath = "/auth/agency/two-factor"
)

// Session finds out who is asking, from core.user_sessions. It checks the database on every request,
// so ending a session or suspending a person works at once. A visitor without a valid session goes
// on as nobody: [RequireSignIn] protects the pages of the team.
type Session struct{}

func (Session) Handle(r *web.Request, next web.Next) *web.Response {
	if tenancy.ClassifyRoute(r.URL.Path) == tenancy.SurfaceGuest {
		return byLink(r, next)
	}
	token := r.CookieValue(CookieOf(r))
	tenant, ok := tenancy.FromContext(r.Context())
	if token == "" || !ok {
		return next(r)
	}

	principal, err := auth.NewSessionStore(db.From(r).Pool()).AuthenticateSession(r, tenant.TenantID, tenant.Hostname, token)
	switch {
	case errors.Is(err, auth.ErrUnauthenticated), errors.Is(err, auth.ErrSessionRevoked),
		errors.Is(err, auth.ErrSessionExpired), errors.Is(err, auth.ErrHostnameMismatch):
		return next(r)
	case errors.Is(err, auth.ErrSecondFactorPending) && principal.ActorType == sdk.ActorClientUser && !lets(r, principal):
		return next(r)
	case errors.Is(err, auth.ErrSecondFactorPending):
		return next(r.WithContext(auth.WithPendingPrincipal(r.Context(), principal)))
	case err != nil:
		return web.Fail(err)
	case principal.ActorType == sdk.ActorClientUser && !lets(r, principal):
		return next(r)
	case !principal.AllowedOnSurface(tenancy.ClassifyRoute(r.URL.Path)):
		return web.Abort(http.StatusNotFound)
	}
	ctx := sdk.WithTenantContext(auth.WithPrincipal(r.Context(), principal), principal.ToTenantContext())

	return next(r.WithContext(ctx))
}

// lets asks the server again whether a contact may be in the portal, which it may have closed since. Whoever previews is of
// the agency.
func lets(r *web.Request, p *auth.Principal) bool {
	door := services.From(r.Context()).Portal

	return door.Exists() && (p.IsPreview || door.Lets(p.Email))
}

// RequireSignIn sends a visitor to the sign-in page, or to the second factor when only that is missing,
// and back to the page they wanted after it.
type RequireSignIn struct{}

func (RequireSignIn) Handle(r *web.Request, next web.Next) *web.Response {
	if _, ok := auth.PrincipalFromContext(r.Context()); !ok {
		entry := EntryOf(r)
		if r.ExpectsJSON() {
			return web.Abort(http.StatusUnauthorized)
		}
		if r.Method == http.MethodGet {
			r.Session().Put(entry.Intended, r.URL.RequestURI())
		}

		if _, pending := auth.PendingPrincipalFromContext(r.Context()); pending {
			return web.Redirect(entry.SecondFactor)
		}

		return web.Redirect(entry.SignIn)
	}

	// Shared computers: no copy of the page stays after the session ends. Only a logo asks for more.
	res := next(r)
	if res.Header.Get("Cache-Control") != "" {
		return res
	}

	return res.WithHeader("Cache-Control", "no-store")
}
