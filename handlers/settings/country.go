package settings

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// maxWrong is how many clients the page of a Country Pack lists. It counts the others.
const maxWrong = 50

// lookupSwitch is something that people may search outside. Label and Hint are keys of texts.
type lookupSwitch struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Hint  string `json:"hint,omitempty"`
}

// Country has the settings of a Country Pack that the agency uses, and the clients whose document does not check.
func Country(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	registry := services.From(r.Context()).Modules
	packs := registry.Packs(principal)
	at := slices.IndexFunc(packs, func(pack *modules.Pack) bool { return pack.ID == r.PathValue("module") })
	if at < 0 {
		return web.Abort(http.StatusNotFound)
	}
	pack := packs[at]
	switches := []lookupSwitch{}
	for _, format := range pack.Formats() {
		if format.Lookup != nil {
			switches = append(switches, lookupSwitch{Kind: format.Kind(), Label: format.Label + "_switch"})
		}
	}
	if pack.Indices != nil {
		switches = append(switches, lookupSwitch{modules.LookupIndices, pack.ID + ".index.switch", pack.ID + ".index.switch_about"})
	}
	laws := []string{}
	for _, law := range pack.Laws {
		laws = append(laws, pack.ID+".law_"+law)
	}
	props := inertia.Props{"module": pack.ID, "switches": switches, "laws": laws}
	if err := registry.Within(r.Context(), db.From(r).Pool(), whoIn(r, principal), func(ctx context.Context, tx sdk.Tx) error {
		on, err := pack.Lookups(ctx, tx)
		if err != nil {
			return err
		}
		wrong, err := pack.WrongDocuments(ctx, tx)
		props["on"], props["wrong"], props["total"] = on, wrong[:min(len(wrong), maxWrong)], len(wrong)

		return err
	}); err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsCountry", pack.ID+".module.name", props)
}

// SaveCountry chooses what people may look up.
func SaveCountry(r *web.Request) *web.Response {
	var sent struct {
		On []string `json:"on"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("module")

	return change(r, page.CountryPath(id), "core.country.saved", nil, func(p *auth.Principal) error {
		return services.From(r.Context()).Modules.SaveLookups(r, db.From(r).Pool(), p, id, sent.On, r.IP())
	})
}
