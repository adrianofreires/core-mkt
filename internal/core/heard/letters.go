package heard

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/corrections"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// maxTries is how often a letter is tried, for about seven hours.
	maxTries = 5
	// letterItems are the lines of an e-mail. The others are a count.
	letterItems = 10
	// GuestPath and MailsPath are the pages that the links open, with the token after the #.
	GuestPath = "/g"
	MailsPath = "/g/mails"
	// AccountPath is where someone with an account chooses what to receive.
	AccountPath = portal.Path + "/account"
	// NoticesPath is the page with every notice.
	NoticesPath = portal.Path + "/notices"
)

// Letter is an e-mail to a contact. It never has what somebody wrote, because people forward e-mails.
type Letter struct {
	Template, Tenant string
	Email, Locale    string
	Agency, Client   string
	// ReplyTo is the contact of the agency for its clients, and may be empty.
	ReplyTo       string
	Name, Summary string
	Items         []LetterItem
	// Path is where the button goes. ByLink says that it opens without an account, and Choose is where they choose what to receive.
	Path, Choose string
	ByLink       bool
	Own          messages.Text

	client, contact string
	ids             []string
}

// LetterItem is a line of the list. Path is empty for the count of the others.
type LetterItem struct{ Text, Path string }

func everyAgency(ctx context.Context, db *sql.DB) (ids []string, err error) {
	err = rls.WithSchedulerTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM core.tenants ORDER BY id`)
		ids, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	})

	return ids, err
}

// Work asks for the answers that are due tomorrow, and sends the e-mails whose time has come. Every worker runs it, and the
// database gives each letter to only one.
func (s *Store) Work(ctx context.Context, now time.Time, send func(context.Context, Letter) error) error {
	agencies, err := everyAgency(ctx, s.DB)
	if err != nil {
		return fmt.Errorf("heard: find the agencies: %w", err)
	}
	var failed error
	for _, tenant := range agencies {
		if ctx.Err() != nil {
			break
		}
		if !s.Door.Exists() || !s.Door.Mails { // Whatever waits now does not go in a heap when the server sends again.
			failed = errors.Join(failed, s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `UPDATE core.contact_notices SET mail_at = NULL WHERE tenant_id = $1 AND mail_at <= $2`, tenant, now)

				return err
			}))
		}
		if s.Door.Exists() {
			failed = errors.Join(failed, s.remind(ctx, tenant, now), s.letters(ctx, tenant, now, send))
		}
	}

	return failed
}

// Tidy deletes what is too old, and the accesses that nobody asks for any more, in every agency.
func (s *Store) Tidy(ctx context.Context, now time.Time) error {
	agencies, err := everyAgency(ctx, s.DB)
	for _, tenant := range agencies {
		err = errors.Join(err, s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
			return errors.Join(portal.TidyNotices(ctx, tx, tenant, now), accesses.Tidy(ctx, tx, tenant, now), corrections.Tidy(ctx, tx, tenant, now))
		}))
	}

	return err
}

func (s *Store) system(ctx context.Context, tenant string, fn rls.TxFunc) error {
	return rls.WithSystemTx(ctx, s.DB, tenant, nil, fn)
}

func (s *Store) letters(ctx context.Context, tenant string, now time.Time, send func(context.Context, Letter) error) (failed error) {
	for range 100 {
		taken, err := s.take(ctx, tenant, now)
		if errors.Is(err, sql.ErrNoRows) {
			return failed
		}
		if err != nil {
			return errors.Join(failed, fmt.Errorf("heard: take the e-mail of a contact: %w", err))
		}
		done := `mail_at = NULL`
		letter, err := s.write(ctx, tenant, now, taken)
		if err == nil && letter.Email != "" {
			done, err = `mail_at = NULL, mailed_at = NOW()`, send(ctx, *letter)
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("heard: the e-mail %s of the contact %s: %w", taken.template, taken.contact, err))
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
			_, err := tx.ExecContext(ctx, `UPDATE core.contact_notices SET `+done+` WHERE tenant_id = $1 AND id = ANY($2::uuid[])`, tenant, taken.ids)

			return err
		}))
	}

	return failed
}

// taken are the notices of a letter, which no other worker takes meanwhile.
type taken struct {
	contact, client, template string
	ids                       []string
	notices                   []notice
	listener                  *portal.Listener
}

func (s *Store) take(ctx context.Context, tenant string, now time.Time) (t taken, err error) {
	err = s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		var first string
		if err := tx.QueryRowContext(ctx, `
			SELECT contact_id::text, party_id::text, kind FROM core.contact_notices WHERE tenant_id = $1 AND mail_at <= $2 ORDER BY mail_at, id LIMIT 1`, tenant, now).
			Scan(&t.contact, &t.client, &first); err != nil {
			return err
		}
		if err := lock(ctx, tx, t.contact); err != nil {
			return err
		}
		t.template = portal.Kind(first).Template()
		kinds := []string{}
		for _, kind := range portal.Kinds {
			if kind.Template() == t.template {
				kinds = append(kinds, string(kind))
			}
		}
		rows, err := tx.QueryContext(ctx, `
			WITH taken AS (
				UPDATE core.contact_notices SET mail_tries = mail_tries + 1,
					mail_at = CASE WHEN mail_tries + 1 < $6 THEN $5::timestamptz + INTERVAL '5 minutes' * POWER(3, mail_tries) END
				WHERE tenant_id = $1 AND contact_id = $2 AND party_id = $3 AND kind = ANY($4::text[]) AND mail_at IS NOT NULL
					AND EXISTS (SELECT 1 FROM core.contact_notices d WHERE d.tenant_id = $1 AND d.contact_id = $2 AND d.party_id = $3 AND d.kind = ANY($4::text[]) AND d.mail_at <= $5)
				RETURNING *)
			SELECT `+columns+` FROM taken ORDER BY happened_at, id`, tenant, t.contact, t.client, kinds, now, maxTries)
		if t.notices, err = sdk.Collect(rows, err, scan); err != nil {
			return err
		}
		for _, n := range t.notices {
			t.ids = append(t.ids, n.ID)
		}
		found, err := portal.Listeners(ctx, tx, tenant, t.client, t.contact)
		if len(found) == 1 {
			t.listener = found[0]
		}

		return err
	})

	return t, err
}

func lock(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.heard:' || $1::text, 0))`, id)

	return err
}

