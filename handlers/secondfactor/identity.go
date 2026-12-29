package secondfactor

import (
	"errors"
	"net/http"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
)

// The addresses that receive the code, or the password, that confirms who the person is.
const (
	IdentityPath       = "/app/identity"
	PortalIdentityPath = "/portal/identity"
)

// RequireIdentity protects sensitive actions, which need a recent confirmation of who the person is
// (ADR-07). The screen answers the error "identity" by asking for it and then repeating the action.
type RequireIdentity struct{}

func (RequireIdentity) Handle(r *web.Request, next web.Next) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Abort(http.StatusForbidden)
	}
	if !principal.HasRecentStepUp(time.Now(), auth.StepUpWindow) {
		return form.RefuseField(r, "identity", "core.identity.needed", nil)
	}

	return next(r)
}

// ConfirmIdentity accepts a code from who has a second factor, and the password from who does not.
func ConfirmIdentity(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if principal.HasSecondFactor {
		if refusal := verify(r, principal); refusal != nil {
			return refusal
		}

		return web.Back()
	}

	password, refusal := typed(r, "password")
	if refusal != nil {
		return refusal
	}
	if refusal := throttle(r, principal); refusal != nil {
		return refusal
	}
	err = auth.NewSessionStore(db.From(r).Pool()).ConfirmPassword(r, principal, password, r.IP())
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return form.RefuseField(r, "password", "core.identity.wrong_password", nil)
	}
	if err != nil {
		return web.Fail(err)
	}
	forgive(r, principal)

	return web.Back()
}
