package records

import (
	"bytes"
	"context"
	"net/http"
	"strconv"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
)

// signingRoutes adds what happens to a text that people sign (EM-108): see sdk.Signing. The package signings asks the module
// again whether each step may happen.
func (p pages) signingRoutes(route *routing.Router) {
	if p.Paper.Signing == nil {
		return
	}
	base := p.path() + "/{record}/signing"
	route.Get(base+"/{number}/pdf", p.signedPaper)
	route.Middleware(middleware.RequireModule{Permission: p.Write}).Group(func(route *routing.Router) {
		for path, step := range map[string]string{
			"": sdk.SignPrepare, "/signatures": sdk.SignPerson, "/voids": sdk.SignVoid, "/refusals": sdk.SignRefuse, "/waiting": sdk.SignWait, "/draft": sdk.SignReopen, "/files": sdk.SignFile,
		} {
			route.Post(base+path, p.sign(step))
		}
	})
}

// signingIn adds the signing to the page of a record, on its tab.
func (p pages) signingIn(ctx context.Context, tx sdk.Tx, r *web.Request, id, tab string, props inertia.Props) (err error) {
	if p.Paper == nil || p.Paper.Signing == nil || p.Paper.Signing.Tab != tab {
		return nil
	}
	props["signing"], err = signings.PageOf(ctx, tx, p.Resource, id, files.StoreOf(r))

	return err
}

// signedPaper downloads the PDF of a version, which is always the same file. The audit trail records it.
func (p pages) signedPaper(r *web.Request) *web.Response {
	id := r.PathValue("record")
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || number < 1 || number > 1<<30 || !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var file []byte
	var code string
	return p.change(r, "", "exported", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		code, file, err = modules.SignedPaper(ctx, tx, p.Resource, id, number)

		return id, err
	}, func() *web.Response {
		return web.Attachment(code+"-v"+strconv.Itoa(number)+".pdf", bytes.NewReader(file))
	})
}

func (p pages) sign(step string) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		var sent struct {
			Stamp  *string `json:"stamp"`
			Seen   int     `json:"seen"`
			Until  *string `json:"until"`
			People []int   `json:"people"`
			On     *string `json:"on"`
			Place  *string `json:"place"`
			Event  *string `json:"event"`
			Why    *string `json:"why"`
			File   *string `json:"file"`
		}
		if err := r.BindInto(&sent); err != nil {
			return web.Fail(err)
		}
		id, file := r.PathValue("record"), textOf(sent.File)
		if !sdk.IsID(id) || file != "" && !sdk.IsID(file) {
			return web.Abort(http.StatusNotFound)
		}
		var outcome modules.Outcome

		return p.change(r, p.Write, "signing_"+step, &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
			return id, signings.Do(ctx, tx, p.Resource, id, signings.Step{
				Kind: step, Stamp: textOf(sent.Stamp), Seen: sent.Seen, Until: textOf(sent.Until), People: sent.People, On: textOf(sent.On), Place: textOf(sent.Place),
				Event: textOf(sent.Event), Why: textOf(sent.Why), File: file,
			})
		}, func() *web.Response { return p.back(r, outcome, "core.signing.done_"+step, nil) })
	}
}
