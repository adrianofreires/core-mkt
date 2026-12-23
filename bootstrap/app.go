package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/commands"
	"github.com/adrianofreires/core-mkt/database/migrations"
	"github.com/adrianofreires/core-mkt/database/schema"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/resources"
	"github.com/adrianofreires/core-mkt/routes"
	"github.com/adrianofreires/core-mkt/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure: configure,

		Routes: laravel.Routes{
			Web:    routes.Web,
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,

		Commands: commands.All,
		Jobs:     jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

// configure adds the connection that runs migrations, only where its URL is set.
func configure(cfg *config.Config, env *config.Env) {
	if url := env.String("DATABASE_MIGRATION_URL", ""); url != "" {
		cfg.Database.Connections = map[string]config.Connection{
			commands.MigratorConnection: {URL: url, MaxConnections: 4},
		}
	}
}

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":   config.From(r).App.Name,
		"status": r.Session().Get("status"),
	}, nil
}
