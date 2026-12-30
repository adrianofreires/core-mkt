package records

import (
	"bytes"
	"context"
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/paper"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
)

// paperRoutes adds the text of the records that become a document: see sdk.Paper. Everything about it asks the module
// whether the person may read it, and answers 404 when they may not.
func (p pages) paperRoutes(route *routing.Router) {
	route.Get(p.path()+"/paper-records", p.paperRecords)
	base := p.path() + "/{record}/paper"
	route.Get(base, p.paperNow)
	route.Get(base+"/pdf", p.paperFile)
	route.Get(base+"/versions", p.paperVersions)
	route.Get(base+"/models", p.paperModels)
	route.Middleware(middleware.RequireModule{Permission: p.Write}).Group(func(route *routing.Router) {
		route.Put(base, p.savePaper)
		route.Put(base+"/signers", p.savePaperSigners)
		route.Put(base+"/party", p.savePaperParty)
	})
}

// paperIn adds the text to the page of a record, on its tab.
func (p pages) paperIn(ctx context.Context, tx sdk.Tx, id, tab string, props inertia.Props) error {
	if p.Paper == nil || p.Paper.Tab != tab || !p.Paper.Sees(tx) {
		return nil
	}
	page, err := modules.PaperOf(ctx, tx, p.Resource, id)
	props["text"] = page

	return err
}

// answer reads something about the text of a record, as JSON.
func (p pages) answer(r *web.Request, read func(ctx context.Context, tx sdk.Tx, id string) (any, error)) *web.Response {
	id := r.PathValue("record")
	if id != "" && !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var found any
	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		found, err = read(ctx, tx, id)

		return err
	}, func(modules.Who) *web.Response {
		return web.JSON(found).WithHeader("Cache-Control", "no-store")
	})
}

// paperRecords finds the records whose data a template may show.
func (p pages) paperRecords(r *web.Request) *web.Response {
	text := []rune(clean(r.URL.Query().Get("q")))
	return p.answer(r, func(ctx context.Context, tx sdk.Tx, _ string) (any, error) {
		options, err := modules.OfferedPapers(ctx, tx, p.Resource, string(text[:min(len(text), maxQuery)]))

		return map[string]any{"options": options}, err
	})
}

func (p pages) paperNow(r *web.Request) *web.Response {
	return p.answer(r, func(ctx context.Context, tx sdk.Tx, id string) (any, error) {
		return modules.PaperOf(ctx, tx, p.Resource, id)
	})
}

func (p pages) paperVersions(r *web.Request) *web.Response {
	return p.answer(r, func(ctx context.Context, tx sdk.Tx, id string) (any, error) {
		all, err := modules.PaperVersions(ctx, tx, p.Resource, id)

		return map[string]any{"versions": append([]papers.Version{}, all...)}, err
	})
}

func (p pages) paperModels(r *web.Request) *web.Response {
	return p.answer(r, func(ctx context.Context, tx sdk.Tx, id string) (any, error) {
		all, err := modules.PaperModels(ctx, tx, p.Resource, id)

		return map[string]any{"models": append([]sdk.PaperModel{}, all...)}, err
	})
}

// paperFile downloads the text as PDF. The audit trail records it.
func (p pages) paperFile(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var letter *paper.Letter
	var kept []byte
	var code string
	return p.change(r, "", "exported", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		if code, kept, err = modules.SignedPaper(ctx, tx, p.Resource, id, 0); err != nil || kept != nil {
			return id, err
		}
		letter, err = modules.PaperLetter(ctx, tx, p.Resource, id)

		return id, err
	}, func() *web.Response {
		if kept != nil {
			return web.Attachment(code+".pdf", bytes.NewReader(kept))
		}
		file, err := paper.DrawText(*letter)
		if err != nil {
			return web.Fail(err)
		}

		return web.Attachment(letter.Code+".pdf", bytes.NewReader(file))
	})
}

func (p pages) savePaper(r *web.Request) *web.Response {
	var sent struct {
		Text string `json:"text"`
		// Seen is the revision that the person read. It is null when they already know of the change of someone else, and insist.
		Seen *int `json:"seen"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	if len(sent.Text) > 2*sdk.MaxPaper {
		return form.RefuseField(r, "text", "core.paper.too_long", nil)
	}
	seen := -1
	if sent.Seen != nil {
		seen = max(*sent.Seen, 0)
	}

	return p.changePaper(r, "core.paper.saved", func(ctx context.Context, tx sdk.Tx, id string) ([]modules.Invalid, error) {
		return nil, modules.SavePaper(ctx, tx, p.Resource, id, clean(sent.Text), seen)
	})
}

func (p pages) savePaperSigners(r *web.Request) *web.Response {
	var sent struct {
		Signers []papers.Signer `json:"signers"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	for i := range sent.Signers {
		one := &sent.Signers[i]
		one.Name, one.Job, one.Email, one.Document = clean(one.Name), clean(one.Job), clean(one.Email), clean(one.Document)
		if one.Signer != "" && !sdk.IsID(one.Signer) || one.Contact != "" && !sdk.IsID(one.Contact) {
			return web.Abort(http.StatusNotFound)
		}
	}

	return p.changePaper(r, "core.paper.signers_saved", func(ctx context.Context, tx sdk.Tx, id string) ([]modules.Invalid, error) {
		return modules.SaveSigners(ctx, tx, p.Resource, id, sent.Signers)
	})
}

func (p pages) savePaperParty(r *web.Request) *web.Response {
	var sent modules.PartyChange
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	for _, text := range []*string{sent.Name, sent.LegalName, sent.Country, sent.Document, sent.Email, sent.Phone} {
		if text != nil {
			*text = clean(*text)
		}
	}
	if at := sent.Address; at != nil {
		for _, text := range []*string{&at.Street, &at.Number, &at.Extra, &at.District, &at.City, &at.Region, &at.PostalCode} {
			*text = clean(*text)
		}
	}

	return p.changePaper(r, "core.paper.party_saved", func(ctx context.Context, tx sdk.Tx, id string) ([]modules.Invalid, error) {
		return modules.SaveParty(ctx, tx, p.Resource, id, sent)
	})
}

func (p pages) changePaper(r *web.Request, done string, fn func(ctx context.Context, tx sdk.Tx, id string) ([]modules.Invalid, error)) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var outcome modules.Outcome
	return p.change(r, p.Write, "saved", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		invalid, err := fn(ctx, tx, id)
		if err == nil && len(invalid) > 0 {
			err = refusal(invalid)
		}

		return id, err
	}, func() *web.Response { return p.back(r, outcome, done, nil) })
}

// paperLogo serves the logo of the documents to the team.
func paperLogo(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	drawn, err := papers.Store{DB: db.From(r).Pool()}.Logo(r.Context(), principal, r.PathValue("checksum"))
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return form.Image(drawn)
}
