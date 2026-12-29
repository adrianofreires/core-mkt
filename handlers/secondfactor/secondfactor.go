// Package secondfactor asks the team, and the contacts of the clients, for a second factor, sets it up, and confirms the identity of a
// person before a sensitive action (EM-50).
package secondfactor

import (
	"errors"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/internal/core/twofactor"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/services"
)

const (
	// secretKey names, in the encrypted session of the browser, the key that waits for its first code.
	secretKey = "core.second_factor_setup"
	// codesKey names the recovery codes that the next page shows.
	codesKey = "core.recovery_codes"
)

// A code has six digits, so attempts are few. Only whoever knows the password spends them.
var (
	perMinute = rate.PerMinute(5)
	perDay    = rate.PerDay(50)
)

// Show asks for the code of someone who has just typed the password.
func Show(r *web.Request) *web.Response {
	pending, ok := auth.PendingPrincipalFromContext(r.Context())
	switch {
	case !ok:
		return web.Redirect(middleware.EntryOf(r).Home)
	case !pending.HasSecondFactor:
		return web.Redirect(middleware.EntryOf(r).Setup)
	}

	return page.Render(r, "TwoFactorChallenge", "core.two_factor.title").WithHeader("Cache-Control", "no-store")
}

// Store checks the code and lets the person in.
func Store(r *web.Request) *web.Response {
	pending, ok := auth.PendingPrincipalFromContext(r.Context())
	if !ok || !pending.HasSecondFactor {
		return web.Redirect(middleware.EntryOf(r).SecondFactor)
	}
	if refusal := verify(r, pending); refusal != nil {
		return refusal
	}

	return web.Redirect(next(r))
}

// Setup shows the QR code. Someone who must have a second factor arrives here from the sign-in, and
// everyone else from [Start].
func Setup(r *web.Request) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	person, required := auth.PendingPrincipalFromContext(r.Context())
	if required && person.HasSecondFactor {
		return web.Redirect(middleware.EntryOf(r).SecondFactor)
	}
	if !required {
		var ok bool
		if person, ok = auth.PrincipalFromContext(r.Context()); !ok {
			return web.Redirect(middleware.EntryOf(r).SignIn)
		}
	}

	secret, ok := waitingSecret(r, person)
	if !ok {
		if !required {
			return web.Redirect(middleware.EntryOf(r).TwoFactor)
		}
		secret = newSecret(r, person)
	}
	uri := twofactor.URI(secret, tenant.DisplayName, person.Email)
	size, path, err := qrCode(uri)
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "TwoFactorSetup", "core.two_factor.title", inertia.Props{
		"required": required, "secret": secret, "uri": uri, "qr": map[string]any{"size": size, "path": path},
	}).WithHeader("Cache-Control", "no-store")
}

// Enable turns the second factor on with the first code of the app.
func Enable(r *web.Request) *web.Response {
	person, required := auth.PendingPrincipalFromContext(r.Context())
	if !required {
		var ok bool
		if person, ok = auth.PrincipalFromContext(r.Context()); !ok {
			return web.Redirect(middleware.EntryOf(r).SignIn)
		}
	}
	secret, ok := waitingSecret(r, person)
	if !ok || (required && person.HasSecondFactor) {
		return web.Redirect(middleware.EntryOf(r).Setup)
	}
	code, refusal := typed(r, "code")
	if refusal != nil {
		return refusal
	}
	if refusal := throttle(r, person); refusal != nil {
		return refusal
	}

	codes, err := store(r).Enable(r, person, secret, code, r.IP())
	switch {
	case errors.Is(err, twofactor.ErrWrongCode):
		return form.RefuseField(r, "code", "core.two_factor.wrong_code", nil)
	case errors.Is(err, auth.ErrStepUpRequired) && required:
		return form.Done(r, middleware.EntryOf(r).SignIn, "core.two_factor.setup_expired_sign_in", nil)
	case errors.Is(err, auth.ErrStepUpRequired):
		message, err := form.Text(r, "core.two_factor.setup_expired", nil)
		if err != nil {
			return web.Fail(err)
		}

		return web.Redirect(middleware.EntryOf(r).TwoFactor).WithError("form", message)
	case err != nil:
		return web.Fail(err)
	}
	forgive(r, person)
	r.Session().Forget(secretKey)
	jobs.Warn(r, jobs.SendAccountWarning{TenantID: person.TenantID, Person: person.UserID, What: mails.SecondFactorOn})

	return web.Redirect(middleware.EntryOf(r).RecoveryCodes).With(codesKey, codes)
}

