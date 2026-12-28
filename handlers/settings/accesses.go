package settings

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// Accesses has the passwords that someone who left still knows, and who saw each one. While the server keeps the vault
// off, it says why.
func Accesses(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	all := services.From(r.Context())
	props := inertia.Props{"on": all.ClientVault}
	if all.ClientVault {
		query := r.URL.Query()
		filter := accesses.Filter{Client: query.Get("client"), User: query.Get("person"), After: query.Get("after"), Limit: accesses.Shown}
		who := modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}
		if err := all.Modules.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) error {
			store := accesses.In(tx, all.Modules, nil)
			exposed, err := store.Exposed(ctx)
			if err != nil {
				return err
			}
			lines, more, err := store.Record(ctx, filter)
			if err != nil {
				return err
			}
			people, clients, err := store.Choices(ctx)
			props["exposed"], props["lines"], props["more"], props["people"], props["clients"] = exposed, lines, more, people, clients
			props["filter"] = map[string]string{"person": filter.User, "client": filter.Client, "after": filter.After}

			return err
		}); err != nil {
			return records.Failure(r, err)
		}
	}

	return page.Settings(r, "SettingsAccesses", "core.settings.accesses", props)
}
