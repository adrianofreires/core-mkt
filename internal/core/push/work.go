package push

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// maxTries is how often a message is tried, for about twenty minutes. A late one is of no use: the bell has it.
	maxTries = 3
	// each is how many messages of an agency go in one turn, because the others wait too.
	each = 1000
	// count stands for a number that only the browser knows, in a text.
	count = "\u0001"
)

var unmarshal = json.Unmarshal

// Reader says which of these the person still sees and has not read, in the order that they came.
type Reader func(ctx context.Context, tenant, member string, ids []string) ([]string, error)

// Sender has what the worker needs besides the database.
type Sender struct {
	Client *Client
	// Address returns that of an agency, such as https://erp.example.com.
	Address func(ctx context.Context, tenant string) (string, error)
	// Text translates.
	Text func(locale, key string, values map[string]any) (string, error)
	// Works reports whether an agency works on a civil date.
	Works func(ctx context.Context, tx *sql.Tx, tenant, date string) (bool, error)
	// Readers are of each source.
	Readers map[string]Reader
}

// Message is what a browser receives, and shows as it is. It has no name and no title of anything.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Same is the text for many alike, where {count} is the number, and Count how many there are.
	Same  string `json:"same,omitempty"`
	Count int    `json:"count"`
	// Tag makes one take the place of the other.
	Tag string `json:"tag"`
	// URL is what a click opens, and All what it opens for many.
	URL string `json:"url"`
	All string `json:"all"`
}

// person is who receives.
type person struct {
	tenant, member, user string
	actor                sdk.ActorType
	agency, locale, zone string
}

// batch is what one person has of one kind. source is the same for all, because each kind of a side comes from one place.
type batch struct {
	person
	kind, source string
	ids          []string
}

type target struct {
	id           string
	endpoint     string
	p256dh, auth []byte
}

// Work sends what waits, of every agency. Every worker runs it, and the database gives each message to only one.
func (s *Store) Work(ctx context.Context, now time.Time, with Sender) (failed error) {
	agencies, err := s.agencies(ctx)
	if err != nil {
		return err
	}
	for _, tenant := range agencies {
		for range each {
			if ctx.Err() != nil {
				return failed
			}
			one, to, err := s.take(ctx, tenant, now, with)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("push: take a message: %w", err))

				break
			}
			done := len(to) == 0
			if !done {
				if done, err = s.deliver(ctx, now, with, one, to); err != nil {
					failed = errors.Join(failed, fmt.Errorf("push: the message %s to %s: %w", one.kind, one.member, err))
				}
			}
			if done { // Otherwise the time of the next try is already there.
				failed = errors.Join(failed, s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error { return forget(ctx, tx, one) }))
			}
		}
	}

	return failed
}

