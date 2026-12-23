package middleware

import (
	"log/slog"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/log"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
)

// RequestLog adds the agency to every log line of the request and writes one
// line when it finishes. That line has the route's pattern, never the path or the
// query: those can hold tokens and personal data (ADR-05).
type RequestLog struct{}

func (RequestLog) Handle(r *web.Request, next web.Next) *web.Response {
	started := time.Now()
	ctx := r.Context()
	if tenant, ok := tenancy.FromContext(ctx); ok {
		ctx = log.With(ctx, "tenant_id", tenant.TenantID)
	}

	res := next(r.WithContext(ctx))

	// In local development the framework already writes this line.
	if config.From(ctx).App.Env != config.Local {
		slog.InfoContext(ctx, "Request handled.",
			"method", r.Method,
			"route", r.Route().URI,
			"status", max(res.Status, 200),
			"duration_ms", float64(time.Since(started).Microseconds())/1000,
		)
	}

	return res
}
