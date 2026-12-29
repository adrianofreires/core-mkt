package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// PasswordResetTTL is how long a link to choose a new password works.
	PasswordResetTTL = time.Hour
	// MinPasswordCharacters applies to passwords that people choose.
	MinPasswordCharacters = 12
)

// PasswordReset is what the e-mail with the link needs.
type PasswordReset struct {
	Token  string
	Email  string
	Name   string
	Locale string
	Agency string
}

// IssuePasswordReset creates the link that lets someone of the team, or a contact of a client, choose a new password for this agency.
// It replaces an earlier link. It returns ErrNotFound when no active member has the e-mail, which the
// caller must not reveal.
func (s *SessionStore) IssuePasswordReset(ctx context.Context, tenantID, email string, as sdk.ActorType) (*PasswordReset, error) {
	token, hash, err := GenerateOpaqueToken(32)
	if err != nil {
		return nil, err
	}
	reset := PasswordReset{Token: token}

	err = rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		var userID string
		err := tx.QueryRowContext(ctx, `
			SELECT u.id::text, u.email, u.full_name, u.preferred_locale, t.display_name
			FROM core.users u
			JOIN core.memberships m ON m.user_id = u.id
			JOIN core.tenants t ON t.id = m.tenant_id`+among(as)+`
			WHERE LOWER(u.email) = $1 AND u.status = 'active' AND u.deleted_at IS NULL
			  AND m.tenant_id = $2 AND m.actor_type = $3 AND m.status = 'active' AND m.deleted_at IS NULL
			LIMIT 1`,
			normalizeEmail(email), tenantID, as).Scan(&userID, &reset.Email, &reset.Name, &reset.Locale, &reset.Agency)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.password_resets (tenant_id, user_id, token_hash, expires_at) VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, user_id)
			DO UPDATE SET token_hash = EXCLUDED.token_hash, expires_at = EXCLUDED.expires_at, created_at = NOW()`,
			tenantID, userID, hash, s.now().Add(PasswordResetTTL)); err != nil {
			return err
		}

		return Audit(ctx, tx, tenantID, "", "core.auth.password_reset_requested", "user", userID, "")
	})
	if errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("auth: issue a password reset: %w", err)
	}

	return &reset, nil
}

const findPasswordReset = `
	SELECT r.user_id::text
	FROM core.password_resets r
	JOIN core.users u ON u.id = r.user_id
	JOIN core.memberships m ON m.tenant_id = r.tenant_id AND m.user_id = r.user_id
	WHERE r.tenant_id = $1 AND r.token_hash = $2 AND r.expires_at > $3
	  AND u.status = 'active' AND u.deleted_at IS NULL
	  AND m.actor_type = $4 AND m.status = 'active' AND m.deleted_at IS NULL`

// CheckPasswordReset returns ErrLinkInvalid unless the link still works.
func (s *SessionStore) CheckPasswordReset(ctx context.Context, tenantID, token string, as sdk.ActorType) error {
	return rls.WithSystemTx(ctx, s.db, tenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		_, err := s.passwordResetUser(ctx, tx, findPasswordReset, tenantID, token, as)

		return err
	})
}

// ResetPassword uses up the link: it sets the password for this agency and ends the person's sessions
// there. Only one of two simultaneous uses succeeds. It returns ErrLinkInvalid for a link that no
// longer works.
func (s *SessionStore) ResetPassword(ctx context.Context, tenantID, token, password, ip string, as sdk.ActorType) error {
	// Before the expensive hash, which nobody without a link may ask for.
	if err := s.CheckPasswordReset(ctx, tenantID, token, as); err != nil {
		return err
	}
	hash, err := NewPasswordHasher(0).Hash(password)
	if err != nil {
		return err
	}

	return rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		userID, err := s.passwordResetUser(ctx, tx, findPasswordReset+` FOR UPDATE OF r`, tenantID, token, as)
		if err != nil {
			return err
		}
		if err := s.replacePassword(ctx, tx, tenantID, userID, hash); err != nil {
			return err
		}
		if err := confirmEmail(ctx, tx, userID); err != nil {
			return err
		}

		return auditAs(ctx, tx, as, tenantID, userID, "core.auth.password_reset", "user", userID, ip)
	})
}

func (s *SessionStore) passwordResetUser(ctx context.Context, tx *sql.Tx, query, tenantID, token string, as sdk.ActorType) (userID string, err error) {
	err = tx.QueryRowContext(ctx, query, tenantID, HashToken(token), s.now(), as).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrLinkInvalid
	}

	return userID, err
}

// confirmEmail records that the person read a message sent to their address.
func confirmEmail(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE core.users SET email_verified_at = NOW(), updated_at = NOW() WHERE id = $1 AND email_verified_at IS NULL`, userID)

	return err
}
