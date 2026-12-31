package clients

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/corrections"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has what a contact asked to correct in the data of the client (EM-117).

// company adds what waits for the team, and who confirmed the data in the portal.
func (s *sheet) company(r *web.Request) error {
	registry := services.From(r.Context()).Modules

	return registry.Within(r.Context(), db.From(r).Pool(), s.who, func(ctx context.Context, tx sdk.Tx) error {
		review, checked, err := corrections.Of(ctx, tx, registry, s.client.ID)
		s.props["correction"], s.props["checked"] = review, checked

		return err
	})
}

// AnswerCorrection changes what the person accepted, and tells the client about the rest.
func AnswerCorrection(r *web.Request) *web.Response {
	var fields struct {
		Pick map[string]string `json:"pick"`
		// The framework turns an empty text into null.
		Why map[string]*string `json:"why"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	decision := corrections.Decision{Pick: fields.Pick, Why: map[string]string{}}
	for name, why := range fields.Why {
		if why != nil {
			decision.Why[name] = *why
		}
	}
	registry, id := services.From(r.Context()).Modules, r.PathValue("client")
	// The functions of clients write the audit trail.
	if err := registry.Change(r.Context(), db.From(r).Pool(), who, registry.Core(directory.Client), "", "", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
		invalid, err := corrections.Decide(ctx, tx, registry, id, r.PathValue("correction"), decision)
		if err == nil && len(invalid) > 0 {
			err = records.Refused(invalid)
		}

		return id, err
	}); err != nil {
		return records.Failure(r, err)
	}

	return form.Done(r, Path+"/"+id, "core.company.answered", nil)
}
