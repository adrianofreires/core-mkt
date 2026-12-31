package signing

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/sdk"
)

// MinePath has what waits for the signature of a person for the agency.
const MinePath = "/app/to-sign"

// Mine is the page with everything that waits for the person.
func Mine(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	all, err := records.Signings(r).Waiting(r.Context(), principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "ToSign", "core.sign.mine", inertia.Props{"waiting": all, "max": signings.MaxMine, "hasSecondFactor": principal.HasSecondFactor})
}

// Read opens one of them, whole, and keeps that the person did.
func Read(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	one, err := reading(r, principal)
	if err != nil {
		return records.Failure(r, err)
	}

	return page.Render(r, "ToSignOne", "core.sign.mine", inertia.Props{"id": one.ID, "link": one})
}

func reading(r *web.Request, principal *auth.Principal) (*signings.Guest, error) {
	id := r.PathValue("signing")
	if !sdk.IsID(id) {
		return nil, sdk.ErrNotFound
	}

	return records.Signings(r).ReadMine(r.Context(), principal, id)
}

// Sign signs those that the person chose. The route asks for the second factor just before.
func Sign(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Signings []string `json:"signings"`
		Agrees   bool     `json:"agrees"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	if !principal.HasSecondFactor { // The password alone is not enough to sign for a company.
		return form.RefuseField(r, "signings", "core.sign.needs_factor", nil)
	}
	if !fields.Agrees {
		return form.RefuseField(r, "agrees", "core.sign.must_agree", nil)
	}
	if len(fields.Signings) == 0 || len(fields.Signings) > signings.MaxMine {
		return form.RefuseField(r, "signings", "core.form.choose", nil)
	}
	signed := 0
	for _, id := range fields.Signings {
		err := sdk.ErrNotFound
		if sdk.IsID(id) {
			err = records.Signings(r).SignMine(r.Context(), principal, id, r.IP(), r.UserAgent())
		}
		// Each one stands by itself: what is signed stays, and the page shows what is left.
		if errors.Is(err, sdk.ErrNotFound) && signed > 0 {
			return form.Done(r, MinePath, "core.sign.mine_some", map[string]any{"count": signed})
		}
		if err != nil {
			return records.Failure(r, err)
		}
		signed++
	}

	return form.Done(r, MinePath, "core.sign.mine_done", map[string]any{"count": signed})
}