// write makes the letter with what its contact still sees. One without Email has nothing to send.
func (s *Store) write(ctx context.Context, tenant string, now time.Time, t taken) (*Letter, error) {
	letter := &Letter{Template: t.template, Tenant: tenant, client: t.client, contact: t.contact}
	l := t.listener
	if l == nil || len(t.notices) == 0 {
		return letter, nil
	}
	// They may have changed their mind, or the agency may have.
	wanted := slices.DeleteFunc(t.notices, func(n notice) bool {
		return !slices.Contains(l.Kinds(), portal.Kind(n.Kind)) || !l.Mails(portal.Kind(n.Kind))
	})
	if len(wanted) == 0 {
		return letter, nil
	}
	way, email := portal.ByPortal, l.Email
	// Only what waits for an approval also goes to whoever has no account.
	answers := t.template == messages.ClientPieces || t.template == messages.ClientReminder
	if answers {
		if way, email = s.Door.Way(l, auth.AreaApprovals); way == "" {
			return letter, nil
		}
	}
	if !s.Door.Lets(email) {
		return letter, nil
	}
	p := principalOf(tenant, t.client, l, email)
	if way == portal.ByLink {
		p.ActorType, p.UserID, p.MembershipID, p.Areas, letter.ByLink = sdk.ActorGuestToken, "", "", []string{auth.AreaApprovals}, true
	}
	var rows []Row
	if err := s.Reg.AsContact(ctx, s.DB, modules.Who{Principal: p, Locale: l.Locale}, true, func(ctx context.Context, tx *sql.Tx) (err error) {
		rows, err = s.resolve(ctx, tx, modules.Who{Principal: p, Locale: l.Locale}, wanted)

		return err
	}); err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row Row) bool { return row.Says == saysGiven })
	if answers {
		seen := map[string]bool{}
		rows = slices.DeleteFunc(rows, func(row Row) bool { // Whoever has answered needs no e-mail.
			again := seen[row.record]
			seen[row.record] = true

			return again || row.Says == saysAnswered
		})
	}
	if len(rows) == 0 {
		return letter, nil
	}

	return letter, s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		var zone string
		if err := tx.QueryRowContext(ctx, `
			SELECT t.display_name, t.portal_email, t.default_timezone, c.display_name FROM core.tenants t JOIN core.parties c ON c.tenant_id = t.id AND c.id = $2 WHERE t.id = $1`,
			tenant, t.client).Scan(&letter.Agency, &letter.ReplyTo, &zone, &letter.Client); err != nil {
			return err
		}
		at, err := time.LoadLocation(zone)
		if err != nil {
			return err
		}
		letter.Locale, letter.Name = s.Reg.Texts().Match(l.Locale), l.Name
		w := writer{reg: s.Reg, locale: letter.Locale, agency: letter.Agency, now: now.In(at)}
		w.fill(letter, rows)
		if w.failed != nil {
			return w.failed
		}
		if letter.ByLink {
			if err := s.link(ctx, tx, tenant, email, letter, rows[:min(len(rows), letterItems)]); err != nil {
				return err
			}
		}
		letter.Choose = AccountPath
		if way == portal.ByLink {
			token, err := portal.MailLink(ctx, tx, tenant, t.contact)
			if err != nil {
				return err
			}
			letter.Choose = MailsPath + "#" + token
		}
		if letter.Own, err = messages.Of(ctx, tx, tenant, t.template, letter.Locale); err != nil {
			return err
		}
		letter.Email = email

		return nil
	})
}

