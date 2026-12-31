package signings

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file reads the links of a version (EM-111). Every person has their own, and the database has only what it takes to
// know one again. Whether a link works is calculated each time somebody uses it, so nothing has to stop it on time.

// Store is what the signing of records needs from the server.
type Store struct {
	DB    *sql.DB
	Reg   *modules.Registry
	Files *files.Store
	// Door says whether pages outside of the agency exist, and whom they let in.
	Door portal.Door
}

// Open reports whether the server lets people sign by a link at all.
func (s *Store) Open() bool { return s.Door.Exists() && s.Door.Mails }

// When the agency signs, in core.sign_sendings.
const (
	AgencyLast  = "last"
	AgencyFirst = "first"
	Together    = "all"
)

// sending is a version that somebody sent.
type sending struct {
	id, author, order, phrase, message, until string
	code, closed                              bool
	at                                        time.Time
	people                                    []*recipient
}

// recipient is who signs by a link, at the e-mail of now.
type recipient struct {
	id, email string
	person    int
	mails     []letter
	visits    visits
}

type letter struct {
	kind, state string
	at          time.Time
	sent, seen  sql.NullTime
}

type visits struct {
	count, seconds, percent int
	first, last             sql.NullTime
}

func (d *sending) to(person int) *recipient {
	if d != nil {
		for _, one := range d.people {
			if one.person == person {
				return one
			}
		}
	}

	return nil
}

// inHere reports whether a person signs in the system itself, signed in.
func inHere(one papers.Person) bool { return one.Side == papers.Agency && one.Member != "" }

// turn reports whether it is the time of a person to sign.
func (d *sending) turn(now *papers.Signing, person int) bool {
	before := func(agency bool) bool { // Whether everyone on that side has signed.
		for i, one := range now.People {
			if (one.Side == papers.Agency) == agency && now.Standing(i) == nil {
				return false
			}
		}

		return true
	}
	agency := now.People[person].Side == papers.Agency
	switch d.order {
	case AgencyLast:
		return !agency || before(false)
	case AgencyFirst:
		return agency || before(true)
	}

	return true
}

// sent returns the last sending of a version, or nil. tx is of the system.
func sent(ctx context.Context, tx *sql.Tx, tenant, signing string) (*sending, error) {
	d := &sending{}
	err := tx.QueryRowContext(ctx, `
		SELECT id::text, author_id::text, ordering, phrase, message, expires_on::text, needs_code, closed_at IS NOT NULL, created_at
		FROM core.sign_sendings WHERE tenant_id = $1 AND signing_id = $2 ORDER BY id DESC LIMIT 1`, tenant, signing).
		Scan(&d.id, &d.author, &d.order, &d.phrase, &d.message, &d.until, &d.code, &d.closed, &d.at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT r.id::text, r.email, r.person, COUNT(v.id), COALESCE(SUM(v.seconds), 0), MIN(v.started_at), MAX(v.seen_at), COALESCE((ARRAY_AGG(v.percent ORDER BY v.id DESC))[1], 0)
		FROM core.sign_recipients r LEFT JOIN core.sign_visits v ON v.tenant_id = r.tenant_id AND v.recipient_id = r.id
		WHERE r.tenant_id = $1 AND r.sending_id = $2 AND r.stopped_at IS NULL GROUP BY r.id ORDER BY r.person`, tenant, d.id)
	if d.people, err = sdk.Collect(rows, err, func(row sdk.Scanner, one **recipient) error {
		r := &recipient{}
		*one = r

		return row.Scan(&r.id, &r.email, &r.person, &r.visits.count, &r.visits.seconds, &r.visits.first, &r.visits.last, &r.visits.percent)
	}); err != nil {
		return nil, err
	}
	type of struct {
		recipient string
		letter
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT m.recipient_id::text, m.kind, CASE WHEN m.mailed_at IS NOT NULL THEN 'sent' WHEN m.mail_failed IS NOT NULL THEN m.mail_failed WHEN m.mail_at IS NOT NULL THEN 'waiting' ELSE 'dropped' END,
			m.created_at, m.mailed_at, m.opened_at
		FROM core.sign_mails m JOIN core.sign_recipients r ON r.tenant_id = m.tenant_id AND r.id = m.recipient_id
		WHERE r.tenant_id = $1 AND r.sending_id = $2 AND r.stopped_at IS NULL ORDER BY m.id`, tenant, d.id)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *of) error {
		return row.Scan(&one.recipient, &one.kind, &one.state, &one.at, &one.letter.sent, &one.seen)
	})
	for _, one := range all {
		at := slices.IndexFunc(d.people, func(r *recipient) bool { return r.id == one.recipient })
		d.people[at].mails = append(d.people[at].mails, one.letter)
	}

	return d, err
}

// today is the day of now where the agency is. tx is of the system.
func today(ctx context.Context, tx *sql.Tx, tenant string) (day string, err error) {
	return day, tx.QueryRowContext(ctx, `SELECT (NOW() AT TIME ZONE default_timezone)::date::text FROM core.tenants WHERE id = $1`, tenant).Scan(&day)
}

// lockSigning is the turn of whoever changes the links of a version. Whoever changes the record itself locks that before.
func lockSigning(ctx context.Context, tx *sql.Tx, signing string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.signing_events:' || $1::text, 0))`, signing)

	return err
}

// browserOf says in a few words what a browser is, such as "Chrome, Android". It is what the browser says about itself.
func browserOf(agent string) string {
	first := func(pairs [][2]string) string {
		for _, one := range pairs {
			if strings.Contains(agent, one[0]) {
				return one[1]
			}
		}

		return ""
	}
	names := slices.DeleteFunc([]string{
		first([][2]string{{"Edg", "Edge"}, {"OPR/", "Opera"}, {"SamsungBrowser", "Samsung Internet"}, {"Firefox", "Firefox"}, {"FxiOS", "Firefox"}, {"CriOS", "Chrome"}, {"Chrome", "Chrome"}, {"Safari", "Safari"}}),
		first([][2]string{{"Android", "Android"}, {"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Windows", "Windows"}, {"Mac OS X", "macOS"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}}),
	}, func(name string) bool { return name == "" })

	return strings.Join(names, ", ")
}
