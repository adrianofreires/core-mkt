package middleware

import (
	"context"
	"crypto/rand"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/vite"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/reviews"
	"github.com/adrianofreires/core-mkt/services"
)

// SecurityHeaders sets the browser protections of every response. Pages load
// scripts and styles from the same origin only (ADR-04 / EM-36); the few inline
// tags that the server writes carry the request's nonce.
type SecurityHeaders struct{}

// videos are the only sites that a page has in a frame, when somebody presses play (EM-88).
var videos = " " + strings.Join(reviews.Embeds, " ")

// reaches are the addresses of the form of a service that receives money, which only the page with it may reach (EM-151).
type reaches struct{ scripts, frames, connects string }

type formKey struct{}

// UseForm lets this answer, and no other, use the code of a service.
func UseForm(ctx context.Context, scripts, frames, connects []string) {
	form, _ := ctx.Value(formKey{}).(*reaches)
	if form == nil || len(scripts) == 0 {
		return
	}
	form.scripts += " " + strings.Join(scripts, " ")
	form.frames += " " + strings.Join(frames, " ")
	form.connects += " " + strings.Join(connects, " ")
}

func (SecurityHeaders) Handle(r *web.Request, next web.Next) *web.Response {
	nonce := rand.Text()
	form := &reaches{}
	res := next(r.WithContext(context.WithValue(vite.WithCSPNonce(r.Context(), nonce), formKey{}, form)))

	headers := map[string]string{
		"Cross-Origin-Opener-Policy": "same-origin",
		"Permissions-Policy":         "camera=(), geolocation=(), microphone=()",
		// Guest links and password resets carry a token in the path.
		"Referrer-Policy":        "same-origin",
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
	}
	if !usesViteServer(r) {
		// The browser sends files to the storage of the server, and opens them there (EM-86).
		files := ""
		if disk := services.From(r.Context()).Disk; disk != nil && disk.Files != nil {
			files = " " + disk.Files.Origin()
		}
		headers["Content-Security-Policy"] = "default-src 'self'; " +
			"script-src 'self' 'nonce-" + nonce + "'" + form.scripts + "; " +
			"style-src 'self' 'nonce-" + nonce + "'; " +
			"img-src 'self' data:" + files + "; " +
			"connect-src 'self'" + files + form.connects + "; media-src 'self'" + files + "; frame-src 'self'" + files + videos + form.frames + "; " +
			"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
	}
	if r.IsSecure() {
		// Without includeSubDomains: the agency owns the domain and may serve
		// other sites below it.
		headers["Strict-Transport-Security"] = "max-age=31536000"
	}
	for name, value := range headers {
		if res.Header.Get(name) == "" {
			res.Header.Set(name, value)
		}
	}

	return res
}

// usesViteServer reports whether the page loads its code from the Vite
// development server, which needs another origin and inline styles.
func usesViteServer(r *web.Request) bool {
	cfg := config.From(r)
	if cfg.App.Env != config.Local {
		return false
	}
	_, running := vite.New(cfg.App.PublicPath()).HotURL()

	return running
}
