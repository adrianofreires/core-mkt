package middleware

import (
	"net/http"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
)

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
