package team

import (
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

func hoursOf(r *web.Request, p *auth.Principal) (*hours.Store, modules.Who) {
	return &hours.Store{DB: db.From(r).Pool(), Reg: services.From(r.Context()).Modules},
		modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}
}

func addTerms(r *web.Request, p *auth.Principal, members []member) error {
	ids := make([]string, len(members))
	for i, one := range members {
		ids[i] = one.ID
	}
	store, who := hoursOf(r, p)
	terms, err := store.Profiles(r.Context(), who, ids)
	for i := range members {
		one := terms[members[i].ID]
		members[i].Week = one.Week
		if p.HasPermission(hours.Values) {
			members[i].Rate = &one.Rate
		}
	}

	return err
}

// Profile shows someone of the team: their access, their week, and what the agency charges for their hour.
func Profile(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	person, err := store(r).TeamMember(r, principal, r.PathValue("member"))
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	shown, err := present(r, person)
	if err != nil {
		return web.Fail(err)
	}
	times, who := hoursOf(r, principal)
	profile, err := times.Profile(r.Context(), who, person.ID)
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "TeamProfile", "core.team.profile", inertia.Props{"member": shown, "profile": profile})
}

// SaveHours changes the week and the value of the hour of someone.
func SaveHours(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Week int64  `json:"week"`
		Rate *int64 `json:"rate"`
		Past bool   `json:"past"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	times, who := hoursOf(r, principal)
	err = times.SetProfile(r.Context(), who, r.PathValue("member"), fields.Week, fields.Rate, fields.Past)
	if refused, ok := errors.AsType[*hours.Refused](err); ok {
		return form.RefuseField(r, refused.Field, refused.Key, refused.Values)
	}
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	key := "core.team.profile_saved"
	if fields.Past {
		key = "core.team.profile_saved_past"
	}
	message, err := form.Text(r, key, nil)
	if err != nil {
		return web.Fail(err)
	}

	return web.Back().With("status", message)
}
