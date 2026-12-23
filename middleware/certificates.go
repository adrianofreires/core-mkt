package middleware

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
)

// CertificatePath is where the reverse proxy asks if it may get a certificate for a domain (ADR-05).
const CertificatePath = "/certificates/allowed"

// Certificates answers GET /certificates/allowed?domain=, with 200 only for the domain of an active
// agency. Without it, anyone could point domains to the server and use up the limits of the certificate
// authority. It comes before Tenancy, because the proxy asks without the domain of an agency, and reveals
// nothing that opening the domain does not.
type Certificates struct{}

func (Certificates) Handle(r *web.Request, next web.Next) *web.Response {
	if r.URL.Path != CertificatePath {
		return next(r)
	}

	answer := func(status int, text string) *web.Response {
		return web.Text(text+"\n").WithStatus(status).WithHeader("Cache-Control", "no-store")
	}
	_, err := resolver{}.ResolveHost(r.Context(), r.URL.Query().Get("domain"))
	switch {
	case err == nil:
		return answer(http.StatusOK, "allowed")
	case errors.Is(err, tenancy.ErrTenantNotFound), errors.Is(err, tenancy.ErrInvalidHost):
		return answer(http.StatusNotFound, "unknown domain")
	default:
		return answer(http.StatusServiceUnavailable, "service temporarily unavailable")
	}
}
