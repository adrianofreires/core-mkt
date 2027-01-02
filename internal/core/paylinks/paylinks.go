// Package paylinks lets a client read an invoice on a page of the agency, by a link and without an account (EM-148).
//
// The policies show its tables to nobody. Every function here runs as the system: for the team, after the module said that the
// person sees the record and may send it, and for a client, after the link did.
package paylinks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// Path is the page of a client, with the token after the #, which browsers never send to a server.
	Path = "/g/invoice"
	// MaxMessage is the longest message of who sends, in characters.
	MaxMessage = 500

	maxEmail = 254
	// maxMails is how many e-mails one address receives about one record in a day.
	maxMails = 5
	// works is for how long an address opens the page. Another e-mail has another one.
	works = `INTERVAL '1 year'`
)

// Of is a record, whose key is such as finance.invoice.
type Of struct{ Tenant, Key, ID string }

// Link is who received the page of a record. Email is empty for a link that a person copied.
type Link struct {
	Of
	LinkID string
	Client string
	Email  string
	Locale string
	Author string // The membership of who sent it.
}

// Sent is a link as the team sees it.
type Sent struct {
	Email string `json:"email"`
	By    string `json:"by"`
	// At is when the last e-mail left, or when somebody copied the link. Without it, the e-mail is on its way, unless it Failed.
	At     string `json:"at,omitempty"`
	Failed string `json:"failed,omitempty"`
	// Opened is the last time that somebody had the page on their screen.
	Opened string `json:"opened,omitempty"`
}

// Address checks an e-mail, and returns the key of what is wrong, or an empty text.
func Address(door portal.Door, email string) (string, string) {
	email = strings.ToLower(strings.TrimSpace(email))
	switch at, err := mail.ParseAddress(email); {
	case err != nil, at.Address != email, len(email) > maxEmail:
		return "", "core.form.email"
	case !door.Lets(email): // While the portal is a test.
		return "", "core.pay.not_let"
	}

	return email, ""
}

// take finds the link of an address, or makes it. Two people who send at once wait for each other.
func take(ctx context.Context, tx *sql.Tx, l Link) (id string, err error) {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.pay_links:' || $1::text, 0))`, l.ID); err != nil {
		return "", err
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO core.pay_links (id, tenant_id, record_key, record_id, client_id, email, locale, author_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (tenant_id, record_key, record_id, email) WHERE stopped_at IS NULL DO UPDATE SET locale = EXCLUDED.locale, author_id = EXCLUDED.author_id
		RETURNING id::text`, sdk.NewID(), l.Tenant, l.Key, l.ID, l.Client, l.Email, l.Locale, l.Author).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("paylinks: keep a link: %w", err)
	}

	return id, nil
}

// Send leaves an e-mail for the worker. A [sdk.Refusal] says why nobody may send another one now.
func Send(ctx context.Context, tx *sql.Tx, l Link, said string) error {
	id, err := take(ctx, tx, l)
	if err != nil {
		return err
	}
	var today int
	var waiting bool
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE created_at > NOW() - INTERVAL '1 day'), COALESCE(BOOL_OR(mail_at IS NOT NULL), FALSE) FROM core.pay_mails WHERE tenant_id = $1 AND link_id = $2`,
		l.Tenant, id).Scan(&today, &waiting); err != nil {
		return err
	}
	switch {
	case waiting:
		return &sdk.Refusal{Key: "core.pay.on_its_way"}
	case today >= maxMails:
		return &sdk.Refusal{Key: "core.pay.too_many"}
	case utf8.RuneCountInString(said) > MaxMessage:
		return &sdk.FieldError{Field: "message", Key: "core.form.too_long", Values: map[string]any{"max": MaxMessage}}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO core.pay_mails (id, tenant_id, link_id, said, asked_by) VALUES ($1, $2, $3, $4, $5)`, sdk.NewID(), l.Tenant, id, said, l.Author)

	return err
}

// Copy returns the end of a new address, for a person to send in another way. It is the only time that the server says it.
func Copy(ctx context.Context, tx *sql.Tx, l Link) (string, error) {
	l.Email = ""
	id, err := take(ctx, tx, l)
	if err != nil {
		return "", err
	}

	return issue(ctx, tx, l.Tenant, id)
}

func issue(ctx context.Context, tx *sql.Tx, tenant, link string) (string, error) {
	token, hash, err := auth.GenerateOpaqueToken(32)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO core.pay_tokens (token_hash, tenant_id, link_id) VALUES ($1, $2, $3)`, hash, tenant, link)

	return Path + "#" + token, err
}

