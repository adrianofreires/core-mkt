// Package portal has the pages of the Client Portal, for the contacts of the clients (EM-89). Whatever a page has comes from
// the session: no address says of which client it is, so that changing one finds nothing.
package portal

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/announcements"
	"github.com/adrianofreires/core-mkt/handlers/brand"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/passwords"
	"github.com/adrianofreires/core-mkt/handlers/push"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/handlers/sessions"
	"github.com/adrianofreires/core-mkt/handlers/signin"
	core "github.com/adrianofreires/core-mkt/internal/core/announcements"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// The addresses of the portal. Those to get in are in [middleware.PortalEntry].
const (
	Path        = portal.Path
	AccountPath = Path + "/account"
	PhotoPath   = Path + "/photo"
	SwitchPath  = Path + "/client"
	// ClientLogoPath is the logo of the client whose portal this is.
	ClientLogoPath = Path + "/logo"
	// LogoPath is the logo of the agency, also for whoever has not signed in.
	LogoPath = "/auth/portal/logo"
	SignOut  = "/auth/portal/logout"
	// EnterPath receives someone of the agency who sees the portal as a client, and ExitPath takes them back.
	EnterPath = "/auth/portal/enter"
	ExitPath  = "/auth/portal/preview/exit"
)

const maxNameLength = 80

func store(r *web.Request) *portal.Store {
	return &portal.Store{DB: db.From(r).Pool(), Door: services.From(r.Context()).Portal}
}

func sessionsOf(r *web.Request) *auth.SessionStore { return auth.NewSessionStore(db.From(r).Pool()) }

// Shared is what every page of the portal needs, and nothing of the agency beyond its name.
func Shared(r *web.Request, p *auth.Principal) (inertia.Props, error) {
	others, err := sessionsOf(r).OtherClients(r, p)
	if err != nil {
		return nil, err
	}

	menu, err := menuOf(r, p)
	if err != nil {
		return nil, err
	}

	who, err := whoOf(r)
	if err != nil {
		return nil, err
	}
	unread, err := hearing(r).Unread(r, who)
	if err != nil {
		return nil, err
	}
	mine, err := announcements.Mine(r)
	if err != nil {
		return nil, err
	}

	faces := clients.NewStore(db.From(r).Pool())
	photo, err := faces.OwnPhoto(r, p, PhotoPath)
	if err != nil {
		return nil, err
	}
	logo, err := faces.OwnLogo(r, p, ClientLogoPath)
	if err != nil {
		return nil, err
	}

	return inertia.Props{
		"user": map[string]any{
			"name": p.FullName, "photo": photo, "email": p.Email, "timeZone": p.Timezone, "theme": p.Theme, "hasSecondFactor": p.HasSecondFactor,
		},
		"portal": map[string]any{
			"client": p.ClientName, "logo": logo, "others": others, "areas": openAreas(r, p), "works": menu, "preview": p.IsPreview,
		},
		"unread":       unread,
		"announcement": core.StripOf(mine),
	}, nil
}

// Home is the first page.
func Home(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	settings, err := store(r).Settings(r, p.TenantID)
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{"welcome": settings.Welcome, "brand": nil}
	if props["works"], err = homeWorks(r); err != nil {
		return records.Failure(r, err)
	}
	if props["approvals"], err = approvalsAtHome(r); err != nil {
		return records.Failure(r, err)
	}
	if props["documents"], err = documentsAtHome(r, p); err != nil {
		return records.Failure(r, err)
	}
	if props["asks"], err = asksAtHome(r, p); err != nil {
		return records.Failure(r, err)
	}
	if props["announcements"], err = announcements.Mine(r); err != nil {
		return web.Fail(err)
	}
	if p.SeesArea(auth.AreaBrand) {
		if props["brand"], err = brand.Theirs(r); err != nil {
			return records.Failure(r, err)
		}
	}
	view, _ := props["brand"].(*brand.View)
	last, sources, err := lastFiles(r, view)
	if err != nil {
		return records.Failure(r, err)
	}
	props["files"] = map[string]any{"list": last, "sources": sources}

	return page.Render(r, "PortalHome", "core.nav.home", props)
}

// Brand is the brand of the client.
func Brand(r *web.Request) *web.Response {
	view, err := brand.Theirs(r)
	if errors.Is(err, sdk.ErrNotFound) {
		return Missing(r)
	}
	if err != nil {
		return records.Failure(r, err)
	}

	return page.Render(r, "PortalBrand", "core.client_brand.tab", inertia.Props{"brand": view})
}

// Missing says that there is no such page, and is the same for one that the person may not open.
func Missing(r *web.Request) *web.Response {
	return page.Render(r, "PortalMissing", "core.portal.missing").WithStatus(http.StatusNotFound)
}

// Account is what each person takes care of. Whoever previews does not see it.
func Account(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if p.IsPreview {
		return page.Render(r, "PortalAccount", "core.account.title", inertia.Props{"own": nil})
	}
	photo, err := clients.NewStore(db.From(r).Pool()).OwnPhoto(r, p, PhotoPath)
	if err != nil {
		return web.Fail(err)
	}
	devices, err := sessions.Of(r, p)
	if err != nil {
		return web.Fail(err)
	}

	choices, err := store(r).Own(r, p)
	if err != nil {
		return web.Fail(err)
	}
	browsers, err := push.Of(r, p)
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "PortalAccount", "core.account.title", inertia.Props{"own": map[string]any{
		"photo":   photo,
		"profile": auth.Profile{Name: p.FullName, Locale: p.Locale, TimeZone: p.Timezone},
		"locales": i18n.Core().Locales(), "maxNameLength": maxNameLength, "mailAvailable": mails.Configured(config.From(r)),
		"secondFactorRequired": p.RequiresSecondFactor, "devices": devices, "mails": choices, "push": browsers,
	}})
}

