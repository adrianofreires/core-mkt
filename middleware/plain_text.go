package middleware

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
	"go.laravel.com/web"
)

// NotText is an error of PostgreSQL about a text that it does not take: one with the character zero, or with bytes that are
// not UTF-8. Nobody types them, so it is a mistake of who sends one, and not a failure of the server.
func NotText(err error) bool {
	refused, ok := errors.AsType[*pgconn.PgError](err)

	return ok && (refused.Code == "22021" || refused.Code == "22P05")
}

// RefuseNotText answers for a text of [NotText]. It never takes the character away: a password without one of its characters
// would be another password.
func RefuseNotText(r *web.Request, res *web.Response, err error) *web.Response {
	switch {
	case !NotText(err):
		return res
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		return res.WithStatus(http.StatusNotFound)
	default:
		return res.WithStatus(http.StatusUnprocessableEntity)
	}
}