// Index shows the state of the person's own second factor.
func Index(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	left := 0
	if principal.HasSecondFactor {
		if left, err = store(r).RecoveryCodesLeft(r, principal); err != nil {
			return web.Fail(err)
		}
	}

	return page.Render(r, "TwoFactor", "core.two_factor.title", inertia.Props{
		"enabled": principal.HasSecondFactor, "required": principal.RequiresSecondFactor, "recoveryCodesLeft": left,
	})
}

// Start begins a new setup, which replaces the current second factor only when it ends.
func Start(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	newSecret(r, principal)

	return web.Redirect(middleware.EntryOf(r).Setup)
}

// Destroy turns the second factor off.
func Destroy(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	err = store(r).Disable(r, principal, r.IP())
	if errors.Is(err, twofactor.ErrRequired) {
		return form.Refuse(r, "core.two_factor.required", nil)
	}
	if err != nil && !errors.Is(err, twofactor.ErrNotSet) {
		return web.Fail(err)
	}
	if err == nil {
		jobs.Warn(r, jobs.SendAccountWarning{TenantID: principal.TenantID, Person: principal.UserID, What: mails.SecondFactorOff})
	}

	return form.Done(r, middleware.EntryOf(r).TwoFactor, "core.two_factor.disabled", nil)
}

// RecoveryCodes shows new recovery codes, only once.
func RecoveryCodes(r *web.Request) *web.Response {
	codes, ok := r.Session().Value[[]string](codesKey)
	if !ok {
		return web.Redirect(middleware.EntryOf(r).TwoFactor)
	}

	return page.Render(r, "RecoveryCodes", "core.two_factor.recovery_codes", inertia.Props{"codes": codes, "next": next(r)})
}

// RenewRecoveryCodes replaces the recovery codes.
func RenewRecoveryCodes(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	codes, err := store(r).RenewRecoveryCodes(r, principal, r.IP())
	if errors.Is(err, twofactor.ErrNotSet) {
		return web.Redirect(middleware.EntryOf(r).TwoFactor)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(middleware.EntryOf(r).RecoveryCodes).With(codesKey, codes)
}

func store(r *web.Request) *twofactor.Store {
	return twofactor.NewStore(db.From(r).Pool(), services.From(r).VaultKeys)
}

// next is the page that the person asked for before signing in.
func next(r *web.Request) string {
	entry := middleware.EntryOf(r)
	if intended, ok := r.Session().Pull[string](entry.Intended); ok {
		return intended
	}

	return entry.Home
}

// newSecret keeps a key for the session of this person alone: whoever uses the same browser next must
// not set up a key that someone else saw.
func newSecret(r *web.Request, p *auth.Principal) string {
	secret := twofactor.NewSecret()
	r.Session().Put(secretKey, p.SessionID+" "+secret)

	return secret
}

func waitingSecret(r *web.Request, p *auth.Principal) (string, bool) {
	value, _ := r.Session().Value[string](secretKey)

	return strings.CutPrefix(value, p.SessionID+" ")
}

// typed returns a short text field of the form.
func typed(r *web.Request, field string) (string, *web.Response) {
	var fields struct {
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	value, limit := &fields.Code, 50
	if field == "password" {
		value, limit = &fields.Password, auth.MaxPasswordBytes
	}
	if err := r.ValidateInto(&fields, rule.Field(value, rule.Required, rule.Max(limit))); err != nil {
		return "", web.Fail(err)
	}

	return *value, nil
}

func attempts(p *auth.Principal) string { return form.Key("identity", p.TenantID, p.UserID) }

func throttle(r *web.Request, p *auth.Principal) *web.Response {
	return form.Throttle(r,
		form.Limit{Key: attempts(p), Per: perMinute},
		form.Limit{Key: form.Key(attempts(p), "day"), Per: perDay},
	)
}

// forgive forgets the attempts of someone who proved who they are.
func forgive(r *web.Request, p *auth.Principal) {
	for _, key := range []string{attempts(p), form.Key(attempts(p), "day")} {
		if err := rate.Clear(r, key); err != nil {
			r.Report(err)
		}
	}
}

// verify checks the code of the form. It returns the refusal, or nil to go on.
func verify(r *web.Request, p *auth.Principal) *web.Response {
	code, refusal := typed(r, "code")
	if refusal != nil {
		return refusal
	}
	if refusal := throttle(r, p); refusal != nil {
		return refusal
	}
	err := store(r).Verify(r, p, code, r.IP())
	if errors.Is(err, twofactor.ErrWrongCode) {
		return form.RefuseField(r, "code", "core.two_factor.wrong_code", nil)
	}
	if err != nil {
		return web.Fail(err)
	}
	forgive(r, p)

	return nil
}
