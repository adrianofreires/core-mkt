package modules

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the services that receive money, which modules describe, and the records that they charge for (EM-149).

// Gateway is a service of this installation. Module brings it, and has its texts.
type Gateway struct {
	Module string
	sdk.Gateway
}

func (r *Registry) addGateways(m module) error {
	provider, ok := m.Module.(sdk.GatewayProvider)
	if !ok {
		return nil
	}
	for _, one := range provider.Gateways() {
		fail := func(format string, args ...any) error {
			return fmt.Errorf("modules: %s: the service %q: "+format, append([]any{m.manifest.ID, one.ID}, args...)...)
		}
		switch {
		case !placeRe.MatchString(one.ID) || r.Gateway(one.ID) != nil:
			return fail("needs an ID of its own")
		case one.Name == "" || len(one.Ways) == 0 || len(one.Currencies) == 0:
			return fail("needs a name, a way to pay, and a currency")
		case !slices.Equal(one.Ways, known(one.Ways)):
			return fail("has a way to pay that the Core does not know, or the same one twice, or not in the order of the page")
		case len(one.Whole) > 0 && !waysIn(one.Whole, one.Ways) || one.Again != nil && !waysIn(one.Again.Ways, one.Ways) || one.Inside != nil && !waysIn(one.Inside.Ways, one.Ways):
			return fail("speaks of a way to pay that it does not have")
		case one.Again != nil && (one.Again.Last < 0 || one.Again.First < one.Again.Last):
			return fail("charges again before it may")
		case !strings.HasPrefix(one.Live, "https://") || !strings.HasPrefix(one.Test, "https://"):
			return fail("has to have two addresses with https")
		case slices.ContainsFunc(one.Currencies, func(code string) bool { return !slices.Contains(clients.Currencies, code) }):
			return fail("has something that is not a currency")
		case one.IsTest == nil || one.Sign == nil || one.Account == nil || one.Listen == nil || one.Hears == nil || one.Deafen == nil || one.Warned == nil ||
			one.Payer == nil || one.Charge == nil || one.Find == nil || one.Cancel == nil || one.Show == nil || one.Refund == nil:
			return fail("has to have every function")
		case one.Again != nil && (len(one.Again.Ways) == 0 || one.Again.Charge == nil || one.Again.Forget == nil):
			return fail("keeps a way to pay without every function for it")
		case one.Inside != nil && (one.Inside.Kind != sdk.FormStripe || len(one.Inside.Ways) == 0 || one.Inside.Fits == nil || one.Inside.Pair == nil ||
			slices.ContainsFunc(slices.Concat([]string{one.Inside.Script}, one.Inside.Scripts, one.Inside.Frames, one.Inside.Connects), func(at string) bool {
				return !strings.HasPrefix(at, "https://") || strings.ContainsAny(at, "; '")
			})):
			return fail("has a form that the page cannot draw")
		}
		for _, text := range one.Texts() {
			if key := m.manifest.ID + "." + text; !r.texts.Has(key) {
				return fmt.Errorf("%w: %s: %s is missing", ErrTexts, m.manifest.ID, key)
			}
		}
		r.gateways = append(r.gateways, &Gateway{m.manifest.ID, one})
	}

	return nil
}

// known are the ways that the Core draws, out of some, in the order of the page.
func known(ways []sdk.PayWay) []sdk.PayWay {
	return slices.DeleteFunc([]sdk.PayWay{sdk.PayPix, sdk.PayBoleto, sdk.PayCard}, func(way sdk.PayWay) bool { return !slices.Contains(ways, way) })
}

func waysIn(some, all []sdk.PayWay) bool {
	return !slices.ContainsFunc(some, func(way sdk.PayWay) bool { return !slices.Contains(all, way) })
}

// Gateway returns one by its ID, or nil.
func (r *Registry) Gateway(id string) *Gateway {
	at := slices.IndexFunc(r.gateways, func(g *Gateway) bool { return g.ID == id })
	if at < 0 {
		return nil
	}

	return r.gateways[at]
}

// Gateways are those of the agency of p, of modules that are on.
func (r *Registry) Gateways(p *auth.Principal) (all []*Gateway) {
	for _, one := range r.gateways {
		if r.inUse(p, one.Module) {
			all = append(all, one)
		}
	}

	return all
}

// Charged is the kind of record that a service charges for, when p may connect one, or nil. Whoever does it answers for the keys of
// the agency, and already changes the records.
func (r *Registry) Charged(p *auth.Principal) *Resource {
	if !p.CanConnect() || p.IsPreview {
		return nil
	}
	for _, one := range r.resources {
		if one.Paying != nil && one.Paying.Paid != nil && one.Allows(p) && p.HasPermission(one.Write) && sdk.DataScope(p.DataScope) == sdk.DataScopeAll {
			return one
		}
	}

	return nil
}

