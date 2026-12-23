package guest

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	defaultLinkTTL    = 72 * time.Hour
	defaultSessionTTL = 2 * time.Hour
	defaultOTPTTL     = 10 * time.Minute
	defaultMaxOTPAtt  = 5
)

// CreateLinkRequest defines the parameters for issuing a scoped external guest link (/g/*).
type CreateLinkRequest struct {
	PartyID          string
	ModuleID         string
	ResourceType     string
	ResourceID       string
	AllowedActions   []string
	RequireOTP       bool
	OTPChannel       string
	OTPRecipientHint string
	OTPMaxAttempts   int
	MaxUses          *int
	TTL              time.Duration
	IPAddress        string
	RequestID        string
}

// CreatedGuestLink contains the one-time raw URL token and persisted metadata.
type CreatedGuestLink struct {
	ID             string
	TenantID       string
	PartyID        string
	ModuleID       string
	ResourceType   string
	ResourceID     string
	RawToken       string
	AllowedActions []string
	RequireOTP     bool
	MaxUses        *int
	ExpiresAt      time.Time
}

// OTPChallenge represents a newly issued 6-digit OTP to be delivered via the configured channel.
type OTPChallenge struct {
	GuestLinkID   string
	Code          string
	Channel       string
	RecipientHint string
	ExpiresAt     time.Time
}

// ConfirmEntryRequest carries human POST confirmation input from /g/{token}/enter.
type ConfirmEntryRequest struct {
	TenantID   string
	Hostname   string
	RawToken   string
	OTPCode    string
	IPAddress  string
	UserAgent  string
	SessionTTL time.Duration
}

// ConfirmEntryResult holds the newly minted host-locked guest session token and principal.
type ConfirmEntryResult struct {
	RawSessionToken string
	Principal       *GuestPrincipal
}

// Service manages core.guest_links and core.guest_sessions using Forced RLS transactions.
type Service struct {
	db  *sql.DB
	now func() time.Time
}

