package gateways

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the automatic payments (EM-154). A client allows the next charges of what repeats with one payment in the page of a link,
// and the worker makes them. It never charges more than the client read, nor without an e-mail about it at least a day before, nor twice
// after the bank refused. Each yes has its own card in the service, which erases it when somebody turns it off.

const (
	// heard is how long before a charge its e-mail left, at least, in hours: the evening of the day before is enough.
	heard = 12 * time.Hour
	// insists is for how long the worker asks again for a charge whose answer got lost. The services remember a request for a day.
	insists = 12 * time.Hour
	// opens and closes are the hours of the agency between which it charges, so that somebody is there when a bank refuses.
	opens, closes = 8, 20
)

// Consent is what a client says besides how they pay.
type Consent struct {
	// Keep allows the next charges, up to UpTo, which is what they read. Email is for a link that nobody sent by e-mail.
	Keep  bool
	UpTo  int64
	Email string
}

// Keep is what the page of a link offers to allow.
type Keep struct {
	Ways []string `json:"ways"`
	UpTo int64    `json:"upTo"`
	// Asks says that the client has to write their e-mail.
	Asks bool `json:"asks"`
}

// keeps returns what the page may offer: only what repeats, and only the ways of a service that keeps them.
func (o *offering) keeps() *Keep {
	if o.page.Again == nil || o.page.Again.Last || !o.page.Asks() || o.automatic != nil && (o.automatic.What == paylinks.AutoTakes || o.automatic.What == "") {
		return nil
	}
	k := &Keep{Ways: []string{}, UpTo: o.page.Again.Amount, Asks: o.link.Email == ""}
	for _, p := range o.parts {
		for _, way := range p.ways {
			if p.of.Keeps(sdk.PayWay(way)) && !p.by.keepsOff {
				k.Ways = append(k.Ways, way)
			}
		}
	}
	if len(k.Ways) == 0 || k.UpTo <= 0 {
		return nil
	}

	return k
}

// agreed checks a yes, and returns the e-mail that hears before each charge.
func (o *offering) agreed(door portal.Door, p *part, way sdk.PayWay, c Consent) (string, error) {
	k := o.keeps()
	if k == nil || !slices.Contains(k.Ways, string(way)) {
		return "", ErrNotOffered
	}
	if k.UpTo != c.UpTo { // The amount changed after they read it.
		return "", ErrBusy
	}
	if !k.Asks {
		return o.link.Email, nil
	}
	email, wrong := paylinks.Address(door, c.Email)
	if wrong != "" {
		return "", &sdk.Refusal{Key: wrong}
	}

	return email, nil
}

// promise keeps the yes of a client until they pay.
func (o *offering) promise(ctx context.Context, tx *sql.Tx, p *part, charge string, way sdk.PayWay, email string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.gateway_agreements (id, tenant_id, gateway_id, client_id, record_key, series_id, charge_id, way, amount, currency, yearly, email, locale, author_id, first_day, last_day)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`,
		sdk.NewID(), o.link.Tenant, p.by.id, o.link.Client, o.link.Key, o.page.Again.ID, charge, string(way), o.page.Again.Amount, o.page.Currency, o.page.Again.Yearly, email, o.link.Locale, o.link.Author, p.of.Again.First, p.of.Again.Last)

	return err
}

// agree puts a yes in force, once the client paid with it. The one of before stops. A bank may also say no later, and the client may end
// the yes there.
func (s *Store) agree(ctx context.Context, tx *sql.Tx, c charge, by connection, found sdk.GatewayCharged) error {
	if found.NotKept {
		ended, err := tx.ExecContext(ctx, `
			UPDATE core.gateway_agreements SET state = 'off', ended_at = NOW(), ended_by = 'service', next_at = NOW() WHERE tenant_id = $1 AND charge_id = $2 AND state <> 'off'`, c.of.Tenant, c.id)
		if err != nil {
			return err
		}
		if n, err := ended.RowsAffected(); err != nil || n == 0 {
			return err
		}

		return s.told(ctx, tx, c.of, by.author, sdk.PayAutoOff)
	}
	if found.Kept.ID == "" || found.Kept.Payer == "" || found.State != sdk.GatewayPaid && found.State != sdk.GatewayComing {
		return nil
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id::text FROM core.gateway_agreements WHERE tenant_id = $1 AND charge_id = $2 AND state = 'waiting' FOR UPDATE`, c.of.Tenant, c.id).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.gateway_agreements a SET state = 'off', ended_at = NOW(), ended_by = 'other', next_at = NOW() FROM core.gateway_agreements n
		WHERE n.tenant_id = $1 AND n.id = $2 AND a.tenant_id = n.tenant_id AND a.record_key = n.record_key AND a.series_id = n.series_id AND a.state = 'on'`, c.of.Tenant, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.gateway_agreements SET state = 'on', agreed_at = NOW(), payer_id = $3, kept_id = $4, label = $5, next_at = NOW() WHERE tenant_id = $1 AND id = $2`,
		c.of.Tenant, id, found.Kept.Payer, found.Kept.ID, found.Kept.Label); err != nil {
		return err
	}

	return s.told(ctx, tx, c.of, by.author, sdk.PayAutoOn)
}

