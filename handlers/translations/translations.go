package translations

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/services"
)

// URL returns the address of the catalog in the language of the request. It changes with the texts,
// so browsers may keep each one forever.
func URL(ctx context.Context) string {
	return "/i18n/" + services.Texts(ctx).Version() + "/" + middleware.CurrentLocale(ctx) + ".json"
}

// Show answers the browser with the texts of one language (ADR-04).
func Show(r *web.Request) *web.Response {
	locale, isJSON := strings.CutSuffix(r.PathValue("file"), ".json")
	file, ok := services.Texts(r.Context()).File(locale)
	if !ok || !isJSON {
		return web.Abort(http.StatusNotFound)
	}

	// A page of the previous release may ask an updated server for old texts.
	// It gets the current ones, but must not keep them under that address.
	cache := "no-store"
	if r.PathValue("version") == services.Texts(r.Context()).Version() {
		cache = "public, max-age=31536000, immutable"
	}

	return (&web.Response{Status: http.StatusOK, Header: http.Header{}, Body: file}).
		WithHeader("Content-Type", "application/json").
		WithHeader("Cache-Control", cache)
}
