package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/lookup"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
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
	// ClientVault says that agencies may keep the passwords of their clients here.
	ClientVault bool
}

// VaultOn reports whether the server uses the vault of the clients. It stays off until someone outside reviews the
// security of the system (EM-85), so there is no button for it: only whoever runs the server turns it on.
func VaultOn(env *config.Env) bool { return env.Bool("CLIENT_VAULT", false) }

func New(env *config.Env, registry *modules.Registry) Services {
	// Register refuses keys that do not parse.
	keys, _ := vault.ParseKeyRing(env.String("VAULT_KEYS", ""), "")

	return Services{
		MigrationURL: env.String("DATABASE_MIGRATION_URL", ""),
		ControlURL:   env.String("DATABASE_CONTROL_URL", ""),
		VaultKeys:    keys,
		Modules:      registry,
		Live:         &live.Hub{},
		Lookups:      lookup.New(),
		ClientVault:  VaultOn(env),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

// Texts returns the translations of the Core and of the modules.
func Texts(ctx context.Context) *i18n.Catalogs { return From(ctx).Modules.Texts() }
