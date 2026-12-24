package sdk

import (
	"context"
	"io"
	"io/fs"
)

// Migration represents a single SQL migration owned by Core or a registered module.
// Execution order across modules is governed strictly by the topological DAG of `requires` (EM-35),
// while Version orders migrations inside the same module.
type Migration struct {
	ModuleID string
	Version  string
	Name     string
	UpSQL    string
}

// Module is the minimum contract every domain module or Country Pack must satisfy (ADR-03).
// Domain modules register solely through the SDK single gate and never import internal/core.
type Module interface {
	Manifest() Manifest
	// Migrations run as the owner of the module's schema, where a name without a schema ends up. The
	// Core creates that schema, and refuses a table without forced Row-Level Security or tenant_id. It
	// also keeps agencies apart in each table, so the module's policies decide only who sees what
	// inside one agency.
	Migrations() []Migration
	// Translations holds lang/<locale>.json for each language, "en" at least. The Core needs the texts
	// of NameKey, DescriptionKey, and PermissionTextKey.
	Translations() fs.FS
	// OnTenantEnable runs each time an agency turns the module on, so it must be idempotent. An error
	// leaves the module off.
	OnTenantEnable(ctx context.Context, tenantID string) error
}

// AttachmentAuthRequest carries context for pre-signed download/upload authorization (EM-01, EM-26).
type AttachmentAuthRequest struct {
	AttachmentID string
	OwnerType    string
	OwnerID      string
	PartyID      string
	Action       string // "read" | "upload" | "delete"
	SizeBytes    int64
}

// AttachmentAuthorizer is consulted by Core before issuing short-lived pre-signed URLs (EM-01, EM-26).
type AttachmentAuthorizer interface {
	AuthorizeAttachment(ctx context.Context, req AttachmentAuthRequest) error
}

// GuestResolution maps a verified guest_token resource into its Guest View route/archetype (EM-02).
type GuestResolution struct {
	ResourceType   string
	ResourceID     string
	AllowedActions []string
	Archetype      string
}

// GuestResourceResolver validates whether a resource still accepts passwordless guest access (EM-02).
type GuestResourceResolver interface {
	ResolveGuestResource(ctx context.Context, resourceType, resourceID string) (GuestResolution, error)
}

// SearchHit represents a single federated Command Palette entry (EM-12).
type SearchHit struct {
	ModuleID string
	Type     string
	ID       string
	Code     string
	Title    string
	Subtitle string
	URL      string
}

// SearchProvider exposes RLS-scoped federated search for the Agency Shell Command Palette (EM-12).
type SearchProvider interface {
	Search(ctx context.Context, query string, limit int) ([]SearchHit, error)
}

// TaxRequest and TaxResult decouple neutral domain modules from regional Country Packs (EM-21).
type TaxRequest struct {
	NetAmountMinor int64
	Currency       string
	OriginCountry  string
	TargetCountry  string
	ItemKind       string
}

type TaxResult struct {
	TaxAmountMinor int64
	EffectiveRate  string
	BreakdownJSON  []byte
}

// TaxCalculator is optionally implemented by Country Packs (EM-21).
type TaxCalculator interface {
	CalculateTax(ctx context.Context, req TaxRequest) (TaxResult, error)
}

// InboundWebhookVerifier validates provider signatures and anti-replay at `/webhooks/in/*` (EM-25).
type InboundWebhookVerifier interface {
	ProviderSlug() string
	VerifyInboundWebhook(ctx context.Context, headers map[string][]string, rawBody []byte) (externalEventID string, err error)
}

// TenantDataExporter streams portable schema records as JSONL for tenant offboarding/migration (EM-32).
// Encrypted write-only secrets must never be emitted by exporters.
type TenantDataExporter interface {
	ExportTenantJSONL(ctx context.Context, tenantID string, w io.Writer) error
}
