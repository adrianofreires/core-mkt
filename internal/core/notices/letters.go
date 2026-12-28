package notices

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// letterWait is for who is at the computer, and reads the bell first. What comes meanwhile goes in one e-mail.
	letterWait = 5 * time.Minute
	// letterItems are the lines of an e-mail. The others are a count.
	letterItems = 10
	noticesPath = "/app/notices"
)

// Letter is the e-mail about notices of one kind that the person has not read (EM-79). It never has the text of a
// comment, because an e-mail stays where nobody can take it back.
type Letter struct {
	Template       string // One of messages.Templates.
	Email, Locale  string
	Agency, Domain string
	Name, Summary  string
	Items          []LetterItem
	// Action is the key of the text of the button, and Path where it goes.
	Action, Path string
	Own          messages.Text

	member string
	ids    []string
}

// LetterItem is a line of the list. Path may be empty.
type LetterItem struct{ Text, Path string }

// Letters sends the e-mails of notices whose wait is over. As with [Mails], each one is taken before it goes.
func Letters(ctx context.Context, db *sql.DB, reg *modules.Registry, now time.Time, send func(context.Context, Letter) error) error {
	agencies, err := everyAgency(ctx, db)
	if err != nil {
		return err
	}
	var failed error
	for _, tenant := range agencies {
		for range 100 {
			letter, err := takeLetter(ctx, db, reg, tenant, now)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("notices: take the e-mail of a notice: %w", err))

				break
			}
			if letter.Email != "" {
				if err := send(ctx, letter); err != nil {
					failed = errors.Join(failed, fmt.Errorf("notices: send the e-mail %s to %s: %w", letter.Template, letter.member, err))

					continue
				}
			}
			failed = errors.Join(failed, rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `UPDATE core.notifications SET mail_at = NULL WHERE tenant_id = $1 AND id = ANY($2::uuid[])`, tenant, letter.ids)

				return err
			}))
		}
	}

	return failed
}

type sender struct {
	name, locale, zone, domain string
	off                        []string
}

func senderOf(ctx context.Context, tx *sql.Tx, tenant string) (from sender, err error) {
	if err = tx.QueryRowContext(ctx, `
		SELECT t.display_name, t.default_locale, t.default_timezone, COALESCE(d.hostname, '')
		FROM core.tenants t LEFT JOIN core.tenant_domains d ON d.tenant_id = t.id AND d.id = t.primary_agency_domain_id
		WHERE t.id = $1`, tenant).Scan(&from.name, &from.locale, &from.zone, &from.domain); err != nil {
		return from, err
	}
	from.off, err = messages.Off(ctx, tx, tenant)

	return from, err
}

type letterNotice struct {
	one
	row string
	at  time.Time
}

// takeLetter takes every notice of one person and one kind that waits. A letter without Email has nothing to send.
func takeLetter(ctx context.Context, db *sql.DB, reg *modules.Registry, tenant string, now time.Time) (letter Letter, err error) {
	err = rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		var kind string
		if err := tx.QueryRowContext(ctx, `
			SELECT membership_id::text, kind FROM core.notifications WHERE tenant_id = $1 AND mail_at <= $2 ORDER BY mail_at, id LIMIT 1`,
			tenant, now).Scan(&letter.member, &kind); err != nil {
			return err
		}
		// Two workers may have found it. The second one finds nothing due any more.
		if err := lock(ctx, tx, letter.member); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.notifications SET mail_at = NULL WHERE tenant_id = $1 AND membership_id = $2 AND mail_at IS NOT NULL AND read_at IS NOT NULL`,
			tenant, letter.member); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			WITH taken AS (
				UPDATE core.notifications SET mail_tries = mail_tries + 1,
					mail_at = CASE WHEN mail_tries + 1 < $5 THEN $4::timestamptz + INTERVAL '5 minutes' * POWER(3, mail_tries) END
				WHERE tenant_id = $1 AND membership_id = $2 AND kind = $3 AND mail_at IS NOT NULL
				  AND EXISTS (SELECT 1 FROM core.notifications d WHERE d.tenant_id = $1 AND d.membership_id = $2 AND d.kind = $3 AND d.mail_at <= $4)
				RETURNING id, COALESCE(record_key, '') AS key, COALESCE(record_id::text, '') AS record, details, happened_at)
			SELECT id::text, key, record, details, happened_at FROM taken ORDER BY happened_at, id`, tenant, letter.member, kind, now, maxMailTries)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, n *letterNotice) error {
			var raw []byte
			if err := row.Scan(&n.row, &n.Key, &n.ID, &raw, &n.at); err != nil {
				return err
			}
			n.Kind = kind
			var err error
			n.Details, err = decode(raw)

			return err
		})
		if err != nil || len(found) == 0 {
			return err
		}
		for _, n := range found {
			letter.ids = append(letter.ids, n.row)
		}

		people, err := auth.Members(ctx, tx, tenant, letter.member)
		p := people[letter.member]
		if err != nil || p == nil {
			return err
		}
		from, err := senderOf(ctx, tx, tenant)
		if err != nil {
			return err
		}
		wants, err := preferences(ctx, tx, p)
		if err != nil || !wants.mails(kind) || slices.Contains(from.off, kind) { // They may have changed their mind.
			return err
		}
		letter.Template, letter.Agency, letter.Domain, letter.Name, letter.Locale = kind, from.name, from.domain, p.FullName, from.locale
		if p.Locale != "" {
			letter.Locale = p.Locale
		}
		zone, err := time.LoadLocation(from.zone)
		if err != nil {
			return err
		}
		w := writer{ctx: ctx, tx: tx, reg: reg, p: p, locale: reg.Texts().Match(letter.Locale), zone: zone, now: now, tenant: tenant}
		switch kind {
		case Mention:
			err = w.mentions(&letter, found)
		case Morning:
			err = w.morning(&letter, found[len(found)-1])
		default:
			err = w.assigned(&letter, found)
		}
		if err != nil || len(letter.Items) == 0 {
			return err
		}
		if more := len(letter.Items) - letterItems; more > 0 {
			letter.Items = append(letter.Items[:letterItems], LetterItem{Text: w.text("core.notices.more_items", map[string]any{"count": more})})
		}
		if letter.Own, err = messages.Of(ctx, tx, tenant, kind, letter.Locale); err != nil {
			return err
		}
		letter.Email = p.Email

		return w.failed
	})

	return letter, err
}

