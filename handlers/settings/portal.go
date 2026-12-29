package settings

import (
	"net/url"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/services"
)

func portalStore(r *web.Request) *portal.Store {
	return &portal.Store{DB: db.From(r).Pool(), Door: services.From(r.Context()).Portal}
}

// Portal has what the clients of the agency see. While the server keeps the portal closed, the page only says so.
func Portal(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	store := portalStore(r)
	props := inertia.Props{"mode": store.Door.Mode, "address": "", "portal": nil}
	if store.Door.Exists() {
		if props["portal"], err = store.Settings(r, principal.TenantID); err != nil {
			return web.Fail(err)
		}
		address, err := middleware.PortalRoot(r)
		if err != nil {
			return web.Fail(err)
		}
		at, err := url.Parse(address)
		if err != nil {
			return web.Fail(err)
		}
		props["address"], props["allAreas"] = at.Host+portal.Path, auth.PortalAreas
		props["limits"] = map[string]int{"message": portal.MaxMessage, "phone": portal.MaxPhone}
	}

	return page.Settings(r, "SettingsPortal", "core.settings.portal", props)
}

// TurnPortalArea shows an area to every client, or hides it from all of them.
func TurnPortalArea(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	area, done := r.PathValue("area"), "core.portal_settings.area_off"
	if fields.On {
		done = "core.portal_settings.area_on"
	}

	return change(r, page.PortalPath, done, nil, func(p *auth.Principal) error {
		return portalStore(r).SetArea(r, p, area, fields.On, r.IP())
	})
}

// SavePortalFactor asks a second factor of every contact, or leaves it to each one.
func SavePortalFactor(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, page.PortalPath, "core.portal_settings.saved", nil, func(p *auth.Principal) error {
		return portalStore(r).SetSecondFactor(r, p, fields.On, r.IP())
	})
}

// SavePortalWelcome changes what every client reads on the first page.
func SavePortalWelcome(r *web.Request) *web.Response {
	var fields portal.Welcome
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, page.PortalPath, "core.portal_settings.saved", nil, func(p *auth.Principal) error {
		return portalStore(r).SetWelcome(r, p, fields, r.IP())
	})
}
