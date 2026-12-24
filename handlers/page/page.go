// Package page renders the screens of the ERP.
package page

import (
	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/services"
)

// Render answers with a page component. The browser's tab shows the text of titleKey and the name
// of the agency, never the name of this software (ADR-01).
func Render(r *web.Request, component, titleKey string, props ...inertia.Props) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	title, err := services.Texts(r.Context()).Translate(middleware.CurrentLocale(r.Context()), titleKey, nil)
	if err != nil {
		return web.Fail(err)
	}
	head.Merge(r, head.Head{Title: title + " · " + tenant.DisplayName, TitleTemplate: "%s"})

	return inertia.Render(component, props...)
}
