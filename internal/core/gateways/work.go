package gateways

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what nobody asks for: the warnings of the services, and the worker, which asks them what happened. A warning is only
// a hint, so a false one, a lost one, and a repeated one all end in the same place.

// Warned keeps a warning of a service for the worker. An sdk.ErrNotFound says that there is no such connection, and an
// sdk.ErrGatewayForeign that the warning is not of the service.
func (s *Store) Warned(ctx context.Context, tenant, provider, id string, headers map[string][]string, body []byte) error {
	if !sdk.IsID(id) || s.Reg.Gateway(provider) == nil {
		return sdk.ErrNotFound
	}
	c := connection{}
	err := s.system(ctx, tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		return scanConnection(tx.QueryRowContext(ctx, selectConnections+` AND g.id = $2 AND g.provider = $3`, tenant, id, provider), &c)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return sdk.ErrNotFound
	}
	if err != nil {
		return err
	}
	to, kept, err := s.reach(ctx, c)
	if errors.Is(err, vault.ErrSecretNotFound) {
		return sdk.ErrNotFound
	}
	if err != nil {
		return err
	}
	word, err := s.hookSecret(ctx, c, kept)
	if err != nil {
		return err
	}
	w, err := to.of.Warned(headers, body, word)
	if err != nil || w.Charge == "" {
		return err
	}
	ref := w.Ref
	if !sdk.IsID(ref) {
		ref = ""
	}

	return s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		// The account of the agency may have charges of other systems, and they are none of ours. One whose answer got lost learns
		// its ID here.
		_, err := tx.ExecContext(ctx, `
			WITH ours AS (
				UPDATE core.gateway_charges SET external_id = COALESCE(external_id, $3), next_at = NOW()
				WHERE tenant_id = $1 AND gateway_id = $2 AND (external_id = $3 OR external_id IS NULL AND id = NULLIF($4, '')::uuid
					OR $6 <> '' AND id IN (SELECT a.charge_id FROM core.gateway_agreements a WHERE a.tenant_id = $1 AND a.gateway_id = $2 AND a.payer_id = $6))
					AND NOT EXISTS (SELECT 1 FROM core.inbound_webhook_events e WHERE e.tenant_id = $1 AND e.gateway_id = $2 AND e.event_id = $5)
				RETURNING id)
			INSERT INTO core.inbound_webhook_events (tenant_id, gateway_id, event_id, charge_id) SELECT $1, $2, $5, id FROM ours ON CONFLICT DO NOTHING`,
			tenant, id, w.Charge, ref, w.ID, w.Payer)

		return err
	})
}

// settle keeps what a service says of a charge, and tells the module of a payment, once.
func (s *Store) settle(ctx context.Context, c charge, by connection, found sdk.GatewayCharged) error {
	if err := s.onClock(ctx, c, &found); err != nil {
		return err
	}
	failed := s.settleOnce(ctx, c, by, found, true)
	if failed == nil || ctx.Err() != nil {
		return failed
	}
	// The money exists, whatever happened here, so a person hears of it. Who runs the server reads why.
	return errors.Join(fmt.Errorf("gateways: register the payment of the charge %s: %w", c.id, failed), s.settleOnce(ctx, c, by, found, false))
}

