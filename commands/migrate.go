package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"

	"github.com/adrianofreires/core-mkt/database/migrations"
	"github.com/adrianofreires/core-mkt/internal/core/schema"
)

// MigratorConnection names the database connection that logs in as the owner of
// the schemas (erp_migrator). It exists only where DATABASE_MIGRATION_URL is
// set, which must not include the app and worker containers.
const MigratorConnection = "migrator"

// Migrate brings the whole database up to date: the framework's tables first,
// then the Core's (ADR-02). The framework's own migrate command knows only the
// former.
type Migrate struct {
	force bool
}

func (*Migrate) Name() string { return "erp:migrate" }

func (*Migrate) Description() string {
	return "Run every pending migration: framework, then Core"
}

func (m *Migrate) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&m.force, "force", false, "Run without asking in production")
}

func (m *Migrate) Run(ctx context.Context, c *console.Console) error {
	if config.From(ctx).Database.Connections[MigratorConnection].URL == "" {
		return errors.New("DATABASE_MIGRATION_URL is not set: migrations need the role that owns the schemas, never the one in DATABASE_URL")
	}
	if ok, err := c.ConfirmToProceed(ctx, m.force); err != nil {
		return err
	} else if !ok {
		return console.Exit(1)
	}

	ctx = db.Connection(ctx, MigratorConnection)
	conn := db.From(ctx)
	if err := requireSchemaOwner(ctx, conn); err != nil {
		return err
	}

	framework, err := db.Migrator{
		DB:         conn,
		Migrations: migrations.All,
		Starting:   func(name string) { c.Step("Migrating `" + name + "`...") },
	}.Migrate(ctx)
	if err != nil {
		return fmt.Errorf("framework migrations: %w", err)
	}

	core, err := schema.ApplyCore(ctx, conn.Pool())
	if err != nil {
		return fmt.Errorf("core migrations: %w", err)
	}

	if framework+core == 0 {
		c.Info("The database is already up to date.")

		return nil
	}
	c.Successf("Migrations applied: %d framework, %d Core.", framework, core)

	return nil
}

// requireSchemaOwner rejects a login that would create tables in the wrong
// place or without the grants of erp_app. Default privileges apply only to
// tables that the schema's owner creates, so a superuser is refused too.
func requireSchemaOwner(ctx context.Context, conn *db.DB) error {
	ready, err := conn.SelectOne[bool](ctx, `
		SELECT COALESCE(current_schema() = 'framework', false) AND count(*) = 2
		FROM pg_namespace
		WHERE nspname IN ('framework', 'core') AND pg_get_userbyid(nspowner) = current_user`)
	if err != nil {
		return fmt.Errorf("connect with DATABASE_MIGRATION_URL: %w", err)
	}
	if !ready {
		return errors.New("DATABASE_MIGRATION_URL must log in as the owner of the framework and core schemas, with search_path=framework: run database/init/01-bootstrap.sql first and use erp_migrator")
	}

	return nil
}