func principalOf(tenant, client string, l *portal.Listener, email string) *auth.Principal {
	return &auth.Principal{
		TenantID: tenant, ActorType: sdk.ActorClientUser, ActorScope: auth.ActorScopePortal, PartyID: client, ContactID: l.ID,
		DataScope: auth.DataScopeOwnOnly, UserID: l.User, MembershipID: l.Membership, Areas: l.Areas, FullName: l.Name, Email: email, Locale: l.Locale,
	}
}

// link gives each line its own link, which opens after a code. The person who sent the record is who made it.
func (s *Store) link(ctx context.Context, tx *sql.Tx, tenant, email string, letter *Letter, rows []Row) error {
	for i, row := range rows {
		res, user := s.Reg.Find(row.key), ""
		if err := tx.QueryRowContext(ctx, `
			SELECT m.user_id::text FROM core.contact_notices n JOIN core.review_sendings s ON s.tenant_id = n.tenant_id AND s.id = n.sending_id
			JOIN core.memberships m ON m.tenant_id = s.tenant_id AND m.id = s.author_id WHERE n.tenant_id = $1 AND n.id = $2`, tenant, row.ID).Scan(&user); err != nil {
			return err
		}
		token, err := guest.IssueFrom(ctx, tx, tenant, user, guest.ContactLink{
			Client: letter.client, Contact: letter.contact, Email: email, Module: res.Module, Kind: res.Kind, Record: row.record,
		})
		if err != nil {
			return err
		}
		letter.Items[i].Path = GuestPath + "#" + token
	}
	letter.Path = letter.Items[0].Path

	return nil
}

// writer writes a letter in the language of its contact.
type writer struct {
	reg            *modules.Registry
	locale, agency string
	now            time.Time
	failed         error
}

func (w *writer) text(key string, values map[string]any) string {
	text, err := w.reg.Texts().Translate(w.locale, key, values)
	w.failed = errors.Join(w.failed, err)

	return text
}

// day writes a civil date, with the year only when it is another one.
func (w *writer) day(on string) string {
	date, err := time.Parse(time.DateOnly, on)
	if err != nil {
		return on
	}
	if date.Year() != w.now.Year() {
		return w.text("core.format.date", map[string]any{"year": date.Format("2006"), "month": date.Format("01"), "day": date.Format("02")})
	}
	months := strings.Split(w.text("core.format.months", nil), ",")

	return w.text("core.format.day", map[string]any{"day": strconv.Itoa(date.Day()), "month": months[int(date.Month())-1]})
}

func (w *writer) fill(letter *Letter, rows []Row) {
	name, tomorrow := "core.mail."+letter.Template, w.now.AddDate(0, 0, 1).Format(time.DateOnly)
	for _, row := range rows {
		item := LetterItem{Text: row.Title, Path: row.Path}
		switch {
		case row.Says == "asked_"+accesses.AskChange:
			item.Text = w.text(name+"_change", map[string]any{"title": row.Title})
		case letter.Template == messages.ClientNews:
			item.Text = w.text(name+"_"+row.Says, map[string]any{"title": row.Title, "count": row.Count})
		case row.Due != "":
			item.Text = w.text("core.mail.client_due", map[string]any{"title": row.Title, "date": w.day(row.Due)})
		}
		letter.Items = append(letter.Items, item)
	}
	count := "many"
	if letter.Template == messages.ClientReminder && !slices.ContainsFunc(rows, func(row Row) bool { return row.Due != tomorrow }) {
		count = "tomorrow"
	}
	letter.Summary = w.text(name+"_"+count, map[string]any{"count": len(rows), "agency": w.agency, "title": rows[0].Title})
	letter.Path = NoticesPath
	if len(rows) == 1 {
		letter.Path = rows[0].Path
	}
	if more := len(letter.Items) - letterItems; more > 0 {
		letter.Items = append(letter.Items[:letterItems], LetterItem{Text: w.text("core.notices.more_items", map[string]any{"count": more})})
	}
}
