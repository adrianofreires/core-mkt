package sdk

import (
	"context"
	"errors"
)

// ActorType identifies the four official actor classes defined in ADR-01 and ADR-06.
type ActorType string

const (
	ActorAgencyMember ActorType = "agency_member"
	ActorClientUser   ActorType = "client_user"
	ActorGuestToken   ActorType = "guest_token"
	ActorAPIClient    ActorType = "api_client"
)

// DataScope restricts intra-agency visibility per ADR-01 (EM-11).
type DataScope string

const (
	DataScopeAll              DataScope = "all"
	DataScopeAssignedAccounts DataScope = "assigned_accounts"
	DataScopeAssignedRecords  DataScope = "assigned_records"
	DataScopeOwnOnly          DataScope = "own_only"
)

// Visibility controls the Client Portal transparency boundary (ADR-01 / EM-04).
type Visibility string

const (
	VisibilityInternalOnly  Visibility = "internal_only"
	VisibilityClientVisible Visibility = "client_visible"
)

// TenantContext holds the verified request/job isolation context resolved by Core.
// Values here are never populated from untrusted user input.
type TenantContext struct {
	TenantID           string
	ActorType          ActorType
	UserID             string
	MembershipID       string
	DataScope          DataScope
	PartyID            string
	IsPreview          bool
	ImpersonatorUserID string
	GuestLinkID        string
	GuestModuleID      string
	GuestResourceID    string
	APIAppID           string
	Locale             string
	Timezone           string
}

type tenantContextKey struct{}

// ErrMissingTenantContext is returned when a tenant-scoped operation is invoked
// without a resolved TenantContext (fail-closed per ADR-01).
var ErrMissingTenantContext = errors.New("sdk: missing tenant context")

// WithTenantContext attaches an immutable TenantContext to ctx.
func WithTenantContext(ctx context.Context, tc TenantContext) context.Context {
	return context.WithValue(ctx, tenantContextKey{}, tc)
}

// FromContext retrieves the TenantContext from ctx.
func FromContext(ctx context.Context) (TenantContext, bool) {
	if ctx == nil {
		return TenantContext{}, false
	}
	tc, ok := ctx.Value(tenantContextKey{}).(TenantContext)
	if !ok || tc.TenantID == "" {
		return TenantContext{}, false
	}
	return tc, true
}

// MustTenantContext returns the TenantContext or ErrMissingTenantContext.
func MustTenantContext(ctx context.Context) (TenantContext, error) {
	tc, ok := FromContext(ctx)
	if !ok {
		return TenantContext{}, ErrMissingTenantContext
	}
	return tc, nil
}

// IsPreview reports whether the current execution is running inside read-only Portal Preview (EM-07).
// Modules must use this helper to suppress side effects such as read receipts, view counters,
// last_seen timestamps, and activity notifications.
func IsPreview(ctx context.Context) bool {
	tc, ok := FromContext(ctx)
	return ok && tc.IsPreview
}
