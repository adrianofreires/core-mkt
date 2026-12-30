// Package provisioning creates agencies on behalf of the operator of the installation.
package provisioning

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
)

var (
	slugRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	countryRe  = regexp.MustCompile(`^[A-Z]{2}$`)
)

// Conflicts with an agency that already exists.
var (
	ErrSlugTaken   = errors.New("another agency already uses this slug")
	ErrDomainTaken = errors.New("this domain is already in use")
)

// cleanupTimeout bounds the removal of a half-created agency, which runs even when ctx is cancelled.
const cleanupTimeout = 10 * time.Second

// Agency describes the agency to create and its first administrator.
type Agency struct {
	Name     string
	Slug     string
	Domain   string
	Locale   string
	Timezone string
	Currency string
	Country  string // ISO 3166-1 alpha-2; empty when not configured yet

	OwnerName  string
	OwnerEmail string
}

// Created identifies the new records.
type Created struct {
	TenantID string
	OwnerID  string
	Domain   string
	// OwnerExisted reports that the owner's e-mail already belonged to someone on this installation,
	// whose name was kept.
	OwnerExisted bool
}

// CreateAgency creates an agency that answers on its domain, with an owner who holds every agency
// permission but has no password yet.
//
// The operator vouches for the domain, so it starts verified. Two database logins take part (EM-40):
// control (erp_control) owns agencies and identities, and app (erp_app) owns roles and memberships.
// No transaction spans both, so the agency stays suspended until it is complete, and a failure
// removes it.
func CreateAgency(ctx context.Context, control, app *sql.DB, agency Agency) (Created, error) {
	agency, err := agency.normalized()
	if err != nil {
		return Created{}, err
	}

	var ids [8]string
	for i := range ids {
		if ids[i], err = auth.NewUUIDv7(); err != nil {
			return Created{}, err
		}
	}
	tenantID, domainID, newOwnerID, roleID, membershipID, auditID := ids[0], ids[1], ids[2], ids[3], ids[4], ids[5]
	adminRoleID, memberRoleID := ids[6], ids[7]
	created := Created{TenantID: tenantID, Domain: agency.Domain}

	err = rls.WithControlPlaneTx(ctx, control, nil, func(ctx context.Context, tx *sql.Tx) error {
		if err := insertUnlessTaken(ctx, tx, ErrSlugTaken, `
			INSERT INTO core.tenants (id, slug, display_name, status, default_locale, default_timezone, default_currency, country_code)
			VALUES ($1, $2, $3, 'suspended', $4, $5, $6, NULLIF($7, ''))
			ON CONFLICT (slug) DO NOTHING`,
			tenantID, agency.Slug, agency.Name, agency.Locale, agency.Timezone, agency.Currency, agency.Country); err != nil {
			return err
		}
		if err := insertUnlessTaken(ctx, tx, ErrDomainTaken, `
			INSERT INTO core.tenant_domains (id, tenant_id, hostname, host_scope, kind, verification_status, verified_at, tls_status)
			VALUES ($1, $2, $3, 'both', 'custom_domain', 'verified', NOW(), 'active')
			ON CONFLICT (hostname) DO NOTHING`,
			domainID, tenantID, agency.Domain); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.tenants SET primary_agency_domain_id = $1 WHERE id = $2`, domainID, tenantID); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.users (id, email, full_name, preferred_locale, preferred_timezone)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (LOWER(email)) DO NOTHING`,
			newOwnerID, agency.OwnerEmail, agency.OwnerName, agency.Locale, agency.Timezone); err != nil {
			return err
		}

		return tx.QueryRowContext(ctx, `SELECT id::text FROM core.users WHERE LOWER(email) = $1`, agency.OwnerEmail).Scan(&created.OwnerID)
	})
	if err != nil {
		return Created{}, fmt.Errorf("provisioning: create the agency: %w", err)
	}
	created.OwnerExisted = created.OwnerID != newOwnerID

	err = rls.WithSystemTx(ctx, app, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		for _, step := range []struct {
			query string
			args  []any
		}{
			{`INSERT INTO core.roles (id, tenant_id, slug, name_key, actor_scope, default_data_scope, is_system)
			  VALUES ($1, $2, 'owner', 'core.roles.owner', 'agency', 'all', TRUE)`, []any{roleID, tenantID}},
			{`INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
			  SELECT $1, $2, key, actor_scope FROM core.permissions WHERE actor_scope = 'agency'`, []any{tenantID, roleID}},
			// Starting points that the agency can change, so that not everyone becomes an owner. Only
			// owners start with the permissions of modules, as in agencies that already exist.
			{`INSERT INTO core.roles (id, tenant_id, slug, name_key, actor_scope, default_data_scope)
			  VALUES ($1, $3, 'admin', 'core.roles.admin', 'agency', 'all'),
			         ($2, $3, 'member', 'core.roles.member', 'agency', 'assigned_accounts')`, []any{adminRoleID, memberRoleID, tenantID}},
			{`INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
			  SELECT $1::uuid, $2::uuid, key, actor_scope FROM core.permissions
			  WHERE actor_scope = 'agency' AND module_id = 'core' AND key NOT IN ('core.tenants.manage', 'core.domains.manage', 'core.secrets.manage', 'core.hours.values',
			    'core.accesses.read', 'core.accesses.write', 'core.services.manage')
			  UNION ALL
			  SELECT $1::uuid, $3::uuid, key, actor_scope FROM core.permissions
			  WHERE key IN ('core.parties.read', 'core.parties.write')`, []any{tenantID, adminRoleID, memberRoleID}},
			{`INSERT INTO core.memberships (id, tenant_id, user_id, actor_type, actor_scope, role_id, data_scope)
			  VALUES ($1, $2, $3, 'agency_member', 'agency', $4, 'all')`, []any{membershipID, tenantID, created.OwnerID, roleID}},
			{`INSERT INTO core.audit_logs (id, tenant_id, actor_type, action, entity_type, entity_id)
			  VALUES ($1, $2, 'system', 'core.tenant.created', 'tenant', $2)`, []any{auditID, tenantID}},
		} {
			if _, err := tx.ExecContext(ctx, step.query, step.args...); err != nil {
				return err
			}
		}

		return nil
	})
	if err == nil {
		err = rls.WithControlPlaneTx(ctx, control, nil, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE core.tenants SET status = 'active', updated_at = NOW() WHERE id = $1`, tenantID)

			return err
		})
	}
	if err != nil {
		err = fmt.Errorf("provisioning: set up the agency: %w", err)

		return Created{}, errors.Join(err, remove(ctx, control, created))
	}

	return created, nil
}

// remove deletes a half-created agency, and its owner unless that person existed before.
func remove(ctx context.Context, control *sql.DB, created Created) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()

	err := rls.WithControlPlaneTx(ctx, control, nil, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.tenants WHERE id = $1`, created.TenantID); err != nil {
			return err
		}
		if created.OwnerExisted {
			return nil
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM core.users WHERE id = $1`, created.OwnerID)

		return err
	})
	if err != nil {
		return fmt.Errorf("provisioning: the suspended agency %s could not be removed: %w", created.TenantID, err)
	}

	return nil
}

func insertUnlessTaken(ctx context.Context, tx *sql.Tx, taken error, query string, args ...any) error {
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 0 {
		return taken
	}

	return nil
}

// normalized cleans the fields and reports every invalid one at once.
func (a Agency) normalized() (Agency, error) {
	a.Name = strings.TrimSpace(a.Name)
	a.OwnerName = strings.TrimSpace(a.OwnerName)
	a.OwnerEmail = strings.ToLower(strings.TrimSpace(a.OwnerEmail))

	var problems []error
	check := func(valid bool, problem string) {
		if !valid {
			problems = append(problems, errors.New(problem))
		}
	}
	check(a.Name != "", "the agency needs a name")
	check(a.OwnerName != "", "the owner needs a name")
	check(slugRe.MatchString(a.Slug), "the slug takes 3 to 63 lowercase letters, digits, and hyphens")

	domain, err := tenancy.NormalizeHost(a.Domain)
	check(err == nil && !strings.Contains(a.Domain, ":"), "the domain must be a full host name without port, such as erp.example.com or agency.localhost")
	a.Domain = domain

	address, err := mail.ParseAddress(a.OwnerEmail)
	check(err == nil && address.Address == a.OwnerEmail, "the owner's e-mail is not valid")

	check(slices.Contains(i18n.Core().Locales(), a.Locale), "the locale must be one of: "+strings.Join(i18n.Core().Locales(), ", "))
	check(currencyRe.MatchString(a.Currency), "the currency must be an ISO 4217 code, such as USD or BRL")
	check(a.Country == "" || countryRe.MatchString(a.Country), "the country must be an ISO 3166-1 code, such as US or BR")
	_, err = time.LoadLocation(a.Timezone)
	check(err == nil && a.Timezone != "" && a.Timezone != "Local", "the time zone must be an IANA name, such as UTC or America/Sao_Paulo")

	return a, errors.Join(problems...)
}
