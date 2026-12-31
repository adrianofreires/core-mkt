package portal

import (
	"errors"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has how a contact without an account gets in: the agency gives them a link, and a code goes to their e-mail
// (EM-91). Until the code is right, the page says only the name of the agency, so that neither a program that opens links nor
// whoever received it by mistake learns anything.

// GuestPath is where the links go, with the token after the #, which browsers never send to a server.
const GuestPath = "/g"

const (
	linkKey = "core.guest_link" // The token, in the encrypted session of the browser.
	sentKey = "core.guest_code" // The link whose code is on its way.
)

// Tries are counted per network. The link itself counts its codes, and how often somebody gets one wrong.
var (
	perLinkNetwork = rate.PerMinute(20)
	perCodeNetwork = rate.PerHour(30)
)

// The steps of the page.
const (
	stepAgain = "again" // The browser has no link.
	stepDead  = "dead"
	stepAsk   = "ask"
	stepCode  = "code"
	stepEnter = "enter" // The agency asks for no code.
)

func asked(r *web.Request) (tenant string, link guest.Asked, step string, err error) {
	at, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return "", link, "", err
	}
	token, ok := r.Session().Value[string](linkKey)
	if !ok {
		return at.TenantID, link, stepAgain, nil
	}
	link, err = middleware.GuestLinks(r).Find(r.Context(), at.TenantID, token)
	if errors.Is(err, guest.ErrGuestLinkNotFound) || err == nil && !services.From(r.Context()).Portal.Lets(link.Email) {
		return at.TenantID, guest.Asked{}, stepDead, nil
	}
	step = stepAsk
	if sent, _ := r.Session().Value[string](sentKey); sent == link.ID {
		step = stepCode
	}
	if err == nil && !link.Code {
		step = stepEnter
	}

	return at.TenantID, link, step, err
}

// address is the page of what a link opens, or empty when the module is off.
func (d door) address(module, kind, record string) string {
	for _, res := range registry(d.Request).Resources() {
		if res.Module == module && res.Kind == kind && res.Review != nil && res.Review.Client != nil {
			return GuestPath + "/" + res.Review.Client.Path + "/" + record
		}
	}

	return ""
}

type door struct{ *web.Request }

// Link is the first page of a link. It changes nothing, whoever opens it.
func Link(r *web.Request) *web.Response {
	tenant, link, step, err := asked(r)
	if err != nil {
		return web.Fail(err)
	}
	// Whoever is already in does not need another code, also for another link of theirs.
	if in, ok := guest.InsideOf(r.Context()); ok {
		to := in.Module + "/" + in.Kind + "/" + in.Record
		if step == stepAsk || step == stepCode || step == stepEnter {
			if link.Contact != in.ContactID || link.Client != in.PartyID {
				to = ""
			} else {
				in.Module, in.Kind, in.Record = link.Module, link.Kind, link.Record
			}
		}
		if at := (door{r}).address(in.Module, in.Kind, in.Record); to != "" && at != "" {
			return web.Redirect(at)
		}
	}

	// Whoever has a link that stopped may ask for another one.
	settings, err := store(r).Settings(r, tenant)
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "GuestLink", "core.guest.title", inertia.Props{
		"step": step, "hint": link.Hint, "email": settings.Email, "minutes": int(guest.CodeTTL.Minutes()), "mail": mails.Configured(config.From(r)),
	}).WithHeader("Cache-Control", "no-store").WithHeader("X-Robots-Tag", "noindex, nofollow")
}

// OpenLink keeps the token of a link for the pages after it.
func OpenLink(r *web.Request) *web.Response {
	if refusal := form.Throttle(r, form.Limit{Key: form.Key("guest-link", r.IPNetwork()), Per: perLinkNetwork}); refusal != nil {
		return refusal
	}
	r.Session().Forget(sentKey)

	return form.KeepToken(r, linkKey, GuestPath)
}

