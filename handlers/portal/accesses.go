package portal

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/handlers/secondfactor"
	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has the accounts of the client that the agency enters (EM-94). A contact writes a password here, and nothing here
// ever answers with one.

// AccessesPath is the page of the accesses.
const AccessesPath = Path + "/" + auth.AreaAccesses

// perAccesses is for whoever fills the vault of an agency with a stolen session.
var perAccesses = rate.PerHour(60)

// RequireAccesses answers as if the page did not exist to whoever does not see the area, and while the vault is off. With
// Writes it also refuses whoever has no second factor: a password alone must not change those of other accounts.
type RequireAccesses struct{ Writes bool }

func (m RequireAccesses) Handle(r *web.Request, next web.Next) *web.Response {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || !accesses.Opens(registry(r), p) {
		return Missing(r)
	}
	if !m.Writes {
		return next(r)
	}
	if !p.HasSecondFactor {
		return form.RefuseField(r, "second_factor", "core.portal_accesses.protect_first", nil)
	}
	if refusal := form.Throttle(r, form.Limit{Key: form.Key("portal-accesses", p.TenantID, p.MembershipID), Per: perAccesses}); refusal != nil {
		return refusal
	}

	return next(r)
}

// Accesses is what the agency has of the client, and what it asked for.
func Accesses(r *web.Request) *web.Response {
	props := inertia.Props{}
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		out, err := accesses.Out(tx, registry(r), who, nil)
		if err != nil {
			return err
		}
		all, err := out.List(ctx)
		if err != nil {
			return err
		}
		props["accesses"] = all
		props["form"], err = out.Form(ctx, all)

		return err
	}); err != nil {
		return failed(r, err)
	}
	for _, one := range props["accesses"].([]accesses.OutAccess) {
		opened(r, custom.SecretKey, one.ID)
	}

	return page.Render(r, "PortalAccesses", "core.portal_accesses.title", props)
}

// asksAtHome are what the agency waits for, for the first page.
func asksAtHome(r *web.Request, p *auth.Principal) (asks []accesses.OutAccess, err error) {
	asks = []accesses.OutAccess{}
	if !accesses.Opens(registry(r), p) {
		return asks, nil
	}

	return asks, read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		out, err := accesses.Out(tx, registry(r), who, nil)
		if err != nil {
			return err
		}
		asks, err = out.Asks(ctx)

		return err
	})
}

// Protect starts the second factor of whoever wants to send a password, and brings them back here after it.
func Protect(r *web.Request) *web.Response {
	r.Session().Put(middleware.EntryOf(r).Intended, AccessesPath)

	return secondfactor.Start(r)
}

// onAccess runs fn as the contact, in a transaction that may change the accesses, and tells the contact by e-mail when it has
// something to warn about: whoever entered with their account cannot stop that.
func onAccess(r *web.Request, done string, fn func(ctx context.Context, out *accesses.Outside) (warn *jobs.SendAccessWarning, invalid []modules.Invalid, err error)) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var warn *jobs.SendAccessWarning
	err = registry(r).AsContact(r.Context(), db.From(r).Pool(), who, false, func(ctx context.Context, tx *sql.Tx) error {
		out, err := accesses.Out(tx, registry(r), who, services.From(r.Context()).VaultKeys)
		if err != nil {
			return err
		}
		var invalid []modules.Invalid
		if warn, invalid, err = fn(ctx, out); err == nil && len(invalid) > 0 {
			err = records.Refused(invalid)
		}

		return err
	})
	if errors.Is(err, sdk.ErrNotFound) {
		return Missing(r)
	}
	if err != nil {
		return records.Failure(r, err)
	}
	if warn != nil {
		warn.TenantID, warn.Person, warn.At = who.Principal.TenantID, who.Principal.MembershipID, time.Now()
		jobs.Warn(r, *warn)
	}

	return form.Done(r, AccessesPath, done, nil)
}

// SendAccess gives the agency what it asked for, or another access.
func SendAccess(r *web.Request) *web.Response {
	var fields struct {
		Name         *string `json:"name"` // The framework turns an empty text into null.
		Kind         *string `json:"kind"`
		URL          *string `json:"url"`
		Way          *string `json:"way"`
		Username     *string `json:"username"`
		SecondFactor *string `json:"secondFactor"`
		// Secrets never stay in the session: see DontFlash in bootstrap.
		Secrets map[string]*string `json:"secrets"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	filled, err := records.CustomOf(r)
	if err != nil {
		return web.Fail(err)
	}
	params := accesses.SendParams{Custom: filled, Secrets: map[string]string{}}
	for _, one := range []struct {
		to   *string
		sent *string
	}{{&params.Name, fields.Name}, {&params.Kind, fields.Kind}, {&params.URL, fields.URL}, {&params.Way, fields.Way}, {&params.Username, fields.Username}, {&params.SecondFactor, fields.SecondFactor}} {
		if one.sent != nil {
			*one.to = *one.sent
		}
	}
	for slot, value := range fields.Secrets {
		if value != nil {
			params.Secrets[slot] = *value
		}
	}
	done := "core.portal_accesses.sent"
	if params.Way == accesses.Invitation {
		done = "core.portal_accesses.invited"
	}

	return onAccess(r, done, func(ctx context.Context, out *accesses.Outside) (*jobs.SendAccessWarning, []modules.Invalid, error) {
		invalid, err := out.Send(ctx, r.PathValue("access"), params)

		return nil, invalid, err
	})
}

// ChangeAccess keeps a new password in the place of the one that the agency had.
func ChangeAccess(r *web.Request) *web.Response {
	var fields struct {
		Secrets struct {
			Password *string `json:"password"`
		} `json:"secrets"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	password := ""
	if fields.Secrets.Password != nil {
		password = *fields.Secrets.Password
	}

	return onAccess(r, "core.portal_accesses.changed", func(ctx context.Context, out *accesses.Outside) (*jobs.SendAccessWarning, []modules.Invalid, error) {
		name, invalid, err := out.Change(ctx, r.PathValue("access"), password)

		return &jobs.SendAccessWarning{What: mails.AccessChanged, Access: name}, invalid, err
	})
}

// EraseAccess takes a password from the agency.
func EraseAccess(r *web.Request) *web.Response {
	return onAccess(r, "core.portal_accesses.erased", func(ctx context.Context, out *accesses.Outside) (*jobs.SendAccessWarning, []modules.Invalid, error) {
		name, err := out.Erase(ctx, r.PathValue("access"))

		return &jobs.SendAccessWarning{What: mails.AccessErased, Access: name}, nil, err
	})
}

// UninviteAccess tells the agency that it is out of an account.
func UninviteAccess(r *web.Request) *web.Response {
	return onAccess(r, "core.portal_accesses.uninvited", func(ctx context.Context, out *accesses.Outside) (*jobs.SendAccessWarning, []modules.Invalid, error) {
		_, err := out.Uninvite(ctx, r.PathValue("access"))

		return nil, nil, err
	})
}

// openAreas are those of a contact, without one that this server does not have.
func openAreas(r *web.Request, p *auth.Principal) []string {
	return slices.DeleteFunc(append([]string{}, p.Areas...), func(area string) bool { return !registry(r).OpensArea(area) })
}
