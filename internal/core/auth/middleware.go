package auth

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
)

// DefaultSessionCookieName is the host-locked session cookie name (no Domain attribute, Path=/).
const DefaultSessionCookieName = "__Host-coremkt_session"

// SessionMiddlewareConfig configures HTTP session authentication and surface-actor enforcement.
type SessionMiddlewareConfig struct {
	// Authenticator verifies session tokens against core.user_sessions. Required.
	Authenticator Authenticator

	// CookieName overrides DefaultSessionCookieName (useful in HTTP-only local dev).
	CookieName string

	// AllowBearerHeader enables extracting the session token from Authorization: Bearer <token>.
	AllowBearerHeader bool

	// UnauthorizedHandler handles missing/expired/revoked sessions. Defaults to 401 plain text.
	UnauthorizedHandler http.Handler

	// NotFoundHandler renders uniform anti-leak 404 responses for surface mismatches.
	NotFoundHandler http.Handler
}

// SessionMiddleware authenticates the request within the tenant resolved by tenancy.Middleware,
// enforces Agency vs. Portal actor separation, and injects both Principal and sdk.TenantContext.
func SessionMiddleware(cfg SessionMiddlewareConfig) func(http.Handler) http.Handler {
	cookieName := cfg.CookieName
	if cookieName == "" {
		cookieName = DefaultSessionCookieName
	}
	unauth := cfg.UnauthorizedHandler
	if unauth == nil {
		unauth = http.HandlerFunc(defaultUnauthorizedHandler)
	}
	notFound := cfg.NotFoundHandler
	if notFound == nil {
		notFound = http.HandlerFunc(tenancy.DefaultNotFoundHandler)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rt, err := tenancy.MustFromContext(r.Context())
			if err != nil {
				notFound.ServeHTTP(w, r)
				return
			}
			if cfg.Authenticator == nil {
				writeAuthError(w, http.StatusServiceUnavailable, "service temporarily unavailable\n")
				return
			}

			rawToken := extractSessionToken(r, cookieName, cfg.AllowBearerHeader)
			if rawToken == "" {
				unauth.ServeHTTP(w, r)
				return
			}

			principal, err := cfg.Authenticator.AuthenticateSession(r.Context(), rt.TenantID, rt.Hostname, rawToken)
			if err != nil {
				if errors.Is(err, ErrUnauthenticated) ||
					errors.Is(err, ErrSessionRevoked) ||
					errors.Is(err, ErrSessionExpired) ||
					errors.Is(err, ErrHostnameMismatch) {
					unauth.ServeHTTP(w, r)
					return
				}
				writeAuthError(w, http.StatusServiceUnavailable, "service temporarily unavailable\n")
				return
			}

			// Enforce strict Agency vs. Client Portal surface alignment.
			surface, ok := tenancy.SurfaceFromContext(r.Context())
			if !ok {
				surface = tenancy.ClassifyRoute(r.URL.Path)
			}
			if !isActorAllowedOnSurface(principal, surface) {
				notFound.ServeHTTP(w, r)
				return
			}

			ctx := WithPrincipal(r.Context(), principal)
			ctx = sdk.WithTenantContext(ctx, principal.ToTenantContext())
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// PreviewReadOnlyConfig configures the HTTP-layer Portal Preview mutation lock (ADR-01).
type PreviewReadOnlyConfig struct {
	// AllowedPostPaths lists explicit paths (such as "/portal/preview/exit") permitted to POST
	// so the agency operator can exit preview mode cleanly.
	AllowedPostPaths []string
}

// PreviewReadOnlyMiddleware enforces read-only HTTP semantics whenever is_preview = true,
// complementing PostgreSQL RESTRICTIVE RLS policies (defense in depth).
func PreviewReadOnlyMiddleware(cfg PreviewReadOnlyConfig) func(http.Handler) http.Handler {
	allowedPost := make(map[string]struct{}, len(cfg.AllowedPostPaths))
	for _, p := range cfg.AllowedPostPaths {
		allowedPost[tenancy.CleanPath(p)] = struct{}{}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := PrincipalFromContext(r.Context())
			isPreview := (ok && p.IsPreview) || sdk.IsPreview(r.Context())
			if !isPreview {
				next.ServeHTTP(w, r)
				return
			}

			w.Header().Set("X-Portal-Preview", "true")

			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			case http.MethodPost:
				if _, allowed := allowedPost[tenancy.CleanPath(r.URL.Path)]; allowed {
					next.ServeHTTP(w, r)
					return
				}
			}

			w.Header().Set("X-Portal-Preview-ReadOnly", "true")
			writeAuthError(w, http.StatusForbidden, "portal preview is read-only\n")
		})
	}
}

// RequirePermission enforces that the authenticated Principal holds permKey.
// For client_user actors, missing permissions return 404 Not Found (ADR-01 anti-leak);
// for agency_member actors, missing permissions return 403 Forbidden.
func RequirePermission(permKey string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, err := MustPrincipalFromContext(r.Context())
			if err != nil {
				defaultUnauthorizedHandler(w, r)
				return
			}
			if !p.HasPermission(permKey) {
				if p.ActorType == sdk.ActorClientUser {
					tenancy.DefaultNotFoundHandler(w, r)
					return
				}
				writeAuthError(w, http.StatusForbidden, "forbidden\n")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireStepUp enforces recent Step-Up Authentication (ADR-07 / EM-30) for sensitive agency actions.
func RequireStepUp(maxAge time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, err := MustPrincipalFromContext(r.Context())
			if err != nil {
				defaultUnauthorizedHandler(w, r)
				return
			}
			if !p.HasRecentStepUp(time.Now().UTC(), maxAge) {
				w.Header().Set("X-Step-Up-Required", "true")
				writeAuthError(w, http.StatusForbidden, "step-up authentication required\n")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isActorAllowedOnSurface(p *Principal, surface tenancy.RouteSurface) bool {
	if p == nil {
		return false
	}
	switch surface {
	case tenancy.SurfaceAgency:
		return p.ActorType == sdk.ActorAgencyMember && !p.IsPreview
	case tenancy.SurfacePortal:
		return p.ActorType == sdk.ActorClientUser
	default:
		return true
	}
}

func extractSessionToken(r *http.Request, cookieName string, allowBearer bool) string {
	if c, err := r.Cookie(cookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	if allowBearer {
		authz := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
			return strings.TrimSpace(authz[7:])
		}
	}
	return ""
}

func defaultUnauthorizedHandler(w http.ResponseWriter, _ *http.Request) {
	writeAuthError(w, http.StatusUnauthorized, "unauthorized\n")
}

func writeAuthError(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}
