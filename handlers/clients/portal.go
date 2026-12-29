package clients

import (
	"errors"
	"net/http"
	"net/url"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	portalpages "github.com/adrianofreires/core-mkt/handlers/portal"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/twofactor"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file is what the team decides about the portal in the tab of the contacts of a client (EM-89).

// invitations keeps an agency from using the installation to send unwanted e-mail.
var portalInvitations = rate.PerHour(100)

func portalStore(r *web.Request) *portal.Store {
	return &portal.Store{DB: db.From(r).Pool(), Door: services.From(r.Context()).Portal}
}

// portalOf has who enters the portal of a client, or nil while the server keeps it closed.
func (s *sheet) portalOf(r *web.Request) (any, error) {
	store, p := portalStore(r), s.who.Principal
	if !store.Door.Exists() {
		return nil, nil
	}
	ids := []string{}
	for _, one := range s.contacts {
		ids = append(ids, one.ID)
	}
	accesses, err := store.Of(r, p, s.client.ID, ids...)
	if err != nil {
		return nil, err
	}
	settings, err := store.Settings(r, p.TenantID)
	if err != nil {
		return nil, err
	}
	answering, err := store.Answering(r, p, s.client.ID)
	if err != nil {
		return nil, err
	}
	receiving, err := store.Receiving(r, p, s.client.ID)

	return map[string]any{
		"accesses": accesses, "areas": services.From(r.Context()).Modules.PortalAreas(p), "open": settings.Areas, "invites": p.CanInviteContacts(), "previews": p.CanPreviewPortal() && !s.client.Archived,
		"writesEmail": p.CanEditClients(), "days": int(auth.InvitationTTL.Hours() / 24), "maxNote": portal.MaxNote,
		"answering": answering, "managesPortal": p.CanManagePortal(),
		"receiving": receiving, "mails": store.Door.Mails,
	}, err
}

type portalForm struct {
	Email string   `json:"email"`
	Note  string   `json:"note"`
	Areas []string `json:"areas"`
}

// InviteToPortal asks a contact into the portal.
func InviteToPortal(r *web.Request) *web.Response {
	var fields portalForm
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}

	return sendInvitation(r, "core.portal_access.invited", func(p *auth.Principal, client, contact string) (string, error) {
		return portalStore(r).Invite(r, p, auth.PortalInvitation{Client: client, Contact: contact, Email: fields.Email, Note: fields.Note, Areas: fields.Areas}, r.IP())
	})
}

// RenewPortalInvitation sends another link, and the one before stops working.
func RenewPortalInvitation(r *web.Request) *web.Response {
	return sendInvitation(r, "core.portal_access.renewed", func(p *auth.Principal, client, contact string) (string, error) {
		return portalStore(r).Renew(r, p, client, contact, r.IP())
	})
}

func sendInvitation(r *web.Request, done string, fn func(p *auth.Principal, client, contact string) (string, error)) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		if !mails.Configured(config.From(r)) {
			return form.Refuse(r, "core.auth.mail_unavailable", nil)
		}
		if refusal := form.Throttle(r, form.Limit{Key: form.Key("portal-invitation", p.TenantID), Per: portalInvitations}); refusal != nil {
			return refusal
		}
		id, err := fn(p, r.PathValue("client"), r.PathValue("contact"))
		if err != nil {
			return portalFailure(r, err)
		}
		address, err := middleware.PortalRoot(r)
		if err != nil {
			return web.Fail(err)
		}
		if _, err := queue.Dispatch(r, jobs.SendInvitation{TenantID: p.TenantID, InvitationID: id, URL: address}); err != nil {
			return web.Fail(err)
		}

		return form.Done(r, contactsOf(r), done, nil)
	})
}

func contactsOf(r *web.Request) string { return Path + "/" + r.PathValue("client") + "/" + tabContacts }

// SavePortalAreas changes what a contact sees.
func SavePortalAreas(r *web.Request) *web.Response {
	var fields portalForm
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}

	return changePortal(r, "core.portal_access.saved", func(p *auth.Principal, client, contact string) error {
		return portalStore(r).SetAreas(r, p, client, contact, fields.Areas, r.IP())
	})
}

// CancelPortalInvitation stops the link of an invitation, and offers to take that back.
func CancelPortalInvitation(r *web.Request) *web.Response {
	response := changePortal(r, "core.portal_access.canceled", func(p *auth.Principal, client, contact string) error {
		return portalStore(r).Cancel(r, p, client, contact, false, r.IP())
	})
	if response.Cause() != nil || response.Header.Get("Location") == "" {
		return response
	}
	undo, err := form.Text(r, "core.comments.undo", nil)
	if err != nil {
		return web.Fail(err)
	}

	return response.With("offer", map[string]any{"label": undo, "address": contactsOf(r) + "/" + r.PathValue("contact") + "/portal/invitation/undo"})
}