// SaveAccount changes the profile of the person.
func SaveAccount(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		auth.Profile
		Photo       string `json:"photo"`
		RemovePhoto bool   `json:"removePhoto"`
	}
	if err := r.ValidateInto(&fields, rule.Field(&fields.Name, rule.Required, rule.Max(maxNameLength))); err != nil {
		return web.Fail(err)
	}
	photo, err := form.PhotoOf(fields.Photo)
	if err == nil {
		err = sessionsOf(r).SaveProfile(r, p, fields.Profile, r.IP(), func(ctx context.Context, tx *sql.Tx) error {
			if len(photo) == 0 && !fields.RemovePhoto {
				return nil
			}

			return clients.SaveOwnPhoto(ctx, tx, p, photo, fields.RemovePhoto, r.IP())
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

	return form.Done(r, AccountPath, "core.account.saved", nil)
}

// SendPassword sends the person the link that changes their password.
func SendPassword(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return passwords.SendTo(r, p.Email, AccountPath, "core.account.password_sent")
}

// EndOthers signs the person out everywhere else.
func EndOthers(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if err := sessionsOf(r).EndOtherSessions(r, p); err != nil {
		return web.Fail(err)
	}

	return form.Done(r, AccountPath, "core.portal.others_ended", nil)
}

// Photo serves the photo of the person, to them.
func Photo(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	drawn, err := clients.NewStore(db.From(r).Pool()).OwnImage(r, p, r.PathValue("checksum"))

	return imageOr404(drawn, err)
}

// ClientLogo serves the logo of the client whose portal this is.
func ClientLogo(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	drawn, err := clients.NewStore(db.From(r).Pool()).OwnLogoImage(r, p, r.PathValue("checksum"))

	return imageOr404(drawn, err)
}

func imageOr404(drawn []byte, err error) *web.Response {
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return form.Image(drawn)
}

// Switch goes to another client of the same person, with another session.
func Switch(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Client string `json:"client"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return switchTo(r, p, fields.Client, Path)
}

func switchTo(r *web.Request, p *auth.Principal, client, path string) *web.Response {
	token, err := sessionsOf(r).SwitchClient(r, p, client, r.IP(), r.UserAgent())
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if errors.Is(err, auth.ErrSessionRevoked) {
		return web.Redirect(Path)
	}
	if err != nil {
		return web.Fail(err)
	}
	// The back button must not bring back pages of the other client.
	inertia.ClearHistory(r)

	return web.Redirect(path).WithCookie(signin.Cookie(r, token, time.Until(p.ExpiresAt)))
}

// Enter is where someone of the agency arrives, with a token that works once.
func Enter(r *web.Request) *web.Response {
	return page.Render(r, "PortalEnter", "core.portal.preview").WithHeader("Cache-Control", "no-store")
}

// OpenPreview changes the token for a session that only reads.
func OpenPreview(r *web.Request) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Token string `json:"token"`
	}
	if err := r.ValidateInto(&fields, rule.Field(&fields.Token, rule.Required, rule.Max(100))); err != nil {
		return web.Fail(err)
	}
	opened, err := auth.NewPreviewService(db.From(r).Pool(), sessionsOf(r)).RedeemHandoff(r, tenant.TenantID, tenant.Hostname, fields.Token, r.IP(), r.UserAgent())
	if errors.Is(err, auth.ErrHandoffInvalid) {
		return web.Redirect(EnterPath) // The page says that the link no longer works.
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.ClearHistory(r)

	return web.Redirect(opened.ReturnPath).WithCookie(signin.Cookie(r, opened.RawSessionToken, time.Until(opened.Session.ExpiresAt)))
}

// ExitPreview ends the session and goes back to the contacts of the client.
func ExitPreview(r *web.Request) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	address, err := portal.AgencyAddress(r.Context(), db.From(r).Pool(), tenant.TenantID, r.Root())
	if err != nil {
		return web.Fail(err)
	}
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		return inertia.Location(address + middleware.TeamEntry.Home) // It ended on its own.
	}
	if !p.IsPreview {
		return web.Abort(http.StatusNotFound)
	}
	if err := sessionsOf(r).EndSession(r, p, p.SessionID); err != nil && !errors.Is(err, auth.ErrNotFound) {
		return web.Fail(err)
	}
	inertia.ClearHistory(r)

	return inertia.Location(address + clients.Path + "/" + p.PartyID + "/contacts").WithCookie(signin.Cookie(r, "", -time.Second))
}

// Guarded keeps whoever previews out of what is only of the person: their photo, their devices, and their second factor.
type Guarded struct{}

func (Guarded) Handle(r *web.Request, next web.Next) *web.Response {
	if p, ok := auth.PrincipalFromContext(r.Context()); !ok || p.IsPreview {
		return Missing(r)
	}

	return next(r)
}