// contested ends an agreement whose client told their bank that they do not recognize a charge of it.
func contested(ctx context.Context, tx *sql.Tx, c charge) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE core.gateway_agreements SET state = 'off', ended_at = NOW(), ended_by = 'service', next_at = NOW()
		WHERE tenant_id = $1 AND state <> 'off' AND (charge_id = $2 OR id = NULLIF($3, '')::uuid)`, c.of.Tenant, c.id, c.agreement)

	return err
}

// told tells the module, and the pages that are open. One that is off has nobody to tell.
func (s *Store) told(ctx context.Context, tx *sql.Tx, of paylinks.Of, author string, what sdk.PayAutomatic) error {
	if err := s.Reg.PayTold(ctx, tx, of, author, what); err != nil && !errors.Is(err, sdk.ErrNotFound) {
		return err
	}
	module, _, _ := strings.Cut(of.Key, ".")

	return live.Tell(ctx, tx, of.Tenant, module)
}

// Leave turns off the automatic payment of what the page of a link repeats, for the client.
func (s *Store) Leave(ctx context.Context, door portal.Door, tenant, token string) error {
	return s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		l, err := paylinks.Find(ctx, tx, door, tenant, token)
		if err != nil {
			return err
		}
		page, _, _, err := s.Reg.PayPage(ctx, tx, l)
		if err != nil {
			return err
		}
		a, err := paylinks.AgreementOf(ctx, tx, tenant, l.Key, page)
		if err != nil || a == nil {
			return err
		}
		if err := paylinks.EndAgreement(ctx, tx, tenant, a.ID, "client"); err != nil {
			return err
		}

		return s.told(ctx, tx, l.Of, l.Author, sdk.PayAutoOff)
	})
}

// automatic does what is due for the agreements of an agency. Each one is looked at once an hour, by one worker.
func (s *Store) automatic(ctx context.Context, tenant string, now time.Time) (failed error) {
	if err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		// A yes whose payment never came is none.
		_, err := tx.ExecContext(ctx, `
			UPDATE core.gateway_agreements a SET state = 'off', ended_at = NOW(), ended_by = 'unpaid', next_at = NOW() FROM core.gateway_charges c
			WHERE a.tenant_id = $1 AND a.state = 'waiting' AND c.tenant_id = a.tenant_id AND c.id = a.charge_id AND c.state = 'ended'`, tenant)

		return err
	}); err != nil {
		return err
	}
	for range 100 {
		var id, state string
		err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `
				UPDATE core.gateway_agreements SET next_at = $2::timestamptz + INTERVAL '1 hour'
				WHERE id = (SELECT id FROM core.gateway_agreements WHERE tenant_id = $1 AND next_at <= $2 AND state <> 'waiting' ORDER BY next_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING id::text, state`, tenant, now).Scan(&id, &state)
		})
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return errors.Join(failed, err)
		}
		if state == "on" {
			err = s.follow(ctx, tenant, id, now)
		} else {
			err = s.forget(ctx, tenant, id)
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("gateways: the automatic payment %s: %w", id, err))
		}
	}

	return failed
}

// follow writes to the client about what is due, and charges what they already heard of.
func (s *Store) follow(ctx context.Context, tenant, id string, now time.Time) error {
	var due []string
	var a *paylinks.Agreement // Each charge goes some days before it is due, when the bank has to know it.
	by, by8 := connection{}, false
	if err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) (err error) {
		if a, err = paylinks.HoldAgreement(ctx, tx, tenant, id); err != nil || a == nil {
			return err
		}
		if err := scanConnection(tx.QueryRowContext(ctx, selectConnections+` AND g.id = $2`, tenant, a.Gateway), &by); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT EXTRACT(HOUR FROM $2::timestamptz AT TIME ZONE default_timezone) BETWEEN $3 AND $4 FROM core.tenants WHERE id = $1`, tenant, now, opens, closes-1).Scan(&by8); err != nil {
			return err
		}
		due, err = s.Reg.PayNext(ctx, tx, paylinks.Of{Tenant: tenant, Key: a.Key}, by.author, a.Series, a.Since)
		if errors.Is(err, sdk.ErrNotFound) {
			a = nil

			return paylinks.EndAgreement(ctx, tx, tenant, id, "over")
		}

		return err
	}); err != nil || a == nil || !by8 {
		return err
	}
	var failed error
	for _, record := range due {
		takes := false
		err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) (err error) {
			page, _, _, err := s.Reg.PayPage(ctx, tx, a.Link(record))
			if errors.Is(err, sdk.ErrNotFound) { // It is of another client now.
				return nil
			}
			if err != nil {
				return err
			}
			p, err := a.PlanOf(ctx, tx, record, page)
			if err != nil || !a.Tells(p) {
				return err
			}
			if told, err := a.Told(ctx, tx, record, p, page); err != nil || told {
				takes = p.What == paylinks.AutoTakes && p.Left <= a.First && !p.Warned.IsZero() && !p.Warned.After(now.Add(-heard))

				return err
			}
			if !s.Door.Mails || !s.Door.Lets(a.Email) { // Without an e-mail there is no charge.
				return nil
			}
			err = paylinks.Send(ctx, tx, a.Link(record), "")
			if _, refused := errors.AsType[*sdk.Refusal](err); refused { // Another one is on its way, or there were too many today.
				return nil
			}
			if err != nil || p.What == paylinks.AutoTakes {
				return err
			}

			return s.told(ctx, tx, a.Link(record).Of, by.author, sdk.PayAutoMissed)
		})
		if err == nil && takes {
			err = s.take(ctx, a, by, record)
		}
		failed = errors.Join(failed, err)
	}

	return failed
}

