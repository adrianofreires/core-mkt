package portal

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/push"
	"github.com/adrianofreires/core-mkt/internal/core/heard"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has the bell of the portal, and what each contact receives by e-mail (EM-92).

const (
	// NoticesPath is the page with every notice, and MailsPath that of the link at the end of the e-mails.
	NoticesPath = heard.NoticesPath
	MailsPath   = heard.MailsPath

	mailsKey = "core.contact_mails" // The token, in the encrypted session of the browser.
	allShown = 100
)

var perMailsNetwork = rate.PerMinute(30)

func hearing(r *web.Request) *heard.Store {
	all := services.From(r.Context())

	return &heard.Store{DB: db.From(r).Pool(), Reg: all.Modules, Door: all.Portal}
}

// opened marks as read what the person had about the record of the page. It never stops the page.
func opened(r *web.Request, key, id string) {
	who, err := whoOf(r)
	if err == nil {
		err = hearing(r).Opened(r, who, key, id)
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "portal: mark the notices of a record as read", "error", err)
	}
}

func withPerson(r *web.Request, fn func(who modules.Who) (*web.Response, error)) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	response, err := fn(who)
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return response
}

// Notices is the page with every notice.
func Notices(r *web.Request) *web.Response {
	return withPerson(r, func(who modules.Who) (*web.Response, error) {
		rows, err := hearing(r).List(r, who, allShown)
		if err != nil {
			return nil, err
		}

		return page.Render(r, "PortalNotices", "core.notices.title", inertia.Props{"notices": rows, "days": portal.KeptDays}), nil
	})
}

// LatestNotices answers the panel of the bell.
func LatestNotices(r *web.Request) *web.Response {
	return withPerson(r, func(who modules.Who) (*web.Response, error) {
		rows, err := hearing(r).List(r, who, heard.Latest)
		if err != nil {
			return nil, err
		}
		unread, err := hearing(r).Unread(r, who)
		if err != nil {
			return nil, err
		}
		offers, err := push.Offers(r, who.Principal)

		return web.JSON(map[string]any{"notices": rows, "unread": unread, "offer": offers}).WithHeader("Cache-Control", "no-store"), err
	})
}

// ReadNotices marks every one as read.
func ReadNotices(r *web.Request) *web.Response {
	return withPerson(r, func(who modules.Who) (*web.Response, error) { return web.Back(), hearing(r).Read(r, who) })
}

// OpenNotice goes to what a notice is about, and marks it as read. A browser also shows those of the other clients of the
// same person, whose portal then opens first.
func OpenNotice(r *web.Request) *web.Response {
	return withPerson(r, func(who modules.Who) (*web.Response, error) {
		id := r.PathValue("notice")
		if other, err := hearing(r).ClientOf(r, who.Principal, id); err != nil {
			return nil, err
		} else if other != "" {
			return switchTo(r, who.Principal, other, NoticesPath+"/"+id+"/go"), nil
		}
		path, err := hearing(r).Go(r, who, id)
		if path == "" {
			path = NoticesPath
		}

		return web.Redirect(path), err
	})
}

type choice struct {
	Kind string `json:"kind"`
	On   bool   `json:"on"`
}

func (c choice) said() string {
	if c.On {
		return "core.heard.turned_on"
	}
	if c.Kind == "" {
		return "core.heard.stopped"
	}

	return "core.heard.turned_off"
}

// SaveMail keeps what someone with an account chose about one kind of e-mail.
func SaveMail(r *web.Request) *web.Response {
	return withPerson(r, func(who modules.Who) (*web.Response, error) {
		var fields choice
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if err := store(r).ChooseOwn(r, who.Principal, portal.Kind(fields.Kind), fields.On, r.IP()); err != nil {
			return nil, err
		}

		return form.Done(r, AccountPath, fields.said(), nil), nil
	})
}

// Mails is what the link at the end of an e-mail opens. Opening it changes nothing.
func Mails(r *web.Request) *web.Response {
	at, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{"hint": "", "mails": nil}
	if token, ok := r.Session().Value[string](mailsKey); ok {
		one, err := store(r).Reached(r, at.TenantID, token)
		if err != nil && !errors.Is(err, sdk.ErrNotFound) {
			return web.Fail(err)
		}
		if err == nil {
			props["hint"], props["mails"] = one.Hint, one.Choices
		}
	}

	return page.Render(r, "GuestMails", "core.heard.choose", props).WithHeader("Cache-Control", "no-store").WithHeader("X-Robots-Tag", "noindex, nofollow")
}

// OpenMails keeps the token of the link for the page after it.
func OpenMails(r *web.Request) *web.Response {
	if refusal := form.Throttle(r, form.Limit{Key: form.Key("contact-mails", r.IPNetwork()), Per: perMailsNetwork}); refusal != nil {
		return refusal
	}

	return form.KeepToken(r, mailsKey, MailsPath)
}

// SaveMails keeps what somebody with such a link chose, about one kind or about all of them.
func SaveMails(r *web.Request) *web.Response {
	at, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Kind *string `json:"kind"` // The framework turns an empty text into null.
		On   bool    `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	one := choice{On: fields.On}
	if fields.Kind != nil {
		one.Kind = *fields.Kind
	}
	token, _ := r.Session().Value[string](mailsKey)
	err = store(r).ChooseByLink(r, at.TenantID, token, portal.Kind(one.Kind), one.On, r.IP())
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Redirect(MailsPath)
	}
	if err != nil {
		return web.Fail(err)
	}

	return form.Done(r, MailsPath, one.said(), nil)
}
