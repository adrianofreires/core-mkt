package start

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
)

// Show renders the page that proves that the installation works, until the
// sign-in page replaces it.
func Show(r *web.Request) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Start", inertia.Props{"domain": tenant.Hostname})
}
