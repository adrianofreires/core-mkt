package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"log/slog"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	framework "go.laravel.com/middleware"
	"go.laravel.com/vite"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/commands"
	"github.com/adrianofreires/core-mkt/database/migrations"
	"github.com/adrianofreires/core-mkt/database/schema"
	news "github.com/adrianofreires/core-mkt/handlers/announcements"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/portal"
	"github.com/adrianofreires/core-mkt/handlers/push"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/handlers/translations"
	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/announcements"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/brand"
	"github.com/adrianofreires/core-mkt/internal/core/branding"
	"github.com/adrianofreires/core-mkt/internal/core/channels"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/staff"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/internal/core/version"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/lang"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/resources"
	"github.com/adrianofreires/core-mkt/routes"
	"github.com/adrianofreires/core-mkt/services"
)

// Options describes the application with the modules of modules.yaml.
func Options() laravel.Options { return OptionsWith(declared) }

// OptionsWith describes the application with other modules, for tests.
func OptionsWith(entries []modules.Entry) laravel.Options {
	var proxies []string
	var vaultOn bool // As proxies, it has its value once the application starts.
	var registry *modules.Registry
	registry, registryErr := modules.New(entries, slices.Concat(directory.Resources(), staff.Resources(), hours.Resources(func() *modules.Registry { return registry }),
		[]*modules.Resource{brand.Resource(), accesses.Resource(func() bool { return vaultOn }), announcements.Resource(), channels.Resource()})...)

	return laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			proxies = env.List("TRUSTED_PROXIES")
			vaultOn = services.VaultOn(env)

			// The framework would count sign-in attempts in the memory of each process.
			// Commands such as key:generate run without a database.
			if env.String("CACHE_STORE", "") == "" && env.String("DATABASE_URL", "") != "" {
				cfg.Cache.Store = "database"
			}
			// The domains are of the agencies, so no installation has APP_URL, and the framework would say http. From here come the
			// links of the e-mails that the worker sends, and the address where the services warn, which has to be https.
			if env.String("APP_URL", "") == "" && cfg.App.Env == config.Production {
				cfg.App.URL = "https://localhost"
			}
			// Cookies never reach another subdomain (ADR-01).
			cfg.Session.Domain = ""
			// Sessions hold link tokens and keys of second factors for a while.
			cfg.Session.Encrypt = true
		},
		Routes: laravel.Routes{
			Web:    routes.Web(registry),
			Bare:   routes.Bare,
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Proxies = proxies

			// Tenancy knows the domains, so the check against APP_URL goes.
			m.Remove(framework.SecurityHeaders{}, framework.TrustHosts{})
			m.Global.Prepend(middleware.SecurityHeaders{}, &middleware.Readiness{}, middleware.Certificates{}, middleware.Tenancy())

			m.Web.Prepend(middleware.RequestLog{})
			m.Web.Append(middleware.Session{}, middleware.Locale{}, inertia.Middleware{
				Share:     share,
				Version:   pageVersion,
				ErrorPage: "Error",
				// With ClearHistory, the back button cannot show pages after signing out.
				EncryptHistory: true,
			})
		},
		Views: resources.Views,
		ViewFuncs: func(ctx context.Context) template.FuncMap {
			return template.FuncMap{
				"textDirection":  func() string { return i18n.Direction(middleware.CurrentLocale(ctx)) },
				"translationURL": func() string { return translations.URL(ctx) },
				"theme":          func() string { return themeOf(ctx) },
				"manifest":       func() string { return manifestOf(ctx) },
				"tabIcon":        func() string { return tabIconOf(ctx) },
				"brandStyle":     func() template.CSS { return template.CSS(brandOf(ctx).CSS()) }, // It only has what the server calculated.
			}
		},
		Translations: lang.Framework,
		// The passwords of clients never go to the session, not even for a form with a mistake.
		Errors: web.Errors{DontFlash: []string{"secrets"}, Ignore: middleware.NotText, Respond: middleware.RefuseNotText},

		Register: func(app *laravel.Registrar) error {
			if registryErr != nil {
				return registryErr
			}
			if keys := app.Env().String("VAULT_KEYS", ""); keys != "" {
				if _, err := vault.ParseKeyRing(keys, ""); err != nil {
					return fmt.Errorf("VAULT_KEYS: %w", err)
				}
			}
			if err := services.CheckDisk(app.Env()); err != nil {
				return err
			}
			if _, err := services.PortalDoor(app.Env()); err != nil {
				return err
			}
			if app.Config().Mail.Mailer != "smtp" {
				return nil
			}
			transport, err := mails.NewSMTP(app.Env())
			app.Mailer("smtp", transport)

			return err
		},
		LogHandler: func(next slog.Handler, env *config.Env) (slog.Handler, error) {
			if env.String("APP_ENV", "") == string(config.Local) {
				return next, nil
			}

			return middleware.HidePath(next), nil
		},

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,

		Commands: commands.All,
		Jobs:     jobs.All,
		Ticks:    jobs.Ticks(registry),

		Services: laravel.BuildServices(func(env *config.Env, app *laravel.App) services.Services {
			all := services.New(env, registry)
			all.Portal.Mails = mails.Configured(app.Config())
			if all.Modules != nil {
				all.Modules = all.Modules.Behind(all.Portal) // It says too whether the server sends e-mails.
			}

			return all
		}),
	}
}

