package translations

import (
	"net/http"
	"strings"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
)

// URL returns the address of a language's catalog. It changes with the texts,
// so browsers may keep each one forever.
func URL(locale string) string {
	return "/i18n/" + i18n.Core().Version() + "/" + locale + ".json"
}

// Show answers the browser with the texts of one language (ADR-04).
func Show(r *web.Request) *web.Response {
	locale, isJSON := strings.CutSuffix(r.PathValue("file"), ".json")
	file, ok := i18n.Core().File(locale)
	if !ok || !isJSON {
		return web.Abort(http.StatusNotFound)
	}

	// A page of the previous release may ask an updated server for old texts.
	// It gets the current ones, but must not keep them under that address.
	cache := "no-store"
	if r.PathValue("version") == i18n.Core().Version() {
		cache = "public, max-age=31536000, immutable"
	}

	return (&web.Response{Status: http.StatusOK, Header: http.Header{}, Body: file}).
		WithHeader("Content-Type", "application/json").
		WithHeader("Cache-Control", cache)
}