// Stop ends every link of a record, and the e-mails that did not leave yet. It reports whether there was one.
func Stop(ctx context.Context, tx *sql.Tx, of Of) (bool, error) {
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.pay_mails SET mail_at = NULL WHERE tenant_id = $1 AND mail_at IS NOT NULL
			AND link_id IN (SELECT id FROM core.pay_links WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3)`, of.Tenant, of.Key, of.ID); err != nil {
		return false, err
	}
	done, err := tx.ExecContext(ctx, `UPDATE core.pay_links SET stopped_at = NOW() WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND stopped_at IS NULL`, of.Tenant, of.Key, of.ID)
	if err != nil {
		return false, err
	}
	n, err := done.RowsAffected()

	return n > 0, err
}

// All are the links of a record that work, the last one first.
func All(ctx context.Context, tx *sql.Tx, of Of) ([]Sent, error) {
	at := func(column string) string {
		return `COALESCE(TO_CHAR(` + column + ` AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), '')`
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT l.email, u.full_name, CASE WHEN l.email = '' THEN `+at("k.at")+` ELSE `+at("m.mailed_at")+` END, COALESCE(m.mail_failed, ''), `+at("l.seen_at")+`
		FROM core.pay_links l JOIN core.memberships a ON a.tenant_id = l.tenant_id AND a.id = l.author_id JOIN core.users u ON u.id = a.user_id
		LEFT JOIN LATERAL (SELECT MAX(t.created_at) AS at FROM core.pay_tokens t WHERE t.tenant_id = l.tenant_id AND t.link_id = l.id) k ON TRUE
		LEFT JOIN LATERAL (SELECT e.mailed_at, e.mail_failed FROM core.pay_mails e WHERE e.tenant_id = l.tenant_id AND e.link_id = l.id
			AND NOT (e.reminds AND e.mail_at IS NULL AND e.mailed_at IS NULL AND e.mail_failed IS NULL) ORDER BY e.created_at DESC LIMIT 1) m ON TRUE
		WHERE l.tenant_id = $1 AND l.record_key = $2 AND l.record_id = $3 AND l.stopped_at IS NULL ORDER BY l.created_at DESC`, of.Tenant, of.Key, of.ID)

	return sdk.Collect(rows, err, func(row sdk.Scanner, s *Sent) error { return row.Scan(&s.Email, &s.By, &s.At, &s.Failed, &s.Opened) })
}

// EverSent reports whether a record ever had a link, also one that somebody turned off.
func EverSent(ctx context.Context, tx *sql.Tx, of Of) (sent bool, err error) {
	return sent, tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.pay_links WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3)`, of.Tenant, of.Key, of.ID).Scan(&sent)
}

// Usual is where the next record of a client goes: the last address that somebody used for a record of that kind, or that of the
// main contact, or that of the client. Without any, email is empty. locale is that of the client, or of the agency.
func Usual(ctx context.Context, tx *sql.Tx, tenant, key, client string) (email, locale string, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT LOWER(COALESCE(
			(SELECT l.email FROM core.pay_links l WHERE l.tenant_id = p.tenant_id AND l.client_id = p.id AND l.record_key = $3 AND l.email <> '' ORDER BY l.created_at DESC LIMIT 1),
			(SELECT NULLIF(c.primary_email, '') FROM core.party_relationships r JOIN core.parties c ON c.tenant_id = r.tenant_id AND c.id = r.source_party_id AND c.deleted_at IS NULL
				WHERE r.tenant_id = p.tenant_id AND r.target_party_id = p.id AND r.is_primary LIMIT 1),
			p.primary_email, '')), COALESCE(NULLIF(p.locale, ''), t.default_locale)
		FROM core.parties p JOIN core.tenants t ON t.id = p.tenant_id WHERE p.tenant_id = $1 AND p.id = $2`, tenant, client, key).Scan(&email, &locale)
	if errors.Is(err, sql.ErrNoRows) {
		err = sdk.ErrNotFound
	}

	return email, locale, err
}

// Find returns the link of a token while it works, or sdk.ErrNotFound. The server asks it again on every request.
func Find(ctx context.Context, tx *sql.Tx, door portal.Door, tenant, token string) (Link, error) {
	l := Link{Of: Of{Tenant: tenant}}
	err := tx.QueryRowContext(ctx, `
		SELECT l.id::text, l.record_key, l.record_id::text, l.client_id::text, l.email, l.locale, l.author_id::text
		FROM core.pay_tokens k JOIN core.pay_links l ON l.tenant_id = k.tenant_id AND l.id = k.link_id
		WHERE k.tenant_id = $1 AND k.token_hash = $2 AND l.stopped_at IS NULL AND k.created_at > NOW() - `+works, tenant, auth.HashToken(token)).
		Scan(&l.LinkID, &l.Key, &l.ID, &l.Client, &l.Email, &l.Locale, &l.Author)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !lets(door, l.Email) {
		return Link{}, sdk.ErrNotFound
	}

	return l, err
}

