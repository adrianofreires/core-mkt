package twofactor

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/vault"
)

const (
	// RecoveryCodes is how many recovery codes a person gets at a time.
	RecoveryCodes = 10
	// SetupWindow is how long after confirming their identity a person may finish the setup, which can
	// include installing an app.
	SetupWindow = 30 * time.Minute

	recoveryCodeBytes = 10
	// The vault ties what it encrypts to these names, so a key copied to another person does not open.
	namespace = "core.second_factor"
)

var (
	ErrWrongCode = errors.New("twofactor: wrong, expired, or already used code")
	ErrRequired  = errors.New("twofactor: the role requires a second factor")
	ErrNotSet    = errors.New("twofactor: the person has no second factor")
)

// Store keeps the second factors of people, one per agency.
type Store struct {
	db   *sql.DB
	keys *vault.KeyRing
	now  func() time.Time
}

// NewStore returns a store that encrypts with keys.
func NewStore(db *sql.DB, keys *vault.KeyRing) *Store {
	return &Store{db: db, keys: keys, now: func() time.Time { return time.Now().UTC() }}
}

// Verify accepts a code of the authenticator app or a recovery code, each only once. It lets the
// session in and counts as a recent confirmation of identity. It returns ErrWrongCode. The caller
// limits the attempts.
func (s *Store) Verify(ctx context.Context, p *auth.Principal, code, ip string) error {
	code = normalize(code)
	accepted := false
	err := rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		action, err := s.useCode(ctx, tx, p, code)
		if err != nil {
			return err
		}
		if action == "" {
			return auth.AuditBy(ctx, tx, p, "core.auth.second_factor_failed", "session", p.SessionID, ip)
		}
		if err := s.markSession(ctx, tx, p); err != nil {
			return err
		}
		accepted = true

		return auth.AuditBy(ctx, tx, p, action, "session", p.SessionID, ip)
	})
	if err != nil {
		return fmt.Errorf("twofactor: verify: %w", err)
	}
	if !accepted {
		return ErrWrongCode
	}

	return nil
}

