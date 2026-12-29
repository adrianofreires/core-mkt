package middleware

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// Entry has the pages through which someone gets in: the team by one, and the contacts of the clients by the other. Each
// has its own cookie, so that a browser may hold both (EM-89).
type Entry struct {
	As sdk.ActorType
	// Home is the first page inside, and Account where people take care of what is theirs.
	Home, Account string
	SignIn        string
	// SecondFactor asks for the code, Setup sets it up, and TwoFactor has its state.
	SecondFactor, Setup, TwoFactor, RecoveryCodes string
	Forgot, Reset, Invitation                     string
	// Intended names the page, in the framework's session, that a visitor asked for before signing in.
	Intended string
}

// TeamEntry and PortalEntry are the two of them.
var (
	TeamEntry = Entry{
		As: sdk.ActorAgencyMember, Home: "/app", Account: "/app/account/profile",
		SignIn: SignInPath, SecondFactor: SecondFactorPath, Setup: SecondFactorPath + "/setup",
		TwoFactor: "/app/two-factor", RecoveryCodes: "/app/two-factor/recovery-codes",
		Forgot: "/auth/agency/forgot-password", Reset: mails.ResetPasswordPath, Invitation: mails.InvitationPath, Intended: IntendedKey,
	}
	PortalEntry = Entry{
		As: sdk.ActorClientUser, Home: portal.Path, Account: portal.Path + "/account",
		SignIn: "/auth/portal/login", SecondFactor: "/auth/portal/two-factor", Setup: "/auth/portal/two-factor/setup",
		TwoFactor: portal.Path + "/two-factor", RecoveryCodes: portal.Path + "/two-factor/recovery-codes",
		Forgot: "/auth/portal/forgot-password", Reset: mails.PortalResetPath, Invitation: mails.PortalInvitationPath, Intended: "core.portal_intended",
	}
)

// EntryOf returns the entry that an address belongs to.
func EntryOf(r *web.Request) Entry {
	if inPortal(r) {
		return PortalEntry
	}

	return TeamEntry
}

func inPortal(r *web.Request) bool { return tenancy.ClassifyRoute(r.URL.Path) == tenancy.SurfacePortal }

// CookieOf returns the name of the cookie with the session of an address.
func CookieOf(r *web.Request) string {
	if inPortal(r) {
		return auth.PortalCookieName(r.IsSecure())
	}

	return auth.SessionCookieName(r.IsSecure())
}

// RequirePortal answers 404 for all of the portal while the server keeps it closed.
type RequirePortal struct{}

func (RequirePortal) Handle(r *web.Request, next web.Next) *web.Response {
	if !services.From(r.Context()).Portal.Exists() {
		return web.Abort(http.StatusNotFound)
	}

	return next(r)
}

// ReadOnlyPreview keeps whoever sees the portal as a client from changing anything there.
func ReadOnlyPreview(exit string) web.Middleware {
	return web.WrapMiddleware(auth.PreviewReadOnlyMiddleware(auth.PreviewReadOnlyConfig{AllowedPostPaths: []string{exit}}))
}

// PortalRoot returns the address of the portal of the agency of a request, such as https://clients.example.com.
func PortalRoot(r *web.Request) (string, error) {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return "", err
	}

	return portal.Address(r.Context(), db.From(r).Pool(), tenant.TenantID, r.Root())
}
