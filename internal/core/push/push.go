// Package push sends notices to the browsers of who turned them on, also with the ERP closed (EM-98).
//
// A message passes through the service of the browser, of Google, Apple, Mozilla, or Microsoft, and appears on a locked
// screen. So it is encrypted, and even then it says only what kind of thing happened: never a name, a title, or a text.
// Whoever writes a notice leaves it with [Enqueue], in the same transaction, and the worker reads everything again a
// moment later, before anything leaves. The database stops a browser when the session that turned it on ends.
package push

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The kinds that go to the browser. The team and the contacts share some names, and each side has its own texts.
const (
	Assigned     = "assigned"
	Mention      = "mention"
	Reply        = "reply"
	FromClient   = "client" // A client answered, wrote, or sent something.
	Morning      = "morning"
	Announcement = "announcement"
	Reminder     = "reminder"
	Pieces       = "pieces"
	Talk         = "talk"
	Access       = "access"
	News         = "news"
	Document     = "document"
	Amount       = "amount"
	Ending       = "ending"
)

var (
	team        = []string{Assigned, Mention, Reply, FromClient, Morning, Announcement, Reminder}
	teamUsual   = []string{Assigned, Mention, FromClient, Reminder}
	client      = []string{Pieces, Reminder, Talk, Access, News, Announcement, Document, Amount, Ending}
	clientUsual = []string{Pieces, Reminder, Talk, Access, Document, Amount, Ending}
)

// The tables that a waiting line is about.
const (
	OfNotice       = "notice"       // core.notifications
	OfContact      = "contact"      // core.contact_notices
	OfAnnouncement = "announcement" // core.announcements
)

const (
	// Wait is for who is at the computer, and reads the bell first.
	Wait = time.Minute
	// idleDays is for how long a browser goes on without the person entering there.
	idleDays = 90
	// perPerson is how many browsers of one person receive. The oldest ones leave.
	perPerson = 20
	// undoFor is how long the person may take back that they stopped another device.
	undoFor     = time.Hour
	maxEndpoint = 1024

	namespace = "core.push"
	keyName   = "vapid"
)

// kindsOf returns those of a side, and the usual ones.
func kindsOf(actor sdk.ActorType) (all, usual []string) {
	if actor == sdk.ActorClientUser {
		return client, clientUsual
	}

	return team, teamUsual
}

// receives is somebody with a browser that is on now, as a condition about the membership m.
const receives = `EXISTS (SELECT 1 FROM core.push_devices d JOIN core.user_sessions s ON s.id = d.session_id
	WHERE d.tenant_id = m.tenant_id AND d.user_id = m.user_id AND s.actor_type = m.actor_type AND d.stopped_at IS NULL)`

