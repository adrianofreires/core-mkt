package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// PermissionPortalImpersonate is the explicit agency permission required to start Portal Preview.
	PermissionPortalImpersonate = "core.portal.impersonate"

	defaultHandoffTTL        = 60 * time.Second
	maxHandoffTTL            = 5 * time.Minute
	defaultPreviewSessionTTL = 30 * time.Minute
)

// IssueHandoffRequest requests a one-time cross-domain preview handoff token for a client membership.
type IssueHandoffRequest struct {
	TargetPartyID      string
	TargetMembershipID string
	TargetHostname     string
	ReturnPath         string
	TTL                time.Duration
	IPAddress          string
	RequestID          string
}

// HandoffResult contains the one-time raw handoff token and target portal metadata.
type HandoffResult struct {
	HandoffID      string
	RawToken       string
	TargetHostname string
	ReturnPath     string
	ExpiresAt      time.Time
}

// RedeemHandoffResult contains the newly minted read-only preview session token and redirect path.
type RedeemHandoffResult struct {
	RawSessionToken string
	Session         *SessionRecord
	ReturnPath      string
}

// PreviewService coordinates cross-domain Portal Preview issuance and single-use redemption (ADR-01).
type PreviewService struct {
	db       *sql.DB
	sessions *SessionStore
	now      func() time.Time
}

