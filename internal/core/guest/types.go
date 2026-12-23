package guest

import (
	"context"
	"errors"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// PermissionGuestLinksManage is required for agency members to issue or revoke guest links.
	PermissionGuestLinksManage = "core.guest_links.manage"

	// PolicyGuestLinksEnabled is the closed-by-default portal policy governing external guest links.
	PolicyGuestLinksEnabled = "core.guest_links.enabled"

	// DefaultGuestCookieName is the host-locked cookie carrying a confirmed guest session.
	DefaultGuestCookieName = "__Host-coremkt_guest"

	// actorGuestToken matches the PostgreSQL RLS actor_type value 'guest_token'.
	actorGuestToken = sdk.ActorType("guest_token")
)

var (
	ErrGuestLinkNotFound   = errors.New("guest: link not found, expired, revoked, or exhausted")
	ErrGuestPolicyDisabled = errors.New("guest: guest links portal policy is disabled")
	ErrOTPRequired         = errors.New("guest: otp verification required")
	ErrOTPInvalid          = errors.New("guest: otp code invalid or expired")
	ErrOTPLocked           = errors.New("guest: otp maximum verification attempts exceeded")
	ErrGuestSessionInvalid = errors.New("guest: guest session invalid, expired, or revoked")
	ErrActionNotAllowed    = errors.New("guest: action not allowed for this guest link")
)

// GuestPrincipal represents an authenticated external guest session scoped to one resource.
type GuestPrincipal struct {
	SessionID      string
	GuestLinkID    string
	TenantID       string
	PartyID        string
	ModuleID       string
	ResourceType   string
	ResourceID     string
	Hostname       string
	AllowedActions map[string]struct{}
	ExpiresAt      time.Time
}

// AllowsAction returns true if the guest link explicitly authorized action (e.g. "view", "approve").
func (g *GuestPrincipal) AllowsAction(action string) bool {
	if g == nil || action == "" || len(g.AllowedActions) == 0 {
		return false
	}
	_, ok := g.AllowedActions[action]
	return ok
}

// ToTenantContext converts a verified GuestPrincipal into the RLS-enforced sdk.TenantContext.
func (g *GuestPrincipal) ToTenantContext() sdk.TenantContext {
	if g == nil {
		return sdk.TenantContext{}
	}
	return sdk.TenantContext{
		TenantID:        g.TenantID,
		ActorType:       actorGuestToken,
		PartyID:         g.PartyID,
		GuestResourceID: g.ResourceID,
		GuestModuleID:   g.ModuleID,
		IsPreview:       false,
	}
}

type contextKey int

const guestPrincipalKey contextKey = 1

// WithGuestPrincipal binds a verified GuestPrincipal to ctx.
func WithGuestPrincipal(ctx context.Context, g *GuestPrincipal) context.Context {
	return context.WithValue(ctx, guestPrincipalKey, g)
}

// GuestPrincipalFromContext extracts the GuestPrincipal from ctx, if present.
func GuestPrincipalFromContext(ctx context.Context) (*GuestPrincipal, bool) {
	if ctx == nil {
		return nil, false
	}
	g, ok := ctx.Value(guestPrincipalKey).(*GuestPrincipal)
	if !ok || g == nil || g.TenantID == "" || g.ResourceID == "" {
		return nil, false
	}
	return g, true
}

// MustGuestPrincipalFromContext extracts the GuestPrincipal or fails closed.
func MustGuestPrincipalFromContext(ctx context.Context) (*GuestPrincipal, error) {
	g, ok := GuestPrincipalFromContext(ctx)
	if !ok {
		return nil, ErrGuestSessionInvalid
	}
	return g, nil
}
