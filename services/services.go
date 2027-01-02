package services

import (
	"context"
	"database/sql"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/adrianofreires/core-mkt/internal/core/announcements"
	"github.com/adrianofreires/core-mkt/internal/core/backup"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/fonts"
	"github.com/adrianofreires/core-mkt/internal/core/gateways"
	"github.com/adrianofreires/core-mkt/internal/core/heard"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/lookup"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/push"
	"github.com/adrianofreires/core-mkt/internal/core/storage"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
)

type Services struct {
	// MigrationURL is the login of erp:migrate. It is deliberately not one of
	// the application's connections, so requests and jobs cannot select it.
	MigrationURL string
	// ControlURL is the login of agency:create, kept apart for the same reason.
	ControlURL string
	// VaultKeys encrypts the secrets in the database. It is nil without VAULT_KEYS, and the application
	// then serves nothing.
	VaultKeys *vault.KeyRing
	// Modules are the modules compiled into the binary.
	Modules *modules.Registry
	// Live tells the open pages of this server what changed.
	Live *live.Hub
	// Lookups asks the services outside that the Country Packs know.
	Lookups *lookup.Client
	// Fonts brings those of Google, so that no browser asks for them (EM-87).
	Fonts *fonts.Client
	// Gateways asks the services that receive money (EM-149).
	Gateways *gateways.Client
	// Push sends to the services of the browsers (EM-98).
	Push *push.Client
	// ClientVault says that agencies may keep the passwords of their clients here.
	ClientVault bool
	// Portal says whether the contacts of the clients may enter, and which ones (EM-89).
	Portal portal.Door
	// Disk has the files that the team sends, and who checks them (EM-86).
	Disk *files.Disk
	// Backups is where the backups of the database go, or nil. Only the operator has its settings, and a mistake in them
	// stops the backup but never the application (EM-107).
	Backups func() (*backup.Store, error)
	// BackupAlert is who hears of a backup that failed.
	BackupAlert BackupAlert
}

// BackupAlert says who receives an e-mail when a backup fails: addresses with commas, the language, and the name of the
// server in the e-mail.
type BackupAlert struct{ To, Locale, Server string }

// bucketOf reads one place with files.
func bucketOf(env *config.Env, prefix string) storage.Config {
	return storage.Config{
		Endpoint: env.String(prefix+"ENDPOINT", ""), Bucket: env.String(prefix+"BUCKET", ""), Region: env.String(prefix+"REGION", ""),
		AccessKey: env.String(prefix+"ACCESS_KEY", ""), SecretKey: env.String(prefix+"SECRET_KEY", ""),
	}
}

// diskOf reads where the files are. Without any of it, people only keep links.
func diskOf(env *config.Env) (*files.Disk, error) {
	bucket := func(prefix string) (*storage.Bucket, error) {
		found, err := storage.New(bucketOf(env, prefix))
		if err != nil {
			return nil, fmt.Errorf("%s*: %w", prefix, err)
		}

		return found, nil
	}
	disk := &files.Disk{Quota: int64(env.Int("STORAGE_QUOTA_GB", 10)) << 30}
	if address := env.String("CLAMAV_ADDRESS", ""); address != "" {
		disk.Antivirus = &storage.Antivirus{Address: address}
	}
	var err error
	if disk.Files, err = bucket("STORAGE_"); err != nil {
		return nil, err
	}
	disk.Copies, err = bucket("STORAGE_COPY_")

	return disk, err
}

// CheckDisk refuses half of a configuration, before the application starts.
func CheckDisk(env *config.Env) error {
	_, err := diskOf(env)

	return err
}

// VaultOn reports whether the server uses the vault of the clients. It comes off, and there is no button for it: only
// whoever runs the server turns it on, knowing that an artificial intelligence reviewed its security and no
// specialized company did (EM-85, EM-93).
func VaultOn(env *config.Env) bool { return env.Bool("CLIENT_VAULT", false) }

// PortalDoor reads whether the server has the Client Portal. As with the vault, there is no button for it.
func PortalDoor(env *config.Env) (portal.Door, error) {
	return portal.NewDoor(env.String("CLIENT_PORTAL", ""), env.String("CLIENT_PORTAL_TESTERS", ""))
}

// New keeps the modules as they came. Whoever calls it says which door they are behind, once it is known: see modules.Registry.Behind.
func New(env *config.Env, registry *modules.Registry) Services {
	// Register refuses keys that do not parse.
	keys, _ := vault.ParseKeyRing(env.String("VAULT_KEYS", ""), "")
	disk, err := diskOf(env)
	if err != nil {
		disk = &files.Disk{}
	}

	door, _ := PortalDoor(env) // Register refuses a wrong one, and it is closed.

	return Services{
		MigrationURL: env.String("DATABASE_MIGRATION_URL", ""),
		ControlURL:   env.String("DATABASE_CONTROL_URL", ""),
		VaultKeys:    keys,
		Modules:      registry.Charging(gateways.Offers),
		Live:         &live.Hub{},
		Lookups:      lookup.New(),
		Fonts:        fonts.New(),
		Gateways:     gateways.New(),
		Push:         push.New(),
		ClientVault:  VaultOn(env),
		Portal:       door,
		Disk:         disk,
		Backups: func() (*backup.Store, error) {
			return backup.New(bucketOf(env, "BACKUP_"), env.String("BACKUP_PUBLIC_KEY", ""))
		},
		BackupAlert: BackupAlert{
			To: env.String("BACKUP_ALERT_TO", ""), Locale: env.String("BACKUP_ALERT_LOCALE", "en"), Server: env.String("BACKUP_ALERT_SERVER", ""),
		},
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

// PushSender has what sends a notice to the browsers. root is the address of this installation.
func (s *Services) PushSender(pool *sql.DB, root string) push.Sender {
	contacts := &heard.Store{DB: pool, Reg: s.Modules, Door: s.Portal}
	news := &announcements.Store{DB: pool, Reg: s.Modules, Door: s.Portal}

	return push.Sender{
		Client: s.Push, Text: s.Modules.Texts().Translate,
		Address: func(ctx context.Context, tenant string) (string, error) {
			return portal.AgencyAddress(ctx, pool, tenant, root)
		},
		Works: func(ctx context.Context, tx *sql.Tx, tenant, date string) (bool, error) {
			calendar, err := s.Modules.Calendar(ctx, tx, tenant, "", date)

			return calendar.Works(date), err
		},
		Readers: map[string]push.Reader{
			push.OfNotice: func(ctx context.Context, tenant, member string, ids []string) ([]string, error) {
				return notices.Unseen(ctx, pool, s.Modules, tenant, member, ids)
			},
			push.OfContact: contacts.Unseen, push.OfAnnouncement: news.Unseen,
		},
	}
}

// GatewayStore receives the money of the agencies. root is the address of this installation.
func (s *Services) GatewayStore(pool *sql.DB, root string) *gateways.Store {
	return &gateways.Store{
		DB: pool, Keys: s.VaultKeys, Reg: s.Modules, Client: s.Gateways, Door: s.Portal,
		Address: func(ctx context.Context, tenant string) (string, error) {
			return portal.AgencyAddress(ctx, pool, tenant, root)
		},
	}
}

// Texts returns the translations of the Core and of the modules.
func Texts(ctx context.Context) *i18n.Catalogs { return From(ctx).Modules.Texts() }