// onClock says on which day a client paid, for a service that only says the moment. Without a day for the money, it is the same one.
func (s *Store) onClock(ctx context.Context, c charge, found *sdk.GatewayCharged) error {
	if found.PaidOn == "" && !found.PaidAt.IsZero() {
		if err := s.system(ctx, c.of.Tenant, true, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT ($2::timestamptz AT TIME ZONE default_timezone)::date::text FROM core.tenants WHERE id = $1`, c.of.Tenant, found.PaidAt).Scan(&found.PaidOn)
		}); err != nil {
			return err
		}
	}
	found.Day = max(found.Day, found.PaidOn) // Another part of the world may already be in the next day.

	return nil
}

func (s *Store) settleOnce(ctx context.Context, c charge, by connection, found sdk.GatewayCharged, registers bool) error {
	return s.system(ctx, c.of.Tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		var state string
		var disputed bool
		if err := tx.QueryRowContext(ctx, `SELECT state, disputed FROM core.gateway_charges WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, c.of.Tenant, c.id).Scan(&state, &disputed); err != nil {
			return err
		}
		next := state
		if state == making || state == coming && found.State == sdk.GatewayWaits { // A warning came before the answer, or the bank took its word back.
			next = open
		}
		switch found.State {
		case sdk.GatewayHeld:
			if found.Disputed && state != paid && state != ended { // The client paid, and the system did not know.
				next = coming
			}
		case sdk.GatewayComing:
			if next = coming; state == paid {
				next = paid
			} else if state == ended { // It was taken away, and somebody paid it before that.
				var other bool
				if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.gateway_charges WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND state IN ('making', 'open', 'coming'))`,
					c.of.Tenant, c.of.Key, c.of.ID).Scan(&other); err != nil {
					return err
				}
				if other {
					next = ended
				}
			}
		case sdk.GatewayPaid:
			next = paid
		case sdk.GatewayBack, sdk.GatewayEnded:
			if next = ended; state == paid {
				next = paid
			}
		}
		// A charge that is open is asked about often in the beginning, and then once an hour. Somebody may still contest one that is
		// paid, or give it back on the website of the service, so it is asked about once a day, and a refund on its way as one that is open.
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.gateway_charges SET state = $3, disputed = $6, way = $7, gross = NULLIF($8::bigint, 0), fee = $9, paid_on = NULLIF($10, '')::date, day = NULLIF($11, '')::date, settled = NULLIF($12::bigint, 0), settled_currency = NULLIF($13, ''), next_at = CASE
				WHEN $3 IN ('open', 'coming') OR $4 OR EXISTS (
					SELECT 1 FROM core.gateway_refunds r WHERE r.tenant_id = $1 AND r.charge_id = $2 AND r.state = 'asked' AND r.asked_at > NOW() - INTERVAL '30 days') THEN NOW() + LEAST(INTERVAL '1 hour', GREATEST(INTERVAL '2 minutes', (NOW() - created_at) / 4))
				WHEN $3 = 'paid' AND created_at > NOW() - $5 * INTERVAL '1 second' THEN NOW() + INTERVAL '1 day' END
			WHERE tenant_id = $1 AND id = $2`, c.of.Tenant, c.id, next, found.State == sdk.GatewayComing || found.Disputed || found.Moving > 0 || found.Deciding, int64(watches/time.Second), found.Disputed, string(found.Way), found.Gross, found.Fee, found.PaidOn, found.Day, found.Settled.AmountMinor, found.Settled.Currency); err != nil {
			return err
		}
		if found.State == sdk.GatewayPaid {
			if err := s.register(ctx, tx, c, by, found, registers); err != nil {
				return err
			}
		}
		changed, err := s.returns(ctx, tx, c, by, found, registers, disputed)
		if err != nil {
			return err
		}
		if registers && (state == coming || next == coming || found.Disputed || disputed) {
			now := sdk.PayAwaited{Disputed: found.Disputed}
			if next == coming {
				now.Day = found.Day
			}
			if err := s.Reg.Awaits(ctx, tx, c.of, by.author, now); err != nil && !errors.Is(err, sdk.ErrNotFound) {
				return err
			}
		}
		if found.Disputed && !disputed {
			if err := contested(ctx, tx, c); err != nil {
				return err
			}
		} else if registers {
			if err := s.agree(ctx, tx, c, by, found); err != nil {
				return err
			}
		}
		if next == state && !changed && found.Disputed == disputed {
			return nil
		}
		module, _, _ := strings.Cut(c.of.Key, ".")

		return live.Tell(ctx, tx, c.of.Tenant, module)
	})
}

// watches is for how long a charge that is paid is still asked about: the client has months to contest a card.
const watches = 180 * 24 * time.Hour

