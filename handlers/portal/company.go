package portal

import (
	"context"
	"database/sql"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/channels"
	"github.com/adrianofreires/core-mkt/internal/core/corrections"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the data of the company, which a contact confirms or asks the agency to correct (EM-117).

// CompanyPath is its page.
const CompanyPath = corrections.Path

// perCorrections keeps somebody from filling the bell of the team.
var perCorrections = rate.PerHour(30)

// Company is what the agency has of the client.
func Company(r *web.Request) *web.Response {
	var shown *corrections.Page
	var places *channels.Page
	var client string
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		out, err := corrections.Out(ctx, tx, registry(r), who)
		if err != nil {
			return err
		}
		client = who.Principal.PartyID
		if shown, err = out.Page(ctx); err != nil {
			return err
		}
		published, err := channels.Out(tx, registry(r), who)
		if err != nil {
			return err
		}
		places, err = published.Page(ctx)

		return err
	}); err != nil {
		return failed(r, err)
	}
	opened(r, corrections.Key, client)

	return page.Render(r, "PortalCompany", "core.company.title", inertia.Props{"company": shown, "channels": places})
}

// onCompany runs fn as the contact, in a transaction that may leave something for the agency.
func onCompany(r *web.Request, done string, fn func(ctx context.Context, out *corrections.Outside) ([]modules.Invalid, error)) *web.Response {
	return inCompany(r, done, func(ctx context.Context, tx *sql.Tx, who modules.Who) ([]modules.Invalid, error) {
		out, err := corrections.Out(ctx, tx, registry(r), who)
		if err != nil {
			return nil, err
		}

		return fn(ctx, out)
	})
}

// inCompany is [onCompany] for anything on the page.
func inCompany(r *web.Request, done string, fn func(ctx context.Context, tx *sql.Tx, who modules.Who) ([]modules.Invalid, error)) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if refusal := form.Throttle(r, form.Limit{Key: form.Key("portal-company", who.Principal.TenantID, who.Principal.MembershipID), Per: perCorrections}); refusal != nil {
		return refusal
	}
	err = registry(r).AsContact(r.Context(), db.From(r).Pool(), who, false, func(ctx context.Context, tx *sql.Tx) error {
		invalid, err := fn(ctx, tx, who)
		if err == nil && len(invalid) > 0 {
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

	return form.Done(r, CompanyPath, done, nil)
}

// AskCorrection sends the agency what is wrong.
func AskCorrection(r *web.Request) *web.Response {
	var fields struct {
		// The framework turns an empty text into null, and here it empties a field.
		Text map[string]*string `json:"text"`
		Note *string            `json:"note"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	filled, err := records.CustomOf(r)
	if err != nil {
		return web.Fail(err)
	}
	params := corrections.Params{Text: map[string]string{}, Custom: filled}
	for name, value := range fields.Text {
		params.Text[name] = ""
		if value != nil {
			params.Text[name] = *value
		}
	}
	if fields.Note != nil {
		params.Note = *fields.Note
	}

	return onCompany(r, "core.company.sent", func(ctx context.Context, out *corrections.Outside) ([]modules.Invalid, error) {
		return out.Ask(ctx, params)
	})
}

// CancelCorrection takes it back.
func CancelCorrection(r *web.Request) *web.Response {
	return onCompany(r, "core.company.canceled", func(ctx context.Context, out *corrections.Outside) ([]modules.Invalid, error) {
		return nil, out.Cancel(ctx, r.PathValue("correction"))
	})
}

// ConfirmCompany says that everything is right.
func ConfirmCompany(r *web.Request) *web.Response {
	var fields struct {
		Seen string `json:"seen"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return onCompany(r, "core.company.confirmed", func(ctx context.Context, out *corrections.Outside) ([]modules.Invalid, error) {
		return nil, out.Confirm(ctx, fields.Seen)
	})
}