// lets is that of the door. Nobody knows who has a link that somebody copied, so it waits until the portal is open to everyone.
func lets(door portal.Door, email string) bool {
	return door.Mode == portal.Open || email != "" && door.Lets(email)
}

// Seen keeps that the page of a link is on a screen, and reports whether the team should hear of it now.
func Seen(ctx context.Context, tx *sql.Tx, l Link, now time.Time) (bool, error) {
	done, err := tx.ExecContext(ctx, `
		UPDATE core.pay_links SET opened_at = COALESCE(opened_at, $3), seen_at = $3 WHERE tenant_id = $1 AND id = $2 AND (seen_at IS NULL OR seen_at < $3::timestamptz - INTERVAL '5 minutes')`, l.Tenant, l.LinkID, now)
	if err != nil {
		return false, err
	}
	n, err := done.RowsAffected()

	return n > 0, err
}

// Waiting is a payment that came by a service and that waits for a person (EM-149).
type Waiting struct {
	PaidOn string `json:"paidOn"`
	Gross  int64  `json:"gross"`
	Why    string `json:"why"`
}

// Waits are those of a record.
func Waits(ctx context.Context, tx *sql.Tx, of Of) ([]Waiting, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT y.paid_on::text, y.gross, y.why FROM core.gateway_payments y JOIN core.gateway_charges c ON c.tenant_id = y.tenant_id AND c.id = y.charge_id
		WHERE y.tenant_id = $1 AND y.state = 'check' AND c.record_key = $2 AND c.record_id = $3 ORDER BY y.created_at, y.id`, of.Tenant, of.Key, of.ID)

	return sdk.Collect(rows, err, func(row sdk.Scanner, w *Waiting) error { return row.Scan(&w.PaidOn, &w.Gross, &w.Why) })
}

// Payment is money of a client that a service received, or that is on its way (EM-150). ID is that of the charge.
type Payment struct {
	ID       string `json:"id"`
	Provider string `json:"-"`
	Name     string `json:"name"` // Of the service.
	Way      string `json:"way"`
	Gross    int64  `json:"gross"`
	Fee      int64  `json:"fee"`
	Back     int64  `json:"back"`
	// Settled is what Gross was worth in the balance, in SettledIn, when the service exchanged it. Then Fee is in that currency.
	Settled   int64  `json:"settled"`
	SettledIn string `json:"settledIn"`
	PaidOn    string `json:"paidOn"`
	Day       string `json:"day"`
	Coming    bool   `json:"coming"`
	Disputed  bool   `json:"disputed"`
	// Whole says that the service only gives back everything, and Gone that somebody disconnected it.
	Whole bool `json:"whole"`
	Gone  bool `json:"gone"`
	// Asked is the last refund that a person asked for: asked, done, or denied. Amount and Link are of it.
	Asked  string `json:"asked"`
	Amount int64  `json:"amount"`
	Link   string `json:"link"`
}

// Payments are those of a record, from the oldest one.
func Payments(ctx context.Context, tx *sql.Tx, of Of) ([]Payment, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT c.id::text, g.provider, COALESCE(y.way, c.way), COALESCE(y.gross, c.gross), COALESCE(y.fee, c.fee), COALESCE(y.back, 0), COALESCE(y.paid_on, c.paid_on)::text, COALESCE(y.day, c.day)::text,
			y.id IS NULL, COALESCE(y.settled, c.settled, 0), COALESCE(y.settled_currency, c.settled_currency, ''), c.disputed, g.erased_at IS NOT NULL, COALESCE(f.state, ''), COALESCE(f.amount, 0), COALESCE(f.link, '')
		FROM core.gateway_charges c JOIN core.gateways g ON g.tenant_id = c.tenant_id AND g.id = c.gateway_id
		LEFT JOIN core.gateway_payments y ON y.tenant_id = c.tenant_id AND y.charge_id = c.id
		LEFT JOIN LATERAL (SELECT f.state, f.amount, f.link FROM core.gateway_refunds f WHERE f.tenant_id = c.tenant_id AND f.charge_id = c.id ORDER BY f.asked_at DESC, f.id DESC LIMIT 1) f ON TRUE
		WHERE c.tenant_id = $1 AND c.record_key = $2 AND c.record_id = $3 AND (y.id IS NOT NULL OR c.state = 'coming' AND c.gross IS NOT NULL) ORDER BY c.created_at, c.id`, of.Tenant, of.Key, of.ID)

	return sdk.Collect(rows, err, func(row sdk.Scanner, p *Payment) error {
		return row.Scan(&p.ID, &p.Provider, &p.Way, &p.Gross, &p.Fee, &p.Back, &p.PaidOn, &p.Day, &p.Coming, &p.Settled, &p.SettledIn, &p.Disputed, &p.Gone, &p.Asked, &p.Amount, &p.Link)
	})
}

