package gateways

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what a client does on the page of a link: they see the ways to pay, and choose one.

// The situations of a charge.
const (
	making = "making" // The service did not answer yet.
	open   = "open"
	coming = "coming" // The client paid, and the money is on its way.
	paid   = "paid"
	ended  = "ended"
)

// Offer is what the page of a link has besides the invoice.
type Offer struct {
	Ways []string `json:"ways"`
	// Coming says that the client paid, and that the money is on its way.
	Coming bool `json:"coming"`
	// Test says that no money is real.
	Test bool `json:"test"`
}

// charge is a row of core.gateway_charges.
type charge struct {
	id, external string
	gateway      string
	of           paylinks.Of
	client       string
	stamp, state string
	made         time.Time
}

const selectCharges = `
	SELECT c.id::text, COALESCE(c.external_id, ''), c.gateway_id::text, c.tenant_id::text, c.record_key, c.record_id::text, c.client_id::text, c.stamp, c.state, c.created_at
	FROM core.gateway_charges c WHERE c.tenant_id = $1`

func scanCharge(row sdk.Scanner, c *charge) error {
	return row.Scan(&c.id, &c.external, &c.gateway, &c.of.Tenant, &c.of.Key, &c.of.ID, &c.client, &c.stamp, &c.state, &c.made)
}

// ErrBusy says that another request is charging the same record now, or that it has just changed: the client tries again.
var ErrBusy = errors.New("gateways: the charge is changing now")

// ErrNotOffered says that the page does not offer that way to pay.
var ErrNotOffered = errors.New("gateways: there is no such way to pay")

// offering is who charges a page, and how.
type offering struct {
	link  paylinks.Link
	page  *sdk.PayPage
	by    *connection // nil when nobody does.
	ways  []string
	test  bool
	live  *charge
	payer sdk.GatewayPayer
}

// stamp changes when the charge that exists is not right anymore.
func (o *offering) stamp() string { return o.page.Terms.Stamp + "|" + strings.Join(o.ways, ",") }

// offer reads who charges the record of a link. The invoice says which company receives, and only a service whose money goes to the
// same company, in the same currency, may charge it.
func (s *Store) offer(ctx context.Context, tx *sql.Tx, l paylinks.Link, page *sdk.PayPage) (*offering, error) {
	o := &offering{link: l, page: page, ways: []string{}}
	all, err := connectionsOf(ctx, tx, l.Tenant)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, selectCharges+` AND c.record_key = $2 AND c.record_id = $3 AND c.state IN ('making', 'open', 'coming')`, l.Tenant, l.Key, l.ID)
	live, err := sdk.Collect(rows, err, scanCharge)
	if err != nil {
		return nil, err
	}
	if len(live) > 0 {
		o.live = &live[0]
	}
	all = slices.DeleteFunc(all, func(c connection) bool { return c.closed || c.key != l.Key })
	if !page.Asks() || len(all) == 0 {
		return o, nil
	}
	if o.payer.Name, o.payer.Document, err = paylinks.Payer(ctx, tx, l.Tenant, l.Client); err != nil {
		return nil, err
	}
	o.payer.Ref, o.payer.Email = l.Client, l.Email
	places, err := s.Reg.PayPlaces(ctx, tx, l.Tenant, l.Author, l.Key)
	if err != nil {
		return nil, err
	}
	for _, c := range all {
		of := s.Reg.Gateway(c.provider)
		fits := slices.ContainsFunc(places, func(one sdk.PayPlace) bool {
			return one.ID == c.place && one.CompanyID == page.CompanyID && one.Currency == page.Currency
		})
		if of == nil || !fits || !of.Charges(page.Currency) || of.NeedsDocument && sdk.NumberKey(o.payer.Document) == "" {
			continue
		}
		o.by, o.ways = &c, c.ways
		if err := tx.QueryRowContext(ctx, `SELECT test FROM core.gateways WHERE tenant_id = $1 AND id = $2`, l.Tenant, c.id).Scan(&o.test); err != nil {
			return nil, err
		}

		break
	}

	return o, nil
}