func (s *Store) register(ctx context.Context, tx *sql.Tx, c charge, by connection, found sdk.GatewayCharged, registers bool) error {
	id := sdk.NewID()
	done, err := tx.ExecContext(ctx, `
		INSERT INTO core.gateway_payments (id, tenant_id, charge_id, way, gross, fee, paid_on, day, state, settled, settled_currency) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'registered', NULLIF($9::bigint, 0), NULLIF($10, '')) ON CONFLICT (tenant_id, charge_id) DO NOTHING`,
		id, c.of.Tenant, c.id, string(found.Way), found.Gross, found.Fee, found.PaidOn, found.Day, found.Settled.AmountMinor, found.Settled.Currency)
	if err != nil {
		return err
	}
	if n, err := done.RowsAffected(); err != nil || n == 0 {
		return err
	}
	// Another charge of the same record asks for too much by now.
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.gateway_charges SET next_at = NOW() WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND id <> $4 AND state IN ('open', 'coming')`, c.of.Tenant, c.of.Key, c.of.ID, c.id); err != nil {
		return err
	}
	why := "core.gateways.why_failed"
	if registers {
		err := s.Reg.Paid(ctx, tx, c.of, by.author, sdk.Payment{Place: by.place, Gross: found.Gross, Fee: found.Fee, PaidOn: found.PaidOn, Day: found.Day, Settled: found.Settled})
		refusal, refused := errors.AsType[*sdk.Refusal](err)
		switch {
		case refused:
			why = refusal.Key
		case errors.Is(err, sdk.ErrNotFound): // The module is off, or the record is gone.
			why = "core.gateways.why_gone"
		default:
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE core.gateway_payments SET state = 'check', why = $3 WHERE tenant_id = $1 AND id = $2`, c.of.Tenant, id, why)

	return err
}

// Every is how often the worker asks each service whether it still warns this server.
const Every = time.Hour

// keepEvents is for how long the worker remembers a warning. No service repeats one after that.
const keepEvents = 60 * 24 * time.Hour

