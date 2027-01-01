package records

import (
	"cmp"
	"context"
	"regexp"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// sumsQuery reads what the person chose from the address.
func sumsQuery(r *web.Request) sdk.SumsQuery {
	q := sdk.SumsQuery{Values: map[string]string{}}
	for name, chosen := range r.URL.Query() {
		if name != "currency" {
			q.Values[name] = chosen[0]
		} else if currencyRe.MatchString(chosen[0]) {
			q.Currency = chosen[0]
		}
	}

	return q
}

// overview shows what the records of a kind add up to. Whoever may not see it finds nothing at the address.
func (p pages) overview(r *web.Request) *web.Response {
	q := sumsQuery(r)
	var sums *sdk.Sums
	var shared []modules.Page

	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if !p.Overview.Sees(tx) {
			return sdk.ErrNotFound
		}
		if sums, err = p.Overview.Read(ctx, tx, q); err != nil {
			return err
		}
		p.lead(r, sums)
		shared, err = services.From(r.Context()).Modules.PagesIn(ctx, tx, p.Resource)

		return err
	}, func(who modules.Who) *web.Response {
		props := inertia.Props{"sums": sums}
		if p.Overview.First != "" && p.Pages != nil {
			props["pages"], props["heading"] = shared, p.Heading
		}

		return page.Render(r, "RecordOverview", p.key("overview_title"), p.about(r, who), props)
	})
}

// lead writes the address of each link of an overview.
func (p pages) lead(r *web.Request, sums *sdk.Sums) {
	for i := range sums.Waiting {
		one := &sums.Waiting[i]
		one.Href = p.address(r, cmp.Or(one.Kind, p.Kind), one.ID, one.Tab)
	}
	to := func(link *sdk.Go) { p.point(r, link) }
	if sums.Start != nil {
		to(sums.Start.Go)
	}
	for _, total := range sums.Totals {
		to(total.Go)
	}
	for _, say := range sums.Says {
		to(say.Go)
	}
	for _, one := range sums.Statements {
		for _, line := range one.Lines {
			to(line.Go)
		}
	}
}

// point writes the address of a link.
func (p pages) point(r *web.Request, link *sdk.Go) {
	if link == nil {
		return
	}
	id := ""
	if link.New {
		id = "/new"
	}
	if link.List != "" {
		id = "/" + link.List
	}
	if link.Href = p.address(r, link.Kind, "", ""); link.Href != "" {
		link.Href = link.Href[:len(link.Href)-1] + id
	}
	if len(link.Query) > 0 {
		link.Href += "?" + link.Query.Encode()
	}
}
