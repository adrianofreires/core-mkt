package tenancy

import (
	"errors"
	"net/http"
)

// MiddlewareConfig configures the domain-based tenancy HTTP middleware (ADR-01 / EM-05 / EM-10).
type MiddlewareConfig struct {
	// Resolver performs verified domain -> tenant lookups. Required.
	Resolver Resolver

	// TrustForwardedHost enables reading X-Forwarded-Host before r.Host.
	// Keep false unless the application sits exclusively behind a trusted reverse proxy
	// that strips client-supplied X-Forwarded-Host headers.
	TrustForwardedHost bool

	// NotFoundHandler renders the uniform anti-spoofing 404 response for invalid hosts,
	// unknown/unverified/suspended tenants, and out-of-scope routes.
	// If nil, DefaultNotFoundHandler is used.
	NotFoundHandler http.Handler
}

// DefaultNotFoundHandler writes an identical, non-cacheable 404 response to prevent
// attackers from fingerprinting tenant existence, verification status, or domain scope.
func DefaultNotFoundHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("404 page not found\n"))
}

// Middleware resolves the tenant from the incoming Host header, enforces the domain HostScope
// against the normalized request path, sets Vary: Host, and injects ResolvedTenant into r.Context().
func Middleware(cfg MiddlewareConfig) func(http.Handler) http.Handler {
	notFound := cfg.NotFoundHandler
	if notFound == nil {
		notFound = http.HandlerFunc(DefaultNotFoundHandler)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			surface := ClassifyRoute(r.URL.Path)

			// Infrastructure liveness/readiness probes bypass tenant lookup completely.
			if surface == SurfaceHealth {
				ctx := WithRouteSurface(r.Context(), surface)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			// Multi-tenant responses must always vary by Host for CDN/proxy safety.
			w.Header().Add("Vary", "Host")

			if cfg.Resolver == nil {
				writeServiceUnavailable(w)
				return
			}

			host, err := ExtractRequestHost(r, cfg.TrustForwardedHost)
			if err != nil {
				notFound.ServeHTTP(w, r)
				return
			}

			rt, err := cfg.Resolver.ResolveHost(r.Context(), host)
			if err != nil {
				if errors.Is(err, ErrTenantNotFound) || errors.Is(err, ErrInvalidHost) {
					notFound.ServeHTTP(w, r)
					return
				}
				// Infrastructure failure (e.g. database unreachable): fail closed with 503.
				writeServiceUnavailable(w)
				return
			}
			if rt == nil || rt.TenantID == "" {
				notFound.ServeHTTP(w, r)
				return
			}

			if !IsSurfaceAllowed(rt.HostScope, surface) {
				notFound.ServeHTTP(w, r)
				return
			}

			ctx := WithResolvedTenant(r.Context(), rt)
			ctx = WithRouteSurface(ctx, surface)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func writeServiceUnavailable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte("service temporarily unavailable\n"))
}
