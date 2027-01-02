package gateways

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has who receives each way to pay (EM-157). The client only chooses between Pix, boleto, and card.

// payWays are all of them, in the order of the page.
var payWays = []sdk.PayWay{sdk.PayPix, sdk.PayBoleto, sdk.PayCard}

// slot is what one service receives alone, so that a client never has two charges to pay.
type slot struct{ company, way, currency string }

// able is a connection that may receive in a currency, for the company of its place.
type able struct {
	connection
	of      *modules.Gateway
	company string
}

// ables are the open connections that charge a kind of record in a currency, those for fewer currencies first: one of the country of the
// agency costs less. Only a service whose money goes to an account in the same currency is one of them, or one that exchanges it.
func (s *Store) ables(all []connection, places []sdk.PayPlace, key, currency string) (fit []able) {
	for _, c := range all {
		of := s.Reg.Gateway(c.provider)
		at := slices.IndexFunc(places, func(one sdk.PayPlace) bool { return one.ID == c.place })
		if c.closed || c.key != key || of == nil || at < 0 || !of.Charges(currency) || places[at].Currency != currency && !of.Exchanges {
			continue
		}
		fit = append(fit, able{c, of, places[at].CompanyID})
	}
	slices.SortStableFunc(fit, func(a, b able) int { return len(a.of.Currencies) - len(b.of.Currencies) })

	return fit
}

// taker is the ID of who receives a slot, or empty. What somebody chose counts while that connection may do it, and then no other one
// takes its place. Otherwise it is the first of those that started with the way and that may charge this client.
func taker(fit []able, chosen map[slot]string, at slot, may func(able) bool) string {
	does := func(one able) bool {
		return one.company == at.company && slices.Contains(one.of.Ways, sdk.PayWay(at.way))
	}
	if id, ok := chosen[at]; ok {
		if id == "" {
			return ""
		}
		if i := slices.IndexFunc(fit, func(one able) bool { return one.id == id && does(one) }); i >= 0 {
			if may(fit[i]) {
				return id
			}

			return ""
		}
	}
	for _, one := range fit {
		if does(one) && slices.Contains(one.ways, at.way) && may(one) {
			return one.id
		}
	}

	return ""
}

func anyone(able) bool { return true }

// chosenOf reads what the agency chose about a kind of record.
func chosenOf(ctx context.Context, tx *sql.Tx, tenant, key string) (map[slot]string, error) {
	type row struct {
		slot
		id string
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT COALESCE(company_id::text, ''), way, currency, COALESCE(gateway_id::text, '') FROM core.gateway_routes WHERE tenant_id = $1 AND record_key = $2`, tenant, key)
	all, err := sdk.Collect(rows, err, func(row_ sdk.Scanner, r *row) error { return row_.Scan(&r.company, &r.way, &r.currency, &r.id) })
	chosen := map[slot]string{}
	for _, one := range all {
		chosen[one.slot] = one.id
	}

	return chosen, err
}

// Route is who receives one way in some currencies. Options and Gateway are connections, and an empty Gateway is nobody.
type Route struct {
	Company     string   `json:"company"`
	CompanyName string   `json:"companyName"`
	Way         string   `json:"way"`
	Currencies  []string `json:"currencies"`
	Options     []string `json:"options"`
	Gateway     string   `json:"gateway"`
}

// routes are all of them, for the settings. Currencies with the same answer and the same options are one question.
func (s *Store) routes(all []connection, chosen map[slot]string, places []sdk.PayPlace, key string, codes []string) []Route {
	found := []Route{}
	seen := map[string]bool{}
	for _, place := range places {
		if seen[place.CompanyID] {
			continue
		}
		seen[place.CompanyID] = true
		for _, way := range payWays {
			first := len(found)
			for _, code := range codes {
				fit := s.ables(all, places, key, code)
				one := Route{Company: place.CompanyID, CompanyName: place.Company, Way: string(way), Currencies: []string{code}}
				for _, c := range fit {
					if c.company == place.CompanyID && slices.Contains(c.of.Ways, way) {
						one.Options = append(one.Options, c.id)
					}
				}
				if len(one.Options) == 0 {
					continue
				}
				one.Gateway = taker(fit, chosen, slot{place.CompanyID, string(way), code}, anyone)
				same := slices.IndexFunc(found[first:], func(other Route) bool {
					return other.Gateway == one.Gateway && slices.Equal(other.Options, one.Options)
				})
				if same >= 0 {
					found[first+same].Currencies = append(found[first+same].Currencies, code)
				} else {
					found = append(found, one)
				}
			}
		}
	}

	return found
}

// Offers are the ways in which a kind of record may be paid, in the company and the currency of a place (EM-158): see
// [modules.Registry.Charging]. It only reads, in the transaction of who writes the record.
func Offers(ctx context.Context, tx *sql.Tx, reg *modules.Registry, tenant, author, key, place string) (offers []sdk.PayOffer, err error) {
	s := &Store{Reg: reg}
	all, err := connectionsOf(ctx, tx, tenant)
	if err != nil || !slices.ContainsFunc(all, func(c connection) bool { return !c.closed && c.key == key }) {
		return nil, err
	}
	places, err := reg.PayPlaces(ctx, tx, tenant, author, key)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(places, func(one sdk.PayPlace) bool { return one.ID == place })
	if at < 0 {
		return nil, nil
	}
	chosen, err := chosenOf(ctx, tx, tenant, key)
	if err != nil {
		return nil, err
	}
	company, currency := places[at].CompanyID, places[at].Currency
	fit := s.ables(all, places, key, currency)
	for _, way := range payWays {
		own := slot{company, string(way), currency}
		one := sdk.PayOffer{Way: way, Default: taker(fit, chosen, own, anyone)}
		for _, c := range fit {
			if c.company != company || !slices.Contains(c.of.Ways, way) {
				continue
			}
			to := slices.IndexFunc(places, func(one sdk.PayPlace) bool { return one.ID == c.place })
			one.Options = append(one.Options, sdk.PayTaker{
				ID: c.id, Name: c.of.Name, Place: c.place, PlaceName: places[to].Name, New: !slices.Contains(c.ways, string(way)) && chosen[own] != c.id,
			})
		}
		if len(one.Options) > 0 {
			offers = append(offers, one)
		}
	}

	return offers, nil
}

// forRecord changes what the agency chose into what somebody chose for one record alone (EM-158). A service that is not here anymore leaves
// the way to that of the settings, and a way that they took away is of nobody.
func forRecord(fit []able, chosen map[slot]string, page *sdk.PayPage) {
	for _, way := range payWays {
		at := slot{page.CompanyID, string(way), page.Currency}
		by, ok := page.Ways.For(way)
		switch {
		case !ok:
			chosen[at] = ""
		case by != "" && slices.ContainsFunc(fit, func(one able) bool { return one.id == by && one.company == page.CompanyID }):
			chosen[at] = by
		}
	}
}

// Answer is who receives a way in some currencies, by the choice of a person.
type Answer struct {
	Way        string   `json:"way"`
	Currencies []string `json:"currencies"`
	Gateway    string   `json:"gateway"`
}

// choose keeps the answers of a person about a company.
func choose(ctx context.Context, tx *sql.Tx, p *auth.Principal, key, company string, answers []Answer) error {
	for _, one := range answers {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.gateway_routes (tenant_id, record_key, company_id, way, currency, gateway_id, chosen_by)
			SELECT $1, $2, NULLIF($3, '')::uuid, $4, code, NULLIF($5, '')::uuid, $6 FROM UNNEST($7::text[]) code
			ON CONFLICT (tenant_id, record_key, company_id, way, currency) DO UPDATE SET gateway_id = EXCLUDED.gateway_id, chosen_by = EXCLUDED.chosen_by, chosen_at = NOW()`,
			p.TenantID, key, company, one.Way, one.Gateway, p.MembershipID, one.Currencies); err != nil {
			return err
		}
	}

	return nil
}

