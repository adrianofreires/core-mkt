package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// SessionTTL ends a session however much it is used.
	SessionTTL = 14 * 24 * time.Hour
	// SessionMaxIdle ends a session that nobody uses, such as one left open on a borrowed computer.
	SessionMaxIdle = 24 * time.Hour
	// activityInterval spares a write on every request: last_active_at may be this far behind.
	activityInterval = time.Minute
)

// CreateSessionParams defines the attributes for persisting a new core.user_sessions row.
type CreateSessionParams struct {
	TenantID           string
	UserID             string
	MembershipID       string
	ActorType          sdk.ActorType
	PartyID            string
	Hostname           string
	AuthMethod         AuthMethod
	IsPreview          bool
	ImpersonatorUserID string
	IPAddress          string
	UserAgent          string
	TTL                time.Duration
	// StepUp records that the person has just proved who they are.
	StepUp bool

	// follows is the session that this one continues, whose confirmations of identity it keeps.
	follows string
	// precondition runs in the transaction that stores the session, and an error cancels it.
	precondition func(ctx context.Context, tx *sql.Tx, sessionID string) error
}

// SessionRecord summarizes a persisted core.user_sessions row.
type SessionRecord struct {
	ID                 string
	TenantID           string
	UserID             string
	MembershipID       string
	ActorType          sdk.ActorType
	PartyID            string
	Hostname           string
	AuthMethod         AuthMethod
	IsPreview          bool
	ImpersonatorUserID string
	ExpiresAt          time.Time
}

