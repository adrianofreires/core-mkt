// Package search answers the search that every page of the agency has.
package search

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is the address of the search.
const Path = "/app/search"

// maxText is the same as the longest search of a list, which opens with the text of this one.
const maxText = 100

// Index looks for the text "q" in every kind of record that the person reads.
func Index(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	text := strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(r.URL.Query().Get("q"), ""), "\x00", ""))
	if utf8.RuneCountInString(text) > maxText {
		return web.Abort(http.StatusUnprocessableEntity)
	}
	who := modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}

	return web.JSON(map[string]any{"found": services.From(r.Context()).Modules.Search(r.Context(), db.From(r).Pool(), who, text)})
}