// NewService constructs a PostgreSQL-backed Guest Link service.
func NewService(db *sql.DB) *Service {
	return &Service{
		db:  db,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// CreateLink validates agency permission, closed-by-default portal policy, and client_visible party,
// then stores a SHA-256 hashed token in core.guest_links and returns the raw URL token once.
func (s *Service) CreateLink(ctx context.Context, actor *auth.Principal, req CreateLinkRequest) (*CreatedGuestLink, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("guest: service database is nil")
	}
	if actor == nil || actor.ActorType != sdk.ActorAgencyMember {
		return nil, auth.ErrForbidden
	}
	if actor.IsPreview {
		return nil, auth.ErrPreviewReadOnly
	}
	if !actor.HasPermission(PermissionGuestLinksManage) {
		return nil, auth.ErrForbidden
	}
	if req.PartyID == "" || req.ModuleID == "" || req.ResourceType == "" || req.ResourceID == "" {
		return nil, errors.New("guest: party_id, module_id, resource_type, and resource_id are required")
	}

	actions := sanitizeActions(req.AllowedActions)
	if len(actions) == 0 {
		actions = []string{"view"}
	}
	ttl := req.TTL
	if ttl <= 0 {
		ttl = defaultLinkTTL
	}
	otpMaxAttempts := req.OTPMaxAttempts
	if otpMaxAttempts < 1 || otpMaxAttempts > 10 {
		otpMaxAttempts = defaultMaxOTPAtt
	}
	if req.MaxUses != nil && *req.MaxUses < 1 {
		return nil, errors.New("guest: max_uses must be >= 1")
	}

	linkID, err := auth.NewUUIDv7()
	if err != nil {
		return nil, err
	}
	auditID, err := auth.NewUUIDv7()
	if err != nil {
		return nil, err
	}
	rawToken, tokenHash, err := auth.GenerateOpaqueToken(32)
	if err != nil {
		return nil, err
	}

	now := s.now()
	expiresAt := now.Add(ttl)

	txCtx := sdk.WithTenantContext(ctx, actor.ToTenantContext())
	err = rls.WithTenantTx(txCtx, s.db, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		// 1. Enforce closed-by-default core.guest_links.enabled policy (party override > tenant default > FALSE).
		enabled, polErr := isGuestPolicyEnabledTx(innerCtx, tx, actor.TenantID, req.PartyID)
		if polErr != nil {
			return polErr
		}
		if !enabled {
			return ErrGuestPolicyDisabled
		}

		// 2. Party must be active and client_visible.
		var vis, status string
		if err := tx.QueryRowContext(innerCtx, `
			SELECT visibility, status
			FROM core.parties
			WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
		`, actor.TenantID, req.PartyID).Scan(&vis, &status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return auth.ErrNotFound
			}
			return fmt.Errorf("guest: verify party: %w", err)
		}
		if vis != string(auth.VisibilityClientVisible) || status != "active" {
			return auth.ErrNotFound
		}

		var maxUsesArg sql.NullInt64
		if req.MaxUses != nil {
			maxUsesArg = sql.NullInt64{Int64: int64(*req.MaxUses), Valid: true}
		}

		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.guest_links (
				id, tenant_id, party_id, module_id, resource_type, resource_id,
				token_hash, allowed_actions, require_otp, otp_channel, otp_recipient_hint,
				otp_max_attempts, max_uses, expires_at, created_at, updated_at, created_by
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7, $8::text[], $9, NULLIF($10, ''), NULLIF($11, ''),
				$12, $13, $14, $15, $15, $16
			)
		`,
			linkID, actor.TenantID, req.PartyID, req.ModuleID, req.ResourceType, req.ResourceID,
			tokenHash, formatPGTextArray(actions), req.RequireOTP, req.OTPChannel, req.OTPRecipientHint,
			otpMaxAttempts, maxUsesArg, expiresAt, now, actor.UserID,
		); err != nil {
			return fmt.Errorf("guest: insert guest_links: %w", err)
		}

		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.audit_logs (
				id, tenant_id, actor_type, actor_user_id, guest_link_id,
				is_preview, action, module_id, entity_type, entity_id,
				request_id, ip_address
			) VALUES (
				$1, $2, 'agency_member', $3, $4,
				FALSE, 'guest_link.created', $5, $6, $7,
				NULLIF($8, ''), NULLIF($9, '')::inet
			)
		`, auditID, actor.TenantID, actor.UserID, linkID, req.ModuleID, req.ResourceType, req.ResourceID, req.RequestID, req.IPAddress); err != nil {
			return fmt.Errorf("guest: insert create audit log: %w", err)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return &CreatedGuestLink{
		ID:             linkID,
		TenantID:       actor.TenantID,
		PartyID:        req.PartyID,
		ModuleID:       req.ModuleID,
		ResourceType:   req.ResourceType,
		ResourceID:     req.ResourceID,
		RawToken:       rawToken,
		AllowedActions: actions,
		RequireOTP:     req.RequireOTP,
		MaxUses:        req.MaxUses,
		ExpiresAt:      expiresAt,
	}, nil
}

// IssueOTP generates a fresh 6-digit OTP for an OTP-protected guest link after explicit human POST interaction.
// It NEVER increments use_count.
func (s *Service) IssueOTP(ctx context.Context, tenantID, rawToken string) (*OTPChallenge, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("guest: service database is nil")
	}
	if tenantID == "" || strings.TrimSpace(rawToken) == "" {
		return nil, ErrGuestLinkNotFound
	}

	code, err := generateNumericOTP(6)
	if err != nil {
		return nil, err
	}
	tokenHash := auth.HashToken(rawToken)
	now := s.now()
	otpExpires := now.Add(defaultOTPTTL)

	var out OTPChallenge

	txCtx := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:  tenantID,
		ActorType: sdk.ActorAgencyMember,
	})
	err = rls.WithTenantTx(txCtx, s.db, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		var (
			linkID     string
			partyID    string
			requireOTP bool
			channel    sql.NullString
			hint       sql.NullString
			maxUses    sql.NullInt64
			useCount   int
			expiresAt  time.Time
			revokedAt  sql.NullTime
		)
		scanErr := tx.QueryRowContext(innerCtx, `
			SELECT id::text, party_id::text, require_otp, otp_channel, otp_recipient_hint,
			       max_uses, use_count, expires_at, revoked_at
			FROM core.guest_links
			WHERE tenant_id = $1 AND token_hash = $2
			FOR UPDATE
		`, tenantID, tokenHash).Scan(
			&linkID, &partyID, &requireOTP, &channel, &hint,
			&maxUses, &useCount, &expiresAt, &revokedAt,
		)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrGuestLinkNotFound
		}
		if scanErr != nil {
			return fmt.Errorf("guest: select link for otp: %w", scanErr)
		}

		if revokedAt.Valid || !expiresAt.After(now) || !requireOTP {
			return ErrGuestLinkNotFound
		}
		if maxUses.Valid && int64(useCount) >= maxUses.Int64 {
			return ErrGuestLinkNotFound
		}

		enabled, polErr := isGuestPolicyEnabledTx(innerCtx, tx, tenantID, partyID)
		if polErr != nil {
			return polErr
		}
		if !enabled {
			return ErrGuestLinkNotFound
		}

		otpHash := hashOTP(linkID, code)
		if _, err := tx.ExecContext(innerCtx, `
			UPDATE core.guest_links
			SET otp_code_hash = $1,
			    otp_expires_at = $2,
			    otp_attempts = 0,
			    updated_at = $3
			WHERE tenant_id = $4 AND id = $5
		`, otpHash, otpExpires, now, tenantID, linkID); err != nil {
			return fmt.Errorf("guest: store otp hash: %w", err)
		}

		out = OTPChallenge{
			GuestLinkID:   linkID,
			Code:          code,
			Channel:       channel.String,
			RecipientHint: hint.String,
			ExpiresAt:     otpExpires,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ConfirmEntry handles human POST confirmation on /g/{token}/enter.
// It atomically verifies policy, expiry, max_uses, and optional OTP, increments use_count,
// mints a host-locked core.guest_sessions row, and writes an audit_logs entry.
func (s *Service) ConfirmEntry(ctx context.Context, req ConfirmEntryRequest) (*ConfirmEntryResult, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("guest: service database is nil")
	}
	normHost := strings.ToLower(strings.TrimSpace(req.Hostname))
	if req.TenantID == "" || normHost == "" || strings.TrimSpace(req.RawToken) == "" {
		return nil, ErrGuestLinkNotFound
	}

	sessionID, err := auth.NewUUIDv7()
	if err != nil {
		return nil, err
	}
	auditID, err := auth.NewUUIDv7()
	if err != nil {
		return nil, err
	}
	rawSessionToken, sessionTokenHash, err := auth.GenerateOpaqueToken(32)
	if err != nil {
		return nil, err
	}

	ttl := req.SessionTTL
	if ttl <= 0 {
		ttl = defaultSessionTTL
	}
	now := s.now()
	tokenHash := auth.HashToken(req.RawToken)

	txCtx := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:  req.TenantID,
		ActorType: sdk.ActorAgencyMember,
	})

	var (
		principal *GuestPrincipal
		otpErr    error
	)

	err = rls.WithTenantTx(txCtx, s.db, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		var (
			linkID         string
			partyID        string
			moduleID       string
			resourceType   string
			resourceID     string
			actionsRaw     string
			requireOTP     bool
			otpCodeHash    sql.NullString
			otpExpiresAt   sql.NullTime
			otpAttempts    int
			otpMaxAttempts int
			maxUses        sql.NullInt64
			useCount       int
			expiresAt      time.Time
			revokedAt      sql.NullTime
			partyVis       string
			partyStatus    string
		)

		scanErr := tx.QueryRowContext(innerCtx, `
			SELECT
				gl.id::text, gl.party_id::text, gl.module_id, gl.resource_type, gl.resource_id::text,
				array_to_string(gl.allowed_actions, ','),
				gl.require_otp, gl.otp_code_hash, gl.otp_expires_at, gl.otp_attempts, gl.otp_max_attempts,
				gl.max_uses, gl.use_count, gl.expires_at, gl.revoked_at,
				p.visibility, p.status
			FROM core.guest_links gl
			JOIN core.parties p ON p.tenant_id = gl.tenant_id AND p.id = gl.party_id AND p.deleted_at IS NULL
			WHERE gl.tenant_id = $1 AND gl.token_hash = $2
			FOR UPDATE OF gl
		`, req.TenantID, tokenHash).Scan(
			&linkID, &partyID, &moduleID, &resourceType, &resourceID,
			&actionsRaw,
			&requireOTP, &otpCodeHash, &otpExpiresAt, &otpAttempts, &otpMaxAttempts,
			&maxUses, &useCount, &expiresAt, &revokedAt,
			&partyVis, &partyStatus,
		)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrGuestLinkNotFound
		}
		if scanErr != nil {
			return fmt.Errorf("guest: select link for confirm: %w", scanErr)
		}

		// Uniform fail-closed validation.
		if revokedAt.Valid || !expiresAt.After(now) {
			return ErrGuestLinkNotFound
		}
		if partyVis != string(auth.VisibilityClientVisible) || partyStatus != "active" {
			return ErrGuestLinkNotFound
		}
		if maxUses.Valid && int64(useCount) >= maxUses.Int64 {
			return ErrGuestLinkNotFound
		}

		enabled, polErr := isGuestPolicyEnabledTx(innerCtx, tx, req.TenantID, partyID)
		if polErr != nil {
			return polErr
		}
		if !enabled {
			return ErrGuestLinkNotFound
		}

		// Optional OTP verification — failed attempts MUST persist (commit) so brute-force tracking cannot roll back.
		if requireOTP {
			if strings.TrimSpace(req.OTPCode) == "" {
				return ErrOTPRequired
			}
			if otpAttempts >= otpMaxAttempts {
				return ErrOTPLocked
			}
			validOTP := otpCodeHash.Valid &&
				otpExpiresAt.Valid &&
				otpExpiresAt.Time.After(now) &&
				subtle.ConstantTimeCompare([]byte(hashOTP(linkID, strings.TrimSpace(req.OTPCode))), []byte(otpCodeHash.String)) == 1

			if !validOTP {
				nextAttempts := otpAttempts + 1
				if _, err := tx.ExecContext(innerCtx, `
					UPDATE core.guest_links
					SET otp_attempts = $1, updated_at = $2
					WHERE tenant_id = $3 AND id = $4
				`, nextAttempts, now, req.TenantID, linkID); err != nil {
					return fmt.Errorf("guest: increment otp_attempts: %w", err)
				}
				if nextAttempts >= otpMaxAttempts {
					otpErr = ErrOTPLocked
				} else {
					otpErr = ErrOTPInvalid
				}
				// Return nil so the otp_attempts increment commits cleanly.
				return nil
			}
		}

		// Atomically increment use_count and invalidate single-use OTP hash.
		if _, err := tx.ExecContext(innerCtx, `
			UPDATE core.guest_links
			SET use_count = use_count + 1,
			    last_used_at = $1,
			    otp_code_hash = NULL,
			    otp_expires_at = NULL,
			    updated_at = $1
			WHERE tenant_id = $2 AND id = $3
		`, now, req.TenantID, linkID); err != nil {
			return fmt.Errorf("guest: increment use_count: %w", err)
		}

		sessionExp := now.Add(ttl)
		if sessionExp.After(expiresAt) {
			sessionExp = expiresAt
		}

		actionsList := splitCSVActions(actionsRaw)
		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.guest_sessions (
				id, tenant_id, guest_link_id, party_id, module_id, resource_type, resource_id,
				hostname, token_hash, allowed_actions, ip_address, user_agent, expires_at, created_at
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7,
				$8, $9, $10::text[], NULLIF($11, '')::inet, NULLIF($12, ''), $13, $14
			)
		`,
			sessionID, req.TenantID, linkID, partyID, moduleID, resourceType, resourceID,
			normHost, sessionTokenHash, formatPGTextArray(actionsList), req.IPAddress, req.UserAgent, sessionExp, now,
		); err != nil {
			return fmt.Errorf("guest: insert guest_sessions: %w", err)
		}

		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.audit_logs (
				id, tenant_id, actor_type, guest_link_id,
				is_preview, action, module_id, entity_type, entity_id, ip_address
			) VALUES (
				$1, $2, 'guest_token', $3,
				FALSE, 'guest_link.entered', $4, $5, $6, NULLIF($7, '')::inet
			)
		`, auditID, req.TenantID, linkID, moduleID, resourceType, resourceID, req.IPAddress); err != nil {
			return fmt.Errorf("guest: insert entered audit log: %w", err)
		}

		actionSet := make(map[string]struct{}, len(actionsList))
		for _, a := range actionsList {
			actionSet[a] = struct{}{}
		}
		principal = &GuestPrincipal{
			SessionID:      sessionID,
			GuestLinkID:    linkID,
			TenantID:       req.TenantID,
			PartyID:        partyID,
			ModuleID:       moduleID,
			ResourceType:   resourceType,
			ResourceID:     resourceID,
			Hostname:       normHost,
			AllowedActions: actionSet,
			ExpiresAt:      sessionExp,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if otpErr != nil {
		return nil, otpErr
	}

	return &ConfirmEntryResult{
		RawSessionToken: rawSessionToken,
		Principal:       principal,
	}, nil
}

