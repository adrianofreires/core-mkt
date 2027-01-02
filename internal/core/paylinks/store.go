package paylinks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what runs without anybody of the team: the page of a link, and the worker that sends the e-mails.

// Reader asks the module what a client reads: modules.Registry.
type Reader interface {
	// PayPage reads a record in the language of the link, with its amount and its day in words.
	PayPage(ctx context.Context, tx *sql.Tx, l Link) (page *sdk.PayPage, amount, due string, err error)
	// PayFile is the PDF of the same record, and the day of today in words.
	PayFile(ctx context.Context, tx *sql.Tx, l Link) (name string, document *sdk.Document, day string, err error)
}

// Store answers to who has a link.
type Store struct {
	DB   *sql.DB
	Reg  Reader
	Door portal.Door
}

func (s *Store) system(ctx context.Context, tenant string, reads bool, fn rls.TxFunc) error {
	return rls.WithSystemTx(ctx, s.DB, tenant, &sql.TxOptions{ReadOnly: reads}, fn)
}

// Read returns the page of a link and its language, or sdk.ErrNotFound. It changes nothing.
func (s *Store) Read(ctx context.Context, tenant, token string) (page *sdk.PayPage, locale string, err error) {
	err = s.system(ctx, tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		l, err := Find(ctx, tx, s.Door, tenant, token)
		if err != nil {
			return err
		}
		locale = l.Locale
		page, _, _, err = s.Reg.PayPage(ctx, tx, l)

		return err
	})

	return page, locale, err
}

// File returns what the PDF of a link has.
func (s *Store) File(ctx context.Context, tenant, token string) (name string, document *sdk.Document, day, locale string, err error) {
	err = s.system(ctx, tenant, true, func(ctx context.Context, tx *sql.Tx) error {
		l, err := Find(ctx, tx, s.Door, tenant, token)
		if err != nil {
			return err
		}
		locale = l.Locale
		name, document, day, err = s.Reg.PayFile(ctx, tx, l)

		return err
	})

	return name, document, day, locale, err
}

// Visit keeps that the page is on a screen. A browser says it, so a program that only follows links does not count.
func (s *Store) Visit(ctx context.Context, tenant, token string) error {
	return s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		l, err := Find(ctx, tx, s.Door, tenant, token)
		if err != nil {
			return err
		}
		news, err := Seen(ctx, tx, l, time.Now())
		if err != nil || !news {
			return err
		}

		module, _, _ := strings.Cut(l.Key, ".")

		return live.Tell(ctx, tx, tenant, module)
	})
}

// Letter is an e-mail with the link of a page.
type Letter struct {
	Tenant, Email, Locale         string
	Agency, ReplyTo               string
	Client, Number, Title, Amount string
	Due, Said                     string
	// Auto is what the automatic payment does with the invoice, or empty, Way how it pays, and Card what it charges (EM-154).
	Auto, Card, Way string
	// Reminds says that the client already received the page, and Late that the day is over.
	Reminds, Late bool
	Path          string
	Own           messages.Text
}

// Template is which of the messages it is.
func (l Letter) Template() string {
	switch {
	case l.Reminds && l.Late:
		return messages.InvoiceLate
	case l.Reminds:
		return messages.InvoiceSoon
	}

	return messages.Invoice
}

const maxTries = 5