// useCode spends the code and returns the action to audit, or "" when the code is wrong.
func (s *Store) useCode(ctx context.Context, tx *sql.Tx, p *auth.Principal, code string) (string, error) {
	var (
		sealed   vault.Envelope
		lastStep int64
	)
	// The lock makes a second use of the same code wait, and then fail.
	err := tx.QueryRowContext(ctx, `
		SELECT kek_id, wrapped_dek, ciphertext, last_step FROM core.user_second_factors
		WHERE tenant_id = $1 AND user_id = $2 FOR UPDATE`, p.TenantID, p.UserID).
		Scan(&sealed.KEKID, &sealed.WrappedDEK, &sealed.Ciphertext, &lastStep)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}

	secret, err := s.keys.Open(p.TenantID, namespace, p.UserID, sealed)
	if err != nil {
		return "", err
	}
	matched, ok, err := matchingStep(string(secret), code, s.now(), lastStep)
	if err != nil {
		return "", err
	}
	if ok {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.user_second_factors SET last_step = $3 WHERE tenant_id = $1 AND user_id = $2`, p.TenantID, p.UserID, matched)

		return "core.auth.second_factor_passed", err
	}

	result, err := tx.ExecContext(ctx, `
		DELETE FROM core.recovery_codes WHERE tenant_id = $1 AND user_id = $2 AND code_hash = $3`,
		p.TenantID, p.UserID, auth.HashToken(code))
	if err != nil {
		return "", err
	}
	if deleted, err := result.RowsAffected(); err != nil || deleted == 0 {
		return "", err
	}

	return "core.auth.recovery_code_used", nil
}

// Enable turns the second factor on, or replaces it, once the person proves that their app has the
// secret. It returns the recovery codes, which nobody can read again. The session must have confirmed
// the person's identity within SetupWindow, or it returns auth.ErrStepUpRequired. Replacing ends the
// person's other sessions in this agency.
func (s *Store) Enable(ctx context.Context, p *auth.Principal, secret, code, ip string) ([]string, error) {
	// Whoever knows only the password must not replace the second factor.
	if !p.HasRecentStepUp(s.now(), SetupWindow) || (p.HasSecondFactor && !p.PassedSecondFactor) {
		return nil, auth.ErrStepUpRequired
	}
	matched, ok, err := matchingStep(secret, normalize(code), s.now(), 0)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrWrongCode
	}
	sealed, err := s.keys.Seal(p.TenantID, namespace, p.UserID, []byte(secret))
	if err != nil {
		return nil, err
	}

	var codes []string
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		// The condition covers two simultaneous first setups: whoever is second did not know the first.
		result, err := tx.ExecContext(ctx, `
			INSERT INTO core.user_second_factors AS f (tenant_id, user_id, kek_id, wrapped_dek, ciphertext, last_step)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id, user_id)
			DO UPDATE SET kek_id = EXCLUDED.kek_id, wrapped_dek = EXCLUDED.wrapped_dek, ciphertext = EXCLUDED.ciphertext,
				last_step = EXCLUDED.last_step, created_at = NOW()
			WHERE $7`,
			p.TenantID, p.UserID, sealed.KEKID, sealed.WrappedDEK, sealed.Ciphertext, matched, p.HasSecondFactor)
		if err != nil {
			return err
		}
		if stored, err := result.RowsAffected(); err != nil || stored == 0 {
			return errors.Join(err, auth.ErrStepUpRequired)
		}
		if err := s.markSession(ctx, tx, p); err != nil {
			return err
		}
		action := "core.auth.second_factor_enabled"
		if p.HasSecondFactor {
			action = "core.auth.second_factor_replaced"
			if err := s.endOtherSessions(ctx, tx, p); err != nil {
				return err
			}
		}
		if codes, err = replaceRecoveryCodes(ctx, tx, p); err != nil {
			return err
		}

		return auth.AuditBy(ctx, tx, p, action, "user", p.UserID, ip)
	})
	if err != nil {
		return nil, fmt.Errorf("twofactor: enable: %w", err)
	}

	return codes, nil
}

// Disable turns the second factor off and ends the person's other sessions in this agency. The caller
// confirms the person's identity first. It returns ErrRequired when the role does not allow it.
func (s *Store) Disable(ctx context.Context, p *auth.Principal, ip string) error {
	if p.RequiresSecondFactor {
		return ErrRequired
	}

	return rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		if err := remove(ctx, tx, p.TenantID, p.UserID); err != nil {
			return err
		}
		if err := s.endOtherSessions(ctx, tx, p); err != nil {
			return err
		}

		return auth.AuditBy(ctx, tx, p, "core.auth.second_factor_disabled", "user", p.UserID, ip)
	})
}

// RenewRecoveryCodes replaces every recovery code of the person. The caller confirms the person's
// identity first.
func (s *Store) RenewRecoveryCodes(ctx context.Context, p *auth.Principal, ip string) (codes []string, err error) {
	if !p.HasSecondFactor {
		return nil, ErrNotSet
	}
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		if codes, err = replaceRecoveryCodes(ctx, tx, p); err != nil {
			return err
		}

		return auth.AuditBy(ctx, tx, p, "core.auth.recovery_codes_renewed", "user", p.UserID, ip)
	})
	if err != nil {
		return nil, fmt.Errorf("twofactor: renew the recovery codes: %w", err)
	}

	return codes, nil
}

// RecoveryCodesLeft counts the recovery codes that the person did not use.
func (s *Store) RecoveryCodesLeft(ctx context.Context, p *auth.Principal) (left int, err error) {
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			SELECT count(*) FROM core.recovery_codes WHERE tenant_id = $1 AND user_id = $2`, p.TenantID, p.UserID).Scan(&left)
	})
	if err != nil {
		return 0, fmt.Errorf("twofactor: count the recovery codes: %w", err)
	}

	return left, nil
}

// Reset removes the second factor of a team member who lost the app and the recovery codes, and ends
// their sessions in this agency. Only the operator of the server calls it: a colleague uses
// [Store.ResetMember]. It returns auth.ErrNotFound
// when no active member has the e-mail, or ErrNotSet.
func (s *Store) Reset(ctx context.Context, tenantID, email string) error {
	return rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		var userID string
		err := tx.QueryRowContext(ctx, `
			SELECT u.id::text FROM core.users u JOIN core.memberships m ON m.user_id = u.id
			WHERE LOWER(u.email) = LOWER(TRIM($1)) AND u.deleted_at IS NULL
			  AND m.tenant_id = $2 AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL`,
			email, tenantID).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrNotFound
		}
		if err != nil {
			return err
		}

		return s.reset(ctx, tx, tenantID, userID, "", "")
	})
}