func share(r *web.Request) (inertia.Props, error) {
	props := inertia.Props{
		"name":   config.From(r).App.Name,
		"status": r.Session().Get("status"),
		"offer":  r.Session().Get("offer"),
		// What changed in the hours, with what the person may do next.
		"clocked": r.Session().Get("clocked"),
		"version": version.Name,
	}
	if tenant, ok := tenancy.FromContext(r.Context()); ok {
		props["agency"] = map[string]any{
			"name":     tenant.DisplayName,
			"currency": tenant.DefaultCurrency,
			// Each one in which it charges, with the main one first.
			"currencies": append([]string{tenant.DefaultCurrency}, tenant.OtherCurrencies...),
			"timeZone":   tenant.DefaultTimezone,
			"domain":     tenant.Hostname,
			"logo":       brandOf(r.Context()).LogoURL(),
			"icon":       push.TabIcon(tenant),
		}
	}
	principal, ok := auth.PrincipalFromContext(r.Context())
	if surface, _ := tenancy.SurfaceFromContext(r.Context()); surface == tenancy.SurfacePortal {
		return inPortal(r, props, principal)
	}
	if surface, _ := tenancy.SurfaceFromContext(r.Context()); surface == tenancy.SurfaceGuest {
		zone := props["agency"]
		if props, err := inPortal(r, props, nil); err != nil {
			return props, err
		}
		if of, ok := zone.(map[string]any); ok {
			props["user"] = map[string]any{"timeZone": of["timeZone"]}
		}
		props["guest"] = portal.GuestShared(r)

		return props, nil
	}
	if ok {
		props["entrance"] = entranceOf(principal)
		unread, err := notices.Unread(r.Context(), db.From(r).Pool(), principal)
		if err != nil {
			return nil, err
		}
		props["unread"] = unread
		if tenant, ok := tenancy.FromContext(r.Context()); ok {
			props["mailsOff"] = append([]string{}, tenant.MailsOff...)
		}
		registry := services.From(r.Context()).Modules
		if hours.Tracks(registry, principal) {
			store := &hours.Store{DB: db.From(r).Pool(), Reg: registry}
			timer, err := store.Now(r.Context(), modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context())})
			if err != nil {
				return nil, err
			}
			props["timer"] = timer
			props["hourRights"] = map[string]any{
				"me": principal.MembershipID, "team": principal.HasPermission(hours.Team),
				"manage": principal.HasPermission(hours.Team) && principal.HasPermission(hours.Manage), "values": principal.HasPermission(hours.Values),
			}
		}
		mine, err := news.Mine(r)
		if err != nil {
			return nil, err
		}
		toSign, err := records.Signings(r).Waiting(r.Context(), principal)
		if err != nil {
			return nil, err
		}
		props["toSign"] = len(toSign)
		props["announcement"] = announcements.StripOf(mine)
		props["searched"] = registry.Searched(principal)
		props["makes"] = records.Makes(registry, principal)
		props["menu"] = records.Menu(services.From(r.Context()).Modules, principal)
		// A part of a page that comes again does not ask for them.
		props["faces"] = inertia.Lazy(func(ctx context.Context) (staff.Faces, error) {
			return staff.NewStore(db.From(r).Pool()).Faces(ctx, principal)
		})
		props["user"] = map[string]any{
			"name":            principal.FullName,
			"email":           principal.Email,
			"timeZone":        principal.Timezone,
			"theme":           principal.Theme,
			"canSeeClients":   principal.CanSeeClients(),
			"editsClients":    principal.CanEditClients(),
			"announces":       principal.CanManageAnnouncements(),
			"managesTeam":     principal.CanManageTeam(),
			"hasSettings":     len(page.Sections(services.From(r.Context()).Modules, principal)) > 0,
			"changesFields":   principal.CanManageAgency(),
			"hasSecondFactor": principal.HasSecondFactor,
		}
	}

	return props, nil
}

