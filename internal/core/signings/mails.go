package signings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file sends the e-mails to who signs by a link, and reminds them (EM-111).

// The kinds of core.sign_mails.
const (
	mailInvite   = "invite"
	mailReminder = "reminder"
	mailAnswer   = "answer"
	// mailTalk only says that the agency wrote. The text stays on the page.
	mailTalk = "talk"
	mailCopy = "copy"
)

var templates = map[string]string{mailInvite: messages.SignInvite, mailReminder: messages.SignReminder, mailAnswer: messages.SignAnswer, mailTalk: messages.SignTalk, mailCopy: messages.SignCopy}

const (
	// Path is the page of who signs, with the token after the #.
	Path = "/g/sign"
	// ImagePath has the image of an e-mail.
	ImagePath = Path + "/i"

	maxTries     = 5
	maxReminders = 3
	reminderHour = 9
	// quietDays is after how many days the team hears that nobody opened a link.
	quietDays = 2
	// visitDays is for how long the visits stay after the end.
	visitDays = 90
)

// queue leaves an e-mail for the worker. member is who of the team asked for it, or empty.
func queue(ctx context.Context, tx *sql.Tx, tenant, recipient, kind, said, copied, member string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.sign_mails (id, tenant_id, recipient_id, kind, said, copy_id, asked_by) VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::uuid, NULLIF($7, '')::uuid)`,
		sdk.NewID(), tenant, recipient, kind, said, copied, member)

	return err
}

// Letter is an e-mail to who signs.
type Letter struct {
	Template, Tenant, Email, Locale string
	Agency, ReplyTo                 string
	Name, Document, Said, Until     string
	// Path is the link, and Image the address of the image, or empty.
	Path, Image string
	// File is the copy with the signatures, called FileName, and Sum its fingerprint.
	File          []byte
	FileName, Sum string
	Own           messages.Text
}

func (s *Store) system(ctx context.Context, tenant string, fn rls.TxFunc) error {
	return rls.WithSystemTx(ctx, s.DB, tenant, nil, fn)
}

func (s *Store) everyAgency(ctx context.Context) (ids []string, err error) {
	err = rls.WithSchedulerTx(ctx, s.DB, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM core.tenants ORDER BY id`)
		ids, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	})

	return ids, err
}

// Work reminds who has not signed, tells the team about who has not opened their link, and sends the e-mails whose time has
// come. Every worker runs it, and the database gives each e-mail to only one.
func (s *Store) Work(ctx context.Context, now time.Time, send func(context.Context, Letter) error) error {
	if !s.Open() {
		return nil
	}
	agencies, err := s.everyAgency(ctx)
	if err != nil {
		return fmt.Errorf("signings: find the agencies: %w", err)
	}
	var failed error
	for _, tenant := range agencies {
		if ctx.Err() != nil {
			break
		}
		var settings papers.SignSettings
		if err := s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) (err error) {
			settings, err = papers.SignSettingsOf(ctx, tx, tenant)

			return err
		}); err != nil {
			failed = errors.Join(failed, err)

			continue
		}
		if settings.Enabled {
			failed = errors.Join(failed, s.remind(ctx, tenant, now, settings))
		}
		failed = errors.Join(failed, s.letters(ctx, tenant, now, settings, send))
	}

	return failed
}

// waitingLinks are those that work now, of the versions that wait.
const waitingLinks = `
	FROM core.sign_recipients r JOIN core.sign_sendings d ON d.tenant_id = r.tenant_id AND d.id = r.sending_id AND d.closed_at IS NULL
	JOIN core.signings s ON s.tenant_id = d.tenant_id AND s.id = d.signing_id JOIN core.tenants t ON t.id = r.tenant_id
	WHERE r.tenant_id = $1 AND r.stopped_at IS NULL AND d.expires_on >= ($2::timestamptz AT TIME ZONE t.default_timezone)::date`

