package clients

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/lookup"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has what the Country Packs add to the form of a client (EM-84).

// LookupPath asks a service outside about a number.
const LookupPath = "/app/lookups"

// Limits on the requests, which the free services count by the address of the server.
var (
	perPerson = rate.PerMinute(20)
	perAgency = rate.PerMinute(60)
)

// Pack is what the browser needs of a Country Pack.
type Pack struct {
	Code       string              `json:"code"`
	Documents  []sdk.LegalDocument `json:"documents"`
	PostalCode *sdk.Format         `json:"postalCode"`
	Regions    []string            `json:"regions"`
	// IdentityCard is the key of the name of another number of a person, or empty.
	IdentityCard string `json:"identityCard"`
	// Lookups are the kinds of number that people may look up.
	Lookups []string `json:"lookups"`
}

// PacksOf returns the Country Packs that the agency uses, for a form.
func PacksOf(r *web.Request) ([]Pack, error) {
	who, err := whoOf(r)
	if err != nil {
		return nil, err
	}
	registry, all := services.From(r.Context()).Modules, []Pack{}
	err = registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) error {
		for _, one := range registry.Packs(who.Principal) {
			lookups, err := one.Lookups(ctx, tx)
			if err != nil {
				return err
			}
			all = append(all, Pack{one.Code, one.Documents, one.PostalCode, one.Regions, one.IdentityCard, lookups})
		}

		return nil
	})

	return all, err
}

// papers says what the document of a client is called, and what to say when it does not check. Both are keys of texts.
type papers struct {
	Label  string `json:"label"`
	Notice string `json:"notice,omitzero"`
}

// papersOf returns nil for a client of a country without a pack.
func papersOf(registry *modules.Registry, who modules.Who, c client) *papers {
	pack := registry.PackFor(who.Principal, c.Country)
	if pack == nil {
		return nil
	}
	document := pack.Document(clients.Kind(c.Kind))
	if document == nil {
		return nil
	}
	said := &papers{Label: document.Label}
	if _, right := document.Check(c.Document); c.Document != "" && !right {
		said.Notice = document.Label + "_notice"
	}

	return said
}

// Lookup answers with what a service outside knows of a number, or with why there is nothing. The number leaves only
// when it checks, and only when somebody asked.
func Lookup(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var sent struct {
		Country string `json:"country"`
		Kind    string `json:"kind"`
		Number  string `json:"number"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	registry := services.From(r.Context()).Modules
	pack := registry.PackFor(who.Principal, sent.Country)
	if pack == nil {
		return web.Abort(http.StatusNotFound)
	}
	var on []string
	if err := registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) (err error) {
		on, err = pack.Lookups(ctx, tx)

		return err
	}); err != nil {
		return web.Fail(err)
	}
	if !slices.Contains(on, sent.Kind) {
		return web.Abort(http.StatusNotFound)
	}
	format := pack.Format(sent.Kind)
	if format == nil {
		return web.Abort(http.StatusNotFound) // The indices are no number of a client.
	}
	number, right := format.Check(sent.Number)
	if !right {
		return web.Abort(http.StatusUnprocessableEntity)
	}
	answer := func(result string, found sdk.Finding) *web.Response {
		return web.JSON(map[string]any{"result": result, "found": found}).WithHeader("Cache-Control", "no-store")
	}
	for _, limit := range []form.Limit{
		{Key: form.Key("lookup", who.Principal.TenantID, who.Principal.MembershipID), Per: perPerson},
		{Key: form.Key("lookup", who.Principal.TenantID), Per: perAgency},
	} {
		_, err := rate.Attempt(r, limit.Key, limit.Per)
		if _, refused := errors.AsType[*rate.TooManyAttemptsError](err); refused {
			return answer("busy", sdk.Finding{})
		}
		if err != nil {
			return web.Fail(err)
		}
	}
	start := time.Now()
	found, err := services.From(r.Context()).Lookups.Ask(r.Context(), format.Lookup, number)
	switch {
	case errors.Is(err, lookup.ErrMissing):
		return answer("missing", found)
	case err != nil:
		slog.WarnContext(r.Context(), "A lookup failed", "kind", format.Label, "after", time.Since(start), "error", err)

		return answer("down", sdk.Finding{})
	}

	return answer("found", found)
}
