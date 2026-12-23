package middleware

import (
	"context"
	"strings"

	"go.laravel.com/lang"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
)

// Locale chooses the language of the request: the agency's, then the browser's, then English
// (ADR-04). The person's own choice comes first once there is a login.
type Locale struct{}

func (Locale) Handle(r *web.Request, next web.Next) *web.Response {
	var agency string
	if tenant, ok := tenancy.FromContext(r.Context()); ok {
		agency = tenant.DefaultLocale
	}
	locale := i18n.Core().Match(agency, r.PreferredLocale())

	// The framework names its files pt_BR.
	return next(r.WithContext(lang.WithLocale(r.Context(), strings.ReplaceAll(locale, "-", "_"))))
}

// CurrentLocale returns the language that Locale chose, such as "pt-BR".
func CurrentLocale(ctx context.Context) string {
	return i18n.Core().Match(lang.Locale(ctx))
}
