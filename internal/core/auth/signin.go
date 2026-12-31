package auth

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// MaxPasswordBytes bounds the work that a sign-in attempt can ask for.
	MaxPasswordBytes  = 1024
	maxUserAgentBytes = 512
	maxListedSessions = 100
)

// noPassword is what a sign-in is compared with when the person or the password does not exist, so
// that the answer takes as long as for a wrong password.
var noPassword = sync.OnceValues(func() (string, error) {
	return NewPasswordHasher(0).Hash("no one signs in with this")
})

// SignInParams is one attempt to enter an agency with a password.
type SignInParams struct {
	TenantID  string
	Hostname  string
	Email     string
	Password  string
	IPAddress string
	UserAgent string
	// As is who enters: the team, when it is empty, or the contacts of the clients.
	As sdk.ActorType
	// Refused stops an e-mail that the server does not let in yet, as if nobody had it.
	Refused bool
}

func (params SignInParams) as() sdk.ActorType { return cmp.Or(params.As, sdk.ActorAgencyMember) }

// SignIn opens a session for an active person who knows the password of this agency (EM-44): someone of the team, or a
// contact, who starts with the client that they opened last.
// Every refusal is the same ErrInvalidCredentials, after the same work, so that nobody can find out
// who has an account. The caller limits the attempts.
func (s *SessionStore) SignIn(ctx context.Context, params SignInParams) (string, *SessionRecord, error) {
	stored, err := noPassword()
	if err != nil {
		return "", nil, err
	}

	var userID, membershipID, partyID string
	err = rls.WithSystemTx(ctx, s.db, params.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		var hash string
		err := tx.QueryRowContext(ctx, `
			SELECT u.id::text, m.id::text, COALESCE(m.party_id::text, ''), c.password_hash
			FROM core.users u
			JOIN core.memberships m ON m.user_id = u.id
			JOIN core.user_credentials c ON c.tenant_id = m.tenant_id AND c.user_id = u.id`+among(params.as())+`
			WHERE LOWER(u.email) = $1 AND u.status = 'active' AND u.deleted_at IS NULL AND NOT $4
			  AND m.tenant_id = $2 AND m.actor_type = $3 AND m.status = 'active' AND m.deleted_at IS NULL
			ORDER BY (SELECT MAX(s.last_active_at) FROM core.user_sessions s WHERE s.tenant_id = m.tenant_id AND s.membership_id = m.id AND NOT s.is_preview) DESC NULLS LAST, m.id
			LIMIT 1`,
			normalizeEmail(params.Email), params.TenantID, params.as(), params.Refused).Scan(&userID, &membershipID, &partyID, &hash)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err == nil {
			stored = hash
		}

		return err
	})
	if err != nil {
		return "", nil, fmt.Errorf("auth: find who signs in: %w", err)
	}

	valid := len(params.Password) <= MaxPasswordBytes && NewPasswordHasher(0).Verify(params.Password, stored)
	if !valid || userID == "" {
		err := rls.WithSystemTx(ctx, s.db, params.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
			return Audit(ctx, tx, params.TenantID, "", "core.auth.sign_in_failed", "user", userID, params.IPAddress)
		})
		if err != nil {
			return "", nil, fmt.Errorf("auth: record the refused sign-in: %w", err)
		}

		return "", nil, ErrInvalidCredentials
	}

	return s.CreateSession(ctx, CreateSessionParams{
		TenantID:     params.TenantID,
		UserID:       userID,
		MembershipID: membershipID,
		ActorType:    params.as(),
		PartyID:      partyID,
		Hostname:     params.Hostname,
		AuthMethod:   AuthMethodPassword,
		StepUp:       true,
		IPAddress:    params.IPAddress,
		UserAgent:    cleanUserAgent(params.UserAgent),
		precondition: func(ctx context.Context, tx *sql.Tx, sessionID string) error {
			// The lock makes a simultaneous change of password wait, and then end this session too.
			var unchanged bool
			err := tx.QueryRowContext(ctx, `
				SELECT password_hash = $3 FROM core.user_credentials
				WHERE tenant_id = $1 AND user_id = $2 FOR SHARE`, params.TenantID, userID, stored).Scan(&unchanged)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && !unchanged) {
				return ErrInvalidCredentials
			}
			if err != nil {
				return err
			}

			return auditAs(ctx, tx, params.as(), params.TenantID, userID, "core.auth.signed_in", "session", sessionID, params.IPAddress)
		},
	})
}

