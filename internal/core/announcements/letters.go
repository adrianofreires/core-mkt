package announcements

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/heard"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// maxTries is how often a letter is tried, for about seven hours.
	maxTries = 5
	// letterWait lets somebody take back what they have just published.
	letterWait = 5 * time.Minute
)

// enqueue leaves an e-mail for each of these people, once for who enters the portal for many clients. Whether they want
// it, and still may read the announcement, is up to the moment when it goes. tx is of the system.
func enqueue(ctx context.Context, tx *sql.Tx, tenant, id string, people []person, reminder bool) error {
	members, mailed, users := []string{}, []bool{}, map[string]bool{}
	for _, p := range people {
		members, mailed = append(members, p.member), append(mailed, !users[p.user])
		users[p.user] = true
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.announcement_people (tenant_id, announcement_id, membership_id, reminded_at, mail_at)
		SELECT $1, $2, t.member, CASE WHEN $5 THEN NOW() END, CASE WHEN t.mailed THEN NOW() END FROM UNNEST($3::uuid[], $4::boolean[]) AS t (member, mailed) ORDER BY t.member
		ON CONFLICT (tenant_id, announcement_id, membership_id) DO UPDATE SET mail_at = EXCLUDED.mail_at, mail_tries = 0,
			reminded_at = COALESCE(EXCLUDED.reminded_at, announcement_people.reminded_at)
		WHERE announcement_people.read_at IS NULL`, tenant, id, members, mailed, reminder)

	return err
}

// Senders send the e-mails: those of the team, and those of the contacts of the clients.
type Senders struct {
	Team   func(context.Context, notices.Letter) error
	Client func(context.Context, heard.Letter) error
}

// Work puts in the queue the e-mails of what started a while ago, and sends those whose time has come. Every worker runs
// it, and the database gives each letter to only one.
func (s *Store) Work(ctx context.Context, now time.Time, send Senders) (failed error) {
	var agencies []string
	if err := rls.WithSchedulerTx(ctx, s.DB, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM core.tenants ORDER BY id`)
		agencies, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	}); err != nil {
		return fmt.Errorf("announcements: find the agencies: %w", err)
	}
	for _, tenant := range agencies {
		if ctx.Err() != nil {
			break
		}
		failed = errors.Join(failed, s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
			return errors.Join(s.start(ctx, tx, tenant, now), s.knock(ctx, tx, tenant, now))
		}), s.letters(ctx, tenant, now, send))
	}

	return failed
}

func (s *Store) system(ctx context.Context, tenant string, fn rls.TxFunc) error {
	return rls.WithSystemTx(ctx, s.DB, tenant, nil, fn)
}

func (s *Store) start(ctx context.Context, tx *sql.Tx, tenant string, now time.Time) error {
	type started struct{ id, author string }
	rows, err := tx.QueryContext(ctx, `
		SELECT a.id::text, COALESCE(a.author_id::text, '') FROM core.announcements a
		WHERE a.tenant_id = $1 AND `+isLive+` AND a.by_mail AND a.told_at IS NULL AND a.starts_at <= $2 ORDER BY a.id FOR UPDATE SKIP LOCKED`, tenant, now.Add(-letterWait))
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *started) error { return row.Scan(&one.id, &one.author) })
	if err != nil {
		return err
	}
	for _, one := range found {
		people, err := audience(ctx, tx, s.Door, tenant, "", one.id)
		if err != nil {
			return err
		}
		// Whoever wrote it knows, and whoever has read it needs no e-mail.
		to := slices.DeleteFunc(people[one.id], func(p person) bool { return p.member == one.author || p.read.Valid })
		if err := enqueue(ctx, tx, tenant, one.id, to, false); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.announcements SET told_at = $3 WHERE tenant_id = $1 AND id = $2`, tenant, one.id, now); err != nil {
			return err
		}
	}

	return nil
}

// letter is what goes to one person. Without send there is nothing to send.
type letter struct {
	id, member string
	send       func() error
}

func (s *Store) letters(ctx context.Context, tenant string, now time.Time, send Senders) (failed error) {
	for range 1000 {
		one, err := s.take(ctx, tenant, now, send)
		if errors.Is(err, sql.ErrNoRows) {
			return failed
		}
		if err != nil {
			return errors.Join(failed, fmt.Errorf("announcements: take an e-mail: %w", err))
		}
		done := `mail_at = NULL`
		if one.send != nil {
			if err := one.send(); err != nil {
				failed = errors.Join(failed, fmt.Errorf("announcements: the e-mail about %s to %s: %w", one.id, one.member, err))
				if refused, ok := errors.AsType[interface {
					error
					Permanent() bool
				}](err); !ok || !refused.Permanent() {
					continue // The time of the next try is already there.
				}
			} else {
				done = `mail_at = NULL, mailed_at = NOW()`
			}
		}
		failed = errors.Join(failed, s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE core.announcement_people SET `+done+` WHERE tenant_id = $1 AND announcement_id = $2 AND membership_id = $3`, tenant, one.id, one.member)

			return err
		}))
	}

	return failed
}

