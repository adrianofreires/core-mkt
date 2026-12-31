// Package push has the notifications of the browser, for the team and for the contacts of the clients: each browser
// where they are on, and what each person chose (EM-98).
package push

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"image/color"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/sessions"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/branding"
	"github.com/adrianofreires/core-mkt/internal/core/paper"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/push"
	"github.com/adrianofreires/core-mkt/internal/core/settings"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// The addresses. Those of the team and of the portal are the same below each one.
const (
	Path       = "/app/push"
	PortalPath = "/portal/push"

	WorkerPath         = "/push.js"
	IconPath           = "/icon"
	FaviconPath        = "/favicon.ico"
	tab                = "tab"
	ManifestPath       = "/app/manifest.webmanifest"
	PortalManifestPath = "/portal/manifest.webmanifest"
)

var (
	perTest = rate.PerMinute(5)
	perTurn = rate.PerMinute(20)
)

//go:embed worker.js
var worker []byte

func store(r *web.Request) *push.Store {
	return &push.Store{DB: db.From(r).Pool(), Keys: services.From(r.Context()).VaultKeys}
}

func with(r *web.Request, fn func(p *auth.Principal) (*web.Response, error)) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	response, err := fn(p)
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return response
}

// State is what a page shows of them.
type State struct {
	Devices []device `json:"devices"`
	push.Choices
}

type device struct {
	push.Device
	Browser string `json:"browser"`
	System  string `json:"system"`
}

// Of returns that of a person, for their page.
func Of(r *web.Request, p *auth.Principal) (*State, error) {
	found, err := store(r).Devices(r, p)
	if err != nil {
		return nil, err
	}
	state := &State{Devices: []device{}}
	for _, one := range found {
		browser, system := sessions.Device(one.UserAgent)
		state.Devices = append(state.Devices, device{one, browser, system})
	}
	state.Choices, err = store(r).Choices(r, p)

	return state, err
}

// Offers reports whether the bell offers to turn them on.
func Offers(r *web.Request, p *auth.Principal) (bool, error) { return store(r).Offers(r, p) }

// Key answers what a browser needs to turn them on.
func Key(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) (*web.Response, error) {
		key, err := store(r).Key(r, p.TenantID)

		return web.JSON(map[string]string{"key": key}).WithHeader("Cache-Control", "no-store"), err
	})
}

// Turn turns them on in the browser of the person.
func Turn(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) (*web.Response, error) {
		var fields push.Subscription
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if refused := form.Throttle(r, form.Limit{Key: form.Key("push.turn", p.TenantID, p.UserID), Per: perTurn}); refused != nil {
			return refused, nil
		}
		id, err := store(r).Turn(r, p, fields, r.UserAgent())
		if errors.Is(err, push.ErrService) {
			return form.Refuse(r, "core.push.unknown", nil), nil
		}

		return web.JSON(map[string]string{"id": id}), err
	})
}

// Here says who is in a browser where they are on, and answers whether they are on for that person.
func Here(r *web.Request) *web.Response {
	return at(r, func(p *auth.Principal, endpoint string) (*web.Response, error) {
		id, err := store(r).Here(r, p, endpoint)

		return web.JSON(map[string]string{"id": id}), err
	})
}

// Off turns them off in the browser of the person.
func Off(r *web.Request) *web.Response {
	return at(r, func(p *auth.Principal, endpoint string) (*web.Response, error) {
		return web.JSON(map[string]string{"id": ""}), store(r).Off(r, p, endpoint)
	})
}

func at(r *web.Request, fn func(p *auth.Principal, endpoint string) (*web.Response, error)) *web.Response {
	return with(r, func(p *auth.Principal) (*web.Response, error) {
		var fields struct {
			Endpoint string `json:"endpoint"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}

		return fn(p, fields.Endpoint)
	})
}

// Test sends one to the browser of the person.
func Test(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) (*web.Response, error) {
		tenant, err := tenancy.MustFromContext(r.Context())
		if err != nil {
			return nil, err
		}
		if refused := form.Throttle(r, form.Limit{Key: form.Key("push.test", p.TenantID, p.UserID), Per: perTest}); refused != nil {
			return refused, nil
		}
		err = store(r).Test(r, p, r.PathValue("device"), tenant.DisplayName, middleware.CurrentLocale(r.Context()), services.From(r.Context()).PushSender(db.From(r).Pool(), config.From(r).App.URL))
		if errors.Is(err, sdk.ErrNotFound) {
			return nil, err
		}
		if err != nil { // The service may be out, or this server may not reach it.
			r.Report(err)

			return form.Refuse(r, "core.push.test_failed", nil), nil
		}

		return web.JSON(map[string]bool{"sent": true}), nil
	})
}

// Stop turns them off in another browser of the person, and Resume takes that back.
func Stop(r *web.Request) *web.Response { return stop(r, true) }

// Resume takes back what Stop did.
func Resume(r *web.Request) *web.Response { return stop(r, false) }

func stop(r *web.Request, stop bool) *web.Response {
	return with(r, func(p *auth.Principal) (*web.Response, error) {
		return web.Back(), store(r).Stop(r, p, r.PathValue("device"), stop)
	})
}

// Choose keeps whether a kind goes to the browsers of the person.
func Choose(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) (*web.Response, error) {
		var fields struct {
			Kind string `json:"kind"`
			On   bool   `json:"on"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}

		return web.Back(), store(r).Choose(r, p, fields.Kind, fields.On)
	})
}

