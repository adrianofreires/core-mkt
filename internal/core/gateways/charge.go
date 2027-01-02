package gateways

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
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
	// Scheduled says that the bank of the client already has to pay it, by what they allowed (EM-155). Nobody pays twice, so there is no
	// other way until they end that.
	Scheduled bool `json:"scheduled"`
	// Test says that no money is real.
	Test bool `json:"test"`
	// Automatic is the one in force, and Keep what the client may allow while they pay (EM-154). Both may be nil.
	Automatic *paylinks.Automatic `json:"automatic,omitempty"`
	Keep      *Keep               `json:"keep,omitempty"`
	// Form is what the page draws for the ways that the client finishes there, or nil.
	Form *Form `json:"form,omitempty"`
}

// Form is an sdk.GatewayInside with the key of the agency for the browser.
type Form struct {
	Kind   string   `json:"kind"`
	Name   string   `json:"name"` // Of the service.
	Key    string   `json:"key"`
	Script string   `json:"script"`
	Ways   []string `json:"ways"`
}

// Forms are those of the services that an agency connected, for the addresses that the page of a link may reach.
func (s *Store) Forms(ctx context.Context, tenant string) (forms []*sdk.GatewayInside, err error) {
	var all []connection
	if err := s.system(ctx, tenant, true, func(ctx context.Context, tx *sql.Tx) (err error) {
		all, err = connectionsOf(ctx, tx, tenant)

		return err
	}); err != nil {
		return nil, err
	}
	for _, c := range all {
		if of := s.Reg.Gateway(c.provider); of != nil && of.Inside != nil && !c.closed && !slices.Contains(forms, of.Inside) {
			forms = append(forms, of.Inside)
		}
	}

	return forms, nil
}

// charge is a row of core.gateway_charges.
type charge struct {
	id, external string
	gateway      string
	of           paylinks.Of
	client       string
	stamp, state string
	made         time.Time
	agreement    string // The system made it on its own, by a yes of the client, or empty.
	allowed      bool   // That yes is still in force.
	over         bool   // The day when it was due is over.
	way          string // That of the yes.
}

const selectCharges = `
	SELECT c.id::text, COALESCE(c.external_id, ''), c.gateway_id::text, c.tenant_id::text, c.record_key, c.record_id::text, c.client_id::text, c.stamp, c.state, c.created_at, ` + ofAgreement + `
	FROM core.gateway_charges c WHERE c.tenant_id = $1`

const ofAgreement = `
	COALESCE(c.agreement_id::text, ''), EXISTS (SELECT 1 FROM core.gateway_agreements a WHERE a.tenant_id = c.tenant_id AND a.id = c.agreement_id AND a.state = 'on'),
	c.due_on < (SELECT (NOW() AT TIME ZONE t.default_timezone)::date FROM core.tenants t WHERE t.id = c.tenant_id),
	COALESCE((SELECT a.way FROM core.gateway_agreements a WHERE a.tenant_id = c.tenant_id AND a.id = c.agreement_id), '')`

func scanCharge(row sdk.Scanner, c *charge) error {
	return row.Scan(&c.id, &c.external, &c.gateway, &c.of.Tenant, &c.of.Key, &c.of.ID, &c.client, &c.stamp, &c.state, &c.made, &c.agreement, &c.allowed, &c.over, &c.way)
}

// ErrBusy says that another request is charging the same record now, or that it has just changed: the client tries again.
var ErrBusy = errors.New("gateways: the charge is changing now")

// ErrNotOffered says that the page does not offer that way to pay.
var ErrNotOffered = errors.New("gateways: there is no such way to pay")

// part is one service on a page, with the ways that are its own.
type part struct {
	by   connection
	of   *modules.Gateway
	ways []string
}

// offering is who charges a page, and how. Each way is of one service alone, so that a client never has two charges to pay.
type offering struct {
	link  paylinks.Link
	page  *sdk.PayPage
	parts []part
	// able are all that may charge it, also in no way, and taken the ways that somebody receives, also if not from this client.
	able  []able
	taken []string
	live  *charge
	payer sdk.GatewayPayer
	// automatic is the agreement about what the page repeats, or nil.
	automatic *paylinks.Automatic
}

