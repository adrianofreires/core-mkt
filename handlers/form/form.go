// Package form holds what the forms of the ERP share: messages above the fields and limits.
package form

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"strings"
	"time"

	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/services"
)

// Text returns a text of the catalog in the language of the request.
func Text(r *web.Request, key string, values map[string]any) (string, error) {
	return services.Texts(r.Context()).Translate(middleware.CurrentLocale(r.Context()), key, values)
}

// Refuse returns to the form with a message above its fields.
func Refuse(r *web.Request, key string, values map[string]any) *web.Response {
	return RefuseField(r, "form", key, values)
}

// RefuseField returns to the form with a message at one of its fields.
func RefuseField(r *web.Request, field, key string, values map[string]any) *web.Response {
	message, err := Text(r, key, values)
	if err != nil {
		return web.Fail(err)
	}

	return web.Invalid(field, message)
}

// Done goes to a page that shows a message once.
func Done(r *web.Request, path, key string, values map[string]any) *web.Response {
	message, err := Text(r, key, values)
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(path).With("status", message)
}

// Image serves a PNG whose address has its checksum: another image has another address.
func Image(drawn []byte) *web.Response {
	return web.Attachment("logo.png", bytes.NewReader(drawn)).WithHeader("Content-Disposition", "inline").
		WithHeader("Content-Type", "image/png").WithHeader("Cache-Control", "private, max-age=31536000, immutable")
}

// Limit is how often something may happen for a key.
type Limit struct {
	Key string
	Per rate.Limit
}

// Key joins the parts of a limit's key and hides them, such as an e-mail or an address, which the
// cache would otherwise keep.
func Key(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))

	return "form:" + hex.EncodeToString(sum[:])
}

// Throttle counts an attempt against each limit. It returns the refusal, or nil to go on.
func Throttle(r *web.Request, limits ...Limit) *web.Response {
	for _, limit := range limits {
		_, err := rate.Attempt(r, limit.Key, limit.Per)
		if refused, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return Refuse(r, "core.auth.too_many_attempts", map[string]any{"minutes": minutes(refused.RetryAfter)})
		}
		if err != nil {
			return web.Fail(err)
		}
	}

	return nil
}

func minutes(wait time.Duration) int { return max(1, int(math.Ceil(wait.Minutes()))) }