// SessionStore manages core.user_sessions lifecycle using least-privilege RLS transactions.
type SessionStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewSessionStore creates a PostgreSQL-backed SessionStore.
func NewSessionStore(db *sql.DB) *SessionStore {
	return &SessionStore{
		db:  db,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// CreateSession mints a cryptographically random opaque token, stores only its SHA-256 hash
// in core.user_sessions, and returns the raw token once to the caller.
func (s *SessionStore) CreateSession(ctx context.Context, params CreateSessionParams) (string, *SessionRecord, error) {
	if s == nil || s.db == nil {
		return "", nil, errors.New("auth: session store database is nil")
	}
	if params.TenantID == "" || params.UserID == "" || params.MembershipID == "" {
		return "", nil, errors.New("auth: tenant_id, user_id, and membership_id are required")
	}
	hostname := strings.ToLower(strings.TrimSpace(params.Hostname))
	if hostname == "" {
		return "", nil, errors.New("auth: hostname is required")
	}
	if params.ActorType != sdk.ActorAgencyMember && params.ActorType != sdk.ActorClientUser {
		return "", nil, fmt.Errorf("auth: unsupported session actor_type %q", params.ActorType)
	}
	if params.ActorType == sdk.ActorClientUser && params.PartyID == "" {
		return "", nil, errors.New("auth: client_user session requires party_id")
	}
	if params.AuthMethod == "" {
		params.AuthMethod = AuthMethodPassword
	}
	if params.TTL <= 0 {
		params.TTL = SessionTTL
	}

	sessionID, err := NewUUIDv7()
	if err != nil {
		return "", nil, err
	}
	rawToken, tokenHash, err := GenerateOpaqueToken(32)
	if err != nil {
		return "", nil, err
	}
	expiresAt := s.now().Add(params.TTL)
	stepUpAt := sql.NullTime{Time: s.now(), Valid: params.StepUp && !params.IsPreview}

	err = rls.WithSystemTx(ctx, s.db, params.TenantID, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		if params.precondition != nil {
			if err := params.precondition(innerCtx, tx, sessionID); err != nil {
				return err
			}
		}
		_, execErr := tx.ExecContext(innerCtx, `
			INSERT INTO core.user_sessions (
				id, tenant_id, user_id, membership_id, actor_type, party_id,
				hostname, token_hash, is_preview, impersonator_user_id,
				auth_method, ip_address, user_agent, expires_at, step_up_verified_at, second_factor_at
			) VALUES (
				$1, $2, $3, $4, $5, NULLIF($6, '')::uuid,
				$7, $8, $9, NULLIF($10, '')::uuid,
				$11, NULLIF($12, '')::inet, NULLIF($13, ''), $14,
				COALESCE($15, (SELECT o.step_up_verified_at FROM core.user_sessions o WHERE o.tenant_id = $2 AND o.id::text = $16)),
				(SELECT o.second_factor_at FROM core.user_sessions o WHERE o.tenant_id = $2 AND o.id::text = $16)
			)
		`,
			sessionID, params.TenantID, params.UserID, params.MembershipID, string(params.ActorType), params.PartyID,
			hostname, tokenHash, params.IsPreview, params.ImpersonatorUserID,
			string(params.AuthMethod), params.IPAddress, params.UserAgent, expiresAt, stepUpAt, params.follows,
		)
		return execErr
	})
	if err != nil {
		return "", nil, fmt.Errorf("auth: create session: %w", err)
	}

	return rawToken, &SessionRecord{
		ID:                 sessionID,
		TenantID:           params.TenantID,
		UserID:             params.UserID,
		MembershipID:       params.MembershipID,
		ActorType:          params.ActorType,
		PartyID:            params.PartyID,
		Hostname:           hostname,
		AuthMethod:         params.AuthMethod,
		IsPreview:          params.IsPreview,
		ImpersonatorUserID: params.ImpersonatorUserID,
		ExpiresAt:          expiresAt,
	}, nil
}

// AuthenticateSession validates a session token against core.user_sessions, core.users,
// core.memberships, core.roles, and core.role_permissions inside an RLS transaction.
//
// Security invariants:
//   - Session hostname must match the current request hostname (anti-replay across agency/portal domains).
//   - Revoked, expired, or idle sessions fail immediately.
//   - Inactive users, suspended memberships, or deleted roles fail immediately.
//   - Someone who still owes the second factor comes with ErrSecondFactorPending, never without
//     an error, so a caller that ignores the case lets nobody in (EM-50).
//   - A contact enters only while the client is active and their row of core.portal_accesses is there, and a preview only
//     while whoever started it may still preview (EM-89).
//   - last_active_at is NEVER updated when is_preview = true (ADR-01 zero side-effect preview).
func (s *SessionStore) AuthenticateSession(ctx context.Context, tenantID, hostname, rawToken string) (*Principal, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("auth: session store database is nil")
	}
	if tenantID == "" || strings.TrimSpace(rawToken) == "" {
		return nil, ErrUnauthenticated
	}
	normHost := strings.ToLower(strings.TrimSpace(hostname))
	tokenHash := HashToken(rawToken)
	now := s.now()

	var (
		p                  Principal
		storedHost         string
		actorTypeStr       string
		actorScopeStr      string
		dataScopeStr       string
		authMethodStr      string
		userStatus         string
		membershipStatus   string
		revokedAt          sql.NullTime
		lastActiveAt       time.Time
		stepUpAt           sql.NullTime
		secondFactorAt     sql.NullTime
		partyID            sql.NullString
		impersonatorUserID sql.NullString
		modules            string
		previewed          string
		found              bool
	)

	err := rls.WithSystemTx(ctx, s.db, tenantID, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(innerCtx, `
			SELECT
				s.id::text,
				s.tenant_id::text,
				s.user_id::text,
				s.membership_id::text,
				s.actor_type,
				s.party_id::text,
				s.hostname,
				s.is_preview,
				s.impersonator_user_id::text,
				s.auth_method,
				s.step_up_verified_at,
				s.second_factor_at,
				s.expires_at,
				s.revoked_at,
				s.last_active_at,
				u.full_name,
				u.email,
				u.preferred_locale,
				u.preferred_timezone,
				u.preferred_theme,
				u.status,
				m.status,
				m.actor_scope,
				m.data_scope,
				r.id::text,
				r.slug,
				EXISTS (SELECT 1 FROM core.user_second_factors f WHERE f.tenant_id = s.tenant_id AND f.user_id = s.user_id),
				EXISTS (
					SELECT 1 FROM core.role_permissions rp JOIN core.permissions pm ON pm.key = rp.permission_key
					WHERE rp.tenant_id = r.tenant_id AND rp.role_id = r.id AND pm.is_dangerous
				),
				`+modulesOn+`, COALESCE(s.preview_contact_id::text, '')
			FROM core.user_sessions s
			JOIN core.users u ON u.id = s.user_id AND u.deleted_at IS NULL
			JOIN core.memberships m ON m.tenant_id = s.tenant_id AND m.id = s.membership_id AND m.deleted_at IS NULL
			JOIN core.roles r ON r.tenant_id = m.tenant_id AND r.id = m.role_id AND r.deleted_at IS NULL
			WHERE s.tenant_id = $1
			  AND s.token_hash = $2
			LIMIT 1
		`, tenantID, tokenHash)

		scanErr := row.Scan(
			&p.SessionID,
			&p.TenantID,
			&p.UserID,
			&p.MembershipID,
			&actorTypeStr,
			&partyID,
			&storedHost,
			&p.IsPreview,
			&impersonatorUserID,
			&authMethodStr,
			&stepUpAt,
			&secondFactorAt,
			&p.ExpiresAt,
			&revokedAt,
			&lastActiveAt,
			&p.FullName,
			&p.Email,
			&p.Locale,
			&p.Timezone,
			&p.Theme,
			&userStatus,
			&membershipStatus,
			&actorScopeStr,
			&dataScopeStr,
			&p.RoleID,
			&p.RoleSlug,
			&p.HasSecondFactor,
			&p.RequiresSecondFactor,
			&modules,
			&previewed,
		)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return nil
		}
		if scanErr != nil {
			return fmt.Errorf("auth: query user_sessions: %w", scanErr)
		}
		found = true
		p.Modules = strings.Fields(modules)

		if revokedAt.Valid {
			return ErrSessionRevoked
		}
		if !p.ExpiresAt.After(now) || now.Sub(lastActiveAt) > SessionMaxIdle {
			return ErrSessionExpired
		}
		if normHost != "" && storedHost != normHost {
			return ErrHostnameMismatch
		}
		if userStatus != "active" || membershipStatus != "active" {
			return ErrUnauthenticated
		}

		// Load role permissions scoped to this tenant and role.
		permRows, permErr := tx.QueryContext(innerCtx, `
			SELECT rp.permission_key
			FROM core.role_permissions rp JOIN core.permissions pm ON pm.key = rp.permission_key
			WHERE rp.tenant_id = $1 AND rp.role_id = $2 AND `+moduleOn, tenantID, p.RoleID)
		if permErr != nil {
			return fmt.Errorf("auth: query role_permissions: %w", permErr)
		}
		defer permRows.Close()

		p.Permissions = make(map[string]struct{})
		for permRows.Next() {
			var key string
			if err := permRows.Scan(&key); err != nil {
				return fmt.Errorf("auth: scan permission_key: %w", err)
			}
			p.Permissions[key] = struct{}{}
		}
		if err := permRows.Err(); err != nil {
			return fmt.Errorf("auth: iterate role_permissions: %w", err)
		}

		p.ActorType, p.ActorScope, p.DataScope = sdk.ActorType(actorTypeStr), ActorScope(actorScopeStr), DataScope(dataScopeStr)
		p.PartyID = partyID.String
		if p.ActorType == sdk.ActorClientUser {
			permRows.Close()
			if err := p.enterPortal(innerCtx, tx, previewed); err != nil {
				return err
			}
		}

		// ADR-01: never mutate last_active_at during Portal Preview.
		if !p.IsPreview && now.Sub(lastActiveAt) >= activityInterval {
			if _, err := tx.ExecContext(innerCtx, `
				UPDATE core.user_sessions
				SET last_active_at = $1
				WHERE tenant_id = $2 AND id = $3
			`, now, tenantID, p.SessionID); err != nil {
				return fmt.Errorf("auth: touch last_active_at: %w", err)
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrUnauthenticated
	}

	p.Hostname = storedHost
	p.AuthMethod = AuthMethod(authMethodStr)
	if impersonatorUserID.Valid {
		p.ImpersonatorUserID = impersonatorUserID.String
	}
	if stepUpAt.Valid {
		t := stepUpAt.Time
		p.StepUpVerifiedAt = &t
	}

	p.PassedSecondFactor = p.HasSecondFactor && secondFactorAt.Valid

	if !p.IsPreview &&
		((p.HasSecondFactor && !p.PassedSecondFactor) || (p.RequiresSecondFactor && !p.HasSecondFactor)) {
		return &p, ErrSecondFactorPending
	}

	return &p, nil
}

// RevokeSession immediately revokes a single session by ID (including exiting a Portal Preview session).
func (s *SessionStore) RevokeSession(ctx context.Context, tenantID, sessionID string) error {
	if s == nil || s.db == nil {
		return errors.New("auth: session store database is nil")
	}
	if tenantID == "" || sessionID == "" {
		return errors.New("auth: tenant_id and session_id are required")
	}

	return rls.WithSystemTx(ctx, s.db, tenantID, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(innerCtx, `
			UPDATE core.user_sessions
			SET revoked_at = $1
			WHERE tenant_id = $2 AND id = $3 AND revoked_at IS NULL
		`, s.now(), tenantID, sessionID)
		return err
	})
}

