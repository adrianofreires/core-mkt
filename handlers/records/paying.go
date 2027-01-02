package records

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/secondfactor"
	"github.com/adrianofreires/core-mkt/internal/core/gateways"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has what the team does with the page where a client reads a record and how to pay it: see sdk.Paying (EM-148).

// payRoutes need the permission to change the records, which modules checks.
func (p pages) payRoutes(route *routing.Router) {
	at := p.path() + "/{record}/paying"
	route.Get(at, p.payPage)
	route.Post(at, p.paySend)
	route.Post(at+"/link", p.payLink)
	route.Post(at+"/stop", p.payStop)
	route.Post(at+"/automatic/stop", p.payLeave)
	// It takes money out of the account of the agency, and nobody takes it back.
	route.Middleware(secondfactor.RequireIdentity{}).Post(at+"/{charge}/refund", p.payBack)
}

// payPage shows the page as the client reads it, in their language.
func (p pages) payPage(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	props := inertia.Props{"step": "", "back": p.path() + "/" + id}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}

	return p.read(r, func(ctx context.Context, tx sdk.Tx) error {
		seen, err := p.Paying.Page(ctx, tx, id)
		if err != nil {
			return err
		}
		locale, err := modules.PayLocale(ctx, tx, p.Resource, seen.ClientID)
		if err != nil {
			return err
		}
		if locale != who.Locale { // Its texts too.
			who.Locale, r = locale, middleware.InLocale(r, locale)
			raw, registry, _ := modules.Inside(tx)
			if seen, err = p.Paying.Page(ctx, registry.Inside(raw, who, p.Resource), id); err != nil {
				return err
			}
		}
		raw, _, _ := modules.Inside(tx)
		props["page"] = seen

		return rls.AsSystem(ctx, raw, func() (err error) {
			of := paylinks.Of{Tenant: who.Principal.TenantID, Key: p.ListKey(), ID: id}
			props["offer"], err = services.From(r.Context()).GatewayStore(nil, "").Seen(ctx, raw, of, who.Principal.MembershipID, seen)

			return err
		})
	}, func(modules.Who) *web.Response { return page.Render(r, "GuestInvoice", "core.pay.page", props) })
}

func (p pages) paySend(r *web.Request) *web.Response {
	var sent struct {
		Email   *string `json:"email"`
		Message *string `json:"message"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var outcome modules.Outcome
	var email string

	return p.change(r, p.Write, "pay_sent", &outcome, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		email, err = modules.SendPay(ctx, tx, p.Resource, id, clean(textOf(sent.Email)), clean(textOf(sent.Message)))

		return id, err
	}, func() *web.Response { return p.back(r, outcome, "core.pay.sent", map[string]any{"email": email}) })
}

// payLink answers with a new link, once: nothing else ever has it.
func (p pages) payLink(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	root, err := middleware.PortalRoot(r)
	if err != nil {
		return web.Fail(err)
	}
	var path string

	return p.change(r, p.Write, "pay_link", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		path, err = modules.CopyPay(ctx, tx, p.Resource, id)

		return id, err
	}, func() *web.Response {
		return web.JSON(map[string]string{"link": root + path}).WithHeader("Cache-Control", "no-store")
	})
}

func (p pages) payStop(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var outcome modules.Outcome

	return p.change(r, p.Write, "pay_stopped", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return id, modules.StopPay(ctx, tx, p.Resource, id)
	}, func() *web.Response { return p.back(r, outcome, "core.pay.stopped", nil) })
}

// payLeave turns off the automatic payment that the client allowed.
func (p pages) payLeave(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var outcome modules.Outcome

	return p.change(r, p.Write, "pay_automatic_off", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return id, modules.StopAutomatic(ctx, tx, p.Resource, id)
	}, func() *web.Response { return p.back(r, outcome, "core.pay.auto_stopped", nil) })
}

// payBack gives money back to the client by the service that received it.
func (p pages) payBack(r *web.Request) *web.Response {
	var sent struct {
		Amount *int64  `json:"amount"`
		Reason *string `json:"reason"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	given := gateways.Given{Reason: clean(textOf(sent.Reason))}
	if sent.Amount != nil {
		given.Amount = *sent.Amount
	}
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}

	return p.read(r, func(ctx context.Context, tx sdk.Tx) error { // Only what the person sees.
		_, err := p.Paying.Page(ctx, tx, id)

		return err
	}, func(who modules.Who) *web.Response {
		store := services.From(r.Context()).GatewayStore(db.From(r).Pool(), "")
		back, err := store.Refund(r.Context(), who.Principal, p.Resource, id, r.PathValue("charge"), given, who.IP)
		if err != nil {
			return failure(r, err)
		}
		said := "core.pay.back_done"
		if back.Unsure {
			said = "core.pay.back_unsure"
		} else if back.Link != "" {
			said = "core.pay.back_link"
		}

		return p.back(r, modules.Outcome{}, said, nil)
	})
}