// read finds the link of a token, with its page and who charges it.
func (s *Store) read(ctx context.Context, tx *sql.Tx, door portal.Door, tenant, token string) (*offering, error) {
	l, err := paylinks.Find(ctx, tx, door, tenant, token)
	if err != nil {
		return nil, err
	}
	page, _, _, err := s.Reg.PayPage(ctx, tx, l)
	if err != nil {
		return nil, err
	}

	return s.offer(ctx, tx, l, page)
}

func (o *offering) shown() Offer {
	if o.live != nil && o.live.state == coming {
		return Offer{Ways: []string{}, Coming: o.page.Asks()}
	}

	return Offer{Ways: o.ways, Test: o.test && len(o.ways) > 0}
}

// Offer says what the page of a link offers. It changes nothing.
func (s *Store) Offer(ctx context.Context, door portal.Door, tenant, token string) (shown Offer, err error) {
	err = s.system(ctx, tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		o, err := s.read(ctx, tx, door, tenant, token)
		if err == nil {
			shown = o.shown()
		}

		return err
	})

	return shown, err
}

// Seen is the same for the team, which looks at the page as the client. author is a membership.
func (s *Store) Seen(ctx context.Context, tx *sql.Tx, of paylinks.Of, author string, page *sdk.PayPage) (Offer, error) {
	o, err := s.offer(ctx, tx, paylinks.Link{Of: of, Client: page.ClientID, Author: author}, page)
	if err != nil {
		return Offer{}, err
	}

	return o.shown(), nil
}

// patience is for how long a charge may be in the making. After it, the server that made it is gone.
const patience = time.Minute

// Pay returns what a client needs to pay in one way. Nobody waits with a transaction open while the service answers.
func (s *Store) Pay(ctx context.Context, door portal.Door, tenant, token string, way sdk.PayWay) (shown sdk.GatewayShown, err error) {
	for range 3 {
		var o *offering
		make := ""
		if err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
			if o, err = s.read(ctx, tx, door, tenant, token); err != nil {
				return err
			}
			if o.by == nil || !slices.Contains(o.ways, string(way)) || o.live != nil && o.live.state == coming {
				return ErrNotOffered
			}
			if o.live != nil {
				if o.live.state == making && time.Since(o.live.made) < patience {
					return ErrBusy
				}

				return nil
			}
			make = sdk.NewID()
			made, err := tx.ExecContext(ctx, `
				INSERT INTO core.gateway_charges (id, tenant_id, gateway_id, record_key, record_id, client_id, amount, currency, due_on, stamp)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT DO NOTHING`,
				make, tenant, o.by.id, o.link.Key, o.link.ID, o.link.Client, o.page.Terms.Amount, o.page.Currency, o.page.Terms.Due, o.stamp())
			if err == nil {
				if n, _ := made.RowsAffected(); n == 0 { // Another browser was first.
					return ErrBusy
				}
			}

			return err
		}); err != nil {
			return shown, err
		}
		if make != "" {
			if err := s.make(ctx, o, make); err != nil {
				return shown, err
			}

			continue
		}
		if o.live.external != "" && o.live.gateway == o.by.id && o.live.stamp == o.stamp() {
			to, _, err := s.reach(ctx, *o.by)
			if err != nil {
				return shown, err
			}
			found, err := to.of.Find(ctx, to, o.live.external)
			if err != nil {
				return shown, err
			}
			if found.State == sdk.GatewayWaits {
				return to.of.Show(ctx, to, found, way)
			}
			if err := s.settle(ctx, *o.live, *o.by, found); err != nil {
				return shown, err
			}

			return shown, ErrBusy // Somebody paid it, and the page says so.
		}
		if err := s.end(ctx, *o.live); err != nil {
			return shown, err
		}
	}

	return shown, ErrBusy
}

