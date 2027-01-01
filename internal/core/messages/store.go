package messages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Of returns the text that the agency wrote for an e-mail, or an empty one for the original.
func Of(ctx context.Context, tx *sql.Tx, tenant, template, locale string) (text Text, err error) {
	err = tx.QueryRowContext(ctx, `SELECT subject, body FROM core.mail_templates WHERE tenant_id = $1 AND template = $2 AND locale = $3`,
		tenant, template, i18n.Core().Match(locale)).Scan(&text.Subject, &text.Body)
	if errors.Is(err, sql.ErrNoRows) {
		return Text{}, nil
	}

	return text, err
}

// ForLink is [Of] for the e-mails that people get in with. A failure becomes the original, because the link matters
// more than the words around it.
func ForLink(ctx context.Context, db *sql.DB, tenant, template, locale string) (text Text) {
	if err := rls.WithSystemTx(ctx, db, tenant, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) (err error) {
		text, err = Of(ctx, tx, tenant, template, locale)

		return err
	}); err != nil {
		slog.ErrorContext(ctx, "messages: the original goes, because the text of the agency failed", "template", template, "tenant_id", tenant, "error", err)

		return Text{}
	}

	return text
}

// Off lists the templates that the agency turned off.
func Off(ctx context.Context, tx *sql.Tx, tenant string) (off []string, err error) {
	var all string
	err = tx.QueryRowContext(ctx, `SELECT ARRAY_TO_STRING(mails_off, ' ') FROM core.tenants WHERE id = $1`, tenant).Scan(&all)

	return append([]string{}, strings.Fields(all)...), err
}

// Store is what the screens of the settings ask for. The caller checks CanManageAgency.
type Store struct{ db *sql.DB }

// NewStore returns a store that logs in as erp_app.
func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) asMember(ctx context.Context, p *auth.Principal, readOnly bool, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, &sql.TxOptions{ReadOnly: readOnly}, fn)
}

// Listed is a template with what the agency did to it.
type Listed struct {
	Template
	On bool `json:"on"`
	// Changed are the languages whose text the agency wrote.
	Changed []string `json:"changed"`
}

// List returns every template.
func (s *Store) List(ctx context.Context, p *auth.Principal) (all []Listed, err error) {
	err = s.asMember(ctx, p, true, func(ctx context.Context, tx *sql.Tx) error {
		off, err := Off(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		type changed struct{ template, locale string }
		rows, err := tx.QueryContext(ctx, `SELECT template, locale FROM core.mail_templates WHERE tenant_id = $1`, p.TenantID)
		texts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *changed) error { return row.Scan(&c.template, &c.locale) })
		for _, t := range Templates {
			one := Listed{Template: t, On: t.Fixed || !slices.Contains(off, t.ID), Changed: []string{}}
			for _, locale := range i18n.Core().Locales() {
				if slices.Contains(texts, changed{t.ID, locale}) {
					one.Changed = append(one.Changed, locale)
				}
			}
			all = append(all, one)
		}

		return err
	})

	return all, err
}

// Field is one as the screen offers it.
type Field struct {
	Name string `json:"name"`
	Word string `json:"word"`
	// Example is what the preview shows in its place.
	Example string `json:"example"`
}

// Version is a template in one language.
type Version struct {
	Locale   string  `json:"locale"`
	Fields   []Field `json:"fields"`
	Original Text    `json:"original"`
	// Own is the text of the agency, or nil.
	Own *Text `json:"own"`
	// What always goes with the text.
	Items  []string `json:"items"`
	Action string   `json:"action,omitempty"`
	// Code is an example of one, in place of the button.
	Code     string `json:"code,omitempty"`
	Footnote string `json:"footnote"`
}

// Page is a template with every language.
type Page struct {
	Listed
	Versions []Version `json:"versions"`
}

// ExampleCode is what a preview and a test show.
const ExampleCode = "482913"

// ExampleSum is in the place of the fingerprint of a file.
const ExampleSum = "3f8a…c21e"

// CodeMinutes is how long the code of an approval works.
const CodeMinutes = 10

// Examples are the values of a preview and of a test. The name and the agency are those of who looks.
func (t Template) Examples(locale, name, agency string) map[string]any {
	return map[string]any{
		"name": name, "agency": agency, "person": core(locale, "core.messages.example_person", nil), "text": core(locale, "core.messages.example_text", nil),
		"summary": t.sample(locale, "example"), "client": core(locale, "core.messages.example_client", nil), "document": core(locale, "core.messages.example_document", nil),
		"invoice": core(locale, "core.messages.example_invoice", nil), "work": core(locale, "core.messages.example_work", nil),
		"amount": core(locale, "core.messages.example_amount", nil), "date": core(locale, "core.messages.example_until", nil),
		"until": core(locale, "core.messages.example_until", nil), "sum": ExampleSum, "minutes": t.minutes(), "days": int(auth.InvitationTTL.Hours() / 24),
	}
}

func (t Template) minutes() int {
	if t.Coded {
		return CodeMinutes
	}

	return int(auth.PasswordResetTTL.Minutes())
}

func (t Template) sample(locale, name string) string {
	if !slices.Contains(t.Fields, "summary") {
		return ""
	}

	return core(locale, "core.messages."+t.ID+"_"+name, nil)
}

