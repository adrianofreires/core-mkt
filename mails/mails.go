// Package mails writes the e-mails of the ERP and delivers them by SMTP.
package mails

import (
	"context"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/mail"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/heard"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/sdk"
)

// SecurityQueue is the queue of e-mails that people wait for in order to get in (ADR-07).
const SecurityQueue = "critical-auth"

// The pages that the links open. The token goes after the #, which browsers never send to a server,
// so that it stays out of every access log on the way (EM-49).
const (
	ResetPasswordPath = "/auth/agency/reset-password"
	InvitationPath    = "/auth/agency/invitation"

	PortalResetPath      = "/auth/portal/reset-password"
	PortalInvitationPath = "/auth/portal/invitation"
)

// RemindersPath is the page of the reminders of a person.
const RemindersPath = "/app/reminders"

// Configured reports whether e-mails leave this installation. In local development and in tests the
// log is a valid destination.
func Configured(cfg *config.Config) bool {
	return cfg.Mail.Mailer != "log" || cfg.App.Env == config.Local || cfg.App.Env == config.Testing
}

// PasswordReset carries the link to choose a new password.
type PasswordReset struct {
	Reset *auth.PasswordReset
	URL   string // Address of the agency, or of its portal.
	Own   messages.Text
	// Portal is for a contact of a client.
	Portal bool
}

func (m PasswordReset) Build(ctx context.Context) mail.Message {
	path := ResetPasswordPath
	if m.Portal {
		path = PortalResetPath
	}

	return notice(ctx, letter{
		template: messages.Reset, locale: m.Reset.Locale, agency: m.Reset.Agency, link: m.URL + path + "#" + m.Reset.Token, own: m.Own,
		values: map[string]any{"agency": m.Reset.Agency, "name": m.Reset.Name, "minutes": int(auth.PasswordResetTTL.Minutes())},
	})
}

// PortalInvitation carries the link of a contact to the portal, and what the agency wrote for this person.
type PortalInvitation struct {
	Invitation *auth.IssuedInvitation
	URL        string // Address of the portal.
	Own        messages.Text
}

func (m PortalInvitation) Build(ctx context.Context) mail.Message {
	one := m.Invitation

	return notice(ctx, letter{
		template: messages.PortalInvitation, locale: one.Locale, agency: one.Agency, link: m.URL + PortalInvitationPath + "#" + one.Token, own: m.Own, said: one.Note,
		values: map[string]any{"name": one.Contact, "client": one.Client, "agency": one.Agency, "days": int(auth.InvitationTTL.Hours() / 24)},
	})
}

// ApprovalCode carries the code of a contact who opened a link. It has no link, so that nobody learns to trust one here.
type ApprovalCode struct {
	guest.Code
	Own messages.Text
}

func (m ApprovalCode) Build(ctx context.Context) mail.Message {
	return notice(ctx, letter{
		template: messages.ApprovalCode, locale: m.Locale, agency: m.Agency, code: m.Code.Code, own: m.Own,
		values: map[string]any{"name": m.Name, "agency": m.Agency, "minutes": messages.CodeMinutes},
	})
}

// Invitation carries the link to join a team.
type Invitation struct {
	Invitation *auth.IssuedInvitation
	URL        string // Address of the agency.
	Own        messages.Text
}

func (m Invitation) Build(ctx context.Context) mail.Message {
	return notice(ctx, letter{
		template: messages.Invitation, locale: m.Invitation.Locale, agency: m.Invitation.Agency, link: m.URL + InvitationPath + "#" + m.Invitation.Token, own: m.Own,
		values: map[string]any{"agency": m.Invitation.Agency, "person": m.Invitation.InvitedBy, "days": int(auth.InvitationTTL.Hours() / 24)},
	})
}

// Reminder is one that someone also wanted by e-mail.
type Reminder struct {
	notices.Mail
	URL string // Address of the agency.
}

func (m Reminder) Build(ctx context.Context) mail.Message {
	path := m.Path
	if path == "" {
		path = RemindersPath
	}

	return notice(ctx, letter{
		template: m.Template(), locale: m.Locale, agency: m.Agency, link: m.URL + path, own: m.Own,
		values: map[string]any{"name": m.Name, "text": m.Text, "title": m.Title, "person": m.From, "agency": m.Agency},
	})
}

// Work is about notices that someone also wanted by e-mail.
type Work struct {
	notices.Letter
	URL string // Address of the agency.
}

func (m Work) Build(ctx context.Context) mail.Message {
	items := []Item{}
	for _, one := range m.Items {
		item := Item{Text: one.Text}
		if one.Path != "" {
			item.URL = m.URL + one.Path
		}
		items = append(items, item)
	}

	return notice(ctx, letter{
		template: m.Template, locale: m.Locale, agency: m.Agency, link: m.URL + m.Path, action: m.Action, items: items, own: m.Own,
		values: map[string]any{"name": m.Name, "summary": m.Summary, "agency": m.Agency},
	})
}