// take finds an e-mail whose time has come, and reads everything again: the announcement may have ended, or be for others
// now, and the person may have read it, left, or changed their mind.
func (s *Store) take(ctx context.Context, tenant string, now time.Time, send Senders) (one letter, err error) {
	err = s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		var title string
		var on, reminder bool
		if err := tx.QueryRowContext(ctx, `
			WITH taken AS (
				UPDATE core.announcement_people SET mail_tries = mail_tries + 1,
					mail_at = CASE WHEN mail_tries + 1 < $3 THEN $2::timestamptz + INTERVAL '5 minutes' * POWER(3, mail_tries) END
				WHERE (tenant_id, announcement_id, membership_id) IN (
					SELECT tenant_id, announcement_id, membership_id FROM core.announcement_people WHERE tenant_id = $1 AND mail_at <= $2
					ORDER BY mail_at, announcement_id, membership_id LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING *)
			SELECT a.id::text, w.membership_id::text, a.title, `+isLive+` AND w.read_at IS NULL, w.reminded_at IS NOT NULL
			FROM taken w JOIN core.announcements a ON a.tenant_id = w.tenant_id AND a.id = w.announcement_id`, tenant, now, maxTries).
			Scan(&one.id, &one.member, &title, &on, &reminder); err != nil {
			return err
		}
		if !on {
			return nil
		}
		people, err := audience(ctx, tx, s.Door, tenant, one.member, one.id)
		if err != nil || len(people[one.id]) == 0 {
			return err
		}
		to := people[one.id][0]
		var agency, domain, answers string
		if err := tx.QueryRowContext(ctx, `
			SELECT t.display_name, COALESCE(d.hostname, ''), t.portal_email FROM core.tenants t
			LEFT JOIN core.tenant_domains d ON d.tenant_id = t.id AND d.id = t.primary_agency_domain_id WHERE t.id = $1`, tenant).Scan(&agency, &domain, &answers); err != nil {
			return err
		}
		locale := s.Reg.Texts().Match(to.locale)
		if reminder {
			if title, err = s.Reg.Texts().Translate(locale, "core.mail.announcement_missing", map[string]any{"title": title}); err != nil {
				return err
			}
		}
		if to.client == "" {
			wants, err := wantsMail(ctx, tx, tenant, to.member)
			if err != nil || !wants {
				return err
			}
			own, err := messages.Of(ctx, tx, tenant, messages.Announcement, locale)
			one.send = func() error {
				return send.Team(ctx, notices.Letter{
					Template: messages.Announcement, Email: to.email, Locale: locale, Agency: agency, Domain: domain, Name: to.name, Summary: title, Path: Path, Own: own,
				})
			}

			return err
		}
		listeners, err := portal.Listeners(ctx, tx, tenant, to.client, to.contact)
		if err != nil || !s.Door.Mails || len(listeners) != 1 || !slices.Contains(listeners[0].Kinds(), portal.Announcement) || !listeners[0].Mails(portal.Announcement) {
			return err
		}
		own, err := messages.Of(ctx, tx, tenant, messages.ClientAnnouncement, locale)
		one.send = func() error {
			return send.Client(ctx, heard.Letter{
				Template: messages.ClientAnnouncement, Tenant: tenant, Email: to.email, Locale: locale, Agency: agency, Client: to.clientName, ReplyTo: answers,
				Name: to.name, Summary: title, Path: PortalPath, Choose: heard.AccountPath, Own: own,
			})
		}

		return err
	})

	return one, err
}

func wantsMail(ctx context.Context, tx *sql.Tx, tenant, member string) (bool, error) {
	off, err := messages.Off(ctx, tx, tenant)
	if err != nil || slices.Contains(off, messages.Announcement) {
		return false, err
	}

	return notices.MailsAnnouncements(ctx, tx, &auth.Principal{TenantID: tenant, MembershipID: member})
}