// take starts the charge of a record. It reads everything again after it holds the agreement, which a client may have just left.
func (s *Store) take(ctx context.Context, a *paylinks.Agreement, by connection, record string) error {
	for range 2 {
		var o *offering
		id := ""
		if err := s.system(ctx, a.Tenant, false, func(ctx context.Context, tx *sql.Tx) error {
			held, err := paylinks.HoldAgreement(ctx, tx, a.Tenant, a.ID)
			if err != nil || held == nil {
				return err
			}
			link := a.Link(record)
			page, _, _, err := s.Reg.PayPage(ctx, tx, link)
			if err != nil {
				return err
			}
			plan, err := a.PlanOf(ctx, tx, record, page)
			if err != nil || plan.What != paylinks.AutoTakes || plan.Left > a.First || plan.Warned.IsZero() {
				return err
			}
			if o, err = s.offer(ctx, tx, link, page); err != nil || o.live != nil {
				return err
			}
			// Who allowed it at one service stays there, also when the agency chose another one for that way since then (EM-157).
			state := making
			if !slices.Contains(o.taken, a.Way) || !slices.ContainsFunc(o.able, func(one able) bool { return one.id == a.Gateway }) { // The agency does not charge this record in that way anymore.
				state = ended
			}
			id = sdk.NewID()
			_, err = tx.ExecContext(ctx, `
				INSERT INTO core.gateway_charges (id, tenant_id, gateway_id, record_key, record_id, client_id, amount, currency, due_on, stamp, state, agreement_id, next_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, CASE WHEN $11 = 'making' THEN NOW() + INTERVAL '2 minutes' END)`,
				id, a.Tenant, a.Gateway, a.Key, record, a.Client, page.Pay, page.Currency, page.Due, page.Terms.Stamp, state, a.ID)
			if state == ended {
				id = ""
			}

			return err
		}); err != nil {
			return err
		}
		if id != "" {
			return s.finish(ctx, a.Tenant, id)
		}
		if o == nil || o.live == nil || o.live.state == coming || o.live.agreement != "" {
			return nil
		}
		// The client opened another way to pay and did not. It ends first, and if they paid it, that is the payment.
		if err := s.end(ctx, *o.live); err != nil {
			if errors.Is(err, ErrBusy) {
				return nil
			}

			return err
		}
	}

	return nil
}

