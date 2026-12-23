package tenancy

import (
	"path"
	"strings"
)

// RouteSurface classifies an incoming HTTP request path according to ADR-01 / ADR-06 domain boundaries.
type RouteSurface string

const (
	SurfaceHealth      RouteSurface = "health"
	SurfaceRuntime     RouteSurface = "runtime"
	SurfacePublicAsset RouteSurface = "public_asset"
	SurfaceRoot        RouteSurface = "root"
	SurfaceAgency      RouteSurface = "agency"
	SurfacePortal      RouteSurface = "portal"
	SurfaceGuest       RouteSurface = "guest"
	SurfaceAPI         RouteSurface = "api"
	SurfaceWebhook     RouteSurface = "webhook"
	SurfaceOther       RouteSurface = "other"
)

// CleanPath canonicalizes a request path to eliminate traversal bypasses such as "/portal/../app/settings".
func CleanPath(rawPath string) string {
	if rawPath == "" {
		return "/"
	}
	if !strings.HasPrefix(rawPath, "/") {
		rawPath = "/" + rawPath
	}
	return path.Clean(rawPath)
}

// ClassifyRoute maps a request path (after traversal normalization) to its security surface.
func ClassifyRoute(rawPath string) RouteSurface {
	p := CleanPath(rawPath)

	switch {
	case p == "/up" || p == "/ready":
		return SurfaceHealth
	case p == "/":
		return SurfaceRoot
	case hasPathPrefix(p, "/runtime"):
		return SurfaceRuntime
	case hasPathPrefix(p, "/build") || hasPathPrefix(p, "/i18n") || hasPathPrefix(p, "/assets") || p == "/favicon.ico" || p == "/robots.txt":
		return SurfacePublicAsset
	case hasPathPrefix(p, "/app") || hasPathPrefix(p, "/auth/agency"):
		return SurfaceAgency
	case hasPathPrefix(p, "/portal") || hasPathPrefix(p, "/auth/portal"):
		return SurfacePortal
	case hasPathPrefix(p, "/g"):
		return SurfaceGuest
	case hasPathPrefix(p, "/api/v1"):
		return SurfaceAPI
	case hasPathPrefix(p, "/webhooks/in"):
		return SurfaceWebhook
	default:
		return SurfaceOther
	}
}

// IsSurfaceAllowed enforces the ADR-01 domain scope matrix:
//   - both:        all surfaces allowed.
//   - agency_only: agency, API, inbound webhooks, runtime, static assets, root; blocks portal and guest links.
//   - portal_only: portal, guest links, runtime, static assets, root; blocks agency, API, and inbound webhooks.
func IsSurfaceAllowed(scope HostScope, surface RouteSurface) bool {
	if surface == SurfaceHealth {
		return true
	}

	switch scope {
	case HostScopeBoth:
		return true
	case HostScopeAgencyOnly:
		switch surface {
		case SurfacePortal, SurfaceGuest:
			return false
		default:
			return true
		}
	case HostScopePortalOnly:
		switch surface {
		case SurfaceAgency, SurfaceAPI, SurfaceWebhook:
			return false
		default:
			return true
		}
	default:
		return false
	}
}

func hasPathPrefix(cleaned, prefix string) bool {
	if cleaned == prefix {
		return true
	}
	return strings.HasPrefix(cleaned, prefix+"/")
}
