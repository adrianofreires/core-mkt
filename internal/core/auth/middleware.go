package auth

import (
	"net/http"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
)

// SessionCookieName returns the name of the cookie that holds the session token. Over HTTPS it has
// the __Host- prefix, so the browser accepts it only from this very host, with Secure and Path=/.
// Browsers refuse that prefix over plain HTTP, which serves local development only.
func SessionCookieName(secure bool) string {
	if secure {
		return "__Host-coremkt_session"
	}

	return "coremkt_session"
}

// PortalCookieName is [SessionCookieName] for the Client Portal, which may be on the same host.
func PortalCookieName(secure bool) string {
	if secure {
		return "__Host-coremkt_portal"
	}

	return "coremkt_portal"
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

// AllowedOnSurface keeps team members out of the Client Portal's routes and clients out of the
// agency's (ADR-01). The caller answers 404 when it returns false.
func (p *Principal) AllowedOnSurface(surface tenancy.RouteSurface) bool {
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
