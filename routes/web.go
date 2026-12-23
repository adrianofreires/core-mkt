package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/start"
	"github.com/adrianofreires/core-mkt/handlers/translations"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", start.Show)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}

// Bare holds the routes without a session or cookies.
func Bare(route *routing.Router, cfg *config.Config) {
	route.Get("/i18n/{version}/{file}", translations.Show)
}
