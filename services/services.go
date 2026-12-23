package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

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
}

func New(env *config.Env, app *laravel.App) Services {
	// Register refuses keys that do not parse.
	keys, _ := vault.ParseKeyRing(env.String("VAULT_KEYS", ""), "")

	return Services{
		MigrationURL: env.String("DATABASE_MIGRATION_URL", ""),
		ControlURL:   env.String("DATABASE_CONTROL_URL", ""),
		VaultKeys:    keys,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
