// Package settings has the pages about the whole agency: its details, its brand, its tags, and its holidays.
package settings

import (
	"errors"
	"io"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/branding"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/settings"
	"github.com/adrianofreires/core-mkt/internal/core/tags"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

const maxAgencyName = 80

// Index lists the sections, for phones. A large screen has the list beside every section, so there the page
// opens the first one.
func Index(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if len(page.Sections(services.From(r.Context()).Modules, principal)) == 0 {
		return web.Abort(http.StatusNotFound)
	}

	return page.Settings(r, "Settings", "core.settings.title")
}

// Agency has the form with the details of the agency.
func Agency(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	agency, err := store(r).Agency(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	uses, err := services.From(r.Context()).Modules.CurrenciesUsed(r.Context(), db.From(r).Pool(), whoIn(r, principal), principal.HasPermission(hours.Values))
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsAgency", "core.settings.agency", inertia.Props{
		"details": agency, "countries": clients.Countries, "currencies": settings.Currencies, "locales": i18n.Core().Locales(), "maxNameLength": maxAgencyName,
		"longDays": []int{settings.ShortestLongDay, settings.LongestLongDay}, "uses": uses, "maxCurrencies": currencies.MaxOthers,
	})
}

// SaveAgency changes the details of the agency.
func SaveAgency(r *web.Request) *web.Response {
	var fields settings.Agency
	if err := r.ValidateInto(&fields, rule.Field(&fields.Name, rule.Required, rule.Max(maxAgencyName))); err != nil {
		return web.Fail(err)
	}

	return change(r, page.AgencyPath, "core.settings.agency_saved", nil, func(p *auth.Principal) error {
		return store(r).SaveAgency(r, p, fields, r.IP())
	})
}

// Brand has the form with the color and the symbol of the agency.
func Brand(r *web.Request) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	brand := branding.Parse(tenant.BrandingJSON)

	return page.Settings(r, "SettingsBrand", "core.settings.brand", inertia.Props{
		"color": brand.Color, "color2": brand.Color2, "brandStyle": brand.CSS(), "maxMegabytes": picture.MaxBytes >> 20,
	})
}

// SaveBrand changes the brand of the agency.
func SaveBrand(r *web.Request) *web.Response {
	var fields struct {
		Color      string      `json:"color"`
		Color2     string      `json:"color2"`
		Logo       *web.Upload `json:"logo"`
		RemoveLogo bool        `json:"removeLogo"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	invalid := func() *web.Response {
		return form.RefuseField(r, "logo", "core.brand.logo_invalid", map[string]any{"max": picture.MaxBytes >> 20})
	}
	var file io.Reader
	if fields.Logo != nil {
		if fields.Logo.Size > picture.MaxBytes {
			return invalid()
		}
		opened, err := fields.Logo.Open()
		if err != nil {
			return web.Fail(err)
		}
		defer opened.Close()
		file = opened
	}

	return change(r, page.BrandPath, "core.brand.saved", invalid, func(p *auth.Principal) error {
		return store(r).SaveBrand(r, p, settings.BrandChange{Color: fields.Color, Color2: fields.Color2, Logo: file, RemoveLogo: fields.RemoveLogo}, r.IP())
	})
}

// Logo serves the symbol of the agency to anyone, because the sign-in page shows it.
func Logo(r *web.Request) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	drawn, err := store(r).Logo(r, tenant.TenantID, r.PathValue("checksum"))
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return form.Image(drawn)
}

// Tags lists the tags of the agency.
func Tags(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	all, err := tags.NewStore(db.From(r).Pool()).List(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsTags", "core.settings.tags", inertia.Props{
		"tags": append([]tags.Used{}, all...), "suggested": tags.Suggested, "maxNameLength": sdk.MaxTagName,
	})
}

// StoreTag creates a tag.
func StoreTag(r *web.Request) *web.Response {
	return saveTag(r, "core.tags.created", func(store *tags.Store, p *auth.Principal, change tags.Change) error {
		return store.Create(r, p, change, r.IP())
	})
}

// UpdateTag renames or paints a tag.
func UpdateTag(r *web.Request) *web.Response {
	return saveTag(r, "core.tags.changed", func(store *tags.Store, p *auth.Principal, change tags.Change) error {
		return store.Update(r, p, r.PathValue("tag"), change, r.IP())
	})
}

// JoinTag makes a tag part of the one that already has the name.
func JoinTag(r *web.Request) *web.Response {
	return saveTag(r, "core.tags.changed", func(store *tags.Store, p *auth.Principal, change tags.Change) error {
		change.Join = true

		return store.Update(r, p, r.PathValue("tag"), change, r.IP())
	})
}

func saveTag(r *web.Request, done string, fn func(*tags.Store, *auth.Principal, tags.Change) error) *web.Response {
	var fields struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := r.ValidateInto(&fields, rule.Field(&fields.Name, rule.Required, rule.Max(sdk.MaxTagName))); err != nil {
		return web.Fail(err)
	}

	return change(r, page.TagsPath, done, nil, func(p *auth.Principal) error {
		return fn(tags.NewStore(db.From(r).Pool()), p, tags.Change{Name: fields.Name, Color: fields.Color})
	})
}

// DestroyTag takes a tag away from every record.
func DestroyTag(r *web.Request) *web.Response {
	return change(r, page.TagsPath, "core.tags.deleted", nil, func(p *auth.Principal) error {
		return tags.NewStore(db.From(r).Pool()).Delete(r, p, r.PathValue("tag"), r.IP())
	})
}

// change runs fn and goes back to the page with the message done.
func change(r *web.Request, path, done string, invalid func() *web.Response, fn func(*auth.Principal) error) *web.Response {
	refused := false
	failed := try(r, func(p *auth.Principal) error {
		err := fn(p)
		refused = errors.Is(err, picture.ErrInvalid)

		return err
	})
	switch {
	case refused:
		return invalid()
	case failed != nil:
		return failed
	}

	return form.Done(r, path, done, nil)
}

// try runs fn, and returns what to answer when it fails, or nil.
func try(r *web.Request, fn func(*auth.Principal) error) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	err = fn(principal)
	field, wrong := errors.AsType[*sdk.FieldError](err)
	switch {
	case wrong:
		return form.RefuseField(r, field.Field, field.Key, field.Values)
	case errors.Is(err, auth.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, auth.ErrForbidden):
		return web.Abort(http.StatusForbidden)
	case err != nil:
		return records.Failure(r, err)
	}

	return nil
}

func store(r *web.Request) *settings.Store { return settings.NewStore(db.From(r).Pool()) }