// inPortal leaves out what is of the agency, and adds what the portal needs.
func inPortal(r *web.Request, props inertia.Props, p *auth.Principal) (inertia.Props, error) {
	delete(props, "clocked")
	if tenant, ok := tenancy.FromContext(r.Context()); ok {
		// The addresses of the team do not exist on a domain that is only for clients.
		logo := brandOf(r.Context()).LogoURL()
		if logo != "" {
			logo = portal.LogoPath + strings.TrimPrefix(logo, branding.LogoPath)
		}
		props["agency"] = map[string]any{"name": tenant.DisplayName, "logo": logo}
	}
	if p == nil {
		return props, nil
	}
	if !p.IsPreview {
		props["entrance"] = entranceOf(p)
	}
	own, err := portal.Shared(r, p)
	for name, value := range own {
		props[name] = value
	}

	return props, err
}

// manifestOf is the address of what says how a phone shows this part of the system, or empty outside of both.
func manifestOf(ctx context.Context) string {
	if surface, _ := tenancy.SurfaceFromContext(ctx); surface == tenancy.SurfacePortal {
		return push.PortalManifestPath
	} else if surface == tenancy.SurfaceAgency {
		return push.ManifestPath
	}

	return ""
}

// tabIconOf is the address of the icon of the agency in the tab of a browser, or empty outside of the domains of agencies.
func tabIconOf(ctx context.Context) string {
	if tenant, ok := tenancy.FromContext(ctx); ok {
		return push.TabIcon(tenant)
	}

	return ""
}

// entranceOf is another text each time that somebody enters, and says nothing about the session (EM-98).
func entranceOf(p *auth.Principal) string {
	sum := sha256.Sum256([]byte("core.entrance:" + p.SessionID))

	return hex.EncodeToString(sum[:6])
}

// themeOf returns the choice of whoever is signed in. Everyone else sees the light theme.
func themeOf(ctx context.Context) string {
	if principal, ok := auth.PrincipalFromContext(ctx); ok {
		return principal.Theme
	}

	return auth.Themes[0]
}

// brandOf returns the brand of the agency whose domain the request came to, or the neutral one.
func brandOf(ctx context.Context) branding.Brand {
	tenant, ok := tenancy.FromContext(ctx)
	if !ok {
		return branding.Brand{}
	}

	return branding.Parse(tenant.BrandingJSON)
}

// pageVersion makes the browser reload the page when the code, the texts, or the
// language change, because it loads each of them only once.
func pageVersion(r *web.Request) string {
	assets, _ := vite.From(r).ManifestHash()

	return assets + translations.URL(r.Context())
}
