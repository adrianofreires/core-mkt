package settings

import (
	"errors"
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/sdk"
)

// samples is how many tests someone may send to themselves.
var samples = rate.PerHour(30)

func letters(r *web.Request) *messages.Store { return messages.NewStore(db.From(r).Pool()) }

// Messages lists the e-mails of the agency.
func Messages(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	all, err := letters(r).List(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsMessages", "core.messages.all", inertia.Props{"templates": all, "locales": i18n.Core().Locales()})
}

// Message has the page of an e-mail, with its text in every language.
func Message(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	found, err := letters(r).Show(r, principal, r.PathValue("template"), tenant.DisplayName)
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsMessage", "core.messages.all", inertia.Props{
		"template": found, "sender": config.From(r).Mail.FromAddress, "maxSubject": messages.MaxSubject, "maxBody": messages.MaxBody,
		"available": mails.Configured(config.From(r)),
	})
}

type writtenText struct {
	Locale  string `json:"locale"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// readText checks a text, and answers at its field, such as body.pt-BR, when it cannot be used.
func readText(r *web.Request, template messages.Template, written writtenText) (messages.Text, *web.Response) {
	text, refusal := template.Read(written.Locale, messages.Text{Subject: written.Subject, Body: written.Body})
	if refusal != nil {
		return text, form.RefuseField(r, refusal.Field+"."+written.Locale, refusal.Key, refusal.Values)
	}

	return text, nil
}

func known(locale string) bool { return i18n.Core().Match(locale) == locale }

// SaveMessage keeps the texts of an e-mail that the person changed.
func SaveMessage(r *web.Request) *web.Response {
	var fields struct {
		Texts []writtenText `json:"texts"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	template, ok := messages.Find(r.PathValue("template"))
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	texts := map[string]messages.Text{}
	for _, written := range fields.Texts {
		if !known(written.Locale) {
			return web.Abort(http.StatusNotFound)
		}
		text, refusal := readText(r, template, written)
		if refusal != nil {
			return refusal
		}
		texts[written.Locale] = text
	}

	return changeMessage(r, page.MessagesPath+"/"+template.ID, "core.messages.saved", func(p *auth.Principal) error {
		return letters(r).Save(r, p, template.ID, texts, r.IP())
	})
}

// ResetMessage goes back to the text that comes with the system, in one language.
func ResetMessage(r *web.Request) *web.Response {
	template, ok := messages.Find(r.PathValue("template"))
	locale := r.PathValue("locale")
	if !ok || !known(locale) {
		return web.Abort(http.StatusNotFound)
	}

	return changeMessage(r, page.MessagesPath+"/"+template.ID, "core.messages.restored", func(p *auth.Principal) error {
		return letters(r).Save(r, p, template.ID, map[string]messages.Text{locale: {}}, r.IP())
	})
}

// TurnMessage turns an e-mail on or off for the agency.
func TurnMessage(r *web.Request) *web.Response {
	var fields struct {
		On   bool `json:"on"`
		List bool `json:"list"`
	}
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}
	path, done := page.MessagesPath, "core.messages.turned_off"
	if !fields.List {
		path += "/" + r.PathValue("template")
	}
	if template, _ := messages.Find(r.PathValue("template")); template.Group == "clients" {
		done = "core.messages.turned_off_clients"
	}
	if fields.On {
		done = "core.messages.turned_on"
	}

	return changeMessage(r, path, done, func(p *auth.Principal) error {
		return letters(r).Turn(r, p, r.PathValue("template"), fields.On, r.IP())
	})
}

func changeMessage(r *web.Request, path, done string, fn func(*auth.Principal) error) *web.Response {
	return change(r, path, done, nil, func(p *auth.Principal) error {
		if err := fn(p); !errors.Is(err, sdk.ErrNotFound) {
			return err
		}

		return auth.ErrNotFound
	})
}

// TryMessage sends the text that is on the screen to who wrote it, and to nobody else.
func TryMessage(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var written writtenText
	if err := r.BindInto(&written); err != nil {
		return web.Fail(err)
	}
	template, ok := messages.Find(r.PathValue("template"))
	if !ok || !known(written.Locale) {
		return web.Abort(http.StatusNotFound)
	}
	text, refusal := readText(r, template, written)
	if refusal != nil {
		return refusal
	}
	if !mails.Configured(config.From(r)) {
		return form.Refuse(r, "core.auth.mail_unavailable", nil)
	}
	if refusal := form.Throttle(r, form.Limit{Key: form.Key("sample", principal.TenantID, principal.MembershipID), Per: samples}); refusal != nil {
		return refusal
	}
	if _, err := queue.Dispatch(r, jobs.SendSample{
		Email: principal.Email, Template: template.ID, Locale: written.Locale, Name: principal.FullName, Agency: tenant.DisplayName, URL: r.Root(), Text: text,
	}); err != nil {
		return web.Fail(err)
	}

	return form.Done(r, page.MessagesPath+"/"+template.ID, "core.messages.tried", map[string]any{"email": principal.Email})
}
