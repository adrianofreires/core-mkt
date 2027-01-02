package paylinks

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the automatic payments (EM-154): what a client said yes to, and what the system may do with it about one record. The
// package gateways charges. Nobody is ever charged more than the client read, nor without an e-mail about that amount before.

// Agreement is the yes of a client that is in force.
type Agreement struct {
	ID, Tenant, Key, Series string
	Client, Gateway, Way    string
	// Amount is the most that each charge may be.
	Amount                int64
	Currency              string
	Yearly                bool
	Email, Locale, Author string
	Kept                  sdk.GatewayKept
	// First and Last are those of the sdk.GatewayAgain when the client said yes.
	First, Last int
	// Since is the day when it started. What was due until then is not a part of it.
	Since string
}

// Link is where the e-mails about a record of the agreement go.
func (a *Agreement) Link(record string) Link {
	return Link{Of: Of{Tenant: a.Tenant, Key: a.Key, ID: record}, Client: a.Client, Email: a.Email, Locale: a.Locale, Author: a.Author}
}

const selectAgreements = `
	SELECT a.id::text, a.tenant_id::text, a.record_key, a.series_id::text, a.client_id::text, a.gateway_id::text, a.way, a.amount, a.currency, a.yearly, a.email, a.locale, a.author_id::text,
		a.payer_id, a.kept_id, a.label, a.first_day, a.last_day, COALESCE((a.agreed_at AT TIME ZONE t.default_timezone)::date::text, '')
	FROM core.gateway_agreements a JOIN core.tenants t ON t.id = a.tenant_id JOIN core.gateways g ON g.tenant_id = a.tenant_id AND g.id = a.gateway_id
	WHERE a.tenant_id = $1`

func scanAgreement(row sdk.Scanner) (*Agreement, error) {
	var a Agreement
	err := row.Scan(&a.ID, &a.Tenant, &a.Key, &a.Series, &a.Client, &a.Gateway, &a.Way, &a.Amount, &a.Currency, &a.Yearly, &a.Email, &a.Locale, &a.Author,
		&a.Kept.Payer, &a.Kept.ID, &a.Kept.Label, &a.First, &a.Last, &a.Since)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	return &a, err
}

// AgreementOf is the one in force about what a page repeats, or nil. One of another client does not count.
func AgreementOf(ctx context.Context, tx *sql.Tx, tenant, key string, page *sdk.PayPage) (*Agreement, error) {
	if page.Again == nil {
		return nil, nil
	}

	return scanAgreement(tx.QueryRowContext(ctx, selectAgreements+` AND a.state = 'on' AND g.closed_at IS NULL AND a.record_key = $2 AND a.series_id = $3 AND a.client_id = $4`, tenant, key, page.Again.ID, page.ClientID))
}

// HoldAgreement is the one with an ID, in force, which nobody ends while the transaction goes on. Without it, it is nil.
func HoldAgreement(ctx context.Context, tx *sql.Tx, tenant, id string) (*Agreement, error) {
	return scanAgreement(tx.QueryRowContext(ctx, selectAgreements+` AND a.state = 'on' AND g.closed_at IS NULL AND a.id = $2 FOR UPDATE OF a`, tenant, id))
}

// EndAgreement stops the charges at once. The worker then makes the service forget the card.
func EndAgreement(ctx context.Context, tx *sql.Tx, tenant, id, by string) error {
	_, err := tx.ExecContext(ctx, `UPDATE core.gateway_agreements SET state = 'off', ended_at = NOW(), ended_by = $3, next_at = NOW() WHERE tenant_id = $1 AND id = $2 AND state <> 'off'`, tenant, id, by)

	return err
}

// What an automatic payment does with a record.
const (
	AutoTakes   = "takes"   // It charges on the day when it is due.
	AutoMore    = "more"    // It asks for more than the client allowed.
	AutoRefused = "refused" // The bank refused it.
	AutoLate    = "late"    // There was no time to tell the client before.
	AutoOther   = "other"   // The agency does not take that way for this one (EM-158).
	AutoOff     = "off"     // Somebody turned it off after the client heard that it would charge.
)

// Plan is what becomes of a record with an [Agreement].
type Plan struct {
	What string
	// Left are the days until it is due.
	Left int
	// Warned is when the e-mail about this charge left, or zero.
	Warned time.Time
}

// tolerance is for how many days after the due date a charge that the client heard of may still be made, such as after the server was off.
const tolerance = 5

// least is how many days before the charge the client hears of it at the latest, and ahead how many at the earliest. The networks of cards
// ask for seven days with work when the last charge was long ago. A bank that has to know of the charge before needs one more day.
func (a *Agreement) least() int {
	if a.Yearly {
		return max(11, a.Last+1)
	}

	return a.Last + 1
}

func (a *Agreement) ahead() int {
	if a.Yearly {
		return 20
	}

	return max(10, a.First+2)
}

// Tells reports whether it is time for the e-mail.
func (a *Agreement) Tells(p Plan) bool { return p.What != "" && p.Left <= a.ahead() }

