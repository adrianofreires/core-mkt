package commands

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// VaultRotate moves every secret to the first key of VAULT_KEYS, so that an older key can leave the list.
type VaultRotate struct {
	batch int
}

func (*VaultRotate) Name() string { return "vault:rotate" }

func (*VaultRotate) Description() string {
	return "Move every encrypted secret to the first key of VAULT_KEYS. It can stop and start again"
}

func (c *VaultRotate) Flags(flags *flag.FlagSet) {
	flags.IntVar(&c.batch, "batch", 200, "How many secrets change in each transaction")
}

func (c *VaultRotate) Run(ctx context.Context, out *console.Console) error {
	all := services.From(ctx)
	if all.VaultKeys == nil {
		return errors.New("VAULT_KEYS is empty")
	}
	if all.ControlURL == "" {
		return errors.New("DATABASE_CONTROL_URL is not set: only the erp_control role knows every agency")
	}
	control, err := db.Open(db.Config{URL: all.ControlURL, MaxConnections: 1}, postgres.Driver)
	if err != nil {
		return fmt.Errorf("DATABASE_CONTROL_URL: %w", err)
	}
	defer control.Close()

	// Also the agencies that are suspended: their secrets come back with them.
	var tenants []string
	err = rls.WithControlPlaneTx(ctx, control.Pool(), &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM core.tenants ORDER BY id`)
		tenants, err = sdk.Collect(rows, err, func(rows sdk.Scanner, id *string) error { return rows.Scan(id) })

		return err
	})
	if err != nil {
		return err
	}

	primary := all.VaultKeys.PrimaryKeyID()
	done, err := vault.Rotate(ctx, db.From(ctx).Pool(), all.VaultKeys, tenants, c.batch, func(so vault.Rotated) error {
		out.Infof("%d secrets moved to the key %q so far.", so.Moved, primary)

		return ctx.Err()
	})
	if err != nil {
		return fmt.Errorf("%w. %d secrets moved before that, and they stay moved: run the command again to go on", err, done.Moved)
	}
	if done.Failed > 0 {
		return fmt.Errorf("%d secrets moved to the key %q, but %d open with no key of VAULT_KEYS: keep every key until you find theirs", done.Moved, primary, done.Failed)
	}
	out.Successf("%d secrets moved. Every secret that the application reads is under the key %q.", done.Moved, primary)

	return nil
}
