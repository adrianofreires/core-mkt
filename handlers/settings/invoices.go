package settings

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has what the system does on its own with the invoices: creating them (EM-133), and sending them (EM-152). Each choice
// keeps its own permission, and whoever may make only one of them finds only that one.

// Invoices has both choices.
func Invoices(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	all := services.From(r.Context())
	res := all.Modules.Automated(principal)
	if res == nil {
		return web.Abort(http.StatusNotFound)
	}
	who := modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}
	var creating, sending *sdk.ReadyAuto
	if err := all.Modules.Read(r.Context(), db.From(r).Pool(), who, res, func(ctx context.Context, tx sdk.Tx) error {
		if res.Ready.Sees(tx) {
			ready, err := res.Ready.Look(ctx, tx, "")
			if err != nil {
				return err
			}
			creating = ready.Auto
		}
		if !sends(all, principal, res) {
			return nil
		}
		sending, err = res.Paying.Auto(ctx, tx)

		return err
	}); err != nil {
		return records.Failure(r, err)
	}

	return page.Settings(r, "SettingsInvoices", "core.settings.invoices", inertia.Props{
		"texts": res.Key(res.Module, ""), "creating": creating, "sending": sending, "maySend": all.Portal.Exists() && all.Portal.Mails,
	})
}

// sends reports whether p may let the system send what it creates, as far as their permissions tell.
func sends(all *services.Services, p *auth.Principal, res *modules.Resource) bool {
	return all.Modules.Charged(p) == res && res.Paying.Auto != nil && res.Paying.Turn != nil
}

// TurnCreating lets the system create the invoices that repeat, or not.
func TurnCreating(r *web.Request) *web.Response {
	return turnInvoices(r, "creating", "ready_auto", func(ctx context.Context, tx sdk.Tx, _ *auth.Principal, res *modules.Resource, on bool) error {
		if !res.Ready.Sees(tx) {
			return sdk.ErrNotFound
		}

		return res.Ready.Turn(ctx, tx, on)
	})
}

// TurnSending lets the system send what it creates, or not.
func TurnSending(r *web.Request) *web.Response {
	all := services.From(r.Context())

	return turnInvoices(r, "sending", "pay_auto", func(ctx context.Context, tx sdk.Tx, p *auth.Principal, res *modules.Resource, on bool) error {
		// Without the portal and the e-mails, it would only tell about each one that did not go.
		if !sends(all, p, res) || on && (!all.Portal.Exists() || !all.Portal.Mails) {
			return sdk.ErrNotFound
		}

		return res.Paying.Turn(ctx, tx, on)
	})
}

func turnInvoices(r *web.Request, name, action string, turn func(ctx context.Context, tx sdk.Tx, p *auth.Principal, res *modules.Resource, on bool) error) *web.Response {
	var sent struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	done := "core.invoices." + name + "_off"
	if sent.On {
		done = "core.invoices." + name + "_on"
	}

	return change(r, page.InvoicesPath, done, nil, func(p *auth.Principal) error {
		registry := services.From(r.Context()).Modules
		res := registry.Automated(p)
		if res == nil {
			return sdk.ErrNotFound
		}
		who := modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}

		return registry.Change(r.Context(), db.From(r).Pool(), who, res, res.Write, action, &modules.Outcome{Details: map[string]any{"on": sent.On}},
			func(ctx context.Context, tx sdk.Tx) (string, error) { return "", turn(ctx, tx, p, res, sent.On) })
	})
}
