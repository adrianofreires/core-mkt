package records

import (
	"context"
	"regexp"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// overview shows what the records of a kind add up to. Whoever may not see it finds nothing at the address.
func (p pages) overview(r *web.Request) *web.Response {
	currency := r.URL.Query().Get("currency")
	if !currencyRe.MatchString(currency) {
		currency = ""
	}
	var sums *sdk.Sums

	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if !p.Overview.Sees(tx) {
			return sdk.ErrNotFound
		}
		if sums, err = p.Overview.Read(ctx, tx, currency); err != nil {
			return err
		}
		for i := range sums.Waiting {
			one := &sums.Waiting[i]
			one.Href = p.address(r, p.Kind, one.ID, one.Tab)
		}

		return nil
	}, func(who modules.Who) *web.Response {
		return page.Render(r, "RecordOverview", p.key("overview_title"), p.about(r, who), inertia.Props{"sums": sums})
	})
}