// Enqueue leaves a notice for the browsers of someone, if they have any. What they chose is up to the moment when it
// goes. tx is of the system.
func Enqueue(ctx context.Context, tx *sql.Tx, tenant, member, kind, source, id string, at time.Time) error {
	if member == "" || kind == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.push_waiting AS w (tenant_id, membership_id, source, source_id, kind, send_at)
		SELECT m.tenant_id, m.id, $3, $4, $5, $6 FROM core.memberships m WHERE m.tenant_id = $1 AND m.id = $2 AND `+receives+`
		ON CONFLICT (tenant_id, membership_id, source, source_id) DO UPDATE SET
			send_at = CASE WHEN w.tries = 0 THEN w.send_at ELSE EXCLUDED.send_at END, tries = 0`, tenant, member, source, id, kind, at)
	if err != nil {
		return fmt.Errorf("push: leave a notice: %w", err)
	}

	return nil
}

// Store reads and writes the browsers of a person, and what they chose.
type Store struct {
	DB   *sql.DB
	Keys *vault.KeyRing
}

// Device is a browser with the notifications on.
type Device struct {
	ID string `json:"id"`
	// UserAgent is only for the server to name it.
	UserAgent string    `json:"-"`
	Since     time.Time `json:"since"`
}

// Subscription is what a browser gives to whoever may send to it.
type Subscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// Choices are those of a person.
type Choices struct {
	Kinds     []string `json:"kinds"`
	InHours   bool     `json:"in_hours"`
	From      int      `json:"from"`
	Until     int      `json:"until"`
	Dismissed bool     `json:"-"`
}

// key returns that of the agency, and makes it the first time.
func (s *Store) key(ctx context.Context, tenant string) ([]byte, error) {
	found, err := vault.NewStore(s.DB, s.Keys).Own(ctx, tenant, namespace, keyName, NewKey)
	if err != nil {
		return nil, fmt.Errorf("push: read the key of the agency: %w", err)
	}

	return found.Bytes(), nil
}

// Key is what a browser needs to turn them on.
func (s *Store) Key(ctx context.Context, tenant string) (string, error) {
	raw, err := s.key(ctx, tenant)
	if err != nil {
		return "", err
	}

	return PublicKey(raw)
}

// may leaves out whoever only looks, and whoever came by a link.
func may(p *auth.Principal) bool {
	return !p.IsPreview && sdk.IsID(p.MembershipID) && sdk.IsID(p.SessionID) && (p.ActorType == sdk.ActorAgencyMember || p.ActorType == sdk.ActorClientUser)
}

func (s *Store) as(ctx context.Context, p *auth.Principal, fn rls.TxFunc) error {
	if !may(p) {
		return sdk.ErrNotFound
	}

	return rls.WithSystemTx(ctx, s.DB, p.TenantID, nil, fn)
}

func decode(text string) []byte {
	raw, _ := base64.RawURLEncoding.DecodeString(text)

	return raw
}

// Turn turns a browser on for whoever is in it now, also when it was of somebody else, and returns its ID.
func (s *Store) Turn(ctx context.Context, p *auth.Principal, sub Subscription, userAgent string) (id string, err error) {
	if _, err := serviceOf(sub.Endpoint); err != nil {
		return "", err
	}
	p256dh, secret := decode(sub.P256dh), decode(sub.Auth)
	if _, err := seal(nil, p256dh, secret); err != nil {
		return "", ErrService
	}
	runes := []rune(userAgent)
	err = s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO core.push_devices (id, tenant_id, user_id, session_id, endpoint, p256dh, auth, user_agent) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (tenant_id, endpoint) DO UPDATE SET id = EXCLUDED.id, user_id = EXCLUDED.user_id, session_id = EXCLUDED.session_id, p256dh = EXCLUDED.p256dh,
				auth = EXCLUDED.auth, user_agent = EXCLUDED.user_agent, created_at = NOW(), used_at = NOW(), stopped_at = NULL
			RETURNING id::text`,
			sdk.NewID(), p.TenantID, p.UserID, p.SessionID, sub.Endpoint, p256dh, secret, string(runes[:min(len(runes), 400)])).Scan(&id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			DELETE FROM core.push_devices WHERE id IN (
				SELECT id FROM core.push_devices WHERE tenant_id = $1 AND user_id = $2 ORDER BY used_at DESC, created_at DESC, id DESC OFFSET $3)`, p.TenantID, p.UserID, perPerson)

		return err
	})

	return id, err
}

// Here says that whoever is in a browser now is the one who turned it on, so that ending this session stops it. It
// returns an empty ID when it is not on for them, and then it is on for nobody.
func (s *Store) Here(ctx context.Context, p *auth.Principal, endpoint string) (id string, err error) {
	err = s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			UPDATE core.push_devices SET session_id = $4, used_at = NOW()
			WHERE tenant_id = $1 AND endpoint = $2 AND user_id = $3 AND stopped_at IS NULL RETURNING id::text`, p.TenantID, endpoint, p.UserID, p.SessionID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, `DELETE FROM core.push_devices WHERE tenant_id = $1 AND endpoint = $2`, p.TenantID, endpoint)
		}

		return err
	})

	return id, err
}

// Off turns off the browser where the person is.
func (s *Store) Off(ctx context.Context, p *auth.Principal, endpoint string) error {
	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM core.push_devices WHERE tenant_id = $1 AND endpoint = $2 AND user_id = $3`, p.TenantID, endpoint, p.UserID)

		return err
	})
}

// Stop turns off another browser of the person, or takes that back.
func (s *Store) Stop(ctx context.Context, p *auth.Principal, id string, stop bool) error {
	if !sdk.IsID(id) {
		return sdk.ErrNotFound
	}

	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			UPDATE core.push_devices SET stopped_at = CASE WHEN $4 THEN NOW() END
			WHERE tenant_id = $1 AND id = $2 AND user_id = $3 AND (stopped_at IS NULL OR stopped_at > NOW() - make_interval(secs => $5))`,
			p.TenantID, id, p.UserID, stop, undoFor.Seconds())
		if err != nil {
			return err
		}
		if count, err := result.RowsAffected(); err != nil || count == 0 {
			return errors.Join(err, sdk.ErrNotFound)
		}

		return nil
	})
}