// SendCode asks the worker for the e-mail with the code.
func SendCode(r *web.Request) *web.Response {
	tenant, link, step, err := asked(r)
	if err != nil {
		return web.Fail(err)
	}
	if step != stepAsk && step != stepCode {
		return web.Redirect(GuestPath)
	}
	if !mails.Configured(config.From(r)) {
		return form.RefuseField(r, "code", "core.auth.mail_unavailable", nil)
	}
	if refusal := form.Throttle(r, form.Limit{Key: form.Key("guest-code", r.IPNetwork()), Per: perCodeNetwork}); refusal != nil {
		return refusal
	}
	err = middleware.GuestLinks(r).Ask(r.Context(), tenant, link.ID)
	if errors.Is(err, guest.ErrTooManyCodes) {
		return form.RefuseField(r, "code", "core.guest.too_many_codes", nil)
	}
	if err != nil {
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, jobs.SendApprovalCode{TenantID: tenant, LinkID: link.ID}); err != nil {
		return web.Fail(err)
	}
	r.Session().Put(sentKey, link.ID)
	if step == stepAsk {
		return web.Redirect(GuestPath)
	}

	return form.Done(r, GuestPath, "core.guest.sent_again", nil)
}

// EnterLink opens the session of who has the code.
func EnterLink(r *web.Request) *web.Response {
	_, _, step, err := asked(r)
	if err != nil {
		return web.Fail(err)
	}
	if step != stepAsk && step != stepCode && step != stepEnter {
		return web.Redirect(GuestPath)
	}
	var fields struct {
		Code *string `json:"code"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	if refusal := form.Throttle(r, form.Limit{Key: form.Key("guest-enter", r.IPNetwork()), Per: perLinkNetwork}); refusal != nil {
		return refusal
	}
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	token, _ := r.Session().Value[string](linkKey)
	entered, err := middleware.GuestLinks(r).ConfirmEntry(r.Context(), guest.ConfirmEntryRequest{
		TenantID: tenant.TenantID, Hostname: tenant.Hostname, RawToken: token, OTPCode: plain(fields.Code), IPAddress: r.IP(), UserAgent: r.UserAgent(), SessionTTL: guest.ContactSessionTTL,
	})
	switch {
	case errors.Is(err, guest.ErrOTPRequired), errors.Is(err, guest.ErrOTPInvalid):
		return form.RefuseField(r, "code", "core.guest.wrong_code", nil)
	case errors.Is(err, guest.ErrOTPLocked):
		return form.RefuseField(r, "code", "core.guest.locked", nil)
	case errors.Is(err, guest.ErrGuestLinkNotFound), errors.Is(err, guest.ErrGuestPolicyDisabled):
		return web.Redirect(GuestPath)
	case err != nil:
		return web.Fail(err)
	}
	r.Session().Forget(sentKey)
	inertia.ClearHistory(r)
	p := entered.Principal
	at := (door{r}).address(p.ModuleID, p.ResourceType, p.ResourceID)
	if at == "" {
		at = GuestPath
	}

	return web.Redirect(at).WithCookie(middleware.GuestCookie(r, entered.RawSessionToken, p.ExpiresAt))
}

// LeaveLink ends the session of the browser.
func LeaveLink(r *web.Request) *web.Response {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if token := middleware.GuestToken(r); token != "" {
		if err := middleware.GuestLinks(r).Leave(r.Context(), tenant.TenantID, token); err != nil {
			return web.Fail(err)
		}
	}
	r.Session().Forget(linkKey)
	inertia.ClearHistory(r)

	return web.Redirect(GuestPath).WithCookie(middleware.GuestCookie(r, "", time.Time{}))
}

// ByLink is the page of a record, for who came by a link.
func ByLink(r *web.Request) *web.Response {
	res, id := answered(r)
	if res == nil {
		return Missing(r)
	}

	return approval(r, res, id)
}

// RequireCode sends whoever has no session of a link to its first page. Nothing else stays in a shared browser.
type RequireCode struct{}

func (RequireCode) Handle(r *web.Request, next web.Next) *web.Response {
	in, ok := guest.InsideOf(r.Context())
	if !ok || !in.SeesArea(auth.AreaApprovals) {
		return web.Redirect(GuestPath)
	}
	res := next(r)
	if res.Header.Get("Cache-Control") != "" {
		return res
	}

	return res.WithHeader("Cache-Control", "no-store").WithHeader("X-Robots-Tag", "noindex, nofollow")
}

// GuestShared is what the pages of a link need beyond the name and the logo of the agency.
func GuestShared(r *web.Request) map[string]any {
	in, ok := guest.InsideOf(r.Context())
	if !ok {
		return nil
	}

	return map[string]any{"name": in.FullName, "until": in.Until.UTC().Format(time.RFC3339)}
}