// ToClient is an e-mail to a contact of a client, about what waits for them in the portal.
type ToClient struct {
	heard.Letter
	URL string // Address of the portal.
}

func (m ToClient) Build(ctx context.Context) mail.Message {
	items := []Item{}
	for _, one := range m.Items {
		item := Item{Text: one.Text}
		if one.Path != "" {
			item.URL = m.URL + one.Path
		}
		items = append(items, item)
	}
	name := "core.mail." + m.Template
	one := letter{
		template: m.Template, locale: m.Locale, agency: m.Agency, link: m.URL + m.Path, items: items, own: m.Own, choose: m.URL + m.Choose, replyTo: m.ReplyTo,
		values: map[string]any{"name": m.Name, "summary": m.Summary, "agency": m.Agency, "client": m.Client, "days": int(guest.ContactLinkTTL.Hours() / 24)},
	}
	if m.ByLink {
		one.action, one.note = "core.mail.client_link_action", "core.mail.client_link_note"
	} else if m.Template == messages.ClientNews && len(m.Items) == 1 {
		one.action = name + "_action_one"
	}

	return notice(ctx, one)
}

// ToSigner is an e-mail to who signs a document by a link of their own, or the copy with every signature (EM-111).
type ToSigner struct {
	signings.Letter
	URL string // Address of the portal.
}

func (m ToSigner) Build(ctx context.Context) mail.Message {
	one := letter{
		template: m.Template, locale: m.Locale, agency: m.Agency, own: m.Own, said: m.Said, replyTo: m.ReplyTo,
		values: map[string]any{"name": m.Name, "document": m.Document, "agency": m.Agency, "until": m.Until, "sum": m.Sum},
	}
	if m.Path != "" {
		one.link = m.URL + m.Path
	}
	if m.Image != "" {
		one.image = m.URL + m.Image
	}
	message := notice(ctx, one)
	if m.File != nil {
		message.Attachments = append(message.Attachments, mail.AttachData(m.File, m.FileName).WithMime("application/pdf"))
	}

	return message
}

// ToPayer is an e-mail with the link of the page where a client reads an invoice and how to pay it (EM-148).
type ToPayer struct {
	paylinks.Letter
	URL string // Address of the portal.
}

func (m ToPayer) Build(ctx context.Context) mail.Message {
	one := letter{
		template: messages.Invoice, locale: m.Locale, agency: m.Agency, own: m.Own, said: m.Said, replyTo: m.ReplyTo, link: m.URL + m.Path,
		values: map[string]any{"client": m.Client, "invoice": m.Number, "work": m.Title, "amount": m.Amount, "date": m.Due, "agency": m.Agency, "card": m.Card},
	}
	if m.Auto != "" { // The agency cannot change it: nobody is charged without reading it (EM-154).
		one.told = "core.mail.invoice_auto_" + m.Auto
		if m.Way == string(sdk.PayPix) { // A bank takes the money, and there is no card (EM-155).
			one.told += "_pix"
		}
		if m.Auto == paylinks.AutoTakes {
			one.action = "core.mail.invoice_auto_action"
		}
	}

	return notice(ctx, one)
}

// Sample shows a template with the data of an example, to who writes it. Its button works for nothing else.
type Sample struct {
	Template, Locale string
	Name, Agency     string
	URL              string // Address of the agency.
	Own              messages.Text
}

func (m Sample) Build(ctx context.Context) mail.Message {
	template, _ := messages.Find(m.Template)
	locale := i18n.Core().Match(m.Locale)
	items := []Item{}
	for _, text := range template.Items(locale) {
		items = append(items, Item{Text: text})
	}

	sample := letter{
		template: m.Template, locale: locale, agency: m.Agency, items: items, own: m.Own, note: "core.mail.sample",
		values: template.Examples(locale, m.Name, m.Agency),
	}
	if template.Coded {
		sample.code = messages.ExampleCode
	} else if !template.Plain {
		sample.link = m.URL + "/app"
	}

	return notice(ctx, sample)
}

// The warnings that [Warning] writes.
const (
	SecondFactorOn  = "second_factor_on"
	SecondFactorOff = "second_factor_off"
	ManyPasswords   = "many_passwords"
	AccessChanged   = "access_changed"
	AccessErased    = "access_erased"
)

// Warning tells a person that something about their account changed, or an owner that the vault is being read fast.
// It has no button, and no agency writes it or turns it off: it is not in messages.Templates.
type Warning struct {
	What string
	To   auth.Warned
	// Who opened the passwords, and how many in the hour.
	Person string
	Opened int
	// Access is the name of what a contact of a client changed in the portal, and At is when (EM-94).
	Access string
	At     time.Time
}