// ResetMember removes the second factor of a colleague who lost it, and ends their sessions. The
// caller checks that p manages the team, and confirms p's identity. Besides ErrNotSet, it returns the
// errors of [auth.SessionStore.ChangeMember].
func (s *Store) ResetMember(ctx context.Context, p *auth.Principal, membershipID, ip string) error {
	return auth.NewSessionStore(s.db).ChangeMember(ctx, p, membershipID, func(ctx context.Context, tx *sql.Tx, m *auth.Member) error {
		return s.reset(ctx, tx, p.TenantID, m.UserID, p.UserID, ip)
	})
}

// ResetContact is [Store.ResetMember] for a contact of a client. The caller has checked, in this transaction of the
// system, that p decides about the access of this person.
func (s *Store) ResetContact(ctx context.Context, tx *sql.Tx, p *auth.Principal, userID, ip string) error {
	return s.reset(ctx, tx, p.TenantID, userID, p.UserID, ip)
}

func (s *Store) reset(ctx context.Context, tx *sql.Tx, tenantID, userID, resetBy, ip string) error {
	if err := remove(ctx, tx, tenantID, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.user_sessions SET revoked_at = $1 WHERE tenant_id = $2 AND user_id = $3 AND revoked_at IS NULL`,
		s.now(), tenantID, userID); err != nil {
		return err
	}

	return auth.Audit(ctx, tx, tenantID, resetBy, "core.auth.second_factor_reset", "user", userID, ip)
}

// markSession records that the person behind the session has just proved who they are.
func (s *Store) markSession(ctx context.Context, tx *sql.Tx, p *auth.Principal) error {
	result, err := tx.ExecContext(ctx, `
		UPDATE core.user_sessions SET second_factor_at = $1, step_up_verified_at = $1
		WHERE tenant_id = $2 AND id = $3 AND user_id = $4 AND revoked_at IS NULL AND NOT is_preview`,
		s.now(), p.TenantID, p.SessionID, p.UserID)
	if err != nil {
		return err
	}
	if marked, err := result.RowsAffected(); err != nil || marked == 0 {
		return errors.Join(err, auth.ErrSessionRevoked)
	}

	return nil
}

func (s *Store) endOtherSessions(ctx context.Context, tx *sql.Tx, p *auth.Principal) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE core.user_sessions SET revoked_at = $1
		WHERE tenant_id = $2 AND user_id = $3 AND id <> $4 AND revoked_at IS NULL`, s.now(), p.TenantID, p.UserID, p.SessionID)

	return err
}

// remove deletes the second factor, and the recovery codes with it.
func remove(ctx context.Context, tx *sql.Tx, tenantID, userID string) error {
	result, err := tx.ExecContext(ctx, `DELETE FROM core.user_second_factors WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID)
	if err != nil {
		return err
	}
	if removed, err := result.RowsAffected(); err != nil || removed == 0 {
		return errors.Join(err, ErrNotSet)
	}

	return nil
}

func replaceRecoveryCodes(ctx context.Context, tx *sql.Tx, p *auth.Principal) ([]string, error) {
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM core.recovery_codes WHERE tenant_id = $1 AND user_id = $2`, p.TenantID, p.UserID); err != nil {
		return nil, err
	}
	codes := make([]string, RecoveryCodes)
	for i := range codes {
		random := make([]byte, recoveryCodeBytes)
		_, _ = rand.Read(random) // Never fails.
		code := secretEncoding.EncodeToString(random)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.recovery_codes (tenant_id, user_id, code_hash) VALUES ($1, $2, $3)`,
			p.TenantID, p.UserID, auth.HashToken(code)); err != nil {
			return nil, err
		}
		codes[i] = code[:4] + "-" + code[4:8] + "-" + code[8:12] + "-" + code[12:]
	}

	return codes, nil
}

// normalize forgives how people type codes.
func normalize(code string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(code))
}
