package settings

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/workdays"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Holidays lists the days on which the agency does not work.
func Holidays(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	all, week, err := workdays.NewStore(db.From(r).Pool()).List(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsHolidays", "core.settings.holidays", inertia.Props{
		"holidays": append([]workdays.Holiday{}, all...), "week": week, "maxNameLength": workdays.MaxName,
	})
}

// StoreHoliday adds a holiday.
func StoreHoliday(r *web.Request) *web.Response {
	return saveHoliday(r, "core.holidays.created", func(store *workdays.Store, p *auth.Principal, holiday sdk.Holiday) error {
		return store.Create(r, p, holiday, r.IP())
	})
}

// UpdateHoliday changes a holiday.
func UpdateHoliday(r *web.Request) *web.Response {
	return saveHoliday(r, "core.holidays.changed", func(store *workdays.Store, p *auth.Principal, holiday sdk.Holiday) error {
		return store.Update(r, p, r.PathValue("holiday"), holiday, r.IP())
	})
}

func saveHoliday(r *web.Request, done string, fn func(*workdays.Store, *auth.Principal, sdk.Holiday) error) *web.Response {
	var fields struct {
		Name   string  `json:"name"`
		From   *string `json:"from"` // The framework turns an empty text into null.
		To     *string `json:"to"`
		Yearly bool    `json:"yearly"`
	}
	if err := r.ValidateInto(&fields, rule.Field(&fields.Name, rule.Required, rule.Max(workdays.MaxName))); err != nil {
		return web.Fail(err)
	}
	holiday := sdk.Holiday{Name: fields.Name, Yearly: fields.Yearly}
	if fields.From != nil {
		holiday.From = *fields.From
	}
	if fields.To != nil {
		holiday.To = *fields.To
	}

	return change(r, page.HolidaysPath, done, nil, func(p *auth.Principal) error {
		return fn(workdays.NewStore(db.From(r).Pool()), p, holiday)
	})
}

// DestroyHoliday takes a holiday away: its days have work again.
func DestroyHoliday(r *web.Request) *web.Response {
	if !sdk.IsID(r.PathValue("holiday")) {
		return web.Abort(http.StatusNotFound)
	}

	return change(r, page.HolidaysPath, "core.holidays.deleted", nil, func(p *auth.Principal) error {
		return workdays.NewStore(db.From(r).Pool()).Delete(r, p, r.PathValue("holiday"), r.IP())
	})
}
