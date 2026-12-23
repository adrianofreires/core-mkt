package commands

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"time"

	"go.laravel.com/console"

	"github.com/adrianofreires/core-mkt/internal/core/vault"
)

// VaultKey makes a master key for VAULT_KEYS.
type VaultKey struct{}

func (*VaultKey) Name() string { return "vault:key" }

func (*VaultKey) Description() string {
	return "Print a new master key for VAULT_KEYS, which encrypts secrets in the database"
}

func (*VaultKey) Run(_ context.Context, c *console.Console) error {
	key := make([]byte, vault.AES256KeySize)
	_, _ = rand.Read(key) // Never fails.
	// The name tells the keys apart when a new one joins the list.
	c.Line("k" + time.Now().UTC().Format("20060102150405") + ":" + base64.StdEncoding.EncodeToString(key))

	return nil
}