// Work asks the services about what may have changed. Every worker runs it, and the database gives each charge to only one.
func (s *Store) Work(ctx context.Context, now time.Time) error {
	var agencies []string
	if err := rls.WithSchedulerTx(ctx, s.DB, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM core.tenants ORDER BY id`)
		agencies, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	}); err != nil {
		return fmt.Errorf("gateways: find the agencies: %w", err)
	}
	var failed error
	for _, tenant := range agencies {
		if ctx.Err() != nil {
			break
		}
		failed = errors.Join(failed, s.Agency(ctx, tenant, now))
	}

	return failed
}

// Agency is the part of one agency.
func (s *Store) Agency(ctx context.Context, tenant string, now time.Time) error {
	all := []connection{}
	if err := s.system(ctx, tenant, true, func(ctx context.Context, tx *sql.Tx) (err error) {
		all, err = connectionsOf(ctx, tx, tenant)

		return err
	}); err != nil || len(all) == 0 {
		return err
	}
	var failed error
	for range 100 {
		c := charge{}
		err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
			// Another time first, so that a service that does not answer holds nobody.
			return scanCharge(tx.QueryRowContext(ctx, `
				UPDATE core.gateway_charges c SET next_at = $2::timestamptz + INTERVAL '10 minutes'
				WHERE id = (SELECT id FROM core.gateway_charges WHERE tenant_id = $1 AND next_at <= $2 ORDER BY next_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING id::text, COALESCE(external_id, ''), gateway_id::text, tenant_id::text, record_key, record_id::text, client_id::text, stamp, state, created_at, `+ofAgreement, tenant, now), &c)
		})
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return errors.Join(failed, err)
		}
		if err := s.ask(ctx, c); err != nil {
			failed = errors.Join(failed, fmt.Errorf("gateways: the charge %s: %w", c.id, err))
		}
	}
	failed = errors.Join(failed, s.automatic(ctx, tenant, now))
	for _, c := range all {
		if err := s.look(ctx, c, now); err != nil {
			failed = errors.Join(failed, fmt.Errorf("gateways: the connection %s: %w", c.id, err))
		}
	}

	return failed
}

// ask brings a charge up to date, and ends it when it is not right anymore, such as that of an invoice that somebody paid in
// another way.
func (s *Store) ask(ctx context.Context, c charge) error {
	if c.external == "" && c.agreement != "" && c.state == making {
		return s.finish(ctx, c.of.Tenant, c.id)
	}
	by, err := s.connection(ctx, c)
	if errors.Is(err, sdk.ErrNotFound) { // Somebody disconnected the service, and its key is gone.
		return s.stop(ctx, c)
	}
	if err != nil {
		return err
	}
	to, _, err := s.reach(ctx, by)
	if err != nil {
		return err
	}
	found, err := to.of.Find(ctx, to, c.external)
	switch {
	case errors.Is(err, sdk.ErrGatewayKey):
		return s.problem(ctx, by, problemKey)
	case errors.Is(err, sdk.ErrNotFound):
		return s.stop(ctx, c)
	case err != nil:
		return err
	}
	if found.State != sdk.GatewayWaits || c.state == coming || c.state == paid {
		return s.settle(ctx, c, by, found)
	}
	right := false
	var mine *sdk.PayPage // That of a charge that the system made on its own.
	if c.state == open && !by.closed {
		if err := s.system(ctx, c.of.Tenant, true, func(ctx context.Context, tx *sql.Tx) error {
			l := paylinks.Link{Of: c.of, Client: c.client, Author: by.author}
			page, _, _, err := s.Reg.PayPage(ctx, tx, l)
			if errors.Is(err, sdk.ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			if c.agreement != "" {
				mine = page

				return nil
			}
			o, err := s.offer(ctx, tx, l, page)
			right = err == nil && slices.ContainsFunc(o.parts, func(p part) bool {
				return p.by.id == c.gateway && slices.ContainsFunc(p.ways, func(way string) bool { return o.stamp(&p, way, strings.HasSuffix(c.stamp, keepMark)) == c.stamp })
			})

			return err
		}); err != nil {
			return err
		}
	}
	if mine != nil {
		if right, err = s.stands(ctx, to, c, mine); err != nil {
			return err
		}
	}
	if right {
		return s.settle(ctx, c, by, found)
	}
	if err := s.end(ctx, c); !errors.Is(err, ErrBusy) {
		return err
	}

	return nil
}

func (s *Store) stop(ctx context.Context, c charge) error {
	return s.system(ctx, c.of.Tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE core.gateway_charges SET next_at = NULL, state = CASE WHEN state = 'paid' THEN state ELSE 'ended' END WHERE tenant_id = $1 AND id = $2`, c.of.Tenant, c.id)

		return err
	})
}

func (s *Store) problem(ctx context.Context, c connection, what string) error {
	return s.system(ctx, c.tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE core.gateways SET problem = $3, answered_at = NOW() WHERE tenant_id = $1 AND id = $2`, c.tenant, c.id, what)

		return err
	})
}

// look checks a connection once an hour: whether the key works and the service still warns this server, or asks it to do so again. One
// that somebody disconnected ends here, after its charges.
func (s *Store) look(ctx context.Context, c connection, now time.Time) error {
	var email string
	err := s.system(ctx, c.tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			UPDATE core.gateways g SET checked_at = $3 FROM core.memberships m JOIN core.users u ON u.id = m.user_id
			WHERE g.tenant_id = $1 AND g.id = $2 AND m.tenant_id = g.tenant_id AND m.id = g.author_id AND g.erased_at IS NULL
				AND (g.closed_at IS NOT NULL OR g.checked_at < $3::timestamptz - $4 * INTERVAL '1 second') RETURNING u.email`, c.tenant, c.id, now, int64(Every/time.Second)).Scan(&email)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	to, kept, err := s.reach(ctx, c)
	if err != nil {
		return err
	}
	if c.closed {
		return s.leave(ctx, c, to)
	}
	if err := s.system(ctx, c.tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM core.inbound_webhook_events WHERE tenant_id = $1 AND received_at < $2`, c.tenant, now.Add(-keepEvents))

		return err
	}); err != nil {
		return err
	}
	if _, err := to.of.Account(ctx, to); errors.Is(err, sdk.ErrGatewayKey) {
		return s.problem(ctx, c, problemKey)
	} else if err != nil {
		return err
	}
	hears := false
	if c.hook != "" {
		if hears, err = to.of.Hears(ctx, to, c.hook); err != nil {
			return err
		}
	}
	if !hears { // The services stop after some answers that they did not like, and forget nothing that they did not say.
		if c.hook != "" {
			if err := to.of.Deafen(ctx, to, c.hook); err != nil {
				return err
			}
		}
		c.hook = s.listen(ctx, c, to, kept, email)
	}
	problem := ""
	if c.hook == "" {
		problem = problemSilent
	}

	return s.system(ctx, c.tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE core.gateways SET hook_id = $3, problem = $4, answered_at = NOW() WHERE tenant_id = $1 AND id = $2`, c.tenant, c.id, c.hook, problem)

		return err
	})
}