// remind does what is due without anybody asking.
func (s *Store) remind(ctx context.Context, tenant string, now time.Time, settings papers.SignSettings) error {
	type due struct{ recipient, why string }
	var all []due
	if err := s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		// The reminders go at the same hour, some days after the last e-mail, and three times at most.
		rows, err := tx.QueryContext(ctx, `
			SELECT r.id::text, 'reminder' `+waitingLinks+` AND $3 > 0 AND EXTRACT(HOUR FROM $2::timestamptz AT TIME ZONE t.default_timezone) = $4
				AND (SELECT COUNT(*) FROM core.sign_mails m WHERE m.tenant_id = r.tenant_id AND m.recipient_id = r.id AND m.kind = 'reminder' AND m.asked_by IS NULL) < $5
				AND (SELECT (MAX(m.created_at) AT TIME ZONE t.default_timezone)::date FROM core.sign_mails m WHERE m.tenant_id = r.tenant_id AND m.recipient_id = r.id)
					<= ($2::timestamptz AT TIME ZONE t.default_timezone)::date - $3::int
			UNION ALL
			SELECT r.id::text, 'unopened' `+waitingLinks+` AND $6 AND r.told_at IS NULL
				AND EXISTS (SELECT 1 FROM core.sign_mails m WHERE m.tenant_id = r.tenant_id AND m.recipient_id = r.id AND m.mailed_at <= $2::timestamptz - MAKE_INTERVAL(days => $7))
				AND NOT EXISTS (SELECT 1 FROM core.sign_visits v WHERE v.tenant_id = r.tenant_id AND v.recipient_id = r.id)`,
			tenant, now, settings.Remind, reminderHour, maxReminders, settings.Visits, quietDays)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *due) error { return row.Scan(&one.recipient, &one.why) })

		return err
	}); err != nil {
		return fmt.Errorf("signings: find who has not signed: %w", err)
	}
	var failed error
	for _, one := range all {
		err := s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
			in, err := s.find(ctx, tx, tenant, `r.id = $2::uuid`, one.recipient)
			if err != nil {
				return err
			}
			if err := lockSigning(ctx, tx, in.now.ID); err != nil {
				return err
			}
			if in, err = s.find(ctx, tx, tenant, `r.id = $2::uuid`, one.recipient); err != nil || in.state() != StateSign {
				return ignore(err)
			}
			if one.why == "unopened" {
				told, err := tx.ExecContext(ctx, `UPDATE core.sign_recipients SET told_at = NOW() WHERE tenant_id = $1 AND id = $2 AND told_at IS NULL`, tenant, one.recipient)
				if err != nil {
					return err
				}
				if n, err := told.RowsAffected(); err != nil || n == 0 {
					return err
				}

				return s.hear(ctx, tx, in, "unopened")
			}
			// Another worker may have been faster.
			_, err = tx.ExecContext(ctx, `
				INSERT INTO core.sign_mails (id, tenant_id, recipient_id, kind, created_at, mail_at) SELECT $1, $2, $3, 'reminder', $4, $4
				WHERE NOT EXISTS (SELECT 1 FROM core.sign_mails m JOIN core.tenants t ON t.id = m.tenant_id
					WHERE m.tenant_id = $2 AND m.recipient_id = $3 AND (m.created_at AT TIME ZONE t.default_timezone)::date > ($4::timestamptz AT TIME ZONE t.default_timezone)::date - $5::int)`,
				sdk.NewID(), tenant, one.recipient, now, settings.Remind)

			return err
		})
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("signings: remind %s: %w", one.recipient, err))
		}
	}

	return failed
}

func ignore(err error) error {
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}

	return err
}