// forWay is the service of a way, or nil.
func (o *offering) forWay(way string) *part {
	for i := range o.parts {
		if slices.Contains(o.parts[i].ways, way) {
			return &o.parts[i]
		}
	}

	return nil
}

// keepMark is at the end of the stamp of a charge with which the client allows the next ones.
const keepMark = "|keep"

// stamp changes when the charge that exists is not right anymore. One with which the client allows the next ones is of one way, and of
// the amount of one day.
func (o *offering) stamp(p *part, way string, keep bool) string {
	if keep {
		return o.page.Terms.Stamp + "|" + way + "|" + strconv.FormatInt(o.page.Pay, 10) + keepMark
	}
	stamp := o.page.Terms.Stamp + "|" + strings.Join(p.ways, ",")
	if p.of.OnlyToday {
		stamp += "|" + strconv.FormatInt(o.page.Pay, 10)
	}

	return stamp
}

// offer reads who charges the record of a link. The invoice says which company receives, and only a service whose money goes to the
// same company, in the same currency, may charge it, or one that exchanges what it receives. [taker] says which one has each way.
func (s *Store) offer(ctx context.Context, tx *sql.Tx, l paylinks.Link, page *sdk.PayPage) (*offering, error) {
	o := &offering{link: l, page: page}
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
	if o.automatic, err = paylinks.AutomaticOf(ctx, tx, l.Of, page); err != nil {
		return nil, err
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
	chosen, err := chosenOf(ctx, tx, l.Tenant, l.Key)
	if err != nil {
		return nil, err
	}
	may := func(one able) bool { return !one.of.NeedsDocument || sdk.NumberKey(o.payer.Document) != "" }
	fit := s.ables(all, places, l.Key, page.Currency)
	forRecord(fit, chosen, page)
	for _, way := range payWays {
		if taker(fit, chosen, slot{page.CompanyID, string(way), page.Currency}, anyone) != "" {
			o.taken = append(o.taken, string(way))
		}
	}
	for _, c := range fit {
		if c.company != page.CompanyID || !may(c) {
			continue
		}
		o.able = append(o.able, c)
		own := []string{}
		for _, way := range c.of.Ways {
			if taker(fit, chosen, slot{page.CompanyID, string(way), page.Currency}, may) == c.id {
				own = append(own, string(way))
			}
		}
		if len(own) > 0 {
			o.parts = append(o.parts, part{c.connection, c.of, own})
		}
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

// scheduled says that the system is charging the record now, by a yes that is in force.
func (o *offering) scheduled() bool {
	return o.live != nil && o.live.agreement != "" && (o.live.allowed || o.live.state == making)
}

func (o *offering) shown() Offer {
	if o.automatic != nil { // Anybody with a link reads the page.
		o.automatic.Email = ""
	}
	if o.live != nil && o.live.state == coming {
		return Offer{Ways: []string{}, Coming: o.page.Asks(), Automatic: o.automatic}
	}
	if o.scheduled() {
		return Offer{Ways: []string{}, Scheduled: true, Automatic: o.automatic}
	}

	shown := Offer{Ways: []string{}, Automatic: o.automatic, Keep: o.keeps()}
	for _, way := range []sdk.PayWay{sdk.PayPix, sdk.PayBoleto, sdk.PayCard} {
		p := o.forWay(string(way))
		if p == nil {
			continue
		}
		shown.Ways, shown.Test = append(shown.Ways, string(way)), shown.Test || p.by.test
		if !p.of.Draws(way) {
			continue
		}
		if shown.Form == nil {
			shown.Form = &Form{Kind: p.of.Inside.Kind, Name: p.of.Name, Key: p.by.public, Script: p.of.Inside.Script}
		}
		shown.Form.Ways = append(shown.Form.Ways, string(way))
	}

	return shown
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
func (s *Store) Pay(ctx context.Context, door portal.Door, tenant, token string, way sdk.PayWay, yes Consent) (shown sdk.GatewayShown, err error) {
	for range 3 {
		var o *offering
		var p *part
		make := ""
		if err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
			if o, err = s.read(ctx, tx, door, tenant, token); err != nil {
				return err
			}
			if p = o.forWay(string(way)); p == nil || o.live != nil && o.live.state == coming {
				return ErrNotOffered
			}
			if o.scheduled() {
				return ErrBusy
			}
			email := ""
			if yes.Keep {
				if email, err = o.agreed(door, p, way, yes); err != nil {
					return err
				}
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
				make, tenant, p.by.id, o.link.Key, o.link.ID, o.link.Client, o.asks(p, yes.Keep), o.page.Currency, o.page.Terms.Due, o.stamp(p, string(way), yes.Keep))
			if err == nil {
				if n, _ := made.RowsAffected(); n == 0 { // Another browser was first.
					return ErrBusy
				}
				if yes.Keep {
					err = o.promise(ctx, tx, p, make, way, email)
				}
			}

			return err
		}); err != nil {
			return shown, err
		}
		if make != "" {
			if err := s.make(ctx, o, p, make, way, yes.Keep); err != nil {
				return shown, err
			}

			continue
		}
		if o.live.external != "" && o.live.gateway == p.by.id && o.live.stamp == o.stamp(p, string(way), yes.Keep) {
			to, _, err := s.reach(ctx, p.by)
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
			if err := s.settle(ctx, *o.live, p.by, found); err != nil {
				return shown, err
			}
			if found.State == sdk.GatewayEnded { // Its code is too old, and the client gets another one.
				continue
			}

			return shown, ErrBusy // Somebody paid it, and the page says so.
		}
		if err := s.end(ctx, *o.live); err != nil {
			return shown, err
		}
	}

	return shown, ErrBusy
}

// asks is how much a service charges.
func (o *offering) asks(p *part, keep bool) int64 {
	if p.of.OnlyToday || keep {
		return o.page.Pay
	}

	return o.page.Terms.Amount
}

// make charges with the service. What the service does not accept leaves nothing behind.
func (s *Store) make(ctx context.Context, o *offering, p *part, id string, by sdk.PayWay, keep bool) error {
	to, _, err := s.reach(ctx, p.by)
	if err != nil {
		return err
	}
	terms := o.page.Terms
	wanted := sdk.GatewayCharge{
		Ref: id, About: o.page.Number + ": " + o.page.Title, Amount: sdk.Money{AmountMinor: terms.Amount, Currency: o.page.Currency},
		Due: terms.Due, Discount: terms.Discount, Fine: terms.Fine, Interest: terms.Interest, Today: o.page.Pay,
	}
	made := sdk.GatewayCharged{}
	if keep {
		wanted.Ways = []sdk.PayWay{by}
		wanted.Keeps = &sdk.GatewayYes{UpTo: o.page.Again.Amount, About: o.page.Title, Yearly: o.page.Again.Yearly, Who: o.payer}
	} else {
		for _, way := range p.ways {
			wanted.Ways = append(wanted.Ways, sdk.PayWay(way))
		}
		wanted.Payer, err = s.payer(ctx, to, p.by, o.payer)
	}
	if err == nil {
		if made, err = to.of.Charge(ctx, to, wanted); err == nil && made.ID == "" { // Nobody could ask about it later.
			err = sdk.ErrGatewayDown
		}
	}
	if errors.Is(err, sdk.ErrGatewayKeeps) { // The page stops offering it for some days, and the agency reads why in its settings.
		err = errors.Join(&sdk.Refusal{Key: "core.pay.keep_refused"}, s.system(ctx, o.link.Tenant, false, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE core.gateways SET keeps_off_until = NOW() + INTERVAL '7 days' WHERE tenant_id = $1 AND id = $2`, o.link.Tenant, p.by.id)

			return err
		}))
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
		if err == nil && keep { // So that the service forgets them if they never pay.
			_, err = tx.ExecContext(ctx, `UPDATE core.gateway_agreements SET payer_id = $3, kept_id = $4 WHERE tenant_id = $1 AND charge_id = $2`, o.link.Tenant, id, made.Kept.Payer, made.Kept.ID)
		}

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
		if err != nil {
			return err
		}

		return c.missed(ctx, tx)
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