// Services are those that the agency uses to charge a kind of record, and whether the client has the number that some of them need.
func Services(ctx context.Context, tx *sql.Tx, tenant, key, client string) (providers []string, document bool, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT provider FROM core.gateways WHERE tenant_id = $1 AND record_key = $2 AND closed_at IS NULL ORDER BY provider`, tenant, key)
	if providers, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *string) error { return row.Scan(one) }); err != nil || len(providers) == 0 {
		return nil, false, err
	}
	_, number, err := Payer(ctx, tx, tenant, client)

	return providers, number != "", err
}

// Payer is the client as a service knows them: the legal name, and the main number in their country.
func Payer(ctx context.Context, tx *sql.Tx, tenant, client string) (name, document string, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(NULLIF(p.legal_name, ''), p.display_name), COALESCE((
			SELECT d.value FROM core.legal_identifiers d WHERE d.tenant_id = p.tenant_id AND d.party_id = p.id AND d.is_primary
			ORDER BY d.country_code = p.country_code DESC NULLS LAST, d.updated_at DESC LIMIT 1), '')
		FROM core.parties p WHERE p.tenant_id = $1 AND p.id = $2`, tenant, client).Scan(&name, &document)

	return name, document, err
}

// quietAfter is for how long after another e-mail about a record nobody reminds the client of it.
const quietAfter = `INTERVAL '2 days'`

// Reminds finds the link that received the last e-mail about a record, for [Remind], or says why the client hears nothing now.
func Reminds(ctx context.Context, tx *sql.Tx, door portal.Door, of Of, page *sdk.PayPage) (link string, why sdk.PaySilence, err error) {
	if why, err = silence(ctx, tx, of, page); err != nil || why != "" {
		return "", why, err
	}
	var email string
	err = tx.QueryRowContext(ctx, `
		SELECT l.id::text, l.email FROM core.pay_links l JOIN core.pay_mails m ON m.tenant_id = l.tenant_id AND m.link_id = l.id
		WHERE l.tenant_id = $1 AND l.record_key = $2 AND l.record_id = $3 AND l.client_id = $4 AND l.stopped_at IS NULL AND m.mailed_at IS NOT NULL
		ORDER BY m.mailed_at DESC, m.id DESC LIMIT 1`, of.Tenant, of.Key, of.ID, page.ClientID).Scan(&link, &email)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !door.Lets(email) {
		return "", sdk.PaySilentUnsent, nil
	}
	if err != nil {
		return "", "", err
	}
	var recent bool
	// Another reminder does not count, because the agency chose the days of both.
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM core.pay_mails m JOIN core.pay_links l ON l.tenant_id = m.tenant_id AND l.id = m.link_id
			WHERE l.tenant_id = $1 AND l.record_key = $2 AND l.record_id = $3 AND (m.mail_at IS NOT NULL OR NOT m.reminds AND m.mailed_at > NOW() - `+quietAfter+`))`,
		of.Tenant, of.Key, of.ID).Scan(&recent); err != nil {
		return "", "", err
	}
	if recent {
		why = sdk.PaySilentRecent
	}

	return link, why, nil
}

// silence is what the record itself says against a reminder. The worker asks it again when the e-mail leaves.
func silence(ctx context.Context, tx *sql.Tx, of Of, page *sdk.PayPage) (sdk.PaySilence, error) {
	if !page.Asks() {
		return sdk.PaySilentNothing, nil
	}
	if waits, err := Waits(ctx, tx, of); err != nil || len(waits) > 0 {
		return sdk.PaySilentWaits, err
	}
	if a, err := AutomaticOf(ctx, tx, of, page); err != nil || a != nil && a.What == AutoTakes {
		return sdk.PaySilentAutomatic, err
	}

	return "", nil
}

// Remind leaves a reminder for the worker, in the name of a membership.
func Remind(ctx context.Context, tx *sql.Tx, of Of, link, by string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO core.pay_mails (id, tenant_id, link_id, asked_by, reminds) VALUES ($1, $2, $3, $4, TRUE)`, sdk.NewID(), of.Tenant, link, by)

	return err
}