// Hours keeps at which hours they come.
func Hours(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) (*web.Response, error) {
		var fields struct {
			InHours bool `json:"in_hours"`
			From    int  `json:"from"`
			Until   int  `json:"until"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}

		return web.Back(), store(r).Hours(r, p, fields.InHours, fields.From, fields.Until)
	})
}

// Dismiss closes the offer of the bell for good.
func Dismiss(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) (*web.Response, error) {
		return web.JSON(map[string]bool{"offer": false}), store(r).Dismiss(r, p)
	})
}

func plain(kind, cache string, body []byte) *web.Response {
	return (&web.Response{Status: http.StatusOK, Header: http.Header{}, Body: body}).WithHeader("Content-Type", kind).WithHeader("Cache-Control", cache)
}

// Worker is the code that the browser keeps. It has no data of anyone.
func Worker(*web.Request) *web.Response {
	return plain("text/javascript; charset=utf-8", "no-cache", worker)
}

// Manifest says how a phone shows the system on its first screen, which the iPhone needs before it allows notifications.
func Manifest(r *web.Request) *web.Response { return manifest(r, "/app") }

// PortalManifest is that of the portal, while the server has one.
func PortalManifest(r *web.Request) *web.Response {
	if !services.From(r.Context()).Portal.Exists() {
		return web.Abort(http.StatusNotFound)
	}

	return manifest(r, "/portal")
}

func manifest(r *web.Request, start string) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	icons := []map[string]string{}
	for _, size := range picture.IconSizes {
		side := strconv.Itoa(size)
		icons = append(icons, map[string]string{"src": IconPath + "/" + side, "sizes": side + "x" + side, "type": "image/png"})
	}

	return web.JSON(map[string]any{
		"id": start, "start_url": start, "scope": "/", "display": "standalone", "name": tenant.DisplayName, "short_name": tenant.DisplayName, "icons": icons,
	}).WithHeader("Content-Type", "application/manifest+json").WithHeader("Cache-Control", "no-cache")
}

// Icon draws the one of the agency, which whoever opens its sign-in page sees too.
func Icon(r *web.Request) *web.Response {
	if r.PathValue("size") == tab {
		return draw(r, 24*time.Hour, picture.TabIcon)
	}
	for _, size := range picture.IconSizes {
		if strconv.Itoa(size) == r.PathValue("size") {
			return draw(r, 24*time.Hour, func(name string, logo []byte, from, to color.NRGBA, ink color.Color, letters []byte) ([]byte, error) {
				return picture.Icon(size, name, logo, from, to, ink, letters)
			})
		}
	}

	return web.Abort(http.StatusNotFound)
}

// Favicon is the icon of the tab for what asks for it without reading a page, such as a list of favorites.
func Favicon(r *web.Request) *web.Response { return draw(r, time.Hour, picture.TabIcon) }

// TabIcon is the address of the icon of an agency in the tab of a browser. It changes with the brand, because browsers
// keep an icon for a long time (EM-120).
func TabIcon(tenant *tenancy.ResolvedTenant) string {
	sum := sha256.Sum256(append([]byte(tenant.DisplayName+"\n"), tenant.BrandingJSON...))

	return IconPath + "/" + tab + "?v=" + hex.EncodeToString(sum[:6])
}

func draw(r *web.Request, keep time.Duration, with func(name string, logo []byte, from, to color.NRGBA, ink color.Color, letters []byte) ([]byte, error)) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	brand := branding.Parse(tenant.BrandingJSON)
	var logo []byte
	if brand.Logo != "" {
		if logo, err = settings.NewStore(db.From(r).Pool()).Logo(r, tenant.TenantID, brand.Logo); err != nil && !errors.Is(err, auth.ErrNotFound) {
			return web.Fail(err)
		}
	}
	from, to, on := brand.Colors()
	drawn, err := with(strings.TrimSpace(tenant.DisplayName), logo, from, to, on, paper.SemiBold())
	if err != nil {
		return web.Fail(err)
	}

	return plain("image/png", "public, max-age="+strconv.Itoa(int(keep.Seconds())), drawn)
}