func (m Warning) Build(ctx context.Context) mail.Message {
	at := m.At
	if zone, err := time.LoadLocation(m.To.TimeZone); err == nil {
		at = at.In(zone)
	}

	return notice(ctx, letter{
		template: "warning_" + m.What, locale: m.To.Locale, agency: m.To.Agency,
		values: map[string]any{"name": m.To.Name, "agency": m.To.Agency, "person": m.Person, "opened": m.Opened, "access": m.Access, "date": dayIn(m.To.Locale, at), "time": at.Format("15:04")},
	})
}

// dayIn writes a day, with its month by name.
func dayIn(locale string, at time.Time) string {
	texts, locale := i18n.Core(), i18n.Core().Match(locale)
	months, err := texts.Translate(locale, "core.format.months", nil)
	names := strings.Split(months, ",")
	if err != nil || len(names) != 12 {
		return at.Format(time.DateOnly)
	}
	day, err := texts.Translate(locale, "core.format.day", map[string]any{"day": strconv.Itoa(at.Day()), "month": names[at.Month()-1]})
	if err != nil {
		return at.Format(time.DateOnly)
	}

	return day
}

// Test proves that the e-mail service works.
type Test struct{ Locale string }

func (m Test) Build(ctx context.Context) mail.Message {
	return notice(ctx, letter{template: "test", locale: m.Locale})
}

// What [BackupFailed] tells.
const (
	BackupNotSaved = "save"
	BackupNotSent  = "send"
)

// BackupFailed tells whoever answers for the server that a backup was not made, or did not leave the server. It goes to
// no agency, so it is not in messages.Templates.
type BackupFailed struct{ What, Locale, Server string }

func (m BackupFailed) Build(ctx context.Context) mail.Message {
	return notice(ctx, letter{template: "backup_" + m.What, locale: m.Locale, values: map[string]any{"server": m.Server}})
}

// Item is a line of the list of an e-mail. URL may be empty.
type Item struct{ Text, URL string }

type letter struct {
	template, locale, agency, link string
	code                           string // It shows large, in place of the button.
	action                         string // Key of the text of the button, when it is not that of the template.
	note                           string // Key of a text after the explanation.
	told                           string // Key of a text that the system adds, before what somebody wrote, and that no agency changes.
	said                           string // What somebody wrote for this person alone, before the button.
	items                          []Item
	image                          string // Address of an image that nobody sees, or empty.
	choose                         string // Address where the person chooses what to receive, or empty.
	replyTo                        string // Who receives an answer, or empty.
	values                         map[string]any
	own                            messages.Text // What the agency wrote, or empty.
}

// notice builds an e-mail from the texts core.mail.<template>_*, or from those of the agency. The agency is the
// sender's name: the name of this software never shows (ADR-01). The button and its link never come from a text
// that somebody wrote.
func notice(ctx context.Context, l letter) mail.Message {
	locale := i18n.Core().Match(l.locale)
	text := func(key string) string {
		translated, err := i18n.Core().Translate(locale, key, l.values)
		if err != nil {
			// Tests build every e-mail in every language, so this is only the last resort.
			return key
		}

		return translated
	}
	name := "core.mail." + l.template

	template, known := messages.Find(l.template)
	words := messages.Text{Subject: text(name + "_subject"), Body: text(name + "_body")}
	if known {
		if own, ok := template.Write(l.own, l.values); ok {
			words = own
		}
	}
	if l.told != "" {
		words.Body += "\n\n" + text(l.told)
	}
	data := map[string]any{
		"Locale":     locale,
		"Direction":  i18n.Direction(locale),
		"Title":      words.Subject,
		"Paragraphs": append(messages.Paragraphs(words.Body), messages.Paragraphs(l.said)...),
		"Items":      l.items,
		"URL":        l.link,
		"Code":       l.code,
		"Image":      l.image,
	}
	if l.link != "" || l.code != "" || known && template.Plain {
		footnote := text(name + "_footnote")
		if l.note != "" {
			footnote += " " + text(l.note)
		}
		data["Footnote"] = footnote
	}
	if l.link != "" {
		if l.action == "" {
			l.action = name + "_action"
		}
		data["Action"], data["CopyLink"] = text(l.action), text("core.mail.copy_link")
	}
	if l.choose != "" {
		data["Choose"], data["ChooseURL"] = text("core.mail.choose"), l.choose
	}
	message := mail.Message{Subject: words.Subject, View: "mails.notice", TextView: "mails.notice", Data: data}
	if l.agency != "" {
		message.From = mail.Address{Name: l.agency, Email: config.From(ctx).Mail.FromAddress}
	}

	if l.replyTo != "" {
		message.ReplyTo = []mail.Address{{Email: l.replyTo}}
	}

	return message
}
