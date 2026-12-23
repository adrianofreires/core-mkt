package form

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
)

// KeepToken stores the token that the browser took from a link in its encrypted session, under key,
// and goes to the page that uses it. No address and no log line ever holds the token.
func KeepToken(r *web.Request, key, path string) *web.Response {
	var fields struct {
		Token string `json:"token"`
	}
	if err := r.ValidateInto(&fields, rule.Field(&fields.Token, rule.Required, rule.Max(100))); err != nil {
		return web.Fail(err)
	}
	r.Session().Put(key, fields.Token)

	return web.Redirect(path)
}

// NewPassword is the rule for a password that someone chooses. Length matters more than symbols.
func NewPassword(r *web.Request, field *string) validation.FieldRules {
	message, err := Text(r, "core.auth.password_too_short", map[string]any{"min": auth.MinPasswordCharacters})
	if err != nil {
		message = ""
	}

	return rule.Field(field, rule.Required, rule.Password.Min(auth.MinPasswordCharacters).Message(message), rule.Max(auth.MaxPasswordBytes))
}
