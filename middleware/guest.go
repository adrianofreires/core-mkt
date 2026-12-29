package middleware

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has who comes by a link and a code, without an account (EM-91).

// guestCookie names the cookie of such a session. The prefix __Host- needs HTTPS.
func guestCookie(secure bool) string {
	if secure {
		return guest.DefaultGuestCookieName
	}

	return "guest_session"
}

// GuestCookie keeps a session of a link in the browser, or takes it away with an empty token.
func GuestCookie(r *web.Request, token string, until time.Time) *http.Cookie {
	return &http.Cookie{
		Name: guestCookie(r.IsSecure()), Value: token, Path: "/", MaxAge: max(-1, int(time.Until(until).Seconds())),
		Secure: r.IsSecure(), HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}

// GuestToken returns what the cookie of a browser has, or nothing.
func GuestToken(r *web.Request) string { return r.CookieValue(guestCookie(r.IsSecure())) }

// GuestLinks answers for the links of the contacts.
func GuestLinks(r *web.Request) *guest.Service {
	return guest.NewService(db.From(r).Pool())
}

// byLink finds out who came by a link. As with [Session], a visitor without a valid session goes on as nobody.
func byLink(r *web.Request, next web.Next) *web.Response {
	tenant, ok := tenancy.FromContext(r.Context())
	token := GuestToken(r)
	if token == "" || !ok {
		return next(r)
	}
	in, err := GuestLinks(r).Enter(r.Context(), tenant.TenantID, tenant.Hostname, token)
	if errors.Is(err, guest.ErrGuestSessionInvalid) {
		return next(r)
	}
	if err != nil {
		return web.Fail(err)
	}
	if !services.From(r.Context()).Portal.Lets(in.Email) {
		return next(r)
	}

	return next(r.WithContext(guest.WithInside(r.Context(), in)))
}
