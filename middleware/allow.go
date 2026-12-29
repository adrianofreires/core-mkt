package middleware

import (
	"net/http"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
)

// RequireModule answers 404 unless the signed-in person has a permission of a module, which nobody has
// while their agency keeps it off. The answer does not tell which of the two it was.
type RequireModule struct {
	Permission string
}

func (m RequireModule) Handle(r *web.Request, next web.Next) *web.Response {
	if p, ok := auth.PrincipalFromContext(r.Context()); !ok || !p.HasPermission(m.Permission) {
		return web.Abort(http.StatusNotFound)
	}

	return next(r)
}

// Reaches is [Allow] for what nobody else should know about: it answers 404.
type Reaches struct {
	If func(*auth.Principal) bool
}

func (a Reaches) Handle(r *web.Request, next web.Next) *web.Response {
	if p, ok := auth.PrincipalFromContext(r.Context()); !ok || !a.If(p) {
		return web.Abort(http.StatusNotFound)
	}

	return next(r)
}

// Allow protects the pages that only some of the team may open.
type Allow struct {
	// If decides about the signed-in person.
	If func(*auth.Principal) bool
}

func (a Allow) Handle(r *web.Request, next web.Next) *web.Response {
	if p, ok := auth.PrincipalFromContext(r.Context()); !ok || !a.If(p) {
		return web.Abort(http.StatusForbidden)
	}

	return next(r)
}
