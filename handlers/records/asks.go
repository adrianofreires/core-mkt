package records

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// askRoutes adds the changes to a record that need answers first, and what the form of one would do: see sdk.Ask and
// sdk.Resource.
func (p pages) askRoutes(route *routing.Router) {
	p.askAt(route, p.path()+"/{record}/asks/", p.Asks)
	if p.Reports != nil {
		p.askAt(route, p.ReportsPath()+"/{month}/asks/", p.Reports.Asks)
	}
	if p.Look != nil {
		route.Middleware(middleware.RequireModule{Permission: p.Write}).Group(func(route *routing.Router) {
			route.Post(p.path()+"/look", p.look(sdk.Create))
			route.Post(p.path()+"/{record}/look", p.look(sdk.Edit))
		})
	}
}

func (p pages) askAt(route *routing.Router, home string, asks []sdk.Ask) {
	for _, ask := range asks {
		base := home + ask.Name
		route.Middleware(middleware.RequireModule{Permission: ask.Permission}).Group(func(route *routing.Router) {
			route.Get(base, p.askForm(ask))
			if ask.Look != nil {
				route.Post(base+"/look", p.askLook(ask))
			}
			if ask.Run != nil {
				route.Post(base+"/find", p.askFind(ask))
			}
			if ask.Run != nil {
				route.Post(base, p.askRun(ask))
			}
		})
	}
}

// subjectOf is the ID of what an address is about: a record, or the first day of a month of the reports.
func subjectOf(r *web.Request) (id string, ok bool) {
	if month := r.PathValue("month"); month != "" {
		day, err := time.Parse(time.DateOnly, month)

		return month, err == nil && day.Day() == 1
	}
	id = r.PathValue("record")

	return id, sdk.IsID(id)
}

func (p pages) copies() bool { return p.Inside == "" && p.Gathers == nil }

func (p pages) askForm(ask sdk.Ask) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		return p.answer(r, func(ctx context.Context, tx sdk.Tx, id string) (any, error) { return ask.Form(ctx, tx, id) })
	}
}

func (p pages) askLook(ask sdk.Ask) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		sent, err := valuesOf(r)
		if err != nil {
			return web.Fail(err)
		}

		return p.answer(r, func(ctx context.Context, tx sdk.Tx, id string) (any, error) {
			asked, err := ask.Form(ctx, tx, id)
			if err != nil {
				return nil, err
			}

			return ask.Look(ctx, tx, id, right(asked.Fields, sent))
		})
	}
}

// right leaves out of what a person is writing what is not ready yet.
func right(fields []sdk.Field, sent sdk.Values) sdk.Values {
	values, invalid := modules.CheckForm(fields, sent)
	for _, one := range invalid {
		delete(values, one.Field)
	}

	return values
}

func (p pages) askRun(ask sdk.Ask) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		id, ok := subjectOf(r)
		if !ok {
			return web.Abort(http.StatusNotFound)
		}
		about := id
		if !sdk.IsID(id) { // The audit trail has IDs of records.
			about = ""
		}
		sent, err := valuesOf(r)
		if err != nil {
			return web.Fail(err)
		}
		var goes *sdk.Goes
		var outcome modules.Outcome
		if about == "" {
			outcome.Details = map[string]any{"month": id}
		}

		return p.change(r, ask.Permission, ask.Name, &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
			asked, err := ask.Form(ctx, tx, id)
			if err != nil {
				return "", err
			}
			values, invalid := modules.CheckForm(asked.Fields, sent)
			if len(invalid) > 0 {
				return "", refusal(invalid)
			}
			if sent.Get(sdk.Confirmed) == "1" {
				values[sdk.Confirmed] = []string{"1"}
			}
			goes, err = ask.Run(ctx, tx, id, values)

			return about, err
		}, func() *web.Response {
			key := p.key("ask_" + ask.Name + "_done")
			if goes == nil {
				return p.back(r, outcome, key, nil)
			}
			if outcome.Key != "" {
				key = outcome.Key
			}

			to := p.address(r, goes.Kind, goes.ID, goes.Tab)
			if goes.ID == "" {
				to = p.addressOfNew(r, goes.Kind, goes.With)
			}

			return form.Done(r, to, key, outcome.Values)
		})
	}
}