// Devices are the browsers of a person, the newest first.
func (s *Store) Devices(ctx context.Context, p *auth.Principal) (all []Device, err error) {
	err = s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, user_agent, created_at FROM core.push_devices WHERE tenant_id = $1 AND user_id = $2 AND stopped_at IS NULL ORDER BY created_at DESC, id`, p.TenantID, p.UserID)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, d *Device) error { return row.Scan(&d.ID, &d.UserAgent, &d.Since) })

		return err
	})

	return all, err
}

// Choices returns what a person chose, or what is usual.
func (s *Store) Choices(ctx context.Context, p *auth.Principal) (c Choices, err error) {
	err = s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		c, err = choices(ctx, tx, p.TenantID, p.MembershipID, p.ActorType)

		return err
	})

	return c, err
}

func choices(ctx context.Context, tx *sql.Tx, tenant, member string, actor sdk.ActorType) (Choices, error) {
	_, usual := kindsOf(actor)
	c := Choices{Kinds: slices.Clone(usual), From: 8, Until: 18}
	var chosen []byte
	err := tx.QueryRowContext(ctx, `
		SELECT TO_JSONB(kinds), in_hours, from_hour, until_hour, dismissed FROM core.push_choices WHERE tenant_id = $1 AND membership_id = $2`, tenant, member).
		Scan(&chosen, &c.InHours, &c.From, &c.Until, &c.Dismissed)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err == nil && chosen != nil {
		c.Kinds = []string{}
		err = unmarshal(chosen, &c.Kinds)
	}

	return c, err
}

// change locks the choices of a person, so that two ticks in a row both stay.
func (s *Store) change(ctx context.Context, p *auth.Principal, fn func(*Choices) error) error {
	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO core.push_choices (tenant_id, membership_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, p.TenantID, p.MembershipID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `SELECT 1 FROM core.push_choices WHERE tenant_id = $1 AND membership_id = $2 FOR UPDATE`, p.TenantID, p.MembershipID); err != nil {
			return err
		}
		c, err := choices(ctx, tx, p.TenantID, p.MembershipID, p.ActorType)
		if err == nil {
			err = fn(&c)
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE core.push_choices SET kinds = $3, in_hours = $4, from_hour = $5, until_hour = $6, dismissed = $7 WHERE tenant_id = $1 AND membership_id = $2`,
			p.TenantID, p.MembershipID, c.Kinds, c.InHours, c.From, c.Until, c.Dismissed)

		return err
	})
}

// Choose turns a kind on or off for a person.
func (s *Store) Choose(ctx context.Context, p *auth.Principal, kind string, on bool) error {
	if all, _ := kindsOf(p.ActorType); !slices.Contains(all, kind) {
		return sdk.ErrNotFound
	}

	return s.change(ctx, p, func(c *Choices) error {
		c.Kinds = slices.DeleteFunc(c.Kinds, func(one string) bool { return one == kind })
		if on {
			c.Kinds = append(c.Kinds, kind)
		}

		return nil
	})
}

// Hours says at which hours a person receives.
func (s *Store) Hours(ctx context.Context, p *auth.Principal, only bool, from, until int) error {
	if from < 0 || from >= until || until > 24 {
		return sdk.ErrNotFound
	}

	return s.change(ctx, p, func(c *Choices) error {
		c.InHours, c.From, c.Until = only, from, until

		return nil
	})
}

// Dismiss closes the offer of the bell for good.
func (s *Store) Dismiss(ctx context.Context, p *auth.Principal) error {
	return s.change(ctx, p, func(c *Choices) error {
		c.Dismissed = true

		return nil
	})
}

// Offers reports whether the bell offers them: once, to who has never turned any on.
func (s *Store) Offers(ctx context.Context, p *auth.Principal) (offers bool, err error) {
	if !may(p) {
		return false, nil
	}
	err = rls.WithSystemTx(ctx, s.DB, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			SELECT NOT EXISTS (SELECT 1 FROM core.push_devices WHERE tenant_id = $1 AND user_id = $2)
				AND NOT EXISTS (SELECT 1 FROM core.push_choices WHERE tenant_id = $1 AND membership_id = $3 AND dismissed)`, p.TenantID, p.UserID, p.MembershipID).Scan(&offers)
	})

	return offers, err
}
