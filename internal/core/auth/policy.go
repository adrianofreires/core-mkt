package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// PortalTransparencyInput holds all conditions required by ADR-01 logical-AND Client Portal exposure.
type PortalTransparencyInput struct {
	ModuleID             string
	ModuleActive         bool
	PolicyKey            string
	PolicyEnabled        bool
	RequiredPermission   string
	ResourcePartyID      string
	ResourceVisibility   Visibility
	AncestorVisibilities []Visibility
}

// EvaluatePortalExposure enforces the ADR-01 / EM-04 / EM-10 logical-AND transparency rule:
//
//	active module
//	AND portal policy enabled (closed by default)
//	AND role permission granted
//	AND resource belongs to the client's own party_id
//	AND resource visibility == 'client_visible'
//	AND every ancestor visibility == 'client_visible'
//
// Any failure returns ErrNotFound (404 Not Found) rather than 403 to prevent leaking the existence
// of internal_only records or disabled agency capabilities.
func EvaluatePortalExposure(p *Principal, in PortalTransparencyInput) error {
	if p == nil || p.ActorType != sdk.ActorClientUser || p.PartyID == "" {
		return ErrNotFound
	}
	if in.ModuleID != "core" && !in.ModuleActive {
		return ErrNotFound
	}
	if !in.PolicyEnabled {
		return ErrNotFound
	}
	if in.RequiredPermission != "" && !p.HasPermission(in.RequiredPermission) {
		return ErrNotFound
	}
	if in.ResourcePartyID == "" || in.ResourcePartyID != p.PartyID {
		return ErrNotFound
	}
	if in.ResourceVisibility != VisibilityClientVisible {
		return ErrNotFound
	}
	for _, anc := range in.AncestorVisibilities {
		if anc != VisibilityClientVisible {
			return ErrNotFound
		}
	}
	return nil
}

// RecordOwnership describes the ownership attributes used to evaluate a principal's DataScope.
type RecordOwnership struct {
	PartyID         string
	CreatedByUserID string
	AssignedAccount bool
	AssignedRecord  bool
}

// EvaluateDataScope applies the ADR-01 Data Scope restriction for a principal against a record.
func EvaluateDataScope(p *Principal, rec RecordOwnership) bool {
	if p == nil {
		return false
	}

	// Client users are ALWAYS locked to their own party_id regardless of DataScope.
	if p.ActorType == sdk.ActorClientUser {
		return p.PartyID != "" && rec.PartyID == p.PartyID
	}

	switch p.DataScope {
	case DataScopeAll:
		return true
	case DataScopeAssignedAccounts:
		return rec.PartyID != "" && rec.AssignedAccount
	case DataScopeAssignedRecords:
		return rec.AssignedRecord || (rec.CreatedByUserID != "" && rec.CreatedByUserID == p.UserID)
	case DataScopeOwnOnly:
		return rec.CreatedByUserID != "" && rec.CreatedByUserID == p.UserID
	default:
		return false
	}
}

// PortalCheckRequest defines a database-backed logical-AND portal visibility check.
type PortalCheckRequest struct {
	ModuleID             string
	PolicyKey            string
	RequiredPermission   string
	ResourcePartyID      string
	ResourceVisibility   Visibility
	AncestorVisibilities []Visibility
}

// PostgresPortalEvaluator evaluates live module status and per-party/per-tenant portal policies
// inside a read-only RLS transaction using the least-privilege erp_app pool.
type PostgresPortalEvaluator struct {
	db *sql.DB
}

// NewPostgresPortalEvaluator builds a database-backed portal transparency evaluator.
func NewPostgresPortalEvaluator(db *sql.DB) *PostgresPortalEvaluator {
	return &PostgresPortalEvaluator{db: db}
}

// CheckPortalExposure queries core.tenant_modules and core.portal_policy_values (with party-level
// override taking precedence over tenant-wide default, and closed-by-default fallback to false)
// and evaluates the complete ADR-01 logical-AND matrix. Clients cannot read those tables themselves,
// so the lookup runs as a Core service, filtered by the tenant and party of the verified Principal.
func (e *PostgresPortalEvaluator) CheckPortalExposure(ctx context.Context, p *Principal, req PortalCheckRequest) error {
	if e == nil || e.db == nil {
		return errors.New("auth: portal evaluator database is nil")
	}
	if p == nil || p.ActorType != sdk.ActorClientUser || p.PartyID == "" {
		return ErrNotFound
	}
	if req.PolicyKey == "" {
		return ErrNotFound
	}

	var (
		moduleActive  bool
		policyEnabled bool
	)

	err := rls.WithSystemTx(ctx, e.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(innerCtx context.Context, tx *sql.Tx) error {
		// 1. Core is always active; external modules require enabled=TRUE AND status='active'.
		if req.ModuleID == "" || req.ModuleID == "core" {
			moduleActive = true
		} else {
			var enabled bool
			var status string
			scanErr := tx.QueryRowContext(innerCtx, `
				SELECT enabled, status
				FROM core.tenant_modules
				WHERE tenant_id = $1 AND module_id = $2
			`, p.TenantID, req.ModuleID).Scan(&enabled, &status)
			if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
				return fmt.Errorf("auth: query tenant_modules: %w", scanErr)
			}
			moduleActive = scanErr == nil && enabled && status == "active"
		}

		// 2. Resolve policy value: party-specific override beats tenant-wide row; missing row defaults to FALSE.
		var resolved bool
		scanErr := tx.QueryRowContext(innerCtx, `
			SELECT pv.enabled
			FROM core.portal_policy_values pv
			JOIN core.portal_policy_definitions pd ON pd.policy_key = pv.policy_key
			WHERE pv.tenant_id = $1
			  AND pv.policy_key = $2
			  AND (pv.party_id = $3 OR pv.party_id IS NULL)
			ORDER BY (pv.party_id IS NOT NULL) DESC
			LIMIT 1
		`, p.TenantID, req.PolicyKey, p.PartyID).Scan(&resolved)
		if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
			return fmt.Errorf("auth: query portal_policy_values: %w", scanErr)
		}
		policyEnabled = scanErr == nil && resolved
		return nil
	})
	if err != nil {
		return err
	}

	return EvaluatePortalExposure(p, PortalTransparencyInput{
		ModuleID:             req.ModuleID,
		ModuleActive:         moduleActive,
		PolicyKey:            req.PolicyKey,
		PolicyEnabled:        policyEnabled,
		RequiredPermission:   req.RequiredPermission,
		ResourcePartyID:      req.ResourcePartyID,
		ResourceVisibility:   req.ResourceVisibility,
		AncestorVisibilities: req.AncestorVisibilities,
	})
}
