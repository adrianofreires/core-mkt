package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/home"
	"github.com/adrianofreires/core-mkt/handlers/sessions"
	"github.com/adrianofreires/core-mkt/handlers/signin"
	"github.com/adrianofreires/core-mkt/handlers/translations"
	"github.com/adrianofreires/core-mkt/middleware"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", home.Root)

	route.Get(middleware.SignInPath, signin.Show)
	route.Post(middleware.SignInPath, signin.Store)

	route.Middleware(middleware.RequireSignIn{}).Group(func(route *routing.Router) {
		route.Post("/auth/agency/logout", signin.Destroy)

		route.Get("/app", home.Show)
		route.Get("/app/sessions", sessions.Index)
		route.Delete("/app/sessions", sessions.DestroyOthers)
		route.Delete("/app/sessions/{session}", sessions.Destroy)
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}

// Bare holds the routes without a session or cookies.
func Bare(route *routing.Router, cfg *config.Config) {
	route.Get("/i18n/{version}/{file}", translations.Show)
}
