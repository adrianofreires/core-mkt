package tenancy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
)

// Resolver looks up an active, verified tenant by canonical hostname.
type Resolver interface {
	ResolveHost(ctx context.Context, hostname string) (*ResolvedTenant, error)
}

// PostgresResolver resolves tenant domains against PostgreSQL using least-privilege rls.WithHostLookupTx.
type PostgresResolver struct {
	db               *sql.DB
	requireActiveTLS bool
}

// ResolverOption configures a PostgresResolver.
type ResolverOption func(*PostgresResolver)

// WithAllowPendingTLS permits domains whose tls_status is not yet 'active' (intended for local HTTP dev only).
// Domain verification_status='verified' and tenant status='active' remain strictly mandatory.
func WithAllowPendingTLS() ResolverOption {
	return func(r *PostgresResolver) {
		r.requireActiveTLS = false
	}
}

// NewPostgresResolver creates a strict host resolver backed by the least-privilege erp_app pool.
func NewPostgresResolver(db *sql.DB, opts ...ResolverOption) *PostgresResolver {
	r := &PostgresResolver{
		db:               db,
		requireActiveTLS: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

// ResolveHost queries core.tenant_domains and core.tenants inside a read-only host-lookup RLS transaction.
// Any unknown, unverified, revoked, TLS-inactive (when strict), deleted, or non-active tenant returns ErrTenantNotFound.
func (r *PostgresResolver) ResolveHost(ctx context.Context, hostname string) (*ResolvedTenant, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("tenancy: postgres resolver database is nil")
	}

	normalized, err := NormalizeHost(hostname)
	if err != nil {
		return nil, ErrInvalidHost
	}

	var (
		rt                 ResolvedTenant
		hostScope          string
		mailsOff           string
		others             string
		domainKind         string
		verificationStatus string
		tlsStatus          string
		found              bool
	)

	err = rls.WithHostLookupTx(ctx, r.db, normalized, func(txCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(txCtx, `
			SELECT
				t.id::text,
				t.slug,
				t.display_name,
				t.status,
				t.default_locale,
				t.default_timezone,
				t.default_currency,
				ARRAY_TO_STRING(t.other_currencies, ' '),
				t.branding,
				ARRAY_TO_STRING(t.mails_off, ' '),
				COALESCE(t.primary_agency_domain_id::text, ''),
				COALESCE(t.primary_portal_domain_id::text, ''),
				td.id::text,
				td.hostname,
				td.host_scope,
				td.kind,
				td.verification_status,
				td.tls_status
			FROM core.tenant_domains td
			JOIN core.tenants t ON t.id = td.tenant_id
			WHERE td.hostname = $1
			  AND t.deleted_at IS NULL
			LIMIT 1
		`, normalized)

		scanErr := row.Scan(
			&rt.TenantID,
			&rt.Slug,
			&rt.DisplayName,
			&rt.Status,
			&rt.DefaultLocale,
			&rt.DefaultTimezone,
			&rt.DefaultCurrency,
			&others,
			&rt.BrandingJSON,
			&mailsOff,
			&rt.PrimaryAgencyDomainID,
			&rt.PrimaryPortalDomainID,
			&rt.DomainID,
			&rt.Hostname,
			&hostScope,
			&domainKind,
			&verificationStatus,
			&tlsStatus,
		)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return nil
		}
		if scanErr != nil {
			return fmt.Errorf("tenancy: scan host lookup: %w", scanErr)
		}
		rt.MailsOff, rt.OtherCurrencies = strings.Fields(mailsOff), strings.Fields(others)
		found = true
		return nil
	})
	if err != nil {
		return nil, err
	}

	if !found {
		return nil, ErrTenantNotFound
	}

	// Uniform fail-closed enforcement: unverified domains, inactive tenants, or inactive TLS return ErrTenantNotFound.
	if rt.Status != "active" {
		return nil, ErrTenantNotFound
	}
	if verificationStatus != "verified" {
		return nil, ErrTenantNotFound
	}
	if r.requireActiveTLS && tlsStatus != "active" {
		return nil, ErrTenantNotFound
	}

	rt.HostScope = HostScope(hostScope)
	rt.DomainKind = DomainKind(domainKind)
	switch rt.HostScope {
	case HostScopeBoth, HostScopeAgencyOnly, HostScopePortalOnly:
	default:
		return nil, ErrTenantNotFound
	}

	return &rt, nil
}