// AuthenticateGuestSession validates a host-locked guest session cookie/token against
// core.guest_sessions, its parent core.guest_links, party visibility, and the portal policy.
func (s *Service) AuthenticateGuestSession(ctx context.Context, tenantID, hostname, rawSessionToken string) (*GuestPrincipal, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("guest: service database is nil")
	}
	normHost := strings.ToLower(strings.TrimSpace(hostname))
	if tenantID == "" || normHost == "" || strings.TrimSpace(rawSessionToken) == "" {
		return nil, ErrGuestSessionInvalid
	}

	tokenHash := auth.HashToken(rawSessionToken)
	now := s.now()

	txCtx := sdk.WithTenantContext(ctx, sdk.TenantContext{
		TenantID:  tenantID,
		ActorType: sdk.ActorAgencyMember,
	})

	var principal *GuestPrincipal
	err := rls.WithTenantTx(txCtx, s.db, &sql.TxOptions{ReadOnly: true}, func(innerCtx context.Context, tx *sql.Tx) error {
		var (
			p           GuestPrincipal
			storedHost  string
			actionsRaw  string
			sessRevoked sql.NullTime
			linkExpires time.Time
			linkRevoked sql.NullTime
			partyVis    string
			partyStatus string
		)
		scanErr := tx.QueryRowContext(innerCtx, `
			SELECT
				gs.id::text, gs.guest_link_id::text, gs.tenant_id::text, gs.party_id::text,
				gs.module_id, gs.resource_type, gs.resource_id::text, gs.hostname,
				array_to_string(gs.allowed_actions, ','),
				gs.expires_at, gs.revoked_at,
				gl.expires_at, gl.revoked_at,
				p.visibility, p.status
			FROM core.guest_sessions gs
			JOIN core.guest_links gl ON gl.tenant_id = gs.tenant_id AND gl.id = gs.guest_link_id
			JOIN core.parties p ON p.tenant_id = gs.tenant_id AND p.id = gs.party_id AND p.deleted_at IS NULL
			WHERE gs.tenant_id = $1 AND gs.token_hash = $2
			LIMIT 1
		`, tenantID, tokenHash).Scan(
			&p.SessionID, &p.GuestLinkID, &p.TenantID, &p.PartyID,
			&p.ModuleID, &p.ResourceType, &p.ResourceID, &storedHost,
			&actionsRaw,
			&p.ExpiresAt, &sessRevoked,
			&linkExpires, &linkRevoked,
			&partyVis, &partyStatus,
		)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrGuestSessionInvalid
		}
		if scanErr != nil {
			return fmt.Errorf("guest: query guest_sessions: %w", scanErr)
		}

		if sessRevoked.Valid || linkRevoked.Valid || !p.ExpiresAt.After(now) || !linkExpires.After(now) {
			return ErrGuestSessionInvalid
		}
		if storedHost != normHost {
			return ErrGuestSessionInvalid
		}
		if partyVis != string(auth.VisibilityClientVisible) || partyStatus != "active" {
			return ErrGuestSessionInvalid
		}

		enabled, polErr := isGuestPolicyEnabledTx(innerCtx, tx, tenantID, p.PartyID)
		if polErr != nil {
			return polErr
		}
		if !enabled {
			return ErrGuestSessionInvalid
		}

		p.Hostname = storedHost
		p.AllowedActions = make(map[string]struct{})
		for _, a := range splitCSVActions(actionsRaw) {
			p.AllowedActions[a] = struct{}{}
		}
		principal = &p
		return nil
	})
	if err != nil {
		return nil, err
	}
	return principal, nil
}

