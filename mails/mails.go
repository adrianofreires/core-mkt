// Package mails writes the e-mails of the ERP and delivers them by SMTP.
package mails

import (
	"context"

	"go.laravel.com/config"
	"go.laravel.com/mail"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
)

// SecurityQueue is the queue of e-mails that people wait for in order to get in (ADR-07).
const SecurityQueue = "critical-auth"

// The pages that the links open. The token goes after the #, which browsers never send to a server,
// so that it stays out of every access log on the way (EM-49).
const (
	ResetPasswordPath = "/auth/agency/reset-password"
	InvitationPath    = "/auth/agency/invitation"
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
	URL   string // Address of the agency.
}

func (m PasswordReset) Build(ctx context.Context) mail.Message {
	return notice(ctx, "reset", m.Reset.Locale, m.Reset.Agency, m.URL+ResetPasswordPath+"#"+m.Reset.Token,
		map[string]any{"agency": m.Reset.Agency, "name": m.Reset.Name, "minutes": int(auth.PasswordResetTTL.Minutes())})
}

// Invitation carries the link to join a team.
type Invitation struct {
	Invitation *auth.IssuedInvitation
	URL        string // Address of the agency.
}

func (m Invitation) Build(ctx context.Context) mail.Message {
	return notice(ctx, "invitation", m.Invitation.Locale, m.Invitation.Agency, m.URL+InvitationPath+"#"+m.Invitation.Token,
		map[string]any{"agency": m.Invitation.Agency, "person": m.Invitation.InvitedBy, "days": int(auth.InvitationTTL.Hours() / 24)})
}

// Reminder is one that someone also wanted by e-mail.
type Reminder struct {
	notices.Mail
	URL string // Address of the agency.
}

func (m Reminder) Build(ctx context.Context) mail.Message {
	name, path := "reminder", m.Path
	if m.From != "" {
		name = "reminder_from"
	}
	if path == "" {
		path = RemindersPath
	}

	return notice(ctx, name, m.Locale, m.Agency, m.URL+path, map[string]any{"text": m.Text, "title": m.Title, "person": m.From, "agency": m.Agency})
}

// Test proves that the e-mail service works.
type Test struct{ Locale string }

func (m Test) Build(ctx context.Context) mail.Message {
	return notice(ctx, "test", m.Locale, "", "", nil)
}

// notice builds an e-mail from the texts core.mail.<name>_*. The agency is the sender's name: the
// name of this software never shows (ADR-01).
func notice(ctx context.Context, name, locale, agency, link string, values map[string]any) mail.Message {
	locale = i18n.Core().Match(locale)
	text := func(key string) string {
		key = "core.mail." + key
		translated, err := i18n.Core().Translate(locale, key, values)
		if err != nil {
			// Tests build every e-mail in every language, so this is only the last resort.
			return key
		}

		return translated
	}

	data := map[string]string{
		"Locale":    locale,
		"Direction": i18n.Direction(locale),
		"Title":     text(name + "_subject"),
		"Body":      text(name + "_body"),
		"URL":       link,
	}
	if link != "" {
		data["Action"], data["Footnote"], data["CopyLink"] = text(name+"_action"), text(name+"_footnote"), text("copy_link")
	}
	message := mail.Message{Subject: data["Title"], View: "mails.notice", TextView: "mails.notice", Data: data}
	if agency != "" {
		message.From = mail.Address{Name: agency, Email: config.From(ctx).Mail.FromAddress}
	}

	return message
}
