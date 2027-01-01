package records

import (
	"context"
	"encoding/json"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// readyRoutes show the records that the system prepared, and make those that a person confirms (EM-131).
func (p pages) readyRoutes(route *routing.Router) {
	route.Get(p.readyPath(), p.readyPage)
	route.Limits(web.Limits{Body: statementBody}).Timeout(importTime).Post(p.readyPath(), p.storeReady)
	if p.Ready.Turn != nil {
		route.Post(p.readyPath()+"/auto", p.turnReady)
	}
}

func (p pages) readyPath() string { return p.path() + "/ready" }

// preparing runs fn for whoever may confirm them. For the others there is nothing here.
func (p pages) preparing(r *web.Request, fn func(context.Context, sdk.Tx) error) func(context.Context, sdk.Tx) error {
	return func(ctx context.Context, tx sdk.Tx) error {
		if who, err := whoOf(r); err != nil || !p.Prepares(who.Principal) || !p.Ready.Sees(tx) {
			return sdk.ErrNotFound
		}

		return fn(ctx, tx)
	}
}

func (p pages) readyPage(r *web.Request) *web.Response {
	var ready *sdk.ReadyPage

	return p.read(r, p.preparing(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		ready, err = p.Ready.Look(ctx, tx, r.URL.Query().Get("month"))

		return err
	}), func(modules.Who) *web.Response {
		return page.Render(r, "RecordReady", p.key("ready"), inertia.Props{"path": p.path(), "texts": p.key(""), "ready": ready})
	})
}

// turnReady lets the system make them on its own, or not.
func (p pages) turnReady(r *web.Request) *web.Response {
	var sent struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	outcome := &modules.Outcome{Details: map[string]any{"on": sent.On}}
	if err := p.write(r, who, p.Write, "ready_auto", outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return "", p.preparing(r, func(ctx context.Context, tx sdk.Tx) error { return p.Ready.Turn(ctx, tx, sent.On) })(ctx, tx)
	}); err != nil {
		return failure(r, err)
	}

	return web.JSON(map[string]any{"on": sent.On})
}

func (p pages) storeReady(r *web.Request) *web.Response {
	// The answers come as one text, as those of an import do.
	var sent struct {
		Month   string `json:"month"`
		Answers string `json:"answers"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	var answers []sdk.ReadyAnswer
	if json.Unmarshal([]byte(sent.Answers), &answers) != nil {
		return web.Abort(http.StatusNotFound)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	made := 0
	for _, one := range answers {
		if one.Does == sdk.ReadyMake {
			made++
		}
	}
	outcome := &modules.Outcome{Details: map[string]any{"made": made, "answers": len(answers)}}
	if err := p.write(r, who, p.Write, "ready", outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return "", p.preparing(r, func(ctx context.Context, tx sdk.Tx) error {
			ready, err := p.Ready.Look(ctx, tx, sent.Month)
			if err != nil {
				return err
			}
			if err := modules.ReadyAnswers(ready, answers); err != nil {
				return err
			}

			return p.Ready.Save(ctx, tx, ready.Month, answers)
		})(ctx, tx)
	}); err != nil {
		return refusedStatement(r, err)
	}

	return web.JSON(map[string]any{"made": made})
}