// among limits the contacts to those who may enter now.
func among(as sdk.ActorType) string {
	if as == sdk.ActorClientUser {
		return entering
	}

	return ""
}

// ConfirmPassword records that the person behind the session has just proved who they are. It serves
// people without a second factor, and returns ErrInvalidCredentials. The caller limits the attempts.
func (s *SessionStore) ConfirmPassword(ctx context.Context, p *Principal, password, ip string) error {
	var stored string
	err := rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			SELECT password_hash FROM core.user_credentials WHERE tenant_id = $1 AND user_id = $2`, p.TenantID, p.UserID).Scan(&stored)
	})
	if err != nil {
		return fmt.Errorf("auth: confirm the password: %w", err)
	}

	valid := !p.HasSecondFactor && len(password) <= MaxPasswordBytes && NewPasswordHasher(0).Verify(password, stored)
	action := "core.auth.identity_confirmed"
	if !valid {
		action = "core.auth.identity_refused"
	} else if err := s.MarkStepUpVerified(ctx, p.TenantID, p.SessionID); err != nil {
		return err
	}
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		return AuditBy(ctx, tx, p, action, "session", p.SessionID, ip)
	})
	if err == nil && !valid {
		return ErrInvalidCredentials
	}

	return err
}

// SetPassword replaces a team member's password in one agency and ends the person's sessions there.
// It returns ErrNotFound when no active member has the e-mail.
func (s *SessionStore) SetPassword(ctx context.Context, tenantID, email, password string) error {
	hash, err := NewPasswordHasher(0).Hash(password)
	if err != nil {
		return err
	}

	return rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		var userID string
		err := tx.QueryRowContext(ctx, `
			SELECT u.id::text FROM core.users u JOIN core.memberships m ON m.user_id = u.id
			WHERE LOWER(u.email) = $1 AND u.deleted_at IS NULL
			  AND m.tenant_id = $2 AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL`,
			normalizeEmail(email), tenantID).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}

		if err := s.replacePassword(ctx, tx, tenantID, userID, hash); err != nil {
			return err
		}

		return Audit(ctx, tx, tenantID, "", "core.auth.password_set", "user", userID, "")
	})
}

// replacePassword stores the hash of the person's password in this agency, ends their sessions there,
// and cancels a reset link that is still open.
func (s *SessionStore) replacePassword(ctx context.Context, tx *sql.Tx, tenantID, userID, hash string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.user_credentials (tenant_id, user_id, password_hash) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, user_id)
		DO UPDATE SET password_hash = EXCLUDED.password_hash, password_changed_at = NOW(), updated_at = NOW()`,
		tenantID, userID, hash); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.user_sessions SET revoked_at = $1 WHERE tenant_id = $2 AND user_id = $3 AND revoked_at IS NULL`,
		s.now(), tenantID, userID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM core.password_resets WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID)

	return err
}

// ActiveSession is a place where a person is signed in.
type ActiveSession struct {
	ID           string
	IPAddress    string
	UserAgent    string
	CreatedAt    time.Time
	LastActiveAt time.Time
}

// ActiveSessions lists where the person is signed in to this agency, the most recently used first.
func (s *SessionStore) ActiveSessions(ctx context.Context, p *Principal) ([]ActiveSession, error) {
	var sessions []ActiveSession
	err := rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, COALESCE(HOST(ip_address), ''), COALESCE(user_agent, ''), created_at, last_active_at
			FROM core.user_sessions
			WHERE tenant_id = $1 AND user_id = $2 AND NOT is_preview
			  AND revoked_at IS NULL AND expires_at > $3 AND last_active_at >= $4
			  -- Whoever knows only the password is not in.
			  AND (second_factor_at IS NOT NULL OR NOT EXISTS (
				SELECT 1 FROM core.user_second_factors f WHERE f.tenant_id = $1 AND f.user_id = $2))
			ORDER BY last_active_at DESC, id DESC LIMIT $5`,
			p.TenantID, p.UserID, s.now(), s.now().Add(-SessionMaxIdle), maxListedSessions)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a ActiveSession
			if err := rows.Scan(&a.ID, &a.IPAddress, &a.UserAgent, &a.CreatedAt, &a.LastActiveAt); err != nil {
				return err
			}
			sessions = append(sessions, a)
		}

		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("auth: list sessions: %w", err)
	}

	return sessions, nil
}

