package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	framework "go.laravel.com/middleware"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/commands"
	"github.com/adrianofreires/core-mkt/database/migrations"
	"github.com/adrianofreires/core-mkt/database/schema"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/resources"
	"github.com/adrianofreires/core-mkt/routes"
	"github.com/adrianofreires/core-mkt/services"
)

func Options() laravel.Options {
	var proxies []string

	return laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			proxies = env.List("TRUSTED_PROXIES")
		},
		Routes: laravel.Routes{
			Web:    routes.Web,
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Proxies = proxies

			// Tenancy knows the domains, so the check against APP_URL goes.
			m.Remove(framework.SecurityHeaders{}, framework.TrustHosts{})
			m.Global.Prepend(middleware.SecurityHeaders{}, &middleware.Readiness{}, middleware.Tenancy())

			m.Web.Prepend(middleware.RequestLog{})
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

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":   config.From(r).App.Name,
		"status": r.Session().Get("status"),
	}, nil
}