// look answers what the form of a record would do, with what somebody wrote so far.
func (p pages) look(operation sdk.Operation) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		target, ok := targetOf(r, operation)
		if !ok {
			return web.Abort(http.StatusNotFound)
		}
		sent, err := valuesOf(r)
		if err != nil {
			return web.Fail(err)
		}
		p.refill(&target, sent)

		return p.answer(r, func(ctx context.Context, tx sdk.Tx, _ string) (any, error) {
			fields, err := p.Form(ctx, tx, target)
			if err != nil {
				return nil, err
			}

			return p.Look(ctx, tx, target, right(fields, sent))
		})
	}
}

// address opens a record of the module. Kind is empty for one of this kind.
func (p pages) address(r *web.Request, kind, id, tab string) string {
	res := p.Resource
	if kind != "" {
		res = services.From(r.Context()).Modules.Sibling(p.Resource, kind)
	}
	if res == nil {
		return ""
	}
	path := pages{res}.path() + "/" + id
	if tab != "" {
		path += "?tab=" + url.QueryEscape(tab)
	}

	return path
}

// addressOfNew opens the form of a new record of the module.
func (p pages) addressOfNew(r *web.Request, kind string, with map[string]string) string {
	query := url.Values{}
	for name, value := range with {
		query.Set(name, value)
	}

	return p.address(r, kind, "new", "") + "?" + query.Encode()
}

// askOf is what the screen needs for a question of another record of the module.
func (p pages) askOf(r *web.Request, turn *sdk.Turn) *sdk.TurnOther {
	res := services.From(r.Context()).Modules.Sibling(p.Resource, turn.Kind)
	if res == nil {
		return nil
	}
	other := &sdk.TurnOther{Address: pages{res}.path() + "/" + turn.ID, Texts: pages{res}.key("")}
	if at := slices.IndexFunc(res.Asks, func(ask sdk.Ask) bool { return ask.Name == turn.Ask }); at >= 0 {
		other.Danger, other.Looks = res.Asks[at].Danger, res.Asks[at].Look != nil
	}

	return other
}

func (p pages) fillTurns(r *web.Request, turns []sdk.Turn) {
	for i := range turns {
		turn := &turns[i]
		switch {
		case turn.Ask != "" && turn.ID != "":
			turn.Other = p.askOf(r, turn)
		case turn.Ask != "":
		case turn.ID != "":
			turn.Href = p.address(r, turn.Kind, turn.ID, turn.Tab)
		default:
			turn.Href = p.addressOfNew(r, turn.Kind, turn.With)
		}
	}
}

// turnsIn completes what a person may start on the page of a record: the addresses, and the fields of an ask in the page.
func (p pages) turnsIn(ctx context.Context, tx sdk.Tx, r *web.Request, id string, record *sdk.Record) error {
	fill := func(turns []sdk.Turn) { p.fillTurns(r, turns) }
	fill(record.Turns)
	for i := range record.Banners {
		fill(record.Banners[i].Turns)
	}
	for i := range record.Panels {
		panel := &record.Panels[i]
		fill(panel.Turns)
		if panel.Table != nil {
			for line := range panel.Table.Rows {
				fill(panel.Table.Rows[line].Turns)
			}
		}
		if panel.Kind != sdk.PanelAsk {
			continue
		}
		at := slices.IndexFunc(p.Asks, func(ask sdk.Ask) bool { return ask.Name == panel.Add })
		if at < 0 || !tx.Can(p.Asks[at].Permission) {
			return sdk.ErrNotFound
		}
		asked, err := p.Asks[at].Form(ctx, tx, id)
		if err != nil {
			return err
		}
		panel.Ask = asked
	}

	return nil
}

// around is where the form of a new record goes back to, when it is Inside another one.
func (p pages) around(r *web.Request, target sdk.Target) any {
	if p.Inside == "" || target.Operation != sdk.Create {
		return nil
	}
	id := target.With[p.Inside]
	if !sdk.IsID(id) {
		return nil
	}

	return sdk.Parent{Href: p.address(r, p.Inside, id, "")}
}
