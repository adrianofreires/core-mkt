package settings

import (
	"io"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
)

// Papers has the letterhead of the documents, such as contracts.
func Papers(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	look, err := papers.Store{DB: db.From(r).Pool()}.Look(r.Context(), principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsPapers", "core.settings.papers", inertia.Props{
		"look": look, "places": papers.Places, "numbers": papers.Numbers, "keeps": papers.Keeps, "maxFooter": papers.MaxFooter, "maxMegabytes": picture.MaxBytes >> 20,
	})
}

// SavePapers changes the letterhead.
func SavePapers(r *web.Request) *web.Response {
	var fields struct {
		papers.Look
		File       *web.Upload `json:"file"`
		RemoveLogo bool        `json:"removeLogo"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	if !slices.Contains(papers.Places, fields.Place) || !slices.Contains(papers.Numbers, fields.Numbers) {
		return form.RefuseField(r, "place", "core.form.choose", nil)
	}
	if !slices.Contains(papers.Keeps, fields.Keep) {
		return form.RefuseField(r, "keep", "core.form.choose", nil)
	}
	invalid := func() *web.Response {
		return form.RefuseField(r, "file", "core.brand.logo_invalid", map[string]any{"max": picture.MaxBytes >> 20})
	}
	var file io.Reader
	if fields.File != nil {
		if fields.File.Size > picture.MaxBytes {
			return invalid()
		}
		opened, err := fields.File.Open()
		if err != nil {
			return web.Fail(err)
		}
		defer opened.Close()
		file = opened
	}

	return change(r, page.PapersPath, "core.paper.look_saved", invalid, func(p *auth.Principal) error {
		return papers.Store{DB: db.From(r).Pool()}.SaveLook(r.Context(), p, papers.Change{Look: fields.Look, File: file, Remove: fields.RemoveLogo}, r.IP())
	})
}
