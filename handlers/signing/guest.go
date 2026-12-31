// Package signing has the pages of who signs a document in the system: by a link of their own, without an account, or for the
// agency, signed in (EM-111).
package signing

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has who signs by a link. The link is the only thing that says who they are, so every page asks the store about it
// again, and says as little as it can when it does not work.

const (
	tokenKey  = "core.sign_link"   // The token, in the encrypted session of the browser.
	provedKey = "core.sign_proved" // The link whose code the browser had, for an agency that asks for it before the document.
)

// Tries are counted per network. The link itself counts its codes, and how often somebody gets one wrong.
var (
	perNetwork     = rate.PerMinute(30)
	perCodeNetwork = rate.PerHour(30)
	perVisits      = rate.PerMinute(240)
)

// words are the ends of the addresses to those of the store. Each one is a route of its own, because the pages of the pieces
// have addresses of the same form.
func (s side) words() map[string]func(r *web.Request) *web.Response {
	all := map[string]func(r *web.Request) *web.Response{}
	for word, kind := range map[string]string{"signatures": sdk.SignPerson, "asks": sdk.SignAsk, "refusals": sdk.SignRefuse, "talks": ""} {
		all[word] = func(r *web.Request) *web.Response { return s.say(r, kind) }
	}

	return all
}

// side is how somebody reaches their document: by the link, or signed in to the portal (EM-113). Everything after it is the same.
type side struct {
	came func(r *web.Request) (signings.Came, error)
	// home is the page of the document, and missing the answer for whoever may not use it anymore.
	home    func(r *web.Request) string
	missing func(r *web.Request) *web.Response
}

var byLink = side{
	came: func(r *web.Request) (signings.Came, error) {
		who, _, err := came(r)

		return who, err
	},
	home:    func(*web.Request) string { return signings.Path },
	missing: func(*web.Request) *web.Response { return web.Redirect(signings.Path) }, // The page says so.
}

func came(r *web.Request) (signings.Came, bool, error) {
	at, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return signings.Came{}, false, err
	}
	token, has := r.Session().Value[string](tokenKey)
	proved, _ := r.Session().Value[string](provedKey)

	return signings.Came{Tenant: at.TenantID, Token: token, Proved: proved, IP: r.IP(), Agent: r.UserAgent()}, has, nil
}

func quiet(res *web.Response) *web.Response {
	return res.WithHeader("Cache-Control", "no-store").WithHeader("X-Robots-Tag", "noindex, nofollow")
}

// Guest is the page of a link. It changes nothing, whoever opens it.
func Guest(r *web.Request) *web.Response {
	who, has, err := came(r)
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{"step": "again", "minutes": int(signings.CodeTTL.Minutes()), "max": signings.MaxWhy}
	if has {
		sees, err := records.Signings(r).Read(r.Context(), who)
		switch {
		case errors.Is(err, sdk.ErrNotFound):
			props["step"] = "dead"
		case err != nil:
			return web.Fail(err)
		default:
			props["step"], props["link"] = "", sees
		}
	}

	return quiet(page.Render(r, "GuestSign", "core.sign.page", props))
}

// Open keeps the token of a link for the pages after it.
func Open(r *web.Request) *web.Response {
	if refusal := throttle(r, "open", perNetwork); refusal != nil {
		return refusal
	}
	r.Session().Forget(provedKey)
	inertia.ClearHistory(r)

	return form.KeepToken(r, tokenKey, signings.Path)
}

func throttle(r *web.Request, what string, per rate.Limit) *web.Response {
	return form.Throttle(r, form.Limit{Key: form.Key("sign-"+what, r.IPNetwork()), Per: per})
}

// sendCode asks the worker for the e-mail with a code.
func (s side) sendCode(r *web.Request) *web.Response {
	who, err := s.came(r)
	if err != nil {
		return s.failed(r, err)
	}
	if refusal := throttle(r, "code", perCodeNetwork); refusal != nil {
		return refusal
	}
	link, err := records.Signings(r).AskCode(r.Context(), who)
	if errors.Is(err, guest.ErrTooManyCodes) {
		return form.RefuseField(r, "code", "core.guest.too_many_codes", nil)
	}
	if err != nil {
		return s.failed(r, err)
	}
	if _, err := queue.Dispatch(r, jobs.SendSignCode{TenantID: who.Tenant, Recipient: link}); err != nil {
		return web.Fail(err)
	}

	return web.Redirect(s.home(r))
}