// PlanOf says what becomes of a record. Nothing is said about one that is paid, or that is older than the yes of the client.
func (a *Agreement) PlanOf(ctx context.Context, tx *sql.Tx, record string, page *sdk.PayPage) (p Plan, err error) {
	if !page.Asks() || page.Due <= a.Since {
		return p, nil
	}
	var tried, goes bool
	var warned sql.NullTime
	if err := tx.QueryRowContext(ctx, `
		SELECT $4::date - (NOW() AT TIME ZONE t.default_timezone)::date,
			EXISTS (SELECT 1 FROM core.gateway_charges c WHERE c.tenant_id = t.id AND c.agreement_id = $2 AND c.record_id = $3 AND c.state = 'ended'),
			EXISTS (SELECT 1 FROM core.gateway_charges c WHERE c.tenant_id = t.id AND c.agreement_id = $2 AND c.record_id = $3 AND c.state <> 'ended'),
			(SELECT MAX(m.mailed_at) FROM core.pay_mails m JOIN core.pay_links l ON l.tenant_id = m.tenant_id AND l.id = m.link_id
				WHERE m.tenant_id = t.id AND m.agreement_id = $2 AND m.auto = 'takes' AND m.auto_amount >= $5 AND l.record_id = $3 AND l.email = $6)
		FROM core.tenants t WHERE t.id = $1`, a.Tenant, a.ID, record, page.Due, page.Pay, a.Email).Scan(&p.Left, &tried, &goes, &warned); err != nil {
		return p, err
	}
	p.Warned = warned.Time
	from := a.least()
	if warned.Valid {
		if from = a.Last; a.First == 0 {
			from = -tolerance
		}
	}
	_, may := page.Ways.For(sdk.PayWay(a.Way))
	switch {
	case !may && !goes:
		p.What = AutoOther
	case tried:
		p.What = AutoRefused
	case goes: // The bank already has it.
		p.What = AutoTakes
	case page.Pay > a.Amount, page.Currency != a.Currency:
		p.What = AutoMore
	case p.Left >= from:
		p.What = AutoTakes
	default:
		p.What = AutoLate
	}

	return p, nil
}

// Told reports whether an e-mail already said this about a record, also one that did not arrive.
func (a *Agreement) Told(ctx context.Context, tx *sql.Tx, record string, p Plan, page *sdk.PayPage) (told bool, err error) {
	return told, tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM core.pay_mails m JOIN core.pay_links l ON l.tenant_id = m.tenant_id AND l.id = m.link_id
			WHERE m.tenant_id = $1 AND m.agreement_id = $2 AND m.auto = $4 AND (m.auto <> 'takes' OR m.auto_amount >= $5) AND l.record_id = $3 AND l.email = $6)`,
		a.Tenant, a.ID, record, p.What, page.Pay, a.Email).Scan(&told)
}

// says is what the e-mail about a record tells of the automatic payment, and keeps it with the e-mail. Without anything to say it is empty.
func says(ctx context.Context, tx *sql.Tx, l Link, mail string, page *sdk.PayPage) (what, label, way string, err error) {
	a, err := AgreementOf(ctx, tx, l.Tenant, l.Key, page)
	if err != nil {
		return "", "", "", err
	}
	id := ""
	if a != nil {
		p, err := a.PlanOf(ctx, tx, l.ID, page)
		if err != nil {
			return "", "", "", err
		}
		id, what, label, way = a.ID, p.What, a.Kept.Label, a.Way
	}
	if what == "" { // The client may have read that it would be charged.
		err := tx.QueryRowContext(ctx, `
			SELECT a.id::text, a.label, a.way FROM core.pay_mails m JOIN core.pay_links l ON l.tenant_id = m.tenant_id AND l.id = m.link_id
			JOIN core.gateway_agreements a ON a.tenant_id = m.tenant_id AND a.id = m.agreement_id AND a.state = 'off'
			WHERE m.tenant_id = $1 AND l.record_key = $2 AND l.record_id = $3 AND m.auto = 'takes' ORDER BY m.created_at DESC LIMIT 1`, l.Tenant, l.Key, l.ID).Scan(&id, &label, &way)
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", "", nil
		}
		if err != nil {
			return "", "", "", err
		}
		what = AutoOff
	}
	_, err = tx.ExecContext(ctx, `UPDATE core.pay_mails SET agreement_id = $3, auto = $4, auto_amount = $5 WHERE tenant_id = $1 AND id = $2`, l.Tenant, mail, id, what, page.Pay)

	return what, label, way, err
}

// Automatic is an [Agreement] as a page shows it, with what becomes of the record of that page.
type Automatic struct {
	// What is the [Plan], or empty.
	What string `json:"what"`
	// Way is how it pays, and Label what the client knows it by, such as a card.
	Way      string `json:"way"`
	Label    string `json:"label"`
	UpTo     int64  `json:"upTo"`
	Currency string `json:"currency"`
	Since    string `json:"since"`
	// Email hears before each charge. Only the team reads it.
	Email string `json:"email,omitempty"`
}

// AutomaticOf returns it, or nil.
func AutomaticOf(ctx context.Context, tx *sql.Tx, of Of, page *sdk.PayPage) (*Automatic, error) {
	a, err := AgreementOf(ctx, tx, of.Tenant, of.Key, page)
	if err != nil || a == nil {
		return nil, err
	}
	p, err := a.PlanOf(ctx, tx, of.ID, page)

	return &Automatic{What: p.What, Way: a.Way, Label: a.Kept.Label, UpTo: a.Amount, Currency: a.Currency, Since: a.Since, Email: a.Email}, err
}