// leave takes away what is open in a service that somebody disconnected, and then erases its key. A key that the service does not
// accept anymore takes nothing away.
func (s *Store) leave(ctx context.Context, c connection, to call) error {
	var left []charge
	if err := s.system(ctx, c.tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, selectCharges+` AND c.gateway_id = $2 AND c.state IN ('making', 'open')`, c.tenant, c.id)
		left, err = sdk.Collect(rows, err, scanCharge)

		return err
	}); err != nil {
		return err
	}
	works := true
	for _, one := range left {
		err := s.end(ctx, one)
		if errors.Is(err, sdk.ErrGatewayKey) {
			works = false

			break
		}
		if err != nil && !errors.Is(err, ErrBusy) {
			return err
		}
	}
	// The cards that it keeps go before the key.
	var cards []string
	if err := s.system(ctx, c.tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			UPDATE core.gateway_agreements SET state = 'off', ended_at = COALESCE(ended_at, NOW()), ended_by = COALESCE(NULLIF(ended_by, ''), 'service')
			WHERE tenant_id = $1 AND gateway_id = $2 AND forgotten_at IS NULL RETURNING id::text`, c.tenant, c.id)
		cards, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	}); err != nil {
		return err
	}
	for _, id := range cards {
		if err := s.forget(ctx, c.tenant, id); errors.Is(err, sdk.ErrGatewayKey) {
			works = false
		} else if err != nil {
			return err
		}
	}
	if works && c.hook != "" {
		if err := to.of.Deafen(ctx, to, c.hook); err != nil && !errors.Is(err, sdk.ErrGatewayKey) {
			return err
		}
	}

	return s.system(ctx, c.tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		// Money that is still coming keeps the key until it arrives.
		var waits bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.gateway_charges c WHERE c.tenant_id = $1 AND c.gateway_id = $2 AND (c.state = 'coming'
			OR EXISTS (SELECT 1 FROM core.gateway_refunds f WHERE f.tenant_id = c.tenant_id AND f.charge_id = c.id AND f.state = 'asked')))`, c.tenant, c.id).Scan(&waits); err != nil || waits && works {
			return err
		}
		for _, statement := range []string{
			`UPDATE core.gateway_charges SET next_at = NULL, state = CASE WHEN state = 'paid' THEN state ELSE 'ended' END WHERE tenant_id = $1 AND gateway_id = $2`,
			`UPDATE core.gateways SET erased_at = NOW(), hook_id = '' WHERE tenant_id = $1 AND id = $2`,
		} {
			if _, err := tx.ExecContext(ctx, statement, c.tenant, c.id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM core.tenant_secrets WHERE tenant_id = $1 AND namespace = $2 AND secret_key IN ($3, $4)`, c.tenant, namespace, secretKey(c.id), hookKey(c.id))

		return err
	})
}
