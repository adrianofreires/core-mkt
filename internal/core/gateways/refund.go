package gateways

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file gives money back to a client by the service that received it (EM-150). It is the only request that takes money out of the
// balance of an agency, only to who paid, and only when a person asks for it just after they confirmed who they are. The module hears of
// it from the service, as of any other payment, so a refund that somebody made there is the same.

// maxReason is the longest reason, and doubt for how long a refund that the service did not answer about may still be there.
const (
	maxReason = 300
	doubt     = 10 * time.Minute
)

// Given is what somebody wants to give back. Without an Amount it is everything.
type Given struct {
	Amount int64
	Reason string
}

// Back is what became of it. Link is where the client says in which account they want the money, and Unsure that the service did not
// answer, so nobody knows yet.
type Back struct {
	Link   string
	Unsure bool
}

// Refund gives back a payment. The caller already knows that the person sees the record and confirmed who they are.
func (s *Store) Refund(ctx context.Context, p *auth.Principal, res *modules.Resource, record, id string, g Given, ip string) (back Back, err error) {
	if s.Reg.Charged(p) != res || !sdk.IsID(id) {
		return back, sdk.ErrNotFound
	}
	if size := utf8.RuneCountInString(g.Reason); size == 0 || size > maxReason {
		return back, &sdk.FieldError{Field: "reason", Key: "core.gateways.refund_reason"}
	}
	c, currency := charge{}, ""
	of := paylinks.Of{Tenant: p.TenantID, Key: res.ListKey(), ID: record}
	if err := s.system(ctx, p.TenantID, true, func(ctx context.Context, tx *sql.Tx) error {
		if err := scanCharge(tx.QueryRowContext(ctx, selectCharges+` AND c.id = $2 AND c.record_key = $3 AND c.record_id = $4 AND c.external_id IS NOT NULL`, of.Tenant, id, of.Key, of.ID), &c); err != nil {
			return err
		}

		return tx.QueryRowContext(ctx, `SELECT currency FROM core.gateway_charges WHERE tenant_id = $1 AND id = $2`, of.Tenant, id).Scan(&currency)
	}); errors.Is(err, sql.ErrNoRows) {
		return back, sdk.ErrNotFound
	} else if err != nil {
		return back, err
	}
	by, err := s.connection(ctx, c)
	if err != nil {
		return back, err
	}
	to, _, err := s.reach(ctx, by)
	if err != nil {
		return back, err
	}
	refuse := func(field, key string, values map[string]any) error {
		return &sdk.FieldError{Field: field, Key: key, Values: values}
	}
	named := map[string]any{"name": to.of.Name}

	// It takes its place first, so that two clicks never give back twice: only then the service says what is left.
	mine, wanted := sdk.NewID(), sdk.Money{AmountMinor: g.Amount, Currency: currency}
	if g.Amount < 0 {
		return back, refuse("amount", "core.gateways.refund_amount", nil)
	}
	if err := s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		done, err := tx.ExecContext(ctx, `
			INSERT INTO core.gateway_refunds (id, tenant_id, charge_id, amount, reason, denied, asked_by) VALUES ($1, $2, $3, $4, $5, 0, $6) ON CONFLICT DO NOTHING`,
			mine, p.TenantID, c.id, max(wanted.AmountMinor, 1), g.Reason, p.MembershipID)
		if err != nil {
			return err
		}
		if n, err := done.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, refuse("amount", "core.gateways.refund_busy", named))
		}

		return nil
	}); err != nil {
		return back, err
	}
	// drop ends one that the service never heard of.
	drop := func(why error) error {
		return errors.Join(why, s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `DELETE FROM core.gateway_refunds WHERE tenant_id = $1 AND id = $2`, p.TenantID, mine)

			return err
		}))
	}
	found, err := to.of.Find(ctx, to, c.external)
	if err != nil {
		if errors.Is(err, sdk.ErrGatewayDown) || errors.Is(err, sdk.ErrNotFound) {
			err = refuse("amount", "core.gateways.down", named)
		} else if errors.Is(err, sdk.ErrGatewayKey) {
			err = refuse("amount", "core.gateways.problem_key", named)
		}

		return back, drop(err)
	}
	left := found.Gross - found.Back
	if g.Amount == 0 {
		wanted.AmountMinor = left
	}
	switch {
	case found.Disputed:
		return back, drop(refuse("amount", "core.gateways.refund_disputed", nil))
	case found.Moving > 0:
		return back, drop(refuse("amount", "core.gateways.refund_busy", named))
	case left <= 0 || found.State != sdk.GatewayPaid && found.State != sdk.GatewayComing:
		return back, drop(refuse("amount", "core.gateways.refund_nothing", named))
	case wanted.AmountMinor > left:
		return back, drop(refuse("amount", "core.gateways.refund_more", nil))
	case wanted.AmountMinor < found.Gross && (found.State == sdk.GatewayComing || slices.Contains(to.of.Whole, found.Way)):
		return back, drop(refuse("amount", "core.gateways.refund_whole", nil))
	}
	if err := s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE core.gateway_refunds SET amount = $3, denied = $4 WHERE tenant_id = $1 AND id = $2`, p.TenantID, mine, wanted.AmountMinor, found.Denied); err != nil {
			return err
		}

		return audit(ctx, tx, p, "gateway.refunded", c.id, by.provider, ip)
	}); err != nil {
		return back, err
	}

	// The person may leave now, and what the service answers still counts.
	ctx = context.WithoutCancel(ctx)
	with := sdk.GatewayRefund{Amount: wanted, About: s.about(ctx, c, by.author)}
	if with.Contacts, err = s.contacts(ctx, c); err != nil {
		return back, drop(err)
	}
	link, err := to.of.Refund(ctx, to, found, with)
	if lacks, ok := errors.AsType[*sdk.Refusal](err); ok {
		return back, drop(refuse("amount", lacks.Key, lacks.Values))
	}
	_, refused := errors.AsType[*sdk.GatewayRefusal](err)
	refused = refused || errors.Is(err, sdk.ErrGatewayKey) || errors.Is(err, sdk.ErrNotFound)
	state := "asked"
	if refused {
		state = "denied"
	}
	if kept := s.system(ctx, p.TenantID, false, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE core.gateway_refunds SET state = $3, link = $4 WHERE tenant_id = $1 AND id = $2 AND state = 'asked'`, p.TenantID, mine, state, link); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE core.gateway_charges SET next_at = NOW() WHERE tenant_id = $1 AND id = $2`, p.TenantID, c.id)

		return err
	}); kept != nil {
		return back, kept
	}
	if refused {
		return back, refuse("amount", to.of.Module+".gateway."+to.of.ID+"_refund_refused", nil)
	}
	if err != nil && !errors.Is(err, sdk.ErrGatewayDown) {
		return back, err
	}
	back = Back{Link: link, Unsure: err != nil}
	_ = s.ask(ctx, c) // Most services already did it. The worker asks again about the others.

	return back, nil
}

// contacts are the main contact of the client, and the client.
func (s *Store) contacts(ctx context.Context, c charge) (all []sdk.GatewayContact, err error) {
	err = s.system(ctx, c.of.Tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT COALESCE(p.primary_email, ''), COALESCE(p.primary_phone, '') FROM core.parties p
			LEFT JOIN core.party_relationships r ON r.tenant_id = p.tenant_id AND r.source_party_id = p.id AND r.target_party_id = $2 AND r.relation_type = 'contact_of' AND r.is_primary
			WHERE p.tenant_id = $1 AND p.deleted_at IS NULL AND (p.id = $2 OR r.source_party_id IS NOT NULL) ORDER BY p.id = $2`, c.of.Tenant, c.client)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *sdk.GatewayContact) error { return row.Scan(&one.Email, &one.Phone) })

		return err
	})

	return all, err
}