// make charges with the service. What the service does not accept leaves nothing behind.
func (s *Store) make(ctx context.Context, o *offering, id string) error {
	to, _, err := s.reach(ctx, *o.by)
	if err != nil {
		return err
	}
	terms := o.page.Terms
	wanted := sdk.GatewayCharge{
		Ref: id, About: o.page.Number + ": " + o.page.Title, Amount: sdk.Money{AmountMinor: terms.Amount, Currency: o.page.Currency},
		Due: terms.Due, Discount: terms.Discount, Fine: terms.Fine, Interest: terms.Interest,
	}
	for _, way := range o.ways {
		wanted.Ways = append(wanted.Ways, sdk.PayWay(way))
	}
	made := sdk.GatewayCharged{}
	if wanted.Payer, err = s.payer(ctx, to, *o.by, o.payer); err == nil {
		made, err = to.of.Charge(ctx, to, wanted)
	}

	return errors.Join(err, s.system(ctx, o.link.Tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		if _, refused := errors.AsType[*sdk.GatewayRefusal](err); refused || err != nil && !errors.Is(err, sdk.ErrGatewayDown) {
			_, err := tx.ExecContext(ctx, `UPDATE core.gateway_charges SET state = 'ended' WHERE tenant_id = $1 AND id = $2`, o.link.Tenant, id)

			return err
		}
		if err != nil { // The service may have it or not, and nobody knows its ID. A warning about it still says the one of the Core.
			_, err := tx.ExecContext(ctx, `UPDATE core.gateway_charges SET state = 'ended' WHERE tenant_id = $1 AND id = $2 AND external_id IS NULL`, o.link.Tenant, id)

			return err
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE core.gateway_charges SET state = CASE WHEN state = 'making' THEN 'open' ELSE state END, external_id = $3, next_at = NOW() + INTERVAL '2 minutes'
			WHERE tenant_id = $1 AND id = $2`, o.link.Tenant, id, made.ID)

		return err
	}))
}

// payer makes the client known to the service, once for the same data.
func (s *Store) payer(ctx context.Context, to call, c connection, who sdk.GatewayPayer) (id string, err error) {
	print := auth.HashToken(strings.Join([]string{who.Name, who.Document}, "\x00"))
	err = s.system(ctx, c.tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT external_id FROM core.gateway_payers WHERE tenant_id = $1 AND gateway_id = $2 AND client_id = $3 AND print = $4`, c.tenant, c.id, who.Ref, print).Scan(&id)
	})
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	if id, err = to.of.Payer(ctx, to, who); err != nil || id == "" {
		return id, err
	}

	return id, s.system(ctx, c.tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.gateway_payers (tenant_id, gateway_id, client_id, external_id, print) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, gateway_id, client_id) DO UPDATE SET external_id = EXCLUDED.external_id, print = EXCLUDED.print`, c.tenant, c.id, who.Ref, id, print)

		return err
	})
}

// end takes a charge away from the service, unless somebody paid it. One that the service never answered about only stops here.
func (s *Store) end(ctx context.Context, c charge) error {
	by, err := s.connection(ctx, c)
	if err != nil {
		return err
	}
	if c.external != "" {
		to, _, err := s.reach(ctx, by)
		if err != nil {
			return err
		}
		found, err := to.of.Find(ctx, to, c.external)
		if err != nil && !errors.Is(err, sdk.ErrNotFound) {
			return err
		}
		if err == nil && found.State == sdk.GatewayWaits {
			if err := to.of.Cancel(ctx, to, c.external); err != nil {
				return err
			}
		} else if err == nil && found.State != sdk.GatewayEnded {
			return errors.Join(s.settle(ctx, c, by, found), ErrBusy)
		}
	}

	return s.system(ctx, c.of.Tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE core.gateway_charges SET state = 'ended', next_at = NULL WHERE tenant_id = $1 AND id = $2 AND state IN ('making', 'open')`, c.of.Tenant, c.id)

		return err
	})
}

func (s *Store) connection(ctx context.Context, c charge) (by connection, err error) {
	err = s.system(ctx, c.of.Tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		return scanConnection(tx.QueryRowContext(ctx, selectConnections+` AND g.id = $2`, c.of.Tenant, c.gateway), &by)
	})
	if errors.Is(err, sql.ErrNoRows) {
		err = sdk.ErrNotFound
	}

	return by, err
}