// finish asks the service for a charge that waits for its answer. It is the same request every time, so the service charges once.
func (s *Store) finish(ctx context.Context, tenant, id string) error {
	var c charge
	var by connection
	a := &paylinks.Agreement{}
	asked, allowed := sdk.GatewayCharge{Ref: id}, false
	if err := s.system(ctx, tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		if err := scanCharge(tx.QueryRowContext(ctx, selectCharges+` AND c.id = $2`, tenant, id), &c); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `
			SELECT c.amount, c.currency, c.due_on::text, a.locale, a.payer_id, a.kept_id, a.label, a.state = 'on' FROM core.gateway_charges c JOIN core.gateway_agreements a ON a.tenant_id = c.tenant_id AND a.id = c.agreement_id
			WHERE c.tenant_id = $1 AND c.id = $2`, tenant, id).Scan(&asked.Today, &asked.Amount.Currency, &asked.Due, &a.Locale, &a.Kept.Payer, &a.Kept.ID, &a.Kept.Label, &allowed); err != nil {
			return err
		}
		asked.Amount.AmountMinor = asked.Today
		if err := scanConnection(tx.QueryRowContext(ctx, selectConnections+` AND g.id = $2`, tenant, c.gateway), &by); err != nil {
			return err
		}
		// Only the number of the record: whatever somebody may change meanwhile would make it another request.
		page, _, _, err := s.Reg.PayPage(ctx, tx, paylinks.Link{Of: c.of, Client: c.client, Locale: a.Locale, Author: by.author})
		if err == nil {
			asked.About = page.Number
		}

		return err
	}); err != nil {
		return err
	}
	to, _, err := s.reach(ctx, by)
	if err != nil {
		return err
	}
	made := sdk.GatewayCharged{}
	if !allowed {
		// Somebody turned it off while an answer was missing. If it was charged before that, the warning of the service says so.
		err = errors.New("nobody allows it anymore")
	} else if time.Since(c.made) > insists {
		err = errors.New("the service never answered")
	} else if to.of.Again == nil {
		err = sdk.ErrNotFound
	} else if made, err = to.of.Again.Charge(ctx, to, asked, a.Kept); errors.Is(err, sdk.ErrGatewayDown) || err == nil && made.ID == "" {
		return cmp.Or(err, sdk.ErrGatewayDown) // The worker asks again.
	}
	_, refused := errors.AsType[*sdk.GatewayRefusal](err)
	if err != nil && !refused && allowed { // Only who runs the server can do something about it.
		slog.ErrorContext(ctx, "An automatic payment did not go", "charge", id, "error", err)
	}
	over := err != nil
	if err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		if over {
			if _, err := tx.ExecContext(ctx, `UPDATE core.gateway_charges SET state = 'ended', next_at = NULL WHERE tenant_id = $1 AND id = $2 AND state = 'making'`, tenant, id); err != nil {
				return err
			}

			return c.missed(ctx, tx)
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE core.gateway_charges SET state = CASE WHEN state = 'making' THEN 'open' ELSE state END, external_id = $3, next_at = NOW() + INTERVAL '2 minutes'
			WHERE tenant_id = $1 AND id = $2`, tenant, id, made.ID)

		return err
	}); err != nil || over {
		return err
	}
	found, err := to.of.Find(ctx, to, made.ID)
	if err != nil {
		return err
	}
	c.external, c.state = made.ID, open

	return s.settle(ctx, c, by, found)
}

// missed makes the worker tell the client now, and not in an hour, that a charge of their agreement did not go.
func (c charge) missed(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE core.gateway_agreements SET next_at = NOW() WHERE tenant_id = $1 AND id = NULLIF($2, '')::uuid AND state = 'on'`, c.of.Tenant, c.agreement)

	return err
}

