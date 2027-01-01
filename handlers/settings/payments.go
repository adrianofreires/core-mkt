package settings

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/gateways"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has the services that receive money on the internet, such as Asaas (EM-149).

// gatewayLine is a service that the agency may connect. Its texts are of its module.
type gatewayLine struct {
	ID         string       `json:"id"`
	Module     string       `json:"module"`
	Name       string       `json:"name"`
	Ways       []sdk.PayWay `json:"ways"`
	Currencies []string     `json:"currencies"`
	// Public says that it also needs the key for the browser, and Exchanges that it takes an invoice in another currency than the account.
	Public    bool `json:"public"`
	Exchanges bool `json:"exchanges"`
}

// charging returns what the services charge for the person, or nil.
func charging(r *web.Request) (*auth.Principal, *modules.Resource, *gateways.Store, error) {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return nil, nil, nil, err
	}
	all := services.From(r.Context())

	return principal, all.Modules.Charged(principal), all.GatewayStore(db.From(r).Pool(), config.From(r).App.URL), nil
}

// Payments has the services, connected or not, and the payments that wait for a person.
func Payments(r *web.Request) *web.Response {
	principal, res, store, err := charging(r)
	if err != nil {
		return web.Fail(err)
	}
	if res == nil {
		return web.Abort(http.StatusNotFound)
	}
	desk, err := store.Desk(r.Context(), principal, res)
	if err != nil {
		return web.Fail(err)
	}
	lines := []gatewayLine{}
	for _, one := range store.Reg.Gateways(principal) {
		// A service of another currency is of no use to the agency, unless somebody already connected it.
		if !slices.ContainsFunc(desk.Currencies, one.Charges) && !slices.ContainsFunc(desk.Connected, func(c gateways.Connected) bool { return c.Provider == one.ID }) {
			continue
		}
		lines = append(lines, gatewayLine{one.ID, one.Module, one.Name, one.Ways, one.Currencies, one.Inside != nil, one.Exchanges})
	}

	return page.Settings(r, "SettingsPayments", "core.settings.payments", inertia.Props{
		"currencies": desk.Currencies, "gateways": lines, "desk": desk, "portal": services.From(r.Context()).Portal.Exists(), "mails": services.From(r.Context()).Portal.Mails, "found": r.Session().Get("found"),
	})
}

type gatewayFields struct {
	Place  *string  `json:"place"`
	Public *string  `json:"public"`
	Ways   []string `json:"ways"`
	// Secrets never stay in the session: see DontFlash in bootstrap.
	Secrets struct {
		Key *string `json:"key"`
	} `json:"secrets"`
}

// withGateways runs one change of the page. Without the text that says that it is done, it answers only when something is wrong.
func withGateways(r *web.Request, done string, fn func(p *auth.Principal, res *modules.Resource, store *gateways.Store, c gateways.Choice) error) *web.Response {
	var fields gatewayFields
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	c := gateways.Choice{Ways: fields.Ways}
	if fields.Secrets.Key != nil {
		c.Key = *fields.Secrets.Key
	}
	if fields.Public != nil {
		c.Public = *fields.Public
	}
	if fields.Place != nil {
		c.Place = *fields.Place
	}

	failed := try(r, func(*auth.Principal) error {
		principal, res, store, err := charging(r)
		if err == nil && res == nil {
			err = sdk.ErrNotFound
		}
		if err != nil {
			return err
		}

		return fn(principal, res, store, c)
	})
	if failed != nil || done == "" {
		return failed
	}

	return form.Done(r, page.PaymentsPath, done, nil)
}

func service(r *web.Request, store *gateways.Store, p *auth.Principal) (*modules.Gateway, error) {
	for _, one := range store.Reg.Gateways(p) {
		if one.ID == r.PathValue("gateway") {
			return one, nil
		}
	}

	return nil, sdk.ErrNotFound
}

// TryGateway says whose key it is. It keeps nothing.
func TryGateway(r *web.Request) *web.Response {
	var found map[string]any
	failed := withGateways(r, "", func(p *auth.Principal, _ *modules.Resource, store *gateways.Store, c gateways.Choice) error {
		of, err := service(r, store, p)
		if err != nil {
			return err
		}
		account, test, err := store.Try(r.Context(), of, c)
		found = map[string]any{"name": account.Name, "document": account.Document, "test": test}

		return err
	})
	if failed != nil {
		return failed
	}

	return web.Redirect(page.PaymentsPath).With("found", found)
}

// ConnectGateway keeps the key of a service.
func ConnectGateway(r *web.Request) *web.Response {
	return withGateways(r, "core.gateways.connected", func(p *auth.Principal, res *modules.Resource, store *gateways.Store, c gateways.Choice) error {
		of, err := service(r, store, p)
		if err != nil {
			return err
		}

		return store.Connect(r.Context(), p, of, res, c, r.IP())
	})
}

// ChangeGateway changes where the money goes, and how the clients pay.
func ChangeGateway(r *web.Request) *web.Response {
	return withGateways(r, "core.gateways.saved", func(p *auth.Principal, res *modules.Resource, store *gateways.Store, c gateways.Choice) error {
		return store.Change(r.Context(), p, res, r.PathValue("connection"), c, r.IP())
	})
}

// RenewGateway changes the key for another one of the same account.
func RenewGateway(r *web.Request) *web.Response {
	return withGateways(r, "core.gateways.renewed", func(p *auth.Principal, res *modules.Resource, store *gateways.Store, c gateways.Choice) error {
		return store.NewKey(r.Context(), p, res, r.PathValue("connection"), c.Key, r.IP())
	})
}

// DisconnectGateway stops a service.
func DisconnectGateway(r *web.Request) *web.Response {
	return withGateways(r, "core.gateways.disconnected", func(p *auth.Principal, res *modules.Resource, store *gateways.Store, _ gateways.Choice) error {
		return store.Disconnect(r.Context(), p, res, r.PathValue("connection"), r.IP())
	})
}

// SolvePayment takes a payment out of those that wait for a person.
func SolvePayment(r *web.Request) *web.Response {
	return withGateways(r, "core.gateways.solved", func(p *auth.Principal, _ *modules.Resource, store *gateways.Store, _ gateways.Choice) error {
		return store.Solve(r.Context(), p, r.PathValue("payment"))
	})
}

// TurnSending lets the system send what it creates, or not (EM-152).
func TurnSending(r *web.Request) *web.Response {
	var sent struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	done := "core.gateways.sending_off"
	if sent.On {
		done = "core.gateways.sending_on"
	}

	return withGateways(r, done, func(p *auth.Principal, res *modules.Resource, _ *gateways.Store, _ gateways.Choice) error {
		if res.Paying.Turn == nil {
			return sdk.ErrNotFound
		}
		door := services.From(r.Context()).Portal
		if sent.On && (!door.Exists() || !door.Mails) { // It would only tell about each one that did not go.
			return sdk.ErrNotFound
		}
		who := modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}

		return services.From(r.Context()).Modules.Change(r.Context(), db.From(r).Pool(), who, res, res.Write, "pay_auto", &modules.Outcome{Details: map[string]any{"on": sent.On}},
			func(ctx context.Context, tx sdk.Tx) (string, error) { return "", res.Paying.Turn(ctx, tx, sent.On) })
	})
}