func (s *Store) agencies(ctx context.Context) (all []string, err error) {
	err = rls.WithSchedulerTx(ctx, s.DB, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM core.tenants ORDER BY id`)
		all, err = sdk.Collect(rows, err, scanText)

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("push: find the agencies: %w", err)
	}

	return all, nil
}

func scanText(row sdk.Scanner, text *string) error { return row.Scan(text) }

func (s *Store) system(ctx context.Context, tenant string, fn rls.TxFunc) error {
	return rls.WithSystemTx(ctx, s.DB, tenant, nil, fn)
}

// forget leaves out what came again meanwhile, whose tries started over.
func forget(ctx context.Context, tx *sql.Tx, one batch) error {
	_, err := tx.ExecContext(ctx, `
		DELETE FROM core.push_waiting WHERE tenant_id = $1 AND membership_id = $2 AND source = $3 AND source_id = ANY($4::uuid[]) AND tries > 0`, one.tenant, one.member, one.source, one.ids)

	return err
}

// take finds what one person has of one kind, and where it goes: nowhere when they left, chose otherwise, or are resting.
func (s *Store) take(ctx context.Context, tenant string, now time.Time, with Sender) (one batch, to []target, err error) {
	err = s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `
			SELECT membership_id::text, source, kind FROM core.push_waiting WHERE tenant_id = $1 AND send_at <= $2 ORDER BY send_at, source_id LIMIT 1 FOR UPDATE SKIP LOCKED`,
			tenant, now).Scan(&one.member, &one.source, &one.kind); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			WITH taken AS (
				UPDATE core.push_waiting SET tries = tries + 1, send_at = $5::timestamptz + INTERVAL '5 minutes' * POWER(3, tries)
				WHERE tenant_id = $1 AND membership_id = $2 AND source = $3 AND kind = $4 RETURNING source_id, tries)
			SELECT source_id::text FROM taken WHERE tries <= $6 ORDER BY source_id`, tenant, one.member, one.source, one.kind, now, maxTries)
		if one.ids, err = sdk.Collect(rows, err, scanText); err != nil {
			return err
		}
		one.tenant = tenant
		if len(one.ids) == 0 { // Nothing is left to try.
			_, err := tx.ExecContext(ctx, `DELETE FROM core.push_waiting WHERE tenant_id = $1 AND membership_id = $2 AND source = $3 AND kind = $4`, tenant, one.member, one.source, one.kind)

			return err
		}
		err = tx.QueryRowContext(ctx, `
			SELECT m.user_id::text, m.actor_type, t.display_name, COALESCE(u.preferred_locale, t.default_locale), t.default_timezone
			FROM core.memberships m JOIN core.users u ON u.id = m.user_id AND u.status = 'active' AND u.deleted_at IS NULL
			JOIN core.tenants t ON t.id = m.tenant_id AND t.status = 'active'
			WHERE m.tenant_id = $1 AND m.id = $2 AND m.status = 'active' AND m.deleted_at IS NULL`, tenant, one.member).
			Scan(&one.user, &one.actor, &one.agency, &one.locale, &one.zone)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		chosen, err := choices(ctx, tx, tenant, one.member, one.actor)
		if err != nil || !slices.Contains(chosen.Kinds, one.kind) {
			return err
		}
		if rests, err := resting(ctx, tx, one, chosen, now, with); err != nil || rests {
			return err
		}
		to, err = targets(ctx, tx, one.person, "", now)

		return err
	})

	return one, to, err
}

// resting reports whether the person wants nothing now. The reminders of the team have an hour that somebody chose.
func resting(ctx context.Context, tx *sql.Tx, one batch, chosen Choices, now time.Time, with Sender) (bool, error) {
	if !chosen.InHours || one.kind == Reminder && one.actor == sdk.ActorAgencyMember {
		return false, nil
	}
	zone, err := time.LoadLocation(one.zone)
	if err != nil {
		return false, err
	}
	at := now.In(zone)
	if at.Hour() < chosen.From || at.Hour() >= chosen.Until {
		return true, nil
	}
	works, err := with.Works(ctx, tx, one.tenant, at.Format(time.DateOnly))

	return !works, err
}

