package records

import (
	"context"
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// named is a mode or a page of the reports, for the buttons that change them.
type named struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// reports shows one of the pages of sdk.Reports. Whoever may not see them finds nothing at the address.
func (p pages) reports(r *web.Request) *web.Response {
	q := sumsQuery(r)
	mode := p.Reports.Modes[0]
	modes, views := []named{}, []named{}
	for _, one := range p.Reports.Modes {
		modes = append(modes, named{one.Name, one.Label})
		if one.Name == q.Values["mode"] {
			mode = one
		}
	}
	view := mode.Views[0]
	for _, one := range mode.Views {
		views = append(views, named{one.Name, one.Label})
		if one.Name == q.Values["view"] {
			view = one
		}
	}
	var file map[string]any
	if p.Reports.File != nil && mode.File != "" {
		file = map[string]any{"label": mode.File, "items": p.Reports.File.Items}
	}
	var report *sdk.Report
	var shared []modules.Page

	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if !p.Reports.Sees(tx) {
			return sdk.ErrNotFound
		}
		if report, err = view.Read(ctx, tx, q); err != nil {
			return err
		}
		p.leads(r, report)
		shared, err = services.From(r.Context()).Modules.PagesIn(ctx, tx, p.Resource)

		return err
	}, func(who modules.Who) *web.Response {
		return page.Render(r, "RecordReports", p.key("reports_title"), p.about(r, who), inertia.Props{
			"report": report, "modes": modes, "mode": mode.Name, "tabs": views, "tab": view.Name, "pages": shared, "heading": p.Heading, "file": file,
		})
	})
}

// leads writes the address of each link of a report.
func (p pages) leads(r *web.Request, report *sdk.Report) {
	if report.Start != nil {
		p.point(r, report.Start.Go)
	}
	for n := range report.Blocks {
		block := &report.Blocks[n]
		for _, say := range block.Says {
			p.point(r, say.Go)
		}
		for _, step := range block.Steps {
			p.point(r, step.Go)
			p.turnsOn(r, step.Turns)
		}
		p.turnsOn(r, block.Turns)
		if block.Act != nil {
			act := []sdk.Turn{*block.Act}
			p.turnsOn(r, act)
			block.Act = &act[0]
		}
		if block.Table != nil {
			for _, row := range block.Table.Rows {
				p.point(r, row.Go)
				if row.Detail != nil {
					p.point(r, row.Detail.Go)
				}
			}
		}
	}
}

// turnsOn completes the buttons of a report. A question without a kind is one of the reports themselves, about a month.
func (p pages) turnsOn(r *web.Request, turns []sdk.Turn) {
	p.fillTurns(r, turns)
	for i := range turns {
		turn := &turns[i]
		at := slices.IndexFunc(p.Reports.Asks, func(ask sdk.Ask) bool { return turn.Kind == "" && ask.Name == turn.Ask })
		if at >= 0 {
			ask := p.Reports.Asks[at]
			turn.Other = &sdk.TurnOther{Address: p.ReportsPath() + "/" + turn.ID, Texts: p.key(""), Danger: ask.Danger, Looks: ask.Look != nil}
		}
	}
}