// Choose changes who receives in a company. Each service first says whether the agency may receive in what is new for it. The charges
// that are open are made again when a client comes.
func (s *Store) Choose(ctx context.Context, p *auth.Principal, res *modules.Resource, company string, answers []Answer, ip string) error {
	var now []Route
	var all []connection
	if err := s.system(ctx, p.TenantID, true, func(ctx context.Context, tx *sql.Tx) (err error) {
		now, all, err = s.routesOf(ctx, tx, p, res.ListKey())

		return err
	}); err != nil {
		return err
	}
	changed := []Answer{}
	for _, one := range answers {
		before := slices.IndexFunc(now, func(r Route) bool {
			return r.Company == company && r.Way == one.Way && slices.Equal(r.Currencies, one.Currencies)
		})
		if before < 0 || one.Gateway != "" && !slices.Contains(now[before].Options, one.Gateway) {
			// A service left, or a currency arrived, after they opened the page.
			return &sdk.FieldError{Field: "routes", Key: "core.gateways.routes_changed"}
		}
		if one.Gateway == now[before].Gateway {
			continue
		}
		changed = append(changed, one)
		if one.Gateway == "" {
			continue
		}
		at := slices.IndexFunc(all, func(c connection) bool { return c.id == one.Gateway })
		to, _, err := s.reach(ctx, all[at])
		if err != nil {
			return err
		}
		err = ready(ctx, to, []string{one.Way})
		if lacks, ok := errors.AsType[*sdk.FieldError](err); ok {
			lacks.Field = one.Way + "_" + one.Currencies[0]
		}
		if err != nil {
			return err
		}
	}

	return s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		for _, one := range changed { // Somebody may have disconnected it meanwhile.
			if one.Gateway == "" {
				continue
			}
			open := false
			if err := tx.QueryRowContext(ctx, `SELECT closed_at IS NULL FROM core.gateways WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, p.TenantID, one.Gateway).Scan(&open); err != nil {
				return err
			}
			if !open {
				return &sdk.FieldError{Field: "routes", Key: "core.gateways.routes_changed"}
			}
		}
		if err := choose(ctx, tx, p, res.ListKey(), company, answers); err != nil { // What they saw and kept is their choice too.
			return err
		}
		for _, one := range changed {
			if err := auth.AuditChange(ctx, tx, p, "gateway.route_changed", "gateway", cmp.Or(one.Gateway, p.TenantID), ip, map[string]any{"way": one.Way, "currencies": one.Currencies, "nobody": one.Gateway == ""}); err != nil {
				return err
			}
		}

		return nil
	})
}

// routesOf reads everything that the settings know of who receives.
func (s *Store) routesOf(ctx context.Context, tx *sql.Tx, p *auth.Principal, key string) ([]Route, []connection, error) {
	all, err := connectionsOf(ctx, tx, p.TenantID)
	if err != nil {
		return nil, nil, err
	}
	chosen, err := chosenOf(ctx, tx, p.TenantID, key)
	if err != nil {
		return nil, nil, err
	}
	places, err := s.Reg.PayPlaces(ctx, tx, p.TenantID, p.MembershipID, key)
	if err != nil {
		return nil, nil, err
	}
	codes, err := currencies.Of(ctx, tx, p.TenantID)
	if err != nil {
		return nil, nil, err
	}

	return s.routes(all, chosen, places, key, codes), all, nil
}
