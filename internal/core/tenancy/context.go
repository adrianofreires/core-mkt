package tenancy

import (
	"context"
	"errors"

	"github.com/adrianofreires/core-mkt/sdk"
)

type contextKey int

const (
	resolvedTenantKey contextKey = iota + 1
	routeSurfaceKey
)

// ResolvedTenant represents a verified, active tenant and domain resolved from the HTTP Host header.
type ResolvedTenant struct {
	TenantID        string
	Slug            string
	DisplayName     string
	Status          string
	DefaultLocale   string
	DefaultTimezone string
	DefaultCurrency string
	// OtherCurrencies are those in which the agency also charges.
	OtherCurrencies []string
	BrandingJSON    []byte
	// MailsOff are the e-mails that the agency turned off: see internal/core/messages.
	MailsOff              []string
	DomainID              string
	Hostname              string
	HostScope             HostScope
	DomainKind            DomainKind
	PrimaryAgencyDomainID string
	PrimaryPortalDomainID string
}

// DefaultSurface returns the canonical root UI surface for this domain's scope.
func (rt *ResolvedTenant) DefaultSurface() RouteSurface {
	if rt != nil && rt.HostScope == HostScopePortalOnly {
		return SurfacePortal
	}
	return SurfaceAgency
}

// NewTenantContext constructs an sdk.TenantContext bound to this resolved tenant and the given actor type.
func (rt *ResolvedTenant) NewTenantContext(actor sdk.ActorType) sdk.TenantContext {
	return sdk.TenantContext{
		TenantID:  rt.TenantID,
		ActorType: actor,
	}
}

// WithResolvedTenant returns a derived context carrying the verified tenant resolution.
func WithResolvedTenant(ctx context.Context, rt *ResolvedTenant) context.Context {
	return context.WithValue(ctx, resolvedTenantKey, rt)
}

// FromContext extracts the resolved tenant from ctx, if present.
func FromContext(ctx context.Context) (*ResolvedTenant, bool) {
	if ctx == nil {
		return nil, false
	}
	rt, ok := ctx.Value(resolvedTenantKey).(*ResolvedTenant)
	if !ok || rt == nil || rt.TenantID == "" {
		return nil, false
	}
	return rt, true
}

// MustFromContext extracts the resolved tenant or fails closed with an error.
func MustFromContext(ctx context.Context) (*ResolvedTenant, error) {
	rt, ok := FromContext(ctx)
	if !ok {
		return nil, errors.New("tenancy: missing resolved tenant in context")
	}
	return rt, nil
}

// WithRouteSurface stores the classified RouteSurface in ctx.
func WithRouteSurface(ctx context.Context, surface RouteSurface) context.Context {
	return context.WithValue(ctx, routeSurfaceKey, surface)
}

// SurfaceFromContext extracts the classified RouteSurface from ctx.
func SurfaceFromContext(ctx context.Context) (RouteSurface, bool) {
	if ctx == nil {
		return "", false
	}
	surface, ok := ctx.Value(routeSurfaceKey).(RouteSurface)
	return surface, ok
}