// RestorePortalInvitation makes the link of a canceled invitation work again.
func RestorePortalInvitation(r *web.Request) *web.Response {
	return changePortal(r, "core.portal_access.uncanceled", func(p *auth.Principal, client, contact string) error {
		return portalStore(r).Cancel(r, p, client, contact, true, r.IP())
	})
}

// SuspendPortal closes the portal of this client to a contact at once.
func SuspendPortal(r *web.Request) *web.Response {
	return changePortal(r, "core.portal_access.suspended", func(p *auth.Principal, client, contact string) error {
		return portalStore(r).Suspend(r, p, client, contact, false, r.IP())
	})
}

// RestorePortal opens it again.
func RestorePortal(r *web.Request) *web.Response {
	return changePortal(r, "core.portal_access.restored", func(p *auth.Principal, client, contact string) error {
		return portalStore(r).Suspend(r, p, client, contact, true, r.IP())
	})
}

// ResetPortalFactor lets a contact who lost their phone enter with only the password.
func ResetPortalFactor(r *web.Request) *web.Response {
	return changePortal(r, "core.portal_access.factor_reset", func(p *auth.Principal, client, contact string) error {
		factors := twofactor.NewStore(db.From(r).Pool(), services.From(r.Context()).VaultKeys)
		user, err := portalStore(r).ResetSecondFactor(r, p, factors, client, contact, r.IP())
		if err == nil {
			// Whoever sends passwords has to know that their account is weaker now.
			jobs.Warn(r, jobs.SendAccountWarning{TenantID: p.TenantID, Person: user, What: mails.SecondFactorOff})
		}

		return err
	})
}

func changePortal(r *web.Request, done string, fn func(p *auth.Principal, client, contact string) error) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		if err := fn(p, r.PathValue("client"), r.PathValue("contact")); err != nil {
			return portalFailure(r, err)
		}

		return form.Done(r, contactsOf(r), done, nil)
	})
}

// SetApprover lets a contact approve what the agency sends, with or without an account, or stops that at once (EM-91).
func SetApprover(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return with(r, func(p *auth.Principal) *web.Response {
		name, err := portalStore(r).SetApprover(r, p, r.PathValue("client"), r.PathValue("contact"), fields.On, r.IP())
		if err != nil {
			return portalFailure(r, err)
		}
		done := "core.portal_access.approver_off"
		if fields.On {
			done = "core.portal_access.approver_on"
		}

		return form.Done(r, contactsOf(r), done, map[string]any{"name": name})
	})
}

// SetContactMail chooses whether a contact receives a kind of e-mail (EM-92). What they turned off themselves stays off.
func SetContactMail(r *web.Request) *web.Response {
	var fields struct {
		Kind string `json:"kind"`
		On   bool   `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return changePortal(r, "core.portal_access.mail_saved", func(p *auth.Principal, client, contact string) error {
		return portalStore(r).SetMail(r, p, client, contact, portal.Kind(fields.Kind), fields.On, r.IP())
	})
}

// SetApprovalLinks lets the contacts of a client answer by a link and a code, or ends every link of theirs at once.
func SetApprovalLinks(r *web.Request) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	done := "core.portal_access.links_turned_off"
	if fields.On {
		done = "core.portal_access.links_turned_on"
	}

	return changePortal(r, done, func(p *auth.Principal, client, _ string) error {
		return portalStore(r).SetClientLinks(r, p, client, fields.On, r.IP())
	})
}

func portalFailure(r *web.Request, err error) *web.Response {
	if field, ok := errors.AsType[*sdk.FieldError](err); ok {
		return form.RefuseField(r, field.Field, field.Key, field.Values)
	}
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}

	return failure(err)
}

// PreviewPortal goes to the portal as a contact of the client sees it, or as someone with every area.
func PreviewPortal(r *web.Request) *web.Response {
	var fields struct {
		Contact *string `json:"contact"` // The framework turns an empty text into null.
		// Path is the page of the portal to open, such as that of a task.
		Path *string `json:"path"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return with(r, func(p *auth.Principal) *web.Response {
		address, err := middleware.PortalRoot(r)
		if err != nil {
			return web.Fail(err)
		}
		at, err := url.Parse(address)
		if err != nil {
			return web.Fail(err)
		}
		pool := db.From(r).Pool()
		handoff, err := auth.NewPreviewService(pool, nil).IssueHandoff(r, p, auth.IssueHandoffRequest{
			TargetPartyID: r.PathValue("client"), TargetContactID: text(fields.Contact), TargetHostname: at.Hostname(), ReturnPath: text(fields.Path), IPAddress: r.IP(),
		})
		if err != nil {
			return failure(err)
		}

		return inertia.Location(address + portalpages.EnterPath + "#" + handoff.RawToken)
	})
}

func text(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}