// RevokeLink immediately revokes a guest link and all active guest sessions derived from it.
func (s *Service) RevokeLink(ctx context.Context, actor *auth.Principal, linkID, ipAddress, requestID string) error {
	if s == nil || s.db == nil {
		return errors.New("guest: service database is nil")
	}
	if actor == nil || actor.ActorType != sdk.ActorAgencyMember {
		return auth.ErrForbidden
	}
	if actor.IsPreview {
		return auth.ErrPreviewReadOnly
	}
	if !actor.HasPermission(PermissionGuestLinksManage) {
		return auth.ErrForbidden
	}

	auditID, err := auth.NewUUIDv7()
	if err != nil {
		return err
	}
	now := s.now()

	txCtx := sdk.WithTenantContext(ctx, actor.ToTenantContext())
	return rls.WithTenantTx(txCtx, s.db, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		var moduleID, resourceType, resourceID string
		scanErr := tx.QueryRowContext(innerCtx, `
			UPDATE core.guest_links
			SET revoked_at = COALESCE(revoked_at, $1),
			    otp_code_hash = NULL,
			    updated_at = $1
			WHERE tenant_id = $2 AND id = $3
			RETURNING module_id, resource_type, resource_id::text
		`, now, actor.TenantID, linkID).Scan(&moduleID, &resourceType, &resourceID)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrGuestLinkNotFound
		}
		if scanErr != nil {
			return fmt.Errorf("guest: revoke guest_link: %w", scanErr)
		}

		if _, err := tx.ExecContext(innerCtx, `
			UPDATE core.guest_sessions
			SET revoked_at = $1
			WHERE tenant_id = $2 AND guest_link_id = $3 AND revoked_at IS NULL
		`, now, actor.TenantID, linkID); err != nil {
			return fmt.Errorf("guest: cascade revoke guest_sessions: %w", err)
		}

		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.audit_logs (
				id, tenant_id, actor_type, actor_user_id, guest_link_id,
				is_preview, action, module_id, entity_type, entity_id,
				request_id, ip_address
			) VALUES (
				$1, $2, 'agency_member', $3, $4,
				FALSE, 'guest_link.revoked', $5, $6, $7,
				NULLIF($8, ''), NULLIF($9, '')::inet
			)
		`, auditID, actor.TenantID, actor.UserID, linkID, moduleID, resourceType, resourceID, requestID, ipAddress); err != nil {
			return fmt.Errorf("guest: insert revoke audit log: %w", err)
		}
		return nil
	})
}

func isGuestPolicyEnabledTx(ctx context.Context, tx *sql.Tx, tenantID, partyID string) (bool, error) {
	var enabled bool
	err := tx.QueryRowContext(ctx, `
		SELECT pv.enabled
		FROM core.portal_policy_values pv
		JOIN core.portal_policy_definitions pd ON pd.policy_key = pv.policy_key
		WHERE pv.tenant_id = $1
		  AND pv.policy_key = $2
		  AND (pv.party_id = $3 OR pv.party_id IS NULL)
		ORDER BY (pv.party_id IS NOT NULL) DESC
		LIMIT 1
	`, tenantID, PolicyGuestLinksEnabled, partyID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("guest: query portal policy %s: %w", PolicyGuestLinksEnabled, err)
	}
	return enabled, nil
}

func generateNumericOTP(digits int) (string, error) {
	var b strings.Builder
	b.Grow(digits)
	ten := big.NewInt(10)
	for i := 0; i < digits; i++ {
		n, err := rand.Int(rand.Reader, ten)
		if err != nil {
			return "", fmt.Errorf("guest: generate otp digit: %w", err)
		}
		b.WriteByte(byte('0' + n.Int64()))
	}
	return b.String(), nil
}

func hashOTP(linkID, code string) string {
	return auth.HashToken("otp:v1:" + linkID + ":" + code)
}

func sanitizeActions(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, a := range in {
		clean := strings.ToLower(strings.TrimSpace(a))
		if clean == "" || strings.ContainsAny(clean, ",{}\"'\\ ") {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func formatPGTextArray(items []string) string {
	return "{" + strings.Join(items, ",") + "}"
}

func splitCSVActions(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