// writer writes a letter in the language of its person, with what they still see.
type writer struct {
	ctx    context.Context
	tx     *sql.Tx
	reg    *modules.Registry
	p      *auth.Principal
	tenant string
	locale string
	zone   *time.Location
	now    time.Time
	failed error
}

func (w *writer) text(key string, values map[string]any) string {
	text, err := w.reg.Texts().Translate(w.locale, key, values)
	w.failed = errors.Join(w.failed, err)

	return text
}

func (w *writer) briefs(ids map[string][]string) (found map[string]map[string]sdk.Brief, err error) {
	found = map[string]map[string]sdk.Brief{}
	for key, some := range ids {
		if found[key], err = briefsAs(w.ctx, w.tx, w.reg, w.p, key, some); err != nil {
			return nil, err
		}
	}

	return found, nil
}

func (w *writer) names(notices []letterNotice) (map[string]string, error) {
	ids := []string{}
	for _, n := range notices {
		ids = append(ids, n.Details.Actors...)
	}

	return NamesOf(w.ctx, w.tx, w.tenant, ids)
}

// day writes a civil date, with the year only when it is another one.
func (w *writer) day(on string) string {
	date, err := time.Parse(time.DateOnly, on)
	if err != nil {
		return on
	}
	if year := date.Format("2006"); year != w.now.In(w.zone).Format("2006") {
		return w.text("core.format.date", map[string]any{"year": year, "month": date.Format("01"), "day": date.Format("02")})
	}
	months := strings.Split(w.text("core.format.months", nil), ",")

	return w.text("core.format.day", map[string]any{"day": strconv.Itoa(date.Day()), "month": months[int(date.Month())-1]})
}

func (w *writer) list(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	last := len(parts) - 1

	return w.text("core.format.and", map[string]any{"first": strings.Join(parts[:last], ", "), "last": parts[last]})
}

func (w *writer) due(title, due, today string) string {
	date, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return title
	}
	switch {
	case due == "":
		return title
	case due < today:
		return w.text("core.notices.late_since", map[string]any{"title": title, "date": w.day(due)})
	case due == today:
		return w.text("core.notices.due_today", map[string]any{"title": title})
	case due == date.AddDate(0, 0, 1).Format(time.DateOnly):
		return w.text("core.notices.due_tomorrow", map[string]any{"title": title})
	default:
		return w.text("core.notices.due_on", map[string]any{"title": title, "date": w.day(due)})
	}
}

func (w *writer) by(text, name string) string {
	if name == "" {
		return text
	}

	return w.text("core.mail.assigned_item", map[string]any{"item": text, "person": name})
}

// goTo sends the button to the work of the person, when some of it is of a kind with a summary of the morning.
func (w *writer) goTo(letter *Letter, keys []string) {
	letter.Action, letter.Path = "core.mail."+messages.Reminder+"_action", noticesPath
	for _, key := range keys {
		if res := w.reg.Find(key); res != nil && res.Day != nil {
			letter.Action, letter.Path = "core.mail."+letter.Template+"_action", "/app/"+res.Path

			return
		}
	}
	if len(letter.Items) == 1 && letter.Items[0].Path != "" {
		letter.Path = letter.Items[0].Path
	}
}