// RevokeAllUserSessions immediately revokes every active session for userID within tenantID (EM-30).
func (s *SessionStore) RevokeAllUserSessions(ctx context.Context, tenantID, userID string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, errors.New("auth: session store database is nil")
	}
	if tenantID == "" || userID == "" {
		return 0, errors.New("auth: tenant_id and user_id are required")
	}

	var affected int64
	err := rls.WithSystemTx(ctx, s.db, tenantID, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(innerCtx, `
			UPDATE core.user_sessions
			SET revoked_at = $1
			WHERE tenant_id = $2 AND user_id = $3 AND revoked_at IS NULL
		`, s.now(), tenantID, userID)
		if err != nil {
			return err
		}
		affected, _ = res.RowsAffected()
		return nil
	})
	return affected, err
}

// MarkStepUpVerified records a fresh Step-Up Authentication timestamp for a non-preview session.
func (s *SessionStore) MarkStepUpVerified(ctx context.Context, tenantID, sessionID string) error {
	if s == nil || s.db == nil {
		return errors.New("auth: session store database is nil")
	}
	if tenantID == "" || sessionID == "" {
		return errors.New("auth: tenant_id and session_id are required")
	}

	return rls.WithSystemTx(ctx, s.db, tenantID, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(innerCtx, `
			UPDATE core.user_sessions
			SET step_up_verified_at = $1
			WHERE tenant_id = $2 AND id = $3 AND revoked_at IS NULL AND is_preview = FALSE
		`, s.now(), tenantID, sessionID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return ErrSessionRevoked
		}
		return nil
	})
}
