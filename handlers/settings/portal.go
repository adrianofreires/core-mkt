package settings

import (
	"context"
	"net/url"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/channels"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

func portalStore(r *web.Request) *portal.Store {
	return &portal.Store{DB: db.From(r).Pool(), Door: services.From(r.Context()).Portal}
}

// Portal has what the clients of the agency see. While the server keeps the portal closed, the page only says so.
func Portal(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	store := portalStore(r)
	props := inertia.Props{"mode": store.Door.Mode, "address": "", "portal": nil}
	if store.Door.Exists() {
		if props["portal"], err = store.Settings(r, principal.TenantID); err != nil {
			return web.Fail(err)
		}
		address, err := middleware.PortalRoot(r)
		if err != nil {
			return web.Fail(err)
		}
		at, err := url.Parse(address)
		if err != nil {
			return web.Fail(err)
		}
		props["address"], props["allAreas"] = at.Host+portal.Path, services.From(r.Context()).Modules.PortalAreas(principal)
		props["limits"] = map[string]int{"message": portal.MaxMessage, "phone": portal.MaxPhone, "invite": portal.MaxInvite}
		if props["mails"], err = portalMails(r, principal); err != nil {
			return web.Fail(err)
		}
		if props["fields"], err = portalFields(r, principal); err != nil {
			return web.Fail(err)
		}
	}

	return page.Settings(r, "SettingsPortal", "core.settings.portal", props)
}

// TurnPortalArea shows an area to every client, or hides it from all of them.
func TurnPortalArea(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	area, done := r.PathValue("area"), "core.portal_settings.area_off"
	if fields.On {
		done = "core.portal_settings.area_on"
	}

	return change(r, page.PortalPath, done, nil, func(p *auth.Principal) error {
		if !services.From(r.Context()).Modules.OpensArea(area) {
			return auth.ErrNotFound
		}

		return portalStore(r).SetArea(r, p, area, fields.On, r.IP())
	})
}

// SavePortalFactor asks a second factor of every contact, or leaves it to each one.
func SavePortalFactor(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, page.PortalPath, "core.portal_settings.saved", nil, func(p *auth.Principal) error {
		return portalStore(r).SetSecondFactor(r, p, fields.On, r.IP())
	})
}

// SavePortalWelcome changes what every client reads on the first page.
func SavePortalWelcome(r *web.Request) *web.Response {
	var fields portal.Welcome
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, page.PortalPath, "core.portal_settings.saved", nil, func(p *auth.Principal) error {
		return portalStore(r).SetWelcome(r, p, fields, r.IP())
	})
}

// SavePortalInvite changes the account that the clients invite when a service gives access without a password (EM-94).
func SavePortalInvite(r *web.Request) *web.Response {
	var fields struct {
		Invite *string `json:"invite"` // The framework turns an empty text into null.
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	account := ""
	if fields.Invite != nil {
		account = *fields.Invite
	}

	return change(r, page.PortalPath, "core.portal_settings.saved", nil, func(p *auth.Principal) error {
		return portalStore(r).SetInvite(r, p, account, r.IP())
	})
}

// documentMails are the e-mails about contracts, which the agency turns on or off where it opens the area (EM-113).
var documentMails = []string{messages.ClientDocument, messages.ClientAmount, messages.ClientEnding}

func portalMails(r *web.Request, p *auth.Principal) (on map[string]bool, err error) {
	all, err := letters(r).List(r.Context(), p)
	on = map[string]bool{}
	for _, one := range all {
		if slices.Contains(documentMails, one.ID) {
			on[one.ID] = one.On
		}
	}

	return on, err
}

// TurnPortalMail turns one of them on or off for the whole agency.
func TurnPortalMail(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	template := r.PathValue("template")

	return change(r, page.PortalPath, "core.portal_settings.saved", nil, func(p *auth.Principal) error {
		if !slices.Contains(documentMails, template) {
			return auth.ErrNotFound
		}

		return letters(r).Turn(r.Context(), p, template, fields.On, r.IP())
	})
}

// SavePortalRules changes what the clients may do with the projects and the tasks that they see (EM-90).
func SavePortalRules(r *web.Request) *web.Response {
	var fields portal.Rules
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, page.PortalPath, "core.portal_settings.saved", nil, func(p *auth.Principal) error {
		return portalStore(r).SetRules(r, p, fields, r.IP())
	})
}

// SavePortalLinks lets contacts without an account answer by a link and a code, or ends every such link at once (EM-91).
func SavePortalLinks(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, page.PortalPath, "core.portal_settings.saved", nil, func(p *auth.Principal) error {
		return portalStore(r).SetLinks(r, p, fields.On, r.IP())
	})
}

// SavePortalAnnouncements shows to the clients what the agency announces to them, or hides all of it at once (EM-95).
func SavePortalAnnouncements(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	done := "core.portal_settings.announcements_off"
	if fields.On {
		done = "core.portal_settings.announcements_on"
	}

	return change(r, page.PortalPath, done, nil, func(p *auth.Principal) error {
		return portalStore(r).SetAnnouncements(r, p, fields.On, r.IP())
	})
}

// outward reports that the clients may see records of a kind.
func outward(res *modules.Resource) bool {
	return res.ListKey() == clients.ClientTags || res.Portal != nil || res.Review != nil && res.Review.Client != nil || res.Area != "" && res.On != nil && res.On()
}

// portalField is a custom field that the agency may show to its clients. Label is the key of the name of the records.
type portalField struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Label      string `json:"label"`
	On         bool   `json:"on"`
	Restricted bool   `json:"restricted"`
	// Secret says that the clients only write it.
	Secret bool `json:"secret"`
}

func portalFields(r *web.Request, p *auth.Principal) ([]portalField, error) {
	found := []portalField{}
	registry := services.From(r.Context()).Modules
	err := registry.Within(r.Context(), db.From(r).Pool(), whoIn(r, p), func(ctx context.Context, tx sdk.Tx) error {
		raw, _ := modules.Core(tx)
		for _, res := range append([]*modules.Resource{registry.Core(directory.Client)}, append(slices.Clone(registry.Resources()), registry.Core(accesses.Kind), registry.Core(channels.Kind))...) {
			if !outward(res) {
				continue
			}
			all, err := custom.Fields(ctx, raw, p.TenantID, res.ListKey())
			if err != nil {
				return err
			}
			for _, one := range all {
				if !one.Off && one.Kind.Outward() {
					found = append(found, portalField{one.ID, one.Name, res.Key(res.Module, "title"), one.InPortal, one.Restricted, one.Secret})
				}
			}
		}

		return nil
	})

	return found, err
}

// TurnPortalField shows a custom field to the clients, or hides it from them.
func TurnPortalField(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("field")

	return change(r, page.PortalPath, "core.portal_settings.saved", nil, func(p *auth.Principal) error {
		if !sdk.IsID(id) {
			return auth.ErrNotFound
		}
		registry := services.From(r.Context()).Modules

		return registry.Writing(r.Context(), db.From(r).Pool(), whoIn(r, p), func(ctx context.Context, tx sdk.Tx) error {
			raw, _ := modules.Core(tx)
			key, err := custom.KeyOf(ctx, raw, p.TenantID, id)
			if err != nil {
				return err
			}
			if res := registry.Find(key); res == nil || !outward(res) {
				return auth.ErrNotFound
			}
			if err := custom.Lock(ctx, raw, p.TenantID, key); err != nil {
				return err
			}
			_, err = custom.SetOut(ctx, raw, p, key, id, fields.On, r.IP())

			return err
		})
	})
}