// Items are the lines of the list of a preview. Those that let people in have none.
func (t Template) Items(locale string) []string {
	if !t.lists() {
		return []string{}
	}

	return strings.Split(t.sample(locale, "items"), "\n")
}

// Show returns a template, or [sdk.ErrNotFound].
func (s *Store) Show(ctx context.Context, p *auth.Principal, id, agency string) (page Page, err error) {
	all, err := s.List(ctx, p)
	if err != nil {
		return page, err
	}
	at := slices.IndexFunc(all, func(one Listed) bool { return one.ID == id })
	if at < 0 {
		return page, sdk.ErrNotFound
	}
	page.Listed = all[at]
	err = s.asMember(ctx, p, true, func(ctx context.Context, tx *sql.Tx) error {
		for _, locale := range i18n.Core().Locales() {
			t, examples := page.Template, page.Examples(locale, p.FullName, agency)
			one := Version{
				Locale: locale, Original: t.Shown(locale, t.Original(locale)), Items: t.Items(locale),
				Footnote: core(locale, "core.mail."+t.ID+"_footnote", examples),
			}
			if t.Coded {
				one.Code = ExampleCode
			} else if !t.Plain {
				one.Action = core(locale, "core.mail."+t.ID+"_action", examples)
			}
			for _, field := range t.Fields {
				example, _ := examples[field].(string)
				one.Fields = append(one.Fields, Field{field, Word(locale, field), example})
			}
			own, err := Of(ctx, tx, p.TenantID, id, locale)
			if err != nil {
				return err
			}
			if own != (Text{}) {
				own = t.Shown(locale, own)
				one.Own = &own
			}
			page.Versions = append(page.Versions, one)
		}

		return nil
	})

	return page, err
}

// change locks the settings of the agency, runs fn, and records what it did.
func (s *Store) change(ctx context.Context, p *auth.Principal, id, ip string, fn func(ctx context.Context, tx *sql.Tx) (action string, details map[string]any, err error)) error {
	if _, ok := Find(id); !ok {
		return sdk.ErrNotFound
	}

	return s.asMember(ctx, p, false, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}
		action, details, err := fn(ctx, tx)
		if err != nil || action == "" {
			return err
		}
		details["template"] = id

		return auth.AuditChange(ctx, tx, p, action, "mail_template", p.TenantID, ip, details)
	})
}

// Turn turns an e-mail on or off for the whole agency. One that lets people in does not exist here.
func (s *Store) Turn(ctx context.Context, p *auth.Principal, id string, on bool, ip string) error {
	if t, _ := Find(id); t.Fixed {
		return sdk.ErrNotFound
	}

	return s.change(ctx, p, id, ip, func(ctx context.Context, tx *sql.Tx) (string, map[string]any, error) {
		query := `UPDATE core.tenants SET mails_off = ARRAY_APPEND(mails_off, $2), updated_at = NOW() WHERE id = $1 AND NOT mails_off @> ARRAY[$2]`
		action := "core.messages.turned_off"
		if on {
			query = `UPDATE core.tenants SET mails_off = ARRAY_REMOVE(mails_off, $2), updated_at = NOW() WHERE id = $1 AND mails_off @> ARRAY[$2]`
			action = "core.messages.turned_on"
		}
		result, err := tx.ExecContext(ctx, query, p.TenantID, id)
		if err != nil {
			return "", nil, fmt.Errorf("messages: turn %s: %w", id, err)
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			return "", nil, err
		}

		return action, map[string]any{}, nil
	})
}

// Save keeps the texts of an e-mail, by language. One equal to the original is not of the agency. The caller got
// them from [Template.Read].
func (s *Store) Save(ctx context.Context, p *auth.Principal, id string, texts map[string]Text, ip string) error {
	return s.change(ctx, p, id, ip, func(ctx context.Context, tx *sql.Tx) (string, map[string]any, error) {
		t, _ := Find(id)
		changed := []string{}
		for _, locale := range i18n.Core().Locales() {
			text, ok := texts[locale]
			before, err := Of(ctx, tx, p.TenantID, id, locale)
			if err != nil {
				return "", nil, err
			}
			if text == t.Original(locale) {
				text = Text{}
			}
			if !ok || text == before {
				continue
			}
			if text == (Text{}) {
				_, err = tx.ExecContext(ctx, `DELETE FROM core.mail_templates WHERE tenant_id = $1 AND template = $2 AND locale = $3`, p.TenantID, id, locale)
			} else {
				_, err = tx.ExecContext(ctx, `
					INSERT INTO core.mail_templates (tenant_id, template, locale, subject, body, updated_by) VALUES ($1, $2, $3, $4, $5, $6)
					ON CONFLICT (tenant_id, template, locale) DO UPDATE SET subject = $4, body = $5, updated_at = NOW(), updated_by = $6`,
					p.TenantID, id, locale, text.Subject, text.Body, p.UserID)
			}
			if err != nil {
				return "", nil, fmt.Errorf("messages: save %s: %w", id, err)
			}
			changed = append(changed, locale)
		}
		if len(changed) == 0 {
			return "", nil, nil
		}

		return "core.messages.changed", map[string]any{"locales": changed}, nil
	})
}