// EndSession ends one of the person's own sessions. It returns ErrNotFound for any other.
func (s *SessionStore) EndSession(ctx context.Context, p *Principal, sessionID string) error {
	action, which := "core.auth.session_ended", `AND id::text = $4`
	if sessionID == p.SessionID && !p.IsPreview {
		// What the person of the agency was seeing as a client closes too.
		action, which = "core.auth.signed_out", `AND (id::text = $4 OR is_preview)`
	}
	ended, err := s.endSessions(ctx, p, action, sessionID, which, sessionID)
	if err == nil && ended == 0 {
		return ErrNotFound
	}

	return err
}

// EndOtherSessions ends every session of the person in this agency except the current one.
func (s *SessionStore) EndOtherSessions(ctx context.Context, p *Principal) error {
	_, err := s.endSessions(ctx, p, "core.auth.other_sessions_ended", p.SessionID, `AND id::text <> $4 AND NOT is_preview`, p.SessionID)

	return err
}

func (s *SessionStore) endSessions(ctx context.Context, p *Principal, action, auditedID, condition, id string) (ended int64, err error) {
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			UPDATE core.user_sessions SET revoked_at = $1
			WHERE tenant_id = $2 AND user_id = $3 AND revoked_at IS NULL `+condition, s.now(), p.TenantID, p.UserID, id)
		if err != nil {
			return err
		}
		if ended, err = result.RowsAffected(); err != nil || ended == 0 {
			return err
		}

		return AuditBy(ctx, tx, p, action, "session", auditedID, "")
	})
	if err != nil {
		return 0, fmt.Errorf("auth: end sessions: %w", err)
	}

	return ended, nil
}

// Audit records an action of a team member, or of the system when userID is empty.
func Audit(ctx context.Context, tx *sql.Tx, tenantID, userID, action, entityType, entityID, ip string) error {
	return auditAs(ctx, tx, sdk.ActorAgencyMember, tenantID, userID, action, entityType, entityID, ip)
}

// AuditBy is [Audit] for whoever is signed in, of the team or of a client.
func AuditBy(ctx context.Context, tx *sql.Tx, p *Principal, action, entityType, entityID, ip string) error {
	return auditAs(ctx, tx, p.author(), p.TenantID, p.UserID, action, entityType, entityID, ip)
}

// AuditGuest is [Audit] for who has no account, and came by a link.
func AuditGuest(ctx context.Context, tx *sql.Tx, tenantID, action, entityType, entityID, ip string) error {
	return audit(ctx, tx, sdk.ActorGuestToken, tenantID, "", action, entityType, entityID, ip, "{}")
}

func auditAs(ctx context.Context, tx *sql.Tx, as sdk.ActorType, tenantID, userID, action, entityType, entityID, ip string) error {
	return audit(ctx, tx, as, tenantID, userID, action, entityType, entityID, ip, "{}")
}

// author is who really acts: a preview is of someone of the team.
func (p *Principal) author() sdk.ActorType {
	if p.IsPreview || p.ActorType == "" {
		return sdk.ActorAgencyMember
	}

	return p.ActorType
}

// Change is a value before and after, in the audit trail.
type Change struct {
	From any `json:"from"`
	To   any `json:"to"`
}

// AuditChange also records what changed. The details must not hold secrets.
func AuditChange(ctx context.Context, tx *sql.Tx, p *Principal, action, entityType, entityID, ip string, details map[string]any) error {
	diff, err := json.Marshal(details)
	if err != nil {
		return err
	}

	return audit(ctx, tx, p.author(), p.TenantID, p.UserID, action, entityType, entityID, ip, string(diff))
}

func audit(ctx context.Context, tx *sql.Tx, as sdk.ActorType, tenantID, userID, action, entityType, entityID, ip, diff string) error {
	id, err := NewUUIDv7()
	if err != nil {
		return err
	}
	actor := "system"
	if userID != "" || as == sdk.ActorGuestToken {
		actor = string(as)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO core.audit_logs (id, tenant_id, actor_type, actor_user_id, action, entity_type, entity_id, ip_address, diff_redacted)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, NULLIF($7, '')::uuid, NULLIF($8, '')::inet, $9)`,
		id, tenantID, actor, userID, action, entityType, entityID, ip, diff)

	return err
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func cleanUserAgent(userAgent string) string {
	if len(userAgent) > maxUserAgentBytes {
		userAgent = userAgent[:maxUserAgentBytes]
	}

	return strings.ToValidUTF8(userAgent, "")
}