// Work sends the e-mails whose time has come. Every worker runs it, and the database gives each one to only one.
func (s *Store) Work(ctx context.Context, now time.Time, send func(context.Context, Letter) error) error {
	if !s.Door.Exists() {
		return nil
	}
	var agencies []string
	if err := rls.WithSchedulerTx(ctx, s.DB, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM core.tenants ORDER BY id`)
		agencies, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	}); err != nil {
		return fmt.Errorf("paylinks: find the agencies: %w", err)
	}
	var failed error
	for _, tenant := range agencies {
		if ctx.Err() != nil {
			break
		}
		failed = errors.Join(failed, s.letters(ctx, tenant, now, send))
	}

	return failed
}

func (s *Store) letters(ctx context.Context, tenant string, now time.Time, send func(context.Context, Letter) error) (failed error) {
	for range 100 {
		var id, link, said string
		var reminds bool
		err := s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `
				UPDATE core.pay_mails SET mail_tries = mail_tries + 1,
					mail_at = CASE WHEN mail_tries + 1 < $3 THEN $2::timestamptz + INTERVAL '5 minutes' * POWER(3, mail_tries) END
				WHERE id = (SELECT id FROM core.pay_mails WHERE tenant_id = $1 AND mail_at <= $2 ORDER BY mail_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING id::text, link_id::text, said, reminds`, tenant, now, maxTries).Scan(&id, &link, &said, &reminds)
		})
		if errors.Is(err, sql.ErrNoRows) {
			return failed
		}
		if err != nil {
			return errors.Join(failed, fmt.Errorf("paylinks: take an e-mail: %w", err))
		}
		done := `mail_at = NULL`
		one, err := s.write(ctx, tenant, id, link, said, reminds)
		if err == nil && one != nil {
			done, err = `mail_at = NULL, mailed_at = NOW()`, send(ctx, *one)
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("paylinks: the e-mail %s: %w", id, err))
			// The time of the next try is already there, and after the last one there is none.
			done = `mail_failed = CASE WHEN mail_at IS NULL THEN 'failed' END`
			if refused, ok := errors.AsType[interface {
				error
				Permanent() bool
			}](err); ok && refused.Permanent() {
				done = `mail_at = NULL, mail_failed = 'refused'`
			}
		}
		failed = errors.Join(failed, s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE core.pay_mails SET `+done+` WHERE tenant_id = $1 AND id = $2`, tenant, id)

			return err
		}))
	}

	return failed
}

// write makes an e-mail with what is true now, or returns nil when nothing is left to pay. The address is made here, so that
// nothing that waits has one.
func (s *Store) write(ctx context.Context, tenant, id, link, said string, reminds bool) (one *Letter, err error) {
	err = s.system(ctx, tenant, false, func(ctx context.Context, tx *sql.Tx) error {
		l := Link{Of: Of{Tenant: tenant}, LinkID: link}
		var stopped bool
		var today string
		letter := &Letter{Tenant: tenant, Said: said, Reminds: reminds}
		if err := tx.QueryRowContext(ctx, `
			SELECT l.record_key, l.record_id::text, l.client_id::text, l.email, l.locale, l.author_id::text, l.stopped_at IS NOT NULL, t.display_name, t.portal_email, (NOW() AT TIME ZONE t.default_timezone)::date::text
			FROM core.pay_links l JOIN core.tenants t ON t.id = l.tenant_id WHERE l.tenant_id = $1 AND l.id = $2`, tenant, link).
			Scan(&l.Key, &l.ID, &l.Client, &l.Email, &l.Locale, &l.Author, &stopped, &letter.Agency, &letter.ReplyTo, &today); err != nil {
			return err
		}
		if stopped || !s.Door.Lets(l.Email) {
			return nil
		}
		page, amount, due, err := s.Reg.PayPage(ctx, tx, l)
		if errors.Is(err, sdk.ErrNotFound) || err == nil && !page.Asks() {
			return nil
		}
		if err != nil {
			return err
		}
		if reminds { // The client may have paid since it was asked for, or allowed the automatic payment.
			if silent, err := silence(ctx, tx, l.Of, page); err != nil || silent != "" {
				return err
			}
		}
		letter.Email, letter.Locale, letter.Late = l.Email, l.Locale, page.Due < today
		letter.Client, letter.Number, letter.Title, letter.Amount, letter.Due = page.To, page.Number, page.Title, amount, due
		if letter.Auto, letter.Card, letter.Way, err = says(ctx, tx, l, id, page); err != nil {
			return err
		}
		if letter.Path, err = issue(ctx, tx, tenant, link); err != nil {
			return err
		}
		if letter.Own, err = messages.Of(ctx, tx, tenant, letter.Template(), l.Locale); err != nil {
			return err
		}
		one = letter

		return nil
	})

	return one, err
}