// PayOffers reads the ways in which a kind of record may be paid, in the company and the currency of a place.
type PayOffers func(ctx context.Context, tx *sql.Tx, reg *Registry, tenant, author, key, place string) ([]sdk.PayOffer, error)

// Charging returns the same modules for a server that knows who receives each way to pay.
func (r *Registry) Charging(offers PayOffers) *Registry {
	own := *r
	own.offers = offers

	return &own
}

func (r *request) PayOffers(ctx context.Context, kind, place string) (all []sdk.PayOffer, err error) {
	if r.reg.offers == nil || place == "" {
		return nil, nil
	}
	err = rls.AsSystem(ctx, r.tx, func() error {
		all, err = r.reg.offers(ctx, r.tx, r.reg, r.tenant(), r.actor(), r.entity(kind), place)

		return err
	})
	for n := range all {
		if err == nil {
			all[n].Name, err = r.Text("core.pay.way_"+string(all[n].Way), nil)
		}
	}

	return all, err
}

func (r *request) PayChanged(ctx context.Context, kind, id string) error {
	return rls.AsSystem(ctx, r.tx, func() error {
		_, err := r.tx.ExecContext(ctx, `
			UPDATE core.gateway_charges SET next_at = LEAST(next_at, NOW()) WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND state = 'open'`, r.tenant(), r.entity(kind), id)

		return err
	})
}

// PayPlaces are where the money of a kind of record may go. author is who connected the service, or who is about to.
func (r *Registry) PayPlaces(ctx context.Context, tx *sql.Tx, tenant, author, key string) (places []sdk.PayPlace, err error) {
	err = r.outside(ctx, tx, paylinks.Link{Of: paylinks.Of{Tenant: tenant, Key: key}, Author: author}, func(run *request, res *Resource) error {
		if res.Paying.Places == nil {
			return sdk.ErrNotFound
		}
		places, err = res.Paying.Places(ctx, run)

		return err
	})

	return places, err
}

// Paid tells the module that a record was paid, in the name of who connected the service.
func (r *Registry) Paid(ctx context.Context, tx *sql.Tx, of paylinks.Of, author string, payment sdk.Payment) error {
	return r.outside(ctx, tx, paylinks.Link{Of: of, Author: author}, func(run *request, res *Resource) error {
		if res.Paying.Paid == nil {
			return sdk.ErrNotFound
		}
		if err := res.Paying.Paid(ctx, run, of.ID, payment); err != nil {
			return err
		}

		return run.leave(ctx)
	})
}

// Awaits tells the module what is not decided yet about the payment of a record, and Returned that money went back to the client.
func (r *Registry) Awaits(ctx context.Context, tx *sql.Tx, of paylinks.Of, author string, now sdk.PayAwaited) error {
	return r.outside(ctx, tx, paylinks.Link{Of: of, Author: author}, func(run *request, res *Resource) error {
		if err := res.Paying.Awaits(ctx, run, of.ID, now); err != nil {
			return err
		}

		return run.leave(ctx)
	})
}

// PayNext are the records of what repeats that are due after a day, and PayTold tells the module what became of an automatic payment.
func (r *Registry) PayNext(ctx context.Context, tx *sql.Tx, of paylinks.Of, author, again, after string) (ids []string, err error) {
	err = r.outside(ctx, tx, paylinks.Link{Of: of, Author: author}, func(run *request, res *Resource) error {
		if res.Paying.Next == nil {
			return sdk.ErrNotFound
		}
		ids, err = res.Paying.Next(ctx, run, again, after)

		return err
	})

	return ids, err
}

// PayTold is explained in [Registry.PayNext].
func (r *Registry) PayTold(ctx context.Context, tx *sql.Tx, of paylinks.Of, author string, what sdk.PayAutomatic) error {
	return r.outside(ctx, tx, paylinks.Link{Of: of, Author: author}, func(run *request, res *Resource) error {
		if res.Paying.Told == nil {
			return sdk.ErrNotFound
		}
		if err := res.Paying.Told(ctx, run, of.ID, what); err != nil {
			return err
		}

		return run.leave(ctx)
	})
}

// Returned is explained in [Registry.Awaits].
func (r *Registry) Returned(ctx context.Context, tx *sql.Tx, of paylinks.Of, author string, back sdk.PayReturn) error {
	return r.outside(ctx, tx, paylinks.Link{Of: of, Author: author}, func(run *request, res *Resource) error {
		if err := res.Paying.Returned(ctx, run, of.ID, back); err != nil {
			return err
		}

		return run.leave(ctx)
	})
}

// RecordPath is the page of a record, for the team.
func (r *Registry) RecordPath(key, id string) string {
	res := r.byKey(key)
	if res == nil {
		return ""
	}

	return "/app/" + res.Path + "/" + id
}