func (w *writer) assigned(letter *Letter, notices []letterNotice) error {
	ids, keys := map[string][]string{}, []string{}
	for _, n := range notices {
		if n.ID != "" {
			ids[n.Key] = append(ids[n.Key], n.ID)
		}
	}
	briefs, err := w.briefs(ids)
	if err != nil {
		return err
	}
	names, err := w.names(notices)
	if err != nil {
		return err
	}
	count, done, today := map[string]int{}, map[string]bool{}, w.now.In(w.zone).Format(time.DateOnly)
	for _, n := range notices {
		res, name := w.reg.Find(n.Key), ""
		if res == nil || !res.Allows(w.p) || n.ID != "" && done[n.Key+n.ID] {
			continue
		}
		if len(n.Details.Actors) > 0 {
			name = names[n.Details.Actors[0]]
		}
		item, some := LetterItem{Path: "/app/" + res.Path}, max(1, n.Details.Records)
		if n.ID == "" {
			item.Text = w.text(res.Key(res.Module, "notice_new"), map[string]any{"count": some})
		} else if brief, sees := briefs[n.Key][n.ID]; sees {
			item.Text, item.Path = w.due(brief.Title, brief.Due, today), pathOf(w.reg, n.Key, n.ID)
		} else {
			continue
		}
		item.Text, done[n.Key+n.ID] = w.by(item.Text, name), true
		if count[n.Key] == 0 {
			keys = append(keys, n.Key)
		}
		letter.Items, count[n.Key] = append(letter.Items, item), count[n.Key]+some
	}
	parts := []string{}
	for _, key := range keys {
		res := w.reg.Find(key)
		parts = append(parts, w.text(res.Key(res.Module, "notice_new"), map[string]any{"count": count[key]}))
	}
	letter.Summary = w.list(parts)
	w.goTo(letter, keys)

	return nil
}

func (w *writer) mentions(letter *Letter, notices []letterNotice) error {
	ids := map[string][]string{}
	for _, n := range notices {
		ids[n.Key] = append(ids[n.Key], n.ID)
	}
	briefs, err := w.briefs(ids)
	if err != nil {
		return err
	}
	names, err := w.names(notices)
	if err != nil {
		return err
	}
	people, today := []string{}, w.now.In(w.zone).Format(time.DateOnly)
	for _, n := range notices {
		brief, sees := briefs[n.Key][n.ID]
		if !sees || len(n.Details.Actors) == 0 {
			continue
		}
		who, at := n.Details.Actors[0], n.at.In(w.zone)
		name := names[who]
		if name == "" {
			name = w.text("core.notices.someone", nil)
		}
		clock := w.text("core.mail.mention_at", map[string]any{"time": at.Format("15:04")})
		if on := at.Format(time.DateOnly); on != today {
			clock = w.text("core.format.moment", map[string]any{"date": w.day(on), "time": at.Format("15:04")})
		}
		letter.Items = append(letter.Items, LetterItem{
			w.text("core.mail.mention_item", map[string]any{"item": brief.Title, "person": name, "time": clock}), pathOf(w.reg, n.Key, n.ID) + commentIn(w.reg, n.Key, n.Details),
		})
		if !slices.Contains(people, who) {
			people = append(people, who)
		}
		letter.Summary = w.text("core.mail.mention_one", map[string]any{"person": name})
	}
	if len(people) > 1 {
		letter.Summary = w.text("core.mail.mention_many", map[string]any{"count": len(people)})
	}
	letter.Action, letter.Path = "core.mail.mention_action", noticesPath
	if len(letter.Items) == 1 {
		letter.Path = letter.Items[0].Path
	} else {
		letter.Action = "core.notices.see_all"
	}

	return nil
}

func (w *writer) morning(letter *Letter, n letterNotice) error {
	ids, keys := map[string][]string{}, []string{}
	for _, work := range n.Details.Work {
		for _, item := range work.Items {
			ids[work.Key] = append(ids[work.Key], item.ID)
		}
	}
	briefs, err := w.briefs(ids)
	if err != nil {
		return err
	}
	parts, more := []string{}, 0
	for _, work := range n.Details.Work {
		res := w.reg.Find(work.Key)
		if res == nil || !res.Allows(w.p) {
			continue
		}
		keys = append(keys, work.Key)
		for _, pile := range []struct {
			name  string
			count int
		}{{"day_today", work.Today}, {"day_late", work.Late}, {"day_tomorrow", work.Tomorrow}} {
			if pile.count > 0 { // As in the bell, only the first one names what it counts.
				first := "no"
				if len(parts) == 0 || !strings.HasPrefix(parts[len(parts)-1], work.Key) {
					first = "yes"
				}
				parts = append(parts, work.Key+"\n"+w.text(res.Key(res.Module, pile.name), map[string]any{"count": pile.count, "first": first}))
			}
		}
		for _, item := range work.Items {
			if brief, sees := briefs[work.Key][item.ID]; sees {
				letter.Items = append(letter.Items, LetterItem{w.due(brief.Title, item.Due, n.Details.On), pathOf(w.reg, work.Key, item.ID)})
			}
		}
		more += work.Late + work.Today + work.Tomorrow - len(work.Items)
	}
	for i, part := range parts {
		_, parts[i], _ = strings.Cut(part, "\n")
	}
	letter.Summary = w.list(parts)
	if more > 0 && len(letter.Items) > 0 {
		letter.Items = append(letter.Items, LetterItem{Text: w.text("core.notices.more_items", map[string]any{"count": more})})
	}
	w.goTo(letter, keys)

	return nil
}
