package commands

import (
	"context"
	"errors"
	"flag"

	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/mail"

	"github.com/adrianofreires/core-mkt/mails"
)

// TestMail sends one message now, so that the operator sees at once what the provider answers.
type TestMail struct {
	to, locale string
}

func (*TestMail) Name() string        { return "mail:test" }
func (*TestMail) Description() string { return "Send a test e-mail with the configured service" }

func (m *TestMail) Flags(flags *flag.FlagSet) {
	flags.StringVar(&m.to, "to", "", "Address that receives the message (required)")
	flags.StringVar(&m.locale, "locale", "en", "Language of the message, such as pt-BR")
}

func (m *TestMail) Run(ctx context.Context, c *console.Console) error {
	cfg := config.From(ctx)
	if cfg.Mail.Mailer == "log" {
		return errors.New("no e-mail service is configured: set MAIL_MAILER=smtp and the other MAIL_* variables")
	}
	if m.to == "" {
		return errors.New("--to is required")
	}
	if err := mail.To(mail.Address{Email: m.to}).Send(ctx, mails.Test{Locale: m.locale}); err != nil {
		return err
	}
	c.Successf("The %s service accepted the message from %s. Check that it arrived, and not as spam.", cfg.Mail.Mailer, cfg.Mail.FromAddress)

	return nil
}