// targets are the browsers of a person, or only one of them.
func targets(ctx context.Context, tx *sql.Tx, p person, id string, now time.Time) ([]target, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT d.id::text, d.endpoint, d.p256dh, d.auth FROM core.push_devices d JOIN core.user_sessions s ON s.id = d.session_id
		WHERE d.tenant_id = $1 AND d.user_id = $2 AND s.actor_type = $3 AND d.stopped_at IS NULL AND s.revoked_at IS NULL
			AND d.used_at > $4::timestamptz - make_interval(days => $5) AND ($6 = '' OR d.id::text = $6)
		ORDER BY d.id`, p.tenant, p.user, string(p.actor), now, idleDays, id)

	return sdk.Collect(rows, err, func(row sdk.Scanner, t *target) error { return row.Scan(&t.id, &t.endpoint, &t.p256dh, &t.auth) })
}

// deliver sends what is still true, and reports whether there is nothing left to do.
func (s *Store) deliver(ctx context.Context, now time.Time, with Sender, one batch, to []target) (done bool, err error) {
	read := with.Readers[one.source]
	if read == nil {
		return true, fmt.Errorf("nobody reads %q", one.source)
	}
	ids, err := read(ctx, one.tenant, one.member, one.ids)
	if err != nil {
		return false, err
	}
	if len(ids) == 0 {
		return true, nil
	}
	side := sideOf(one.actor)
	message := Message{Title: one.agency, Count: len(ids), Tag: side + "-" + one.kind, URL: pageOf(one.actor, one.source, ids[0]), All: listOf(one.actor, one.source)}
	if len(ids) > 1 {
		message.URL = message.All
	}
	if message.Body, err = with.Text(one.locale, "core.push."+side+"_"+one.kind, nil); err != nil {
		return true, err
	}
	same, err := with.Text(one.locale, "core.push.same", map[string]any{"count": count})
	if err != nil {
		return true, err
	}
	message.Same = strings.ReplaceAll(same, count, "{count}")

	return s.send(ctx, now, with, one.person, message, to, one.kind == Mention || one.kind == Reminder)
}

// send reports whether some browser took the message, or there is none left.
func (s *Store) send(ctx context.Context, now time.Time, with Sender, p person, message Message, to []target, urgent bool) (done bool, failed error) {
	key, err := s.key(ctx, p.tenant)
	if err != nil {
		return false, err
	}
	sender, err := with.Address(ctx, p.tenant)
	if err != nil {
		return false, err
	}
	body, err := json.Marshal(message)
	if err != nil {
		return true, err
	}
	gone, taken := []string{}, 0
	for _, one := range to {
		err := with.Client.post(ctx, key, sender, parcel{endpoint: one.endpoint, p256dh: one.p256dh, auth: one.auth, message: body, topic: message.Tag, urgent: urgent}, now)
		switch {
		case errors.Is(err, errGone):
			gone = append(gone, one.id)
		case err != nil:
			failed = errors.Join(failed, err)
		default:
			taken++
		}
	}
	if len(gone) > 0 {
		failed = errors.Join(failed, s.system(ctx, p.tenant, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `DELETE FROM core.push_devices WHERE tenant_id = $1 AND id = ANY($2::uuid[])`, p.tenant, gone)

			return err
		}))
	}

	return taken > 0 || len(gone) == len(to), failed
}

// Test sends a message at once to the browser where the person is. It is sdk.ErrNotFound for one that is not on.
func (s *Store) Test(ctx context.Context, p *auth.Principal, id, agency, locale string, with Sender) error {
	who := person{tenant: p.TenantID, member: p.MembershipID, user: p.UserID, actor: p.ActorType, agency: agency}
	var to []target
	now := time.Now()
	if err := s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) (err error) {
		if sdk.IsID(id) {
			to, err = targets(ctx, tx, who, id, now)
		}

		return err
	}); err != nil {
		return err
	}
	if len(to) == 0 {
		return sdk.ErrNotFound
	}
	text, err := with.Text(locale, "core.push.test_text", nil)
	if err != nil {
		return err
	}
	at := choicesPath(p.ActorType)
	done, err := s.send(ctx, now, with, who, Message{Title: agency, Body: text, Count: 1, Tag: "test", URL: at, All: at}, to, true)
	if err == nil && done {
		var left []target
		if err := s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) (err error) {
			left, err = targets(ctx, tx, who, id, now)

			return err
		}); err != nil {
			return err
		}
		if len(left) == 0 { // The service said that this browser is gone.
			return sdk.ErrNotFound
		}
	}

	return err
}

// Tidy forgets the browsers where nobody entered for long, those that the person stopped, and what was never sent.
func (s *Store) Tidy(ctx context.Context, now time.Time) (failed error) {
	agencies, err := s.agencies(ctx)
	if err != nil {
		return err
	}
	for _, tenant := range agencies {
		failed = errors.Join(failed, s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM core.push_devices WHERE tenant_id = $1 AND (used_at <= $2::timestamptz - make_interval(days => $3) OR stopped_at <= $2::timestamptz - make_interval(secs => $4))`,
				tenant, now, idleDays, undoFor.Seconds()); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `DELETE FROM core.push_waiting WHERE tenant_id = $1 AND send_at <= $2::timestamptz - INTERVAL '1 day'`, tenant, now)

			return err
		}))
	}

	return failed
}

func sideOf(actor sdk.ActorType) string {
	if actor == sdk.ActorClientUser {
		return "client"
	}

	return "team"
}

// The addresses that a click opens. Each one asks for the sign-in when the session has ended, and goes on from there.
func pageOf(actor sdk.ActorType, source, id string) string {
	if source == OfAnnouncement {
		return listOf(actor, source)
	}

	return listOf(actor, source) + "/" + id + "/go"
}

func listOf(actor sdk.ActorType, source string) string {
	page := "/notices"
	if source == OfAnnouncement {
		page = "/announcements"
	}

	return rootOf(actor) + page
}

func rootOf(actor sdk.ActorType) string {
	if actor == sdk.ActorClientUser {
		return "/portal"
	}

	return "/app"
}

func choicesPath(actor sdk.ActorType) string {
	if actor == sdk.ActorClientUser {
		return "/portal/account"
	}

	return "/app/notices/preferences"
}
