package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// dropStarterUsersTable removes the users table that the framework's starter
// project created. Identities live in core.users, with one password per agency
// in core.user_credentials (EM-39, EM-44). New databases never had the table.
func dropStarterUsersTable(ctx context.Context) error {
	return schema.DropIfExists(ctx, "users")
}
