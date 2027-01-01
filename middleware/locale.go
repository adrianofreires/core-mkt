package middleware

import (
	"context"
	"strings"

	"go.laravel.com/lang"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
)

// Locale chooses the language of the request: the person's, then the agency's, then the browser's,
// then English (ADR-04).
type Locale struct{}

func (Locale) Handle(r *web.Request, next web.Next) *web.Response {
	var person, agency string
	if principal, ok := auth.PrincipalFromContext(r.Context()); ok {
		person = principal.Locale
	} else if principal, ok := auth.PendingPrincipalFromContext(r.Context()); ok {
		person = principal.Locale
	} else if in, ok := guest.InsideOf(r.Context()); ok {
		person = in.Locale
	}
	if tenant, ok := tenancy.FromContext(r.Context()); ok {
		agency = tenant.DefaultLocale
	}
	locale := i18n.Core().Match(person, agency, r.PreferredLocale())

	// The framework names its files pt_BR.
	return next(r.WithContext(lang.WithLocale(r.Context(), strings.ReplaceAll(locale, "-", "_"))))
}

// CurrentLocale returns the language that Locale chose, such as "pt-BR".
func CurrentLocale(ctx context.Context) string {
	return i18n.Core().Match(lang.Locale(ctx))
}

// InLocale is the same request in another language: that of a client whom the agency wrote to.
func InLocale(r *web.Request, locale string) *web.Request {
	return r.WithContext(lang.WithLocale(r.Context(), strings.ReplaceAll(i18n.Core().Match(locale), "-", "_")))
}
