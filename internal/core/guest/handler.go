package guest

import (
	"context"
	"errors"
	"html"
	"net"
	"net/http"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/sdk"
)

// GateService defines the subset of Service used by the anti-unfurling HTTP gate handler.
type GateService interface {
	ConfirmEntry(ctx context.Context, req ConfirmEntryRequest) (*ConfirmEntryResult, error)
}

// GuestAuthenticator verifies a host-locked guest session token.
type GuestAuthenticator interface {
	AuthenticateGuestSession(ctx context.Context, tenantID, hostname, rawSessionToken string) (*GuestPrincipal, error)
}

// GateHandlerConfig configures the anti-unfurling /g/* HTTP gate (ADR-01 / EM-04 / EM-10).
type GateHandlerConfig struct {
	Service    GateService
	CookieName string
	// SecureCookie defaults to true (required for __Host- cookies over HTTPS).
	// Set to false only when testing over plain HTTP locally.
	InsecureHTTPDev bool
}

// NewGateHandler serves:
//   - GET /g/{token}: zero-metadata neutral HTML gate (NEVER touches DB, NEVER consumes use_count,
//     NEVER exposes client/brand/resource metadata to chat/email link unfurlers).
//   - POST /g/{token}/enter: human confirmation (plus optional otp_code) that validates the link,
//     atomically increments use_count, and sets a host-locked HttpOnly session cookie.
func NewGateHandler(cfg GateHandlerConfig) http.Handler {
	cookieName := cfg.CookieName
	if cookieName == "" {
		cookieName = DefaultGuestCookieName
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rt, err := tenancy.MustFromContext(r.Context())
		if err != nil {
			tenancy.DefaultNotFoundHandler(w, r)
			return
		}

		token, isEnter, ok := parseGuestPath(r.URL.Path)
		if !ok {
			tenancy.DefaultNotFoundHandler(w, r)
			return
		}

		// Anti-unfurling & anti-indexing headers on every /g/* response.
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if r.Method == http.MethodGet && !isEnter {
			renderNeutralGateHTML(w, token)
			return
		}

		if r.Method == http.MethodPost && isEnter {
			if cfg.Service == nil {
				http.Error(w, "service temporarily unavailable", http.StatusServiceUnavailable)
				return
			}
			_ = r.ParseForm()
			otpCode := strings.TrimSpace(r.FormValue("otp_code"))

			res, err := cfg.Service.ConfirmEntry(r.Context(), ConfirmEntryRequest{
				TenantID:  rt.TenantID,
				Hostname:  rt.Hostname,
				RawToken:  token,
				OTPCode:   otpCode,
				IPAddress: extractClientIP(r.RemoteAddr),
				UserAgent: r.UserAgent(),
			})
			if err != nil {
				switch {
				case errors.Is(err, ErrOTPRequired):
					w.Header().Set("X-Guest-OTP-Required", "true")
					w.Header().Set("Content-Type", "text/plain; charset=utf-8")
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte("verification code required\n"))
					return
				case errors.Is(err, ErrOTPInvalid):
					w.Header().Set("X-Guest-OTP-Required", "true")
					w.Header().Set("Content-Type", "text/plain; charset=utf-8")
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte("invalid verification code\n"))
					return
				case errors.Is(err, ErrOTPLocked):
					w.Header().Set("Content-Type", "text/plain; charset=utf-8")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte("too many verification attempts\n"))
					return
				case errors.Is(err, ErrGuestLinkNotFound), errors.Is(err, ErrGuestPolicyDisabled):
					tenancy.DefaultNotFoundHandler(w, r)
					return
				default:
					http.Error(w, "service temporarily unavailable", http.StatusServiceUnavailable)
					return
				}
			}

			http.SetCookie(w, &http.Cookie{
				Name:     cookieName,
				Value:    res.RawSessionToken,
				Path:     "/",
				HttpOnly: true,
				Secure:   !cfg.InsecureHTTPDev,
				SameSite: http.SameSiteLaxMode,
				Expires:  res.Principal.ExpiresAt,
			})
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("guest session established\n"))
			return
		}

		w.WriteHeader(http.StatusMethodNotAllowed)
	})
}

// SessionMiddlewareConfig configures guest session authentication for /g/* resource endpoints.
type SessionMiddlewareConfig struct {
	Authenticator     GuestAuthenticator
	CookieName        string
	AllowBearerHeader bool
	NotFoundHandler   http.Handler
}

// SessionMiddleware verifies the host-locked guest session cookie and injects both
// GuestPrincipal and the resource-scoped sdk.TenantContext (actor_type='guest_token').
func SessionMiddleware(cfg SessionMiddlewareConfig) func(http.Handler) http.Handler {
	cookieName := cfg.CookieName
	if cookieName == "" {
		cookieName = DefaultGuestCookieName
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
				http.Error(w, "service temporarily unavailable", http.StatusServiceUnavailable)
				return
			}

			rawToken := extractGuestToken(r, cookieName, cfg.AllowBearerHeader)
			if rawToken == "" {
				notFound.ServeHTTP(w, r)
				return
			}

			gp, err := cfg.Authenticator.AuthenticateGuestSession(r.Context(), rt.TenantID, rt.Hostname, rawToken)
			if err != nil {
				if errors.Is(err, ErrGuestSessionInvalid) {
					notFound.ServeHTTP(w, r)
					return
				}
				http.Error(w, "service temporarily unavailable", http.StatusServiceUnavailable)
				return
			}

			ctx := WithGuestPrincipal(r.Context(), gp)
			ctx = sdk.WithTenantContext(ctx, gp.ToTenantContext())
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireAction enforces that the verified GuestPrincipal explicitly permits action,
// returning uniform 404 Not Found otherwise (ADR-01 anti-leak).
func RequireAction(action string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gp, err := MustGuestPrincipalFromContext(r.Context())
			if err != nil || !gp.AllowsAction(action) {
				tenancy.DefaultNotFoundHandler(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func parseGuestPath(rawPath string) (token string, isEnter bool, ok bool) {
	cleaned := tenancy.CleanPath(rawPath)
	if !strings.HasPrefix(cleaned, "/g/") {
		return "", false, false
	}
	rest := strings.TrimPrefix(cleaned, "/g/")
	parts := strings.Split(rest, "/")
	if len(parts) == 1 && isValidURLToken(parts[0]) {
		return parts[0], false, true
	}
	if len(parts) == 2 && isValidURLToken(parts[0]) && parts[1] == "enter" {
		return parts[0], true, true
	}
	return "", false, false
}

func isValidURLToken(tok string) bool {
	if len(tok) < 16 || len(tok) > 128 {
		return false
	}
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func renderNeutralGateHTML(w http.ResponseWriter, token string) {
	safeAction := html.EscapeString("/g/" + token + "/enter")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="robots" content="noindex, nofollow, noarchive">
<meta name="referrer" content="no-referrer">
<title>Secure Access</title>
</head>
<body>
<main>
<h1>Continue to shared item</h1>
<form method="POST" action="` + safeAction + `">
<button type="submit">Continue</button>
</form>
</main>
</body>
</html>
`))
}

func extractGuestToken(r *http.Request, cookieName string, allowBearer bool) string {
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

func extractClientIP(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}
