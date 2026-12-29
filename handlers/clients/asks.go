package clients

import (
	"context"
	"net/http"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has what the team does about the accesses of a client in the portal (EM-94): it asks for them, shows them, and
// takes them back. None of it touches a password.

// RequirePortalAccesses answers 404 while the server keeps the portal closed.
type RequirePortalAccesses struct{}

func (RequirePortalAccesses) Handle(r *web.Request, next web.Next) *web.Response {
	if !services.From(r.Context()).Portal.Exists() {
		return web.Abort(http.StatusNotFound)
	}

	return next(r)
}

// asking is what the page needs to ask, or nil for whoever may not, and while the portal is closed.
func (s *sheet) asking(r *web.Request, ctx context.Context, store *accesses.Store) (any, error) {
	p, door := s.who.Principal, services.From(r.Context()).Portal
	if !p.CanKeepAccesses() || !door.Exists() {
		return nil, nil
	}
	contacts, err := store.Contacts(ctx, s.client.ID, door)
	if err != nil {
		return nil, err
	}
	viewers, err := store.Viewers(ctx)

	return map[string]any{
		"contacts": contacts, "viewers": viewers, "kinds": accesses.Kinds, "me": p.MembershipID, "previews": p.CanPreviewPortal() && !s.client.Archived, "mails": door.Mails,
	}, err
}

// StoreAsk asks the client for an access that the agency does not have, or for another password of one that it has.
func StoreAsk(r *web.Request) *web.Response {
	var fields struct {
		Name     *string  `json:"name"` // The framework turns an empty text into null.
		Kind     string   `json:"kind"`
		URL      *string  `json:"url"`
		OnlySome bool     `json:"onlySome"`
		People   []string `json:"people"`
		Contacts []string `json:"contacts"`
		Note     *string  `json:"note"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	params := accesses.AskParams{Kind: fields.Kind, OnlySome: fields.OnlySome, People: fields.People, Contacts: fields.Contacts}
	for _, one := range []struct{ to, sent *string }{{&params.Name, fields.Name}, {&params.URL, fields.URL}, {&params.Note, fields.Note}} {
		if one.sent != nil {
			*one.to = *one.sent
		}
	}

	return inPortal(r, "core.access.asked_done", "", func(ctx context.Context, store *accesses.Store) error {
		invalid, err := store.Ask(ctx, r.PathValue("client"), r.PathValue("access"), params, services.From(r.Context()).Portal)
		if err == nil && len(invalid) > 0 {
			return records.Refused(invalid)
		}

		return err
	})
}

// RemindAsk sends an ask once more.
func RemindAsk(r *web.Request) *web.Response {
	return inPortal(r, "core.access.asked_done", "", func(ctx context.Context, store *accesses.Store) error {
		return store.Remind(ctx, r.PathValue("client"), r.PathValue("access"), services.From(r.Context()).Portal)
	})
}

// CancelAsk takes an ask from the portal, and offers to bring it back.
func CancelAsk(r *web.Request) *web.Response {
	return inPortal(r, "core.access.ask_canceled", r.PathValue("access"), func(ctx context.Context, store *accesses.Store) error {
		return store.Cancel(ctx, r.PathValue("client"), r.PathValue("access"))
	})
}

// ShowAccess lets the client see that an access exists, change its password, and erase it.
func ShowAccess(r *web.Request) *web.Response {
	return inPortal(r, "core.access.portal_shown", "", func(ctx context.Context, store *accesses.Store) error {
		return store.Put(ctx, r.PathValue("client"), r.PathValue("access"), true)
	})
}

// HideAccess takes an access from the portal, and offers to bring it back.
func HideAccess(r *web.Request) *web.Response {
	return inPortal(r, "core.access.portal_hidden", r.PathValue("access"), func(ctx context.Context, store *accesses.Store) error {
		return store.Put(ctx, r.PathValue("client"), r.PathValue("access"), false)
	})
}

// UndoAccess brings back what [CancelAsk] or [HideAccess] took.
func UndoAccess(r *web.Request) *web.Response {
	return inPortal(r, "core.access.portal_undone", "", func(ctx context.Context, store *accesses.Store) error {
		return store.Undo(ctx, r.PathValue("client"), r.PathValue("access"))
	})
}

func inPortal(r *web.Request, done, undo string, fn func(ctx context.Context, store *accesses.Store) error) *web.Response {
	if err := keep(r, func(ctx context.Context, _ sdk.Tx, store *accesses.Store) error { return fn(ctx, store) }); err != nil {
		return records.Failure(r, err)
	}
	here := Path + "/" + r.PathValue("client") + "/" + tabAccesses
	response := form.Done(r, here, done, nil)
	if undo == "" || response.Cause() != nil {
		return response
	}
	label, err := form.Text(r, "core.comments.undo", nil)
	if err != nil {
		return web.Fail(err)
	}

	return response.With("offer", map[string]any{"label": label, "address": here + "/" + undo + "/portal/undo"})
}
