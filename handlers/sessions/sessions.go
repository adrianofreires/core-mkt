// Package sessions shows people where they are signed in and lets them end those sessions.
package sessions

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
)

type entry struct {
	ID           string    `json:"id"`
	Browser      string    `json:"browser"`
	System       string    `json:"system"`
	IPAddress    string    `json:"ipAddress"`
	CreatedAt    time.Time `json:"createdAt"`
	LastActiveAt time.Time `json:"lastActiveAt"`
	Current      bool      `json:"current"`
}

// Index lists the person's sessions in this agency.
func Index(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	entries, err := Of(r, principal)
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "Sessions", "core.account.sessions", inertia.Props{"sessions": entries})
}

// Of returns where a person is signed in, for a page.
func Of(r *web.Request, principal *auth.Principal) ([]entry, error) {
	active, err := auth.NewSessionStore(db.From(r).Pool()).ActiveSessions(r, principal)
	if err != nil {
		return nil, err
	}
	entries := make([]entry, len(active))
	for i, s := range active {
		browser, system := device(s.UserAgent)
		entries[i] = entry{s.ID, browser, system, s.IPAddress, s.CreatedAt, s.LastActiveAt, s.ID == principal.SessionID}
	}

	return entries, nil
}

// Destroy ends one of the person's sessions.
func Destroy(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	err = auth.NewSessionStore(db.From(r).Pool()).EndSession(r, principal, r.PathValue("session"))
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/app/sessions")
}

// DestroyOthers ends every session of the person except the current one.
func DestroyOthers(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.NewSessionStore(db.From(r).Pool()).EndOtherSessions(r, principal); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/app/sessions")
}

// The first match wins: browsers name the ones that they descend from, and Android names Linux.
var (
	browsers = [][2]string{{"Edg", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"}, {"CriOS/", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}}
	systems  = [][2]string{{"Windows", "Windows"}, {"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Macintosh", "macOS"}, {"Android", "Android"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}}
)

// device names the browser and the system, or leaves them empty. It only helps people recognize
// their own devices: a browser can claim to be any other.
func device(userAgent string) (browser, system string) {
	find := func(known [][2]string) string {
		for _, k := range known {
			if strings.Contains(userAgent, k[0]) {
				return k[1]
			}
		}

		return ""
	}

	return find(browsers), find(systems)
}
