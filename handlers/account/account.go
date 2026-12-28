// Package account has the page where people change their own profile.
package account

import (
	"context"
	"database/sql"
	"errors"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/passwords"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/staff"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Path is where people find what is theirs. ProfilePath is their profile, and AppearancePath the theme.
const (
	Path           = "/app/account"
	ProfilePath    = Path + "/profile"
	AppearancePath = Path + "/appearance"
)

const maxNameLength = 80

// Index lists what each person has of their own, for phones. A larger screen goes on to the profile.
func Index(r *web.Request) *web.Response {
	return page.Render(r, "AccountMenu", "core.account.title", nil)
}

// Show has the form of the profile.
func Show(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	own, err := staff.NewStore(db.From(r).Pool()).Own(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "Account", "core.account.title", inertia.Props{
		"own": own, "limits": form.ProfileLimits(),
		"profile": auth.Profile{Name: principal.FullName, Locale: principal.Locale, TimeZone: principal.Timezone},
		"locales": i18n.Core().Locales(), "maxNameLength": maxNameLength, "mailAvailable": mails.Configured(config.From(r)),
	})
}

// Update changes the profile.
func Update(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		auth.Profile
		Own form.Profile `json:"own"`
	}
	if err := r.ValidateInto(&fields, rule.Field(&fields.Name, rule.Required, rule.Max(maxNameLength))); err != nil {
		return web.Fail(err)
	}
	params, err := fields.Own.Params()
	if err == nil {
		err = auth.NewSessionStore(db.From(r).Pool()).SaveProfile(r, principal, fields.Profile, r.IP(), func(ctx context.Context, tx *sql.Tx) error {
			return staff.Save(ctx, tx, principal, principal.MembershipID, params, r.IP())
		})
	}
	if errors.Is(err, picture.ErrInvalid) {
		return form.RefusePhoto(r)
	}
	if field, ok := errors.AsType[*sdk.FieldError](err); ok {
		return form.RefuseField(r, field.Field, field.Key, field.Values)
	}
	if err != nil {
		return web.Fail(err)
	}

	return form.Done(r, ProfilePath, "core.account.saved", nil)
}

// Appearance has the themes. Every page already knows the choice of the person.
func Appearance(r *web.Request) *web.Response {
	return page.Render(r, "Appearance", "core.appearance.title", nil)
}

// SaveAppearance changes the theme at once, so the page needs no message about it.
func SaveAppearance(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Theme string `json:"theme"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	err = auth.NewSessionStore(db.From(r).Pool()).SaveTheme(r.Context(), principal, fields.Theme, r.IP())
	if field, ok := errors.AsType[*sdk.FieldError](err); ok {
		return form.RefuseField(r, field.Field, field.Key, field.Values)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Back()
}

// SendPassword sends the person the link that changes their password, so that a computer left open is not
// enough to change it.
func SendPassword(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return passwords.SendTo(r, principal.Email, ProfilePath, "core.account.password_sent")
}
