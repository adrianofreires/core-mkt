package records

import (
	"bytes"
	"context"
	"net/http"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// signingRoutes adds what happens to a text that people sign (EM-108): see sdk.Signing. The package signings asks the module
// again whether each step may happen.
func (p pages) signingRoutes(route *routing.Router) {
	if p.Paper.Signing == nil {
		return
	}
	base := p.path() + "/{record}/signing"
	route.Get(base+"/{number}/pdf", p.signedPaper)
	route.Get(base+"/{number}/signed", p.signedCopy)
	route.Middleware(middleware.RequireModule{Permission: p.Write}).Group(func(route *routing.Router) {
		for path, step := range map[string]string{
			"": sdk.SignPrepare, "/signatures": sdk.SignPerson, "/voids": sdk.SignVoid, "/refusals": sdk.SignRefuse, "/waiting": sdk.SignWait, "/draft": sdk.SignReopen, "/files": sdk.SignFile,
			"/sendings": sdk.SignSend, "/emails": sdk.SignMove, "/reminders": sdk.SignRemind, "/answers": sdk.SignAnswer,
		} {
			route.Post(base+path, p.sign(step))
		}
		route.Post(base+"/links", p.signLink)
	})
}

// signingIn adds the signing to the page of a record, on its tab.
func (p pages) signingIn(ctx context.Context, tx sdk.Tx, r *web.Request, id, tab string, props inertia.Props) (err error) {
	if p.Paper == nil || p.Paper.Signing == nil || !p.Paper.Sees(tx) {
		return nil
	}
	switch tab {
	case p.Paper.Tab:
		props["signing"], err = Signings(r).PageOf(ctx, tx, p.Resource, id)
	case p.Paper.Signing.History:
		props["versions"], err = Signings(r).VersionsOf(ctx, tx, p.Resource, id)
	}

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

// signedCopy downloads the PDF with the page of the signatures, as everyone received it.
func (p pages) signedCopy(r *web.Request) *web.Response {
	id := r.PathValue("record")
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || number < 1 || number > 1<<30 || !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var file []byte
	var code string

	return p.change(r, "", "exported", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		code, file, err = Signings(r).SignedCopy(ctx, tx, p.Resource, id, number)

		return id, err
	}, func() *web.Response {
		name, err := form.Text(r, "core.sign.copy_name", map[string]any{"code": code, "number": number})
		if err != nil {
			return web.Fail(err)
		}

		return web.Attachment(name+".pdf", bytes.NewReader(file))
	})
}

// signLink answers with a new link of somebody, once: nothing else ever has it.
func (p pages) signLink(r *web.Request) *web.Response {
	var sent struct {
		Person int `json:"person"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	root, err := middleware.PortalRoot(r)
	if err != nil {
		return web.Fail(err)
	}
	var path string

	return p.change(r, p.Write, "signing_link", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		path, err = Signings(r).Copy(ctx, tx, p.Resource, id, sent.Person)

		return id, err
	}, func() *web.Response {
		return web.JSON(map[string]string{"link": root + path}).WithHeader("Cache-Control", "no-store")
	})
}

// Signings returns the store of what people sign, on this server.
func Signings(r *web.Request) *signings.Store {
	all := services.From(r.Context())

	return &signings.Store{DB: db.From(r).Pool(), Reg: all.Modules, Files: files.StoreOf(r), Door: all.Portal}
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
			Email  *string `json:"email"`
			// Sending is how the version goes to who signs it.
			Sending *struct {
				To []struct {
					Person int     `json:"person"`
					Email  *string `json:"email"`
				} `json:"to"`
				Order   *string `json:"order"`
				Code    bool    `json:"code"`
				Until   *string `json:"until"`
				Message *string `json:"message"`
			} `json:"sending"`
		}
		if err := r.BindInto(&sent); err != nil {
			return web.Fail(err)
		}
		id, file := r.PathValue("record"), textOf(sent.File)
		if !sdk.IsID(id) || file != "" && !sdk.IsID(file) {
			return web.Abort(http.StatusNotFound)
		}
		var outcome modules.Outcome
		var sending *signings.Sending
		if one := sent.Sending; one != nil {
			sending = &signings.Sending{Order: textOf(one.Order), Code: one.Code, Until: textOf(one.Until), Message: textOf(one.Message)}
			for _, to := range one.To {
				sending.To = append(sending.To, signings.To{Person: to.Person, Email: textOf(to.Email)})
			}
		}

		return p.change(r, p.Write, "signing_"+step, &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
			return id, Signings(r).Do(ctx, tx, p.Resource, id, signings.Step{
				Kind: step, Stamp: textOf(sent.Stamp), Seen: sent.Seen, Until: textOf(sent.Until), People: sent.People, On: textOf(sent.On), Place: textOf(sent.Place),
				Event: textOf(sent.Event), Why: textOf(sent.Why), File: file, Sending: sending, Email: textOf(sent.Email),
			})
		}, func() *web.Response { return p.back(r, outcome, "core.signing.done_"+step, nil) })
	}
}
