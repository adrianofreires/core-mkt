package commands

import (
	"context"
	"errors"
	"os"

	"go.laravel.com/console"

	"github.com/adrianofreires/core-mkt/services"
)

// VaultCheck proves that VAULT_KEYS opens the secrets of a backup, before it replaces a database.
type VaultCheck struct{}

func (*VaultCheck) Name() string { return "vault:check" }

func (*VaultCheck) Description() string {
	return "Check that VAULT_KEYS opens the encrypted secrets that come in the standard input (used by the restore)"
}

func (*VaultCheck) Run(ctx context.Context, c *console.Console) error {
	keys := services.From(ctx).VaultKeys
	if keys == nil {
		return errors.New("VAULT_KEYS is empty")
	}
	if err := keys.Check(os.Stdin); err != nil {
		return err
	}
	c.Success("The master key opens the secrets.")

	return nil
}