// NewPreviewService creates a PostgreSQL-backed Portal Preview service.
func NewPreviewService(db *sql.DB, sessions *SessionStore) *PreviewService {
	if sessions == nil && db != nil {
		sessions = NewSessionStore(db)
	}
	return &PreviewService{
		db:       db,
		sessions: sessions,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// SanitizePortalReturnPath guarantees the post-handoff redirect stays strictly inside /portal.
func SanitizePortalReturnPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.ContainsAny(trimmed, "\r\n\\") {
		return "/portal"
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "/portal" || strings.HasPrefix(cleaned, "/portal/") {
		return cleaned
	}
	return "/portal"
}

// IssueHandoff validates agency impersonation permission, target domain scope, and client membership,
// inserts a short-lived SHA-256 handoff token into core.handoff_tokens, and writes a hidden audit entry.
func (s *PreviewService) IssueHandoff(ctx context.Context, actor *Principal, req IssueHandoffRequest) (*HandoffResult, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("auth: preview service database is nil")
	}
	if actor == nil || actor.ActorType != sdk.ActorAgencyMember {
		return nil, ErrForbidden
	}
	if actor.IsPreview {
		return nil, ErrPreviewReadOnly
	}
	if !actor.HasPermission(PermissionPortalImpersonate) {
		return nil, ErrForbidden
	}

	targetHost := strings.ToLower(strings.TrimSpace(req.TargetHostname))
	if targetHost == "" || req.TargetPartyID == "" || req.TargetMembershipID == "" {
		return nil, ErrHandoffInvalid
	}

	ttl := req.TTL
	if ttl <= 0 {
		ttl = defaultHandoffTTL
	}
	if ttl > maxHandoffTTL {
		ttl = maxHandoffTTL
	}
	returnPath := SanitizePortalReturnPath(req.ReturnPath)

	handoffID, err := NewUUIDv7()
	if err != nil {
		return nil, err
	}
	auditID, err := NewUUIDv7()
	if err != nil {
		return nil, err
	}
	rawToken, tokenHash, err := GenerateOpaqueToken(32)
	if err != nil {
		return nil, err
	}

	now := s.now()
	expiresAt := now.Add(ttl)

	txCtx := sdk.WithTenantContext(ctx, actor.ToTenantContext())
	err = rls.WithTenantTx(txCtx, s.db, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		// 1. Target hostname must belong to this tenant, be verified, and allow portal surface.
		var hostScope string
		if err := tx.QueryRowContext(innerCtx, `
			SELECT host_scope
			FROM core.tenant_domains
			WHERE tenant_id = $1
			  AND hostname = $2
			  AND verification_status = 'verified'
		`, actor.TenantID, targetHost).Scan(&hostScope); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrHandoffInvalid
			}
			return fmt.Errorf("auth: verify target preview domain: %w", err)
		}
		if hostScope != "both" && hostScope != "portal_only" {
			return ErrHandoffInvalid
		}

		// 2. Target party must exist, be active, and be client_visible.
		var partyVisibility, partyStatus string
		if err := tx.QueryRowContext(innerCtx, `
			SELECT visibility, status
			FROM core.parties
			WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
		`, actor.TenantID, req.TargetPartyID).Scan(&partyVisibility, &partyStatus); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("auth: verify target preview party: %w", err)
		}
		if partyVisibility != string(VisibilityClientVisible) || partyStatus != "active" {
			return ErrNotFound
		}

		// 3. Target membership must be an active client_user bound to target_party_id.
		var targetUserID string
		if err := tx.QueryRowContext(innerCtx, `
			SELECT m.user_id::text
			FROM core.memberships m
			JOIN core.users u ON u.id = m.user_id AND u.deleted_at IS NULL AND u.status = 'active'
			WHERE m.tenant_id = $1
			  AND m.id = $2
			  AND m.actor_type = 'client_user'
			  AND m.party_id = $3
			  AND m.status = 'active'
			  AND m.deleted_at IS NULL
		`, actor.TenantID, req.TargetMembershipID, req.TargetPartyID).Scan(&targetUserID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("auth: verify target preview membership: %w", err)
		}

		// 4. Persist one-time SHA-256 handoff token.
		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.handoff_tokens (
				id, tenant_id, token_hash,
				impersonator_user_id, impersonator_membership_id,
				target_user_id, target_membership_id, target_party_id,
				target_hostname, return_path, expires_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		`,
			handoffID, actor.TenantID, tokenHash,
			actor.UserID, actor.MembershipID,
			targetUserID, req.TargetMembershipID, req.TargetPartyID,
			targetHost, returnPath, expiresAt,
		); err != nil {
			return fmt.Errorf("auth: insert handoff_tokens: %w", err)
		}

		// 5. Record hidden audit log (never visible to client_user).
		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.audit_logs (
				id, tenant_id, actor_type, actor_user_id, impersonator_user_id,
				is_preview, action, module_id, entity_type, entity_id,
				request_id, ip_address
			) VALUES (
				$1, $2, 'agency_member', $3, $3,
				FALSE, 'portal.preview.handoff_issued', 'core', 'party', $4,
				NULLIF($5, ''), NULLIF($6, '')::inet
			)
		`, auditID, actor.TenantID, actor.UserID, req.TargetPartyID, req.RequestID, req.IPAddress); err != nil {
			return fmt.Errorf("auth: insert preview handoff audit: %w", err)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return &HandoffResult{
		HandoffID:      handoffID,
		RawToken:       rawToken,
		TargetHostname: targetHost,
		ReturnPath:     returnPath,
		ExpiresAt:      expiresAt,
	}, nil
}