// about is what the client reads next to the money: how the agency calls the record, and never the reason.
func (s *Store) about(ctx context.Context, c charge, author string) (said string) {
	_ = s.system(ctx, c.of.Tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		page, _, _, err := s.Reg.PayPage(ctx, tx, paylinks.Link{Of: c.of, Client: c.client, Author: author})
		if err == nil {
			said = page.Number
		}

		return err
	})

	return said
}

// returns keeps what went back to the client, and tells the module of each part once.
func (s *Store) returns(ctx context.Context, tx *sql.Tx, c charge, by connection, found sdk.GatewayCharged, registers, disputed bool) (changed bool, err error) {
	var payment, state string
	var gross, before, left int64
	err = tx.QueryRowContext(ctx, `SELECT id::text, state, gross, back, settled_back FROM core.gateway_payments WHERE tenant_id = $1 AND charge_id = $2 FOR UPDATE`, c.of.Tenant, c.id).Scan(&payment, &state, &gross, &before, &left)
	if errors.Is(err, sql.ErrNoRows) { // The money never arrived, so only what somebody asked for matters.
		err, gross = nil, found.Back
	}
	if err != nil {
		return false, err
	}
	fresh := min(found.Back, gross) - before
	var asked, reason string
	var amount int64
	var denied int
	var waited bool
	err = tx.QueryRowContext(ctx, `
		SELECT id::text, reason, amount, denied, link = '' AND asked_at < NOW() - $3 * INTERVAL '1 second' FROM core.gateway_refunds WHERE tenant_id = $1 AND charge_id = $2 AND state = 'asked' FOR UPDATE`,
		c.of.Tenant, c.id, int64(doubt/time.Second)).Scan(&asked, &reason, &amount, &denied, &waited)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if asked != "" {
		end := ""
		switch {
		case fresh >= amount:
			end = "done"
		case found.Moving == 0 && found.State != sdk.GatewayHeld && (found.Denied > denied || waited):
			end = "denied"
		}
		if end != "done" {
			reason = ""
		}
		if end != "" {
			changed = true
			if _, err := tx.ExecContext(ctx, `UPDATE core.gateway_refunds SET state = $3 WHERE tenant_id = $1 AND id = $2`, c.of.Tenant, asked, end); err != nil {
				return false, err
			}
		}
	}
	if payment == "" || fresh <= 0 {
		return changed, nil
	}
	settled := sdk.Money{}
	if found.Settled.Currency != "" {
		settled = sdk.Money{AmountMinor: max(0, found.SettledBack-left), Currency: found.Settled.Currency}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE core.gateway_payments SET back = back + $3, settled_back = settled_back + $4 WHERE tenant_id = $1 AND id = $2`, c.of.Tenant, payment, fresh, settled.AmountMinor); err != nil {
		return false, err
	}
	why := ""
	switch {
	case state == "check" && before+fresh == gross: // Nobody has to look at money that is not here anymore.
		_, err := tx.ExecContext(ctx, `UPDATE core.gateway_payments SET state = 'solved', solved_at = NOW() WHERE tenant_id = $1 AND id = $2`, c.of.Tenant, payment)

		return true, err
	case state == "check":
		return true, nil
	case state == "solved": // A person registered it, so only they know where it is.
		why = "core.gateways.why_back"
	case !registers:
		why = "core.gateways.why_failed"
	default:
		err := s.Reg.Returned(ctx, tx, c.of, by.author, sdk.PayReturn{Place: by.place, Amount: fresh, Reason: reason, Disputed: disputed, Settled: settled})
		if refusal, refused := errors.AsType[*sdk.Refusal](err); refused {
			why = refusal.Key
		} else if errors.Is(err, sdk.ErrNotFound) {
			why = "core.gateways.why_gone"
		} else if err != nil {
			return false, err
		}
	}
	if why == "" {
		return true, nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE core.gateway_payments SET state = 'check', why = $3, solved_by = NULL, solved_at = NULL WHERE tenant_id = $1 AND id = $2`, c.of.Tenant, payment, why)

	return true, err
}
