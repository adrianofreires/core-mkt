// Package search answers the search that every page of the agency has.
package search

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is the address of the search.
const Path = "/app/search"

// maxText is the same as the longest search of a list, which opens with the text of this one.
const maxText = 100

// Index looks for the text "q" in the names of every kind of record that the person reads, or inside them when "in"
// is "texts". The page asks for both at once, so that the names never wait.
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

	reg, pool := services.From(r.Context()).Modules, db.From(r).Pool()
	if r.URL.Query().Get("in") == "texts" {
		return web.JSON(map[string]any{"found": reg.SearchTexts(r.Context(), pool, who, text, comments.Search)})
	}

	return web.JSON(map[string]any{"found": reg.Search(r.Context(), pool, who, text)})
}
