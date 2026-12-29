package provisioning

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
)

// ErrNoAgency reports that no agency answers on a domain.
var ErrNoAgency = errors.New("no agency answers on this domain")

// SetPortalDomain gives the Client Portal of the agency that answers on a domain an address of its own, where nothing of the
// team exists. The operator vouches for it, so it starts verified. Doing it again changes nothing (EM-89).
func SetPortalDomain(ctx context.Context, control *sql.DB, agency, portal string) error {
	agency, err := tenancy.NormalizeHost(agency)
	if err != nil {
		return ErrNoAgency
	}
	if strings.Contains(portal, ":") {
		return errors.New("the domain of the portal must be a full host name without port, such as clients.example.com")
	}
	portal, err = tenancy.NormalizeHost(portal)
	if err != nil {
		return errors.New("the domain of the portal must be a full host name without port, such as clients.example.com")
	}
	id, err := auth.NewUUIDv7()
	if err != nil {
		return err
	}

	err = rls.WithControlPlaneTx(ctx, control, nil, func(ctx context.Context, tx *sql.Tx) error {
		var tenantID string
		err := tx.QueryRowContext(ctx, `
			SELECT tenant_id::text FROM core.tenant_domains WHERE hostname = $1 AND host_scope <> 'portal_only' AND verification_status = 'verified'`, agency).Scan(&tenantID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoAgency
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.tenant_domains (id, tenant_id, hostname, host_scope, kind, verification_status, verified_at, tls_status)
			VALUES ($1, $2, $3, 'portal_only', 'custom_domain', 'verified', NOW(), 'active')
			ON CONFLICT (hostname) DO NOTHING`, id, tenantID, portal); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `
			UPDATE core.tenants t SET primary_portal_domain_id = d.id, updated_at = NOW()
			FROM core.tenant_domains d
			WHERE t.id = $1 AND d.tenant_id = t.id AND d.hostname = $2 AND d.host_scope = 'portal_only' AND d.verification_status = 'verified'`, tenantID, portal)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil || changed == 0 {
			// It is of another agency, or the one where this team works.
			return errors.Join(err, ErrDomainTaken)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("provisioning: set the domain of the portal: %w", err)
	}

	return nil
}
