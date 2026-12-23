package form

import (
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
)

// DataScope accepts the names of data scopes.
var DataScope = rule.In(names(auth.DataScopes)...)

// RoleName returns the name of a role in the language of the request.
func RoleName(r *web.Request, role auth.Role) (string, error) {
	if role.CustomName != "" {
		return role.CustomName, nil
	}

	return Text(r, role.NameKey, nil)
}

func names(scopes []auth.DataScope) []string {
	result := make([]string, len(scopes))
	for i, scope := range scopes {
		result[i] = string(scope)
	}

	return result
}