func (s *Store) letters(ctx context.Context, tenant string, now time.Time, settings papers.SignSettings, send func(context.Context, Letter) error) (failed error) {
	for range 100 {
		var id, recipient, kind, said, copied string
		err := s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `
				UPDATE core.sign_mails SET mail_tries = mail_tries + 1,
					mail_at = CASE WHEN mail_tries + 1 < $3 THEN $2::timestamptz + INTERVAL '5 minutes' * POWER(3, mail_tries) END
				WHERE id = (SELECT id FROM core.sign_mails WHERE tenant_id = $1 AND mail_at <= $2 ORDER BY mail_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING id::text, recipient_id::text, kind, said, COALESCE(copy_id::text, '')`, tenant, now, maxTries).Scan(&id, &recipient, &kind, &said, &copied)
		})
		if errors.Is(err, sql.ErrNoRows) {
			return failed
		}
		if err != nil {
			return errors.Join(failed, fmt.Errorf("signings: take an e-mail: %w", err))
		}
		done := `mail_at = NULL`
		one, err := s.write(ctx, tenant, id, recipient, kind, said, copied, settings)
		if err == nil && one != nil {
			done, err = `mail_at = NULL, mailed_at = NOW()`, send(ctx, *one)
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("signings: the e-mail %s: %w", id, err))
			// The time of the next try is already there, and after the last one there is none.
			done = `mail_failed = CASE WHEN mail_at IS NULL THEN 'failed' END`
			if refused, ok := errors.AsType[interface {
				error
				Permanent() bool
			}](err); ok && refused.Permanent() {
				done = `mail_at = NULL, mail_failed = 'refused'`
			}
		}
		failed = errors.Join(failed, s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE core.sign_mails SET `+done+` WHERE tenant_id = $1 AND id = $2`, tenant, id)

			return err
		}))
	}

	return failed
}

// write makes an e-mail with what is true now, or returns nil when there is nothing to say anymore. The link is made here, so
// that nothing that waits has one.
func (s *Store) write(ctx context.Context, tenant, id, recipient, kind, said, copied string, settings papers.SignSettings) (one *Letter, err error) {
	err = s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		in, err := s.find(ctx, tx, tenant, `r.id = $2::uuid`, recipient)
		if err != nil {
			return ignore(err)
		}
		works := in.state() == StateSign
		if kind == mailTalk { // Also to who asked for another text, and waits.
			works = !slices.Contains([]string{StateOld, StateLate, StateDone}, in.state())
		}
		if kind != mailCopy && (!settings.Enabled || !works) || !s.Door.Lets(in.email) {
			return nil
		}
		letter := &Letter{Template: templates[kind], Tenant: tenant, Email: in.email, Agency: in.page.Agency, Name: in.person().Name, Document: in.page.Title, Said: said}
		var zone string
		if err := tx.QueryRowContext(ctx, `SELECT default_locale, portal_email, default_timezone FROM core.tenants WHERE id = $1`, tenant).Scan(&letter.Locale, &letter.ReplyTo, &zone); err != nil {
			return err
		}
		letter.Locale = s.Reg.Texts().Match(letter.Locale)
		if letter.Until, err = s.day(letter.Locale, in.sending.until); err != nil {
			return err
		}
		if kind == mailCopy {
			if err := tx.QueryRowContext(ctx, `SELECT file, sha256 FROM core.signed_copies WHERE tenant_id = $1 AND id = $2`, tenant, copied).Scan(&letter.File, &letter.Sum); err != nil {
				return err
			}
			letter.FileName = in.page.Code + "-v" + strconv.Itoa(in.now.Version) + ".pdf"
		} else {
			token, err := issue(ctx, tx, tenant, recipient, false)
			if err != nil {
				return err
			}
			letter.Path = Path + "#" + token
		}
		if settings.Opens && kind != mailCopy {
			image, hash, err := auth.GenerateOpaqueToken(32)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE core.sign_mails SET image_hash = $3 WHERE tenant_id = $1 AND id = $2`, tenant, id, hash); err != nil {
				return err
			}
			letter.Image = ImagePath + "/" + image
		}
		if letter.Own, err = messages.Of(ctx, tx, tenant, letter.Template, letter.Locale); err != nil {
			return err
		}
		one = letter

		return nil
	})

	return one, err
}

// day writes a civil date in a language.
func (s *Store) day(locale, on string) (string, error) {
	date, err := time.Parse(time.DateOnly, on)
	if err != nil {
		return "", err
	}

	return s.Reg.Texts().Translate(locale, "core.format.date", map[string]any{"year": date.Format("2006"), "month": date.Format("01"), "day": date.Format("02")})
}

// Seen keeps that an image of an e-mail loaded. It is only a sign: some programs load every image by themselves.
func (s *Store) Seen(ctx context.Context, tenant, image string) error {
	return s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE core.sign_mails SET opened_at = NOW() WHERE tenant_id = $1 AND image_hash = $2 AND opened_at IS NULL`, tenant, auth.HashToken(image))

		return err
	})
}

// Tidy forgets the visits of what ended long ago, in every agency. A signature keeps its own proof.
func (s *Store) Tidy(ctx context.Context, now time.Time) error {
	agencies, err := s.everyAgency(ctx)
	for _, tenant := range agencies {
		err = errors.Join(err, s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `
				DELETE FROM core.sign_visits v USING core.sign_recipients r, core.sign_sendings d, core.tenants t
				WHERE v.tenant_id = $1 AND r.tenant_id = v.tenant_id AND r.id = v.recipient_id AND d.tenant_id = r.tenant_id AND d.id = r.sending_id AND t.id = v.tenant_id
					AND LEAST(d.closed_at, r.stopped_at, (d.expires_on + 1)::timestamp AT TIME ZONE t.default_timezone) < $2::timestamptz - MAKE_INTERVAL(days => $3)`, tenant, now, visitDays)

			return err
		}))
	}

	return err
}
