package welcome

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

// Show renders the showcase of the three shells, until the login screen
// replaces it.
func Show(r *web.Request) *web.Response {
	return inertia.Render("Welcome", inertia.Props{})
}