// RedeemHandoff atomically consumes a one-time handoff token on the target portal domain,
// creates a read-only preview session (is_preview = true), and writes a hidden audit trail.
// It NEVER writes to core.outbox_events or emits notifications.
func (s *PreviewService) RedeemHandoff(ctx context.Context, tenantID, currentHostname, rawToken, ipAddress, userAgent string) (*RedeemHandoffResult, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("auth: preview service database is nil")
	}
	normHost := strings.ToLower(strings.TrimSpace(currentHostname))
	if tenantID == "" || normHost == "" || strings.TrimSpace(rawToken) == "" {
		return nil, ErrHandoffInvalid
	}

	tokenHash := HashToken(rawToken)
	now := s.now()

	sessionID, err := NewUUIDv7()
	if err != nil {
		return nil, err
	}
	auditID, err := NewUUIDv7()
	if err != nil {
		return nil, err
	}
	rawSessionToken, sessionTokenHash, err := GenerateOpaqueToken(32)
	if err != nil {
		return nil, err
	}
	sessionExpiresAt := now.Add(defaultPreviewSessionTTL)

	txCtx := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:  tenantID,
		ActorType: sdk.ActorAgencyMember,
	})

	var (
		impersonatorUserID string
		targetUserID       string
		targetMembershipID string
		targetPartyID      string
		returnPath         string
	)

	err = rls.WithTenantTx(txCtx, s.db, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		// 1. Atomic single-use consumption bound to tenant_id, token_hash, and target_hostname.
		scanErr := tx.QueryRowContext(innerCtx, `
			UPDATE core.handoff_tokens
			SET consumed_at = $1
			WHERE tenant_id = $2
			  AND token_hash = $3
			  AND target_hostname = $4
			  AND consumed_at IS NULL
			  AND expires_at > $1
			RETURNING
				impersonator_user_id::text,
				target_user_id::text,
				target_membership_id::text,
				target_party_id::text,
				return_path
		`, now, tenantID, tokenHash, normHost).Scan(
			&impersonatorUserID,
			&targetUserID,
			&targetMembershipID,
			&targetPartyID,
			&returnPath,
		)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrHandoffInvalid
		}
		if scanErr != nil {
			return fmt.Errorf("auth: consume handoff token: %w", scanErr)
		}

		// 2. Re-verify target membership and party are still active and client_visible.
		var ok int
		if err := tx.QueryRowContext(innerCtx, `
			SELECT 1
			FROM core.memberships m
			JOIN core.users u ON u.id = m.user_id AND u.deleted_at IS NULL AND u.status = 'active'
			JOIN core.parties p ON p.tenant_id = m.tenant_id AND p.id = m.party_id
				AND p.deleted_at IS NULL AND p.status = 'active' AND p.visibility = 'client_visible'
			WHERE m.tenant_id = $1
			  AND m.id = $2
			  AND m.user_id = $3
			  AND m.party_id = $4
			  AND m.actor_type = 'client_user'
			  AND m.status = 'active'
			  AND m.deleted_at IS NULL
		`, tenantID, targetMembershipID, targetUserID, targetPartyID).Scan(&ok); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrHandoffInvalid
			}
			return fmt.Errorf("auth: re-verify preview target: %w", err)
		}

		// 3. Mint read-only Portal Preview session bound strictly to currentHostname.
		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.user_sessions (
				id, tenant_id, user_id, membership_id, actor_type, party_id,
				hostname, token_hash, is_preview, impersonator_user_id,
				auth_method, ip_address, user_agent, expires_at
			) VALUES (
				$1, $2, $3, $4, 'client_user', $5,
				$6, $7, TRUE, $8,
				'handoff_preview', NULLIF($9, '')::inet, NULLIF($10, ''), $11
			)
		`,
			sessionID, tenantID, targetUserID, targetMembershipID, targetPartyID,
			normHost, sessionTokenHash, impersonatorUserID,
			ipAddress, userAgent, sessionExpiresAt,
		); err != nil {
			return fmt.Errorf("auth: insert preview session: %w", err)
		}

		// 4. Hidden audit trail recording both impersonator_user_id and simulated target_user_id.
		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.audit_logs (
				id, tenant_id, actor_type, actor_user_id, impersonator_user_id,
				is_preview, action, module_id, entity_type, entity_id, ip_address
			) VALUES (
				$1, $2, 'client_user', $3, $4,
				TRUE, 'portal.preview.started', 'core', 'party', $5, NULLIF($6, '')::inet
			)
		`, auditID, tenantID, targetUserID, impersonatorUserID, targetPartyID, ipAddress); err != nil {
			return fmt.Errorf("auth: insert preview started audit: %w", err)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return &RedeemHandoffResult{
		RawSessionToken: rawSessionToken,
		ReturnPath:      SanitizePortalReturnPath(returnPath),
		Session: &SessionRecord{
			ID:                 sessionID,
			TenantID:           tenantID,
			UserID:             targetUserID,
			MembershipID:       targetMembershipID,
			ActorType:          sdk.ActorClientUser,
			PartyID:            targetPartyID,
			Hostname:           normHost,
			AuthMethod:         AuthMethodHandoffPreview,
			IsPreview:          true,
			ImpersonatorUserID: impersonatorUserID,
			ExpiresAt:          sessionExpiresAt,
		},
	}, nil
}
