package auth

import (
	"context"
	"errors"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// ActorScope separates agency permissions/roles from Client Portal permissions/roles (ADR-01).
type ActorScope string

const (
	ActorScopeAgency ActorScope = "agency"
	ActorScopePortal ActorScope = "portal"
)

// DataScope restricts record visibility within a tenant for a membership (ADR-01).
type DataScope string

const (
	DataScopeAll              DataScope = "all"
	DataScopeAssignedAccounts DataScope = "assigned_accounts"
	DataScopeAssignedRecords  DataScope = "assigned_records"
	DataScopeOwnOnly          DataScope = "own_only"
)

// DataScopes lists every data scope, the widest first.
var DataScopes = []DataScope{DataScopeAll, DataScopeAssignedAccounts, DataScopeAssignedRecords, DataScopeOwnOnly}

// Visibility governs whether a record can cross the Agency <-> Client Portal boundary.
type Visibility string

const (
	VisibilityInternalOnly  Visibility = "internal_only"
	VisibilityClientVisible Visibility = "client_visible"
)

// AuthMethod records how a core.user_sessions row was established.
type AuthMethod string

const (
	AuthMethodPassword       AuthMethod = "password"
	AuthMethodSSOOIDC        AuthMethod = "sso_oidc"
	AuthMethodHandoffPreview AuthMethod = "handoff_preview"
)

var (
	ErrUnauthenticated     = errors.New("auth: unauthenticated")
	ErrSessionRevoked      = errors.New("auth: session revoked")
	ErrSessionExpired      = errors.New("auth: session expired")
	ErrHostnameMismatch    = errors.New("auth: session hostname mismatch")
	ErrForbidden           = errors.New("auth: forbidden")
	ErrPreviewReadOnly     = errors.New("auth: mutations are forbidden during portal preview")
	ErrNotFound            = errors.New("auth: resource not found")
	ErrHandoffInvalid      = errors.New("auth: handoff token invalid, expired, or already consumed")
	ErrStepUpRequired      = errors.New("auth: recent step-up authentication required")
	ErrInvalidCredentials  = errors.New("auth: invalid credentials")
	ErrSecondFactorPending = errors.New("auth: the second factor is still missing")
	ErrLinkInvalid         = errors.New("auth: link invalid, expired, or already used")
	ErrAlreadyMember       = errors.New("auth: the person already belongs to the team")
	ErrRoleUnavailable     = errors.New("auth: the role does not exist or is out of reach")
	ErrRoleNameTaken       = errors.New("auth: another role already has this name")
	ErrRoleInUse           = errors.New("auth: the role is in use")
	ErrAlreadyInvited      = errors.New("auth: the person already has an open invitation")
	ErrSecondFactorFirst   = errors.New("auth: the person needs a second factor before the role opens the vault")
)

// Principal represents a verified, active session bound to a tenant, hostname, role, and permissions.
type Principal struct {
	SessionID    string
	TenantID     string
	UserID       string
	MembershipID string
	RoleID       string
	RoleSlug     string
	FullName     string
	Email        string
	Locale       string
	Timezone     string
	// Theme is one of Themes.
	Theme              string
	ActorType          sdk.ActorType
	ActorScope         ActorScope
	PartyID            string
	DataScope          DataScope
	Hostname           string
	AuthMethod         AuthMethod
	IsPreview          bool
	ImpersonatorUserID string
	StepUpVerifiedAt   *time.Time
	ExpiresAt          time.Time
	// ContactID, ClientName, and Areas are of someone in the portal: which contact they are, of which client, and what they
	// see there. A preview without a contact has no ContactID and no FullName (EM-89).
	ContactID  string
	ClientName string
	Areas      []string
	// Permissions are those of the role, without those of modules that the agency has turned off.
	Permissions map[string]struct{}
	// Modules are those that the agency turned on. The fixed ones, which are always on, are not here.
	Modules []string
	// HasSecondFactor reports that the person set up a second factor in this agency.
	HasSecondFactor bool
	// PassedSecondFactor reports that this session proved it.
	PassedSecondFactor bool
	// RequiresSecondFactor reports that the role holds a dangerous permission, as owners' does (EM-50), or that the agency
	// asks it of every contact.
	RequiresSecondFactor bool
}

// HasPermission returns true when the principal's active role grants permKey.
func (p *Principal) HasPermission(permKey string) bool {
	if p == nil || permKey == "" || len(p.Permissions) == 0 {
		return false
	}
	_, ok := p.Permissions[permKey]
	return ok
}

// CanManageTeam reports whether the principal may invite people and change their access.
func (p *Principal) CanManageTeam() bool { return p.canAdminister(manageTeam) }

// CanManageRoles reports whether the principal may create and change roles.
func (p *Principal) CanManageRoles() bool { return p.canAdminister(manageRoles) }

// CanManageAgency reports whether the principal may change the settings of the agency, such as which
// modules it uses.
func (p *Principal) CanManageAgency() bool { return p.canAdminister(manageAgency) }

// CanSeeClients reports whether the principal may open clients and contacts. Which ones depends on
// the data scope, and the database decides (EM-41).
func (p *Principal) CanSeeClients() bool { return p.isMember() && p.HasPermission("core.parties.read") }

// CanEditClients reports whether the principal may create clients and contacts, and change those
// that they see.
func (p *Principal) CanEditClients() bool {
	return p.CanSeeClients() && p.HasPermission("core.parties.write")
}

// CanAssignClients reports whether the principal may choose who works with each client. Only someone
// who sees every client gives access to one.
func (p *Principal) CanAssignClients() bool {
	return p.CanEditClients() && p.DataScope == DataScopeAll
}

// CanSeeAccesses reports whether the principal may see the passwords of the clients that they see. An access may still
// be only for some people, and the server may keep the vault off (EM-85).
func (p *Principal) CanSeeAccesses() bool {
	return p.CanSeeClients() && p.HasPermission("core.accesses.read")
}

// CanKeepAccesses reports whether the principal may also save them, choose who sees each one, and read who did.
func (p *Principal) CanKeepAccesses() bool {
	return p.CanSeeAccesses() && p.HasPermission("core.accesses.write")
}

// CanConnect reports whether the principal may connect the agency to a service, with its key.
func (p *Principal) CanConnect() bool { return p.HasPermission("core.secrets.manage") }

// PermissionAnnouncements lets somebody write what the agency announces.
const PermissionAnnouncements = "core.announcements.manage"

// CanManageAnnouncements reports whether the principal writes announcements, and sees who confirmed them.
func (p *Principal) CanManageAnnouncements() bool {
	return p.isMember() && p.HasPermission(PermissionAnnouncements)
}

// CanAnnounceToClients reports whether the principal also announces to the clients. One text may go to all of them, so
// this takes seeing all of them.
func (p *Principal) CanAnnounceToClients() bool {
	return p.CanManageAnnouncements() && p.CanSeeClients() && p.DataScope == DataScopeAll
}

// PermissionServices lets somebody change the services that the agency sells, and their prices.
const PermissionServices = "core.services.manage"

// CanManageServices reports whether the principal keeps the catalog of services (EM-103).
func (p *Principal) CanManageServices() bool {
	return p.isMember() && p.HasPermission(PermissionServices)
}

func (p *Principal) isMember() bool {
	return p != nil && p.ActorType == sdk.ActorAgencyMember && !p.IsPreview
}

// canAdminister also requires the full data scope, as the database does (EM-41).
func (p *Principal) canAdminister(permission string) bool {
	return p.isMember() && p.DataScope == DataScopeAll && p.HasPermission(permission)
}

// StepUpWindow is how long a confirmation of identity lasts (ADR-07).
const StepUpWindow = 10 * time.Minute

// HasRecentStepUp reports whether the session passed Step-Up Auth within maxAge (ADR-07 / EM-30).
// Portal Preview sessions never satisfy Step-Up checks.
func (p *Principal) HasRecentStepUp(now time.Time, maxAge time.Duration) bool {
	if p == nil || p.IsPreview || p.StepUpVerifiedAt == nil || maxAge <= 0 {
		return false
	}
	elapsed := now.Sub(*p.StepUpVerifiedAt)
	return elapsed >= 0 && elapsed <= maxAge
}

// ToTenantContext converts this verified principal into the sdk.TenantContext injected into RLS.
func (p *Principal) ToTenantContext() sdk.TenantContext {
	if p == nil {
		return sdk.TenantContext{}
	}
	return sdk.TenantContext{
		TenantID:           p.TenantID,
		ActorType:          p.ActorType,
		UserID:             p.UserID,
		MembershipID:       p.MembershipID,
		DataScope:          sdk.DataScope(p.DataScope),
		PartyID:            p.PartyID,
		IsPreview:          p.IsPreview,
		ImpersonatorUserID: p.ImpersonatorUserID,
	}
}

type contextKey int

const (
	principalContextKey contextKey = 1
	pendingContextKey   contextKey = 2
)

// WithPrincipal attaches an authenticated Principal to ctx.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalContextKey, p)
}

// PrincipalFromContext extracts the authenticated Principal from ctx, if present.
func PrincipalFromContext(ctx context.Context) (*Principal, bool) {
	if ctx == nil {
		return nil, false
	}
	p, ok := ctx.Value(principalContextKey).(*Principal)
	if !ok || p == nil || p.TenantID == "" || p.UserID == "" {
		return nil, false
	}
	return p, true
}

// WithPendingPrincipal attaches someone who proved only their password. No page of the team accepts
// it: [PrincipalFromContext] does not return it.
func WithPendingPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, pendingContextKey, p)
}

// PendingPrincipalFromContext returns the person who still owes the second factor, if any.
func PendingPrincipalFromContext(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(pendingContextKey).(*Principal)

	return p, ok && p != nil
}

// MustPrincipalFromContext extracts the Principal or fails closed with ErrUnauthenticated.
func MustPrincipalFromContext(ctx context.Context) (*Principal, error) {
	p, ok := PrincipalFromContext(ctx)
	if !ok {
		return nil, ErrUnauthenticated
	}
	return p, nil
}

// IsOwner reports whether the role of the person is the one of the owners of the agency.
func (p *Principal) IsOwner() bool { return p.RoleSlug == "owner" }
