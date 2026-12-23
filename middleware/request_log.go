package middleware

import (
	"context"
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

// HidePath removes the path that the framework adds to the lines of failed requests, for the same
// reason. The request_id of the line leads to the one with the route.
func HidePath(next slog.Handler) slog.Handler { return hidePath{next} }

type hidePath struct{ slog.Handler }

func (h hidePath) Handle(ctx context.Context, record slog.Record) error {
	clean := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key != "path" {
			clean.AddAttrs(attr)
		}

		return true
	})

	return h.Handler.Handle(ctx, clean)
}

func (h hidePath) WithAttrs(attrs []slog.Attr) slog.Handler {
	return hidePath{h.Handler.WithAttrs(attrs)}
}
func (h hidePath) WithGroup(name string) slog.Handler { return hidePath{h.Handler.WithGroup(name)} }
