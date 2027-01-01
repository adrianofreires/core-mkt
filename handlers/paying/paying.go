// Package paying has the page where a client reads an invoice and how to pay it, by a link and without an account (EM-148).
package paying

import (
	"bytes"
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

const tokenKey = "core.pay_link" // The token, in the encrypted session of the browser.

// Tries are counted per network.
var (
	perOpening = rate.PerMinute(30)
	perVisit   = rate.PerMinute(120)
	perFile    = rate.PerMinute(20)
)

func store(r *web.Request) *paylinks.Store {
	all := services.From(r.Context())

	return &paylinks.Store{DB: db.From(r).Pool(), Reg: all.Modules, Door: all.Portal}
}

func came(r *web.Request) (tenant, token string, err error) {
	at, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return "", "", err
	}
	token, _ = r.Session().Value[string](tokenKey)

	return at.TenantID, token, nil
}

func quiet(res *web.Response) *web.Response {
	return res.WithHeader("Cache-Control", "no-store").WithHeader("X-Robots-Tag", "noindex, nofollow")
}

// Show is the page of a link. It changes nothing, whoever opens it, and one that does not work says nothing.
func Show(r *web.Request) *web.Response {
	tenant, token, err := came(r)
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{"step": "again"}
	if token != "" {
		seen, locale, err := store(r).Read(r.Context(), tenant, token)
		switch {
		case errors.Is(err, sdk.ErrNotFound):
			props["step"] = "dead"
		case err != nil:
			return web.Fail(err)
		default:
			r = middleware.InLocale(r, locale)
			props["step"], props["page"], props["locale"] = "", seen, locale
		}
	}

	return quiet(page.Render(r, "GuestInvoice", "core.pay.page", props))
}

// Open keeps the token of a link for the page after it.
func Open(r *web.Request) *web.Response {
	if refusal := throttle(r, "open", perOpening); refusal != nil {
		return refusal
	}
	inertia.ClearHistory(r)

	return form.KeepToken(r, tokenKey, paylinks.Path)
}

func throttle(r *web.Request, what string, per rate.Limit) *web.Response {
	return form.Throttle(r, form.Limit{Key: form.Key("pay-"+what, r.IPNetwork()), Per: per})
}

// Visit keeps that the page is on the screen.
func Visit(r *web.Request) *web.Response {
	tenant, token, err := came(r)
	if err != nil {
		return web.Fail(err)
	}
	if refusal := throttle(r, "visit", perVisit); refusal != nil {
		return refusal
	}
	if err := store(r).Visit(r.Context(), tenant, token); err != nil && !errors.Is(err, sdk.ErrNotFound) {
		return web.Fail(err)
	}

	return web.NoContent()
}

// File downloads the PDF.
func File(r *web.Request) *web.Response {
	tenant, token, err := came(r)
	if err != nil {
		return web.Fail(err)
	}
	if refusal := throttle(r, "file", perFile); refusal != nil {
		return refusal
	}
	name, document, day, locale, err := store(r).File(r.Context(), tenant, token)
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	file, err := records.Draw(middleware.InLocale(r, locale), document, day)
	if err != nil {
		return web.Fail(err)
	}

	return quiet(web.Attachment(name+".pdf", bytes.NewReader(file)))
}
