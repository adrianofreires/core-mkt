package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/database/migrations"
	"github.com/adrianofreires/core-mkt/internal/core/schema"
	"github.com/adrianofreires/core-mkt/services"
)

const readinessPath = "/ready"

var (
	errDatabaseBehind = errors.New("the database is behind this version of the application: run erp:migrate")
	errNoVaultKeys    = errors.New("VAULT_KEYS is empty: fill it with a key from vault:key")
)

// Readiness answers GET /ready and refuses every other request while the
// database lacks a migration of this binary, or without the master key (ADR-07). A database ahead of the
// binary is accepted, so that a deploy can be rolled back.
type Readiness struct {
	migrated atomic.Bool
}

func (m *Readiness) Handle(r *web.Request, next web.Next) *web.Response {
	probe := r.URL.Path == readinessPath
	if !probe && m.migrated.Load() {
		return next(r)
	}

	if err := m.check(r.Context()); err != nil {
		laravel.Report(r.Context(), err)

		return web.Text("service temporarily unavailable\n").
			WithStatus(http.StatusServiceUnavailable).
			WithHeader("Cache-Control", "no-store").
			WithHeader("Retry-After", "5")
	}
	if probe {
		return web.Text("ready\n").WithHeader("Cache-Control", "no-store")
	}

	return next(r)
}

// check reaches the database every time, and compares migrations until they
// match once: only a new binary can bring more.
func (m *Readiness) check(ctx context.Context) error {
	if services.From(ctx).VaultKeys == nil {
		return errNoVaultKeys
	}
	conn := db.From(ctx)
	if m.migrated.Load() {
		if err := conn.Pool().PingContext(ctx); err != nil {
			return fmt.Errorf("reach the database: %w", err)
		}

		return nil
	}

	framework, err := db.Migrator{DB: conn, Migrations: migrations.All}.Status(ctx)
	if err != nil {
		return fmt.Errorf("read the framework migrations: %w", err)
	}
	for _, migration := range framework {
		if migration.Registered && migration.Batch == 0 {
			return errDatabaseBehind
		}
	}
	pending, err := schema.PendingCore(ctx, conn.Pool())
	if err != nil {
		return err
	}
	fromModules, err := services.From(ctx).Modules.Pending(ctx, conn.Pool())
	if err != nil {
		return err
	}
	if pending+fromModules > 0 {
		return errDatabaseBehind
	}
	m.migrated.Store(true)

	return nil
}
