package middleware

import (
	"context"
	"errors"
	"log/slog"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
)

// Tenancy finds the agency that owns the request's domain, and answers 404 for
// any other domain (ADR-01). The framework has already replaced the host with
// the forwarded one when the request came through a trusted proxy.
func Tenancy() web.Middleware {
	return web.WrapMiddleware(tenancy.Middleware(tenancy.MiddlewareConfig{Resolver: resolver{}}))
}

// resolver uses the connection of the request's application.
type resolver struct{}

func (resolver) ResolveHost(ctx context.Context, hostname string) (*tenancy.ResolvedTenant, error) {
	tenant, err := tenancy.NewPostgresResolver(db.From(ctx).Pool()).ResolveHost(ctx, hostname)
	switch {
	case errors.Is(err, tenancy.ErrTenantNotFound):
		slog.InfoContext(ctx, "No active agency on this domain.", "host", hostname)
	case err != nil && !errors.Is(err, tenancy.ErrInvalidHost):
		// The visitor gets a plain 503, so the cause is only in the log.
		laravel.Report(ctx, err)
	}

	return tenant, err
}