// stands reports whether a charge that waits for the bank is still right: the client still allows it, the record still asks for the
// same, its day is not over, and the bank did not refuse it.
func (s *Store) stands(ctx context.Context, to call, c charge, page *sdk.PayPage) (bool, error) {
	if !c.allowed || c.over || !page.Asks() || page.Terms.Stamp != c.stamp || to.of.Again == nil {
		return false, nil
	}
	if _, ok := page.Ways.For(sdk.PayWay(c.way)); !ok {
		return false, nil
	}
	if to.of.Again.Stands == nil {
		return true, nil
	}

	return to.of.Again.Stands(ctx, to, c.external)
}

// forget tells the client about a charge that they heard of and that will not come, and makes the service erase the card.
func (s *Store) forget(ctx context.Context, tenant, id string) error {
	var gateway string
	var kept sdk.GatewayKept
	if err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT gateway_id::text, payer_id, kept_id FROM core.gateway_agreements WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&gateway, &kept.Payer, &kept.ID); err != nil {
			return err
		}

		return s.warnOff(ctx, tx, tenant, id)
	}); err != nil {
		return err
	}
	if kept.Payer != "" {
		by, err := s.connection(ctx, charge{of: paylinks.Of{Tenant: tenant}, gateway: gateway})
		if err != nil && !errors.Is(err, sdk.ErrNotFound) {
			return err
		}
		if err == nil {
			to, _, err := s.reach(ctx, by)
			if err != nil {
				return err
			}
			if to.of.Again != nil {
				if err := to.of.Again.Forget(ctx, to, kept); err != nil {
					return err
				}
			}
		}
	}

	return s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE core.gateway_agreements SET forgotten_at = NOW(), next_at = NULL WHERE tenant_id = $1 AND id = $2`, tenant, id)

		return err
	})
}

// warnOff writes about the records that an e-mail said would be charged, unless another agreement charges them now.
func (s *Store) warnOff(ctx context.Context, tx *sql.Tx, tenant, id string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT l.record_key, l.record_id::text, l.client_id::text, l.email, l.locale, l.author_id::text FROM core.pay_mails m JOIN core.pay_links l ON l.tenant_id = m.tenant_id AND l.id = m.link_id
		WHERE m.tenant_id = $1 AND m.agreement_id = $2 AND m.auto = 'takes' AND l.stopped_at IS NULL AND l.email <> ''
			AND NOT EXISTS (SELECT 1 FROM core.pay_mails o WHERE o.tenant_id = m.tenant_id AND o.link_id = l.id AND o.agreement_id = m.agreement_id AND o.auto <> 'takes')
			AND NOT EXISTS (SELECT 1 FROM core.gateway_charges c WHERE c.tenant_id = m.tenant_id AND c.agreement_id = m.agreement_id AND c.record_id = l.record_id AND c.state IN ('making', 'coming', 'paid'))`, tenant, id)
	links, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *paylinks.Link) error {
		l.Tenant = tenant

		return row.Scan(&l.Key, &l.ID, &l.Client, &l.Email, &l.Locale, &l.Author)
	})
	if err != nil {
		return err
	}
	for _, l := range links {
		page, _, _, err := s.Reg.PayPage(ctx, tx, l)
		if errors.Is(err, sdk.ErrNotFound) || err == nil && !page.Asks() {
			continue
		}
		if err != nil {
			return err
		}
		if now, err := paylinks.AgreementOf(ctx, tx, tenant, l.Key, page); err != nil {
			return err
		} else if now != nil {
			continue
		}
		if err := paylinks.Send(ctx, tx, l, ""); err != nil {
			if _, refused := errors.AsType[*sdk.Refusal](err); !refused {
				return err
			}
		}
	}

	return nil
}