func (s side) failed(r *web.Request, err error) *web.Response {
	if errors.Is(err, sdk.ErrNotFound) {
		return s.missing(r)
	}

	return records.Failure(r, err)
}

func trimmed(text *string) string {
	if text == nil {
		return ""
	}

	return strings.TrimSpace(*text)
}

// Prove opens the document with a code.
func Prove(r *web.Request) *web.Response {
	who, _, err := came(r)
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Code *string `json:"code"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	if refusal := throttle(r, "prove", perNetwork); refusal != nil {
		return refusal
	}
	link, err := records.Signings(r).Prove(r.Context(), who, trimmed(fields.Code))
	if err != nil {
		return byLink.failed(r, err)
	}
	r.Session().Put(provedKey, link)

	return web.Redirect(signings.Path)
}

// say keeps what the person signs, asks for, or refuses. Without a kind, it only writes to the agency.
func (s side) say(r *web.Request, kind string) *web.Response {
	who, err := s.came(r)
	if err != nil {
		return s.failed(r, err)
	}
	var fields struct {
		Name     *string `json:"name"`
		Document *string `json:"document"`
		Agrees   bool    `json:"agrees"`
		Code     *string `json:"code"`
		Why      *string `json:"why"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	if refusal := throttle(r, "say", perNetwork); refusal != nil {
		return refusal
	}
	if kind == "" {
		if err := records.Signings(r).Talk(r.Context(), who, trimmed(fields.Why)); err != nil {
			return s.failed(r, err)
		}

		return web.Redirect(s.home(r))
	}
	if err := records.Signings(r).Say(r.Context(), who, signings.Word{
		Kind: kind, Name: trimmed(fields.Name), Document: trimmed(fields.Document), Agrees: fields.Agrees, Code: trimmed(fields.Code), Why: trimmed(fields.Why),
	}); err != nil {
		return s.failed(r, err)
	}

	return web.Redirect(s.home(r))
}

// visit keeps that the document is on the screen. The page tells the person so.
func (s side) visit(r *web.Request) *web.Response {
	who, err := s.came(r)
	if err != nil {
		return s.failed(r, err)
	}
	var fields struct {
		Percent int `json:"percent"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	if refusal := throttle(r, "visit", perVisits); refusal != nil {
		return refusal
	}
	if err := records.Signings(r).Visit(r.Context(), who, fields.Percent); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// file downloads the PDF: what the person reads, or the copy with the signatures.
func (s side) file(r *web.Request) *web.Response {
	who, err := s.came(r)
	if err != nil {
		return s.failed(r, err)
	}
	name, file, err := records.Signings(r).File(r.Context(), who)
	if err != nil {
		return s.failed(r, err)
	}

	return quiet(web.Attachment(name, bytes.NewReader(file)))
}

// logo is that of the document.
func (s side) logo(r *web.Request) *web.Response {
	who, err := s.came(r)
	if err != nil {
		return s.failed(r, err)
	}
	drawn, err := records.Signings(r).Logo(r.Context(), who)
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return quiet(form.Image(drawn))
}

// The routes of who comes by a link.
var (
	SendCode = byLink.sendCode
	Words    = byLink.words()
	Visit    = byLink.visit
	File     = byLink.file
	Logo     = byLink.logo
)

// dot is an image of one transparent pixel.
var dot, _ = base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7")

// Image is what an e-mail loads. The answer is always the same, so that an address says nothing to who tries some.
func Image(r *web.Request) *web.Response {
	at, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if image := r.PathValue("image"); len(image) < 100 {
		if err := records.Signings(r).Seen(r.Context(), at.TenantID, image); err != nil {
			return web.Fail(err)
		}
	}

	return quiet(web.Attachment("i.gif", bytes.NewReader(dot)).WithHeader("Content-Disposition", "inline").WithHeader("Content-Type", "image/gif"))
}
