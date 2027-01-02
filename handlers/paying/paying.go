// Package paying has the page where a client reads an invoice and how to pay it, by a link and without an account (EM-148).
package paying

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/gateways"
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
	perPay     = rate.PerMinute(20)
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
	// The browser keeps the rules of the first answer, which comes before it says which link it is.
	forms, err := money(r).Forms(r.Context(), tenant)
	if err != nil {
		return web.Fail(err)
	}
	for _, one := range forms {
		middleware.UseForm(r.Context(), one.Scripts, one.Frames, one.Connects)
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
			offer, err := money(r).Offer(r.Context(), services.From(r.Context()).Portal, tenant, token)
			if err != nil {
				return web.Fail(err)
			}
			props["step"], props["page"], props["locale"], props["offer"] = "", seen, locale, offer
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

func money(r *web.Request) *gateways.Store {
	return services.From(r.Context()).GatewayStore(db.From(r).Pool(), config.From(r).App.URL)
}

// Pay answers with what the client needs to pay in one way, such as the code of Pix. It charges only what the page asks for now.
func Pay(r *web.Request) *web.Response {
	tenant, token, err := came(r)
	if err != nil {
		return web.Fail(err)
	}
	if refusal := throttle(r, "pay", perPay); refusal != nil {
		return say(r, http.StatusTooManyRequests, "core.pay.way_later")
	}
	var chosen struct {
		Way *string `json:"way"`
		// The client allows the next charges too (EM-154).
		Keep  *bool   `json:"keep"`
		UpTo  *int64  `json:"upTo"`
		Email *string `json:"email"`
	}
	if err := r.BindInto(&chosen); err != nil {
		return web.Fail(err)
	}
	if chosen.Way == nil {
		return web.Abort(http.StatusNotFound)
	}
	yes := gateways.Consent{Keep: chosen.Keep != nil && *chosen.Keep}
	if chosen.UpTo != nil {
		yes.UpTo = *chosen.UpTo
	}
	if chosen.Email != nil {
		yes.Email = *chosen.Email
	}
	shown, err := money(r).Pay(r.Context(), services.From(r.Context()).Portal, tenant, token, sdk.PayWay(*chosen.Way), yes)
	if wrong, ok := errors.AsType[*sdk.Refusal](err); ok && strings.HasPrefix(wrong.Key, "core.") {
		return say(r, http.StatusUnprocessableEntity, wrong.Key) // The e-mail that they wrote.
	}
	switch {
	case errors.Is(err, sdk.ErrNotFound), errors.Is(err, gateways.ErrNotOffered):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, gateways.ErrBusy):
		return say(r, http.StatusConflict, "core.pay.way_busy")
	case err != nil: // The client pays in another way, and who runs the server reads why.
		slog.ErrorContext(r.Context(), "A service did not charge a client", "error", err)

		return say(r, http.StatusBadGateway, "core.pay.way_failed")
	}

	return quiet(web.JSON(shown))
}

// Leave turns off the automatic payment. Whoever has the link may do it, because it only stops charges.
func Leave(r *web.Request) *web.Response {
	tenant, token, err := came(r)
	if err != nil {
		return web.Fail(err)
	}
	if refusal := throttle(r, "pay", perPay); refusal != nil {
		return refusal
	}
	if err := money(r).Leave(r.Context(), services.From(r.Context()).Portal, tenant, token); err != nil && !errors.Is(err, sdk.ErrNotFound) {
		return web.Fail(err)
	}

	return quiet(web.Redirect(paylinks.Path))
}

func say(r *web.Request, status int, key string) *web.Response {
	text, err := form.Text(r, key, nil)
	if err != nil {
		return web.Fail(err)
	}

	return quiet(web.JSON(map[string]string{"error": text}).WithStatus(status))
}

// maxWarning is the longest warning of a service.
const maxWarning = 256 << 10

// Warned receives a warning of a service, and answers at once: the worker asks what happened. It has no session, and only the secret
// that the service brings says that it is the one.
func Warned(r *web.Request) *web.Response {
	at, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	body, err := io.ReadAll(io.LimitReader(r.Request.Body, maxWarning+1))
	if err != nil || len(body) > maxWarning {
		return web.Abort(http.StatusRequestEntityTooLarge)
	}
	err = money(r).Warned(r.Context(), at.TenantID, r.PathValue("provider"), r.PathValue("connection"), r.Header, body)
	switch {
	case errors.Is(err, sdk.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, sdk.ErrGatewayForeign):
		return web.Abort(http.StatusUnauthorized)
	case err != nil:
		return web.Fail(err)
	}

	return quiet(web.JSON(map[string]bool{"ok": true}))
}
