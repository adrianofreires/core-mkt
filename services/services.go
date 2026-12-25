package services

import (
	"cmp"
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/internal/core/version"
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
	// SourceURL is where people get the source code of what is running (AGPL-3.0, section 13).
	SourceURL string
	// Modules are the modules compiled into the binary.
	Modules *modules.Registry
	// Live tells the open pages of this server what changed.
	Live *live.Hub
}

func New(env *config.Env, registry *modules.Registry) Services {
	// Register refuses keys that do not parse.
	keys, _ := vault.ParseKeyRing(env.String("VAULT_KEYS", ""), "")

	return Services{
		MigrationURL: env.String("DATABASE_MIGRATION_URL", ""),
		ControlURL:   env.String("DATABASE_CONTROL_URL", ""),
		VaultKeys:    keys,
		SourceURL:    cmp.Or(env.String("SOURCE_URL", ""), version.SourceURL()),
		Modules:      registry,
		Live:         &live.Hub{},
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

// Texts returns the translations of the Core and of the modules.
func Texts(ctx context.Context) *i18n.Catalogs { return From(ctx).Modules.Texts() }
