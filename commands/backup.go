package commands

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/mail"

	"github.com/adrianofreires/core-mkt/internal/core/backup"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// copies is where the backups go, or an error that says what to do.
func copies(ctx context.Context) (*backup.Store, error) {
	store, err := services.From(ctx).Backups()
	if err == nil && store == nil {
		err = errors.New("the backups stay only on this server: set BACKUP_PUBLIC_KEY, BACKUP_ENDPOINT, BACKUP_BUCKET, BACKUP_REGION, BACKUP_ACCESS_KEY, and BACKUP_SECRET_KEY")
	}

	return store, err
}

// BackupKey makes the pair of keys of the backups that leave the server.
type BackupKey struct{}

func (*BackupKey) Name() string { return "backup:key" }
func (*BackupKey) Description() string {
	return "Print a new pair of keys, which encrypts the backups that leave the server"
}

func (*BackupKey) Run(_ context.Context, c *console.Console) error {
	public, private, err := backup.NewKey()
	if err != nil {
		return err
	}
	c.Line("Private key. Keep it in the password manager, and never on this server. Without it, nobody opens the backups:")
	c.Line(private)
	c.Line("Public key, for the settings of this server:")
	c.Line("BACKUP_PUBLIC_KEY=" + public)

	return nil
}

// BackupCheck tries the place of the backups.
type BackupCheck struct{}

func (*BackupCheck) Name() string        { return "backup:check" }
func (*BackupCheck) Description() string { return "Try the storage of the backups" }

func (*BackupCheck) Run(ctx context.Context, c *console.Console) error {
	store, err := copies(ctx)
	if err != nil {
		return err
	}
	ctx, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	if err := store.Check(ctx, sdk.NewID()); err != nil {
		return err
	}
	c.Success("The storage of the backups writes, lists, and deletes files.")

	return nil
}

// BackupSend sends the backup that comes in the standard input.
type BackupSend struct{ name string }

func (*BackupSend) Name() string { return "backup:send" }
func (*BackupSend) Description() string {
	return "Encrypt the backup that comes in the standard input, and send it to the storage (used by the backup)"
}

func (b *BackupSend) Flags(flags *flag.FlagSet) {
	flags.StringVar(&b.name, "name", "", "Name of the backup (required)")
}

func (b *BackupSend) Run(ctx context.Context, c *console.Console) error {
	store, err := copies(ctx)
	if err != nil {
		return err
	}
	size, err := store.Send(ctx, b.name, os.Stdin)
	if err != nil {
		return err
	}
	c.Successf("Sent %s, encrypted: %s.", b.name, megabytes(size))

	return nil
}

// BackupList says which backups are in the storage.
type BackupList struct{}

func (*BackupList) Name() string        { return "backup:list" }
func (*BackupList) Description() string { return "List the backups that are in the storage" }

func (*BackupList) Run(ctx context.Context, c *console.Console) error {
	store, err := copies(ctx)
	if err != nil {
		return err
	}
	all, err := store.List(ctx)
	if err != nil {
		return err
	}
	for _, one := range all {
		c.Linef("%s  %10s  %s", one.At.UTC().Format("2006-01-02 15:04 UTC"), megabytes(one.Size), one.Name)
	}
	c.Linef("Backups in the storage: %d.", len(all))

	return nil
}

// BackupFetch writes a backup of the storage to the standard output. The private key comes in the standard input, so
// that it is in no list of processes and in no history.
type BackupFetch struct{ name string }

func (*BackupFetch) Name() string { return "backup:fetch" }
func (*BackupFetch) Description() string {
	return "Bring a backup from the storage to the standard output, with the private key in the standard input (used by fetch)"
}

func (b *BackupFetch) Flags(flags *flag.FlagSet) {
	flags.StringVar(&b.name, "name", "", "Name of the backup (required)")
}

func (b *BackupFetch) Run(ctx context.Context, _ *console.Console) error {
	store, err := copies(ctx)
	if err != nil {
		return err
	}
	private, _ := bufio.NewReader(os.Stdin).ReadString('\n')

	return store.Fetch(ctx, b.name, private, os.Stdout)
}

// BackupWarn tells whoever answers for the server that a backup failed.
type BackupWarn struct{ what string }

func (*BackupWarn) Name() string { return "backup:warn" }
func (*BackupWarn) Description() string {
	return "Send an e-mail to BACKUP_ALERT_TO about a backup that failed (used by the backup)"
}

func (b *BackupWarn) Flags(flags *flag.FlagSet) {
	flags.StringVar(&b.what, "what", "", "What failed: save or send (required)")
}

func (b *BackupWarn) Run(ctx context.Context, c *console.Console) error {
	if b.what != mails.BackupNotSaved && b.what != mails.BackupNotSent {
		return errors.New("--what is save or send")
	}
	alert := services.From(ctx).BackupAlert
	if alert.To == "" {
		return errors.New("nobody hears of it: set BACKUP_ALERT_TO")
	}
	if config.From(ctx).Mail.Mailer == "log" {
		return errors.New("no e-mail service is configured: set MAIL_MAILER=smtp and the other MAIL_* variables")
	}
	server, _ := os.Hostname()
	if alert.Server != "" {
		server = alert.Server
	}
	for to := range strings.SplitSeq(alert.To, ",") {
		if err := mail.To(mail.Address{Email: strings.TrimSpace(to)}).Send(ctx, mails.BackupFailed{What: b.what, Locale: alert.Locale, Server: server}); err != nil {
			return err
		}
	}
	c.Success("The e-mail about the backup went out.")

	return nil
}

func megabytes(size int64) string { return fmt.Sprintf("%.1f MB", float64(size)/1e6) }
