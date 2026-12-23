package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	// MigrationURL is the login of erp:migrate. It is deliberately not one of
	// the application's connections, so requests and jobs cannot select it.
	MigrationURL string
	// ControlURL is the login of agency:create, kept apart for the same reason.
	ControlURL string
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		MigrationURL: env.String("DATABASE_MIGRATION_URL", ""),
		ControlURL:   env.String("DATABASE_CONTROL_URL", ""),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
