package vault

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// PermissionSecretsManage is the dangerous agency permission required to write/delete/rotate secrets.
	PermissionSecretsManage = "core.secrets.manage"

	// DefaultStepUpWindow is the default Step-Up Auth recency window for secret mutations (ADR-07 / EM-30).
	DefaultStepUpWindow = 15 * time.Minute
)

var validIdentRe = regexp.MustCompile(`^[a-z][a-z0-9_.-]{1,63}$`)

// SecretMetadata is the write-only metadata DTO safe to return to agency settings UIs.
// It intentionally contains zero plaintext and zero ciphertext fields (ADR-07).
type SecretMetadata struct {
	ID         string
	TenantID   string
	Namespace  string
	SecretKey  string
	KEKID      string
	KeyVersion int
	Configured bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
	RotatedAt  *time.Time
}

// SecretValue wraps decrypted plaintext for internal Core/runtime use only.
// String() and GoString() always return "[REDACTED]" to prevent accidental log leaks.
type SecretValue struct {
	raw []byte
}

// Bytes returns a defensive copy of the secret plaintext.
func (sv *SecretValue) Bytes() []byte {
	if sv == nil || len(sv.raw) == 0 {
		return nil
	}
	out := make([]byte, len(sv.raw))
	copy(out, sv.raw)
	return out
}

// String always returns "[REDACTED]" so fmt/slog never prints raw secret material.
func (sv *SecretValue) String() string {
	return "[REDACTED]"
}

// GoString always returns "vault.SecretValue([REDACTED])".
func (sv *SecretValue) GoString() string {
	return "vault.SecretValue([REDACTED])"
}

// Zero wipes the underlying byte buffer in memory once the caller finishes using the secret.
func (sv *SecretValue) Zero() {
	if sv != nil && len(sv.raw) > 0 {
		clear(sv.raw)
		sv.raw = nil
	}
}

// WriteOptions controls Step-Up Auth and audit metadata when mutating tenant secrets.
type WriteOptions struct {
	RequireStepUp bool
	StepUpMaxAge  time.Duration
	IPAddress     string
	RequestID     string
}

// Store manages per-tenant AEAD-encrypted secrets in core.tenant_secrets via Forced RLS.
type Store struct {
	db   *sql.DB
	ring *KeyRing
	now  func() time.Time
}

// NewStore creates a Secrets Vault store backed by PostgreSQL and a Master KEK KeyRing.
func NewStore(db *sql.DB, ring *KeyRing) *Store {
	return &Store{
		db:   db,
		ring: ring,
		now:  func() time.Time { return time.Now().UTC() },
	}
}

// Put encrypts plaintext using envelope encryption and upserts it into core.tenant_secrets.
// Returns write-only SecretMetadata and records a redacted audit log entry.
func (s *Store) Put(ctx context.Context, actor *auth.Principal, namespace, secretKey string, plaintext []byte, opts WriteOptions) (*SecretMetadata, error) {
	if err := s.validateDependencies(); err != nil {
		return nil, err
	}
	if err := s.authorizeMutation(actor, opts); err != nil {
		return nil, err
	}
	if err := validateIdentifiers(namespace, secretKey); err != nil {
		return nil, err
	}
	if len(plaintext) == 0 {
		return nil, errors.New("vault: secret plaintext cannot be empty")
	}

	env, err := s.ring.Seal(actor.TenantID, namespace, secretKey, plaintext)
	if err != nil {
		return nil, err
	}

	secretID, err := auth.NewUUIDv7()
	if err != nil {
		return nil, err
	}
	auditID, err := auth.NewUUIDv7()
	if err != nil {
		return nil, err
	}

	now := s.now()
	var meta SecretMetadata
	var rotatedAt sql.NullTime

	txCtx := sdk.WithTenantContext(ctx, actor.ToTenantContext())
	err = rls.WithTenantTx(txCtx, s.db, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(innerCtx, `
			INSERT INTO core.tenant_secrets (
				id, tenant_id, namespace, secret_key,
				kek_id, key_version, wrapped_dek, ciphertext,
				created_at, updated_at, created_by, updated_by
			) VALUES (
				$1, $2, $3, $4,
				$5, 1, $6, $7,
				$8, $8, $9, $9
			)
			ON CONFLICT (tenant_id, namespace, secret_key) DO UPDATE SET
				kek_id = EXCLUDED.kek_id,
				key_version = core.tenant_secrets.key_version + 1,
				wrapped_dek = EXCLUDED.wrapped_dek,
				ciphertext = EXCLUDED.ciphertext,
				updated_at = EXCLUDED.updated_at,
				rotated_at = EXCLUDED.updated_at,
				updated_by = EXCLUDED.updated_by
			RETURNING id::text, tenant_id::text, namespace, secret_key, kek_id, key_version, created_at, updated_at, rotated_at
		`,
			secretID, actor.TenantID, namespace, secretKey,
			env.KEKID, env.WrappedDEK, env.Ciphertext,
			now, actor.UserID,
		)
		if scanErr := row.Scan(
			&meta.ID, &meta.TenantID, &meta.Namespace, &meta.SecretKey,
			&meta.KEKID, &meta.KeyVersion, &meta.CreatedAt, &meta.UpdatedAt, &rotatedAt,
		); scanErr != nil {
			return fmt.Errorf("vault: upsert tenant_secrets: %w", scanErr)
		}

		// Audit entry stores ONLY namespace/key/version — never plaintext or ciphertext.
		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.audit_logs (
				id, tenant_id, actor_type, actor_user_id,
				is_preview, action, module_id, entity_type, entity_id,
				request_id, ip_address, diff_redacted
			) VALUES (
				$1, $2, 'agency_member', $3,
				FALSE, 'vault.secret.written', 'core', 'tenant_secret', $4,
				NULLIF($5, ''), NULLIF($6, '')::inet,
				jsonb_build_object('namespace', $7::text, 'secret_key', $8::text, 'key_version', $9::int)
			)
		`, auditID, actor.TenantID, actor.UserID, meta.ID, opts.RequestID, opts.IPAddress, namespace, secretKey, meta.KeyVersion); err != nil {
			return fmt.Errorf("vault: insert secret audit log: %w", err)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	meta.Configured = true
	if rotatedAt.Valid {
		t := rotatedAt.Time
		meta.RotatedAt = &t
	}
	return &meta, nil
}

// ListMetadata returns write-only secret metadata for an agency actor (optionally filtered by namespace).
// Plaintext and ciphertext columns are never selected.
func (s *Store) ListMetadata(ctx context.Context, actor *auth.Principal, namespace string) ([]SecretMetadata, error) {
	if err := s.validateDependencies(); err != nil {
		return nil, err
	}
	if actor == nil || actor.ActorType != sdk.ActorAgencyMember || !actor.HasPermission(PermissionSecretsManage) {
		return nil, auth.ErrForbidden
	}

	txCtx := sdk.WithTenantContext(ctx, actor.ToTenantContext())
	var out []SecretMetadata

	err := rls.WithTenantTx(txCtx, s.db, &sql.TxOptions{ReadOnly: true}, func(innerCtx context.Context, tx *sql.Tx) error {
		var (
			rows *sql.Rows
			qErr error
		)
		if strings.TrimSpace(namespace) != "" {
			rows, qErr = tx.QueryContext(innerCtx, `
				SELECT id::text, tenant_id::text, namespace, secret_key, kek_id, key_version, created_at, updated_at, rotated_at
				FROM core.tenant_secrets
				WHERE tenant_id = $1 AND namespace = $2
				ORDER BY namespace, secret_key
			`, actor.TenantID, namespace)
		} else {
			rows, qErr = tx.QueryContext(innerCtx, `
				SELECT id::text, tenant_id::text, namespace, secret_key, kek_id, key_version, created_at, updated_at, rotated_at
				FROM core.tenant_secrets
				WHERE tenant_id = $1
				ORDER BY namespace, secret_key
			`, actor.TenantID)
		}
		if qErr != nil {
			return fmt.Errorf("vault: list metadata: %w", qErr)
		}
		defer rows.Close()

		for rows.Next() {
			var m SecretMetadata
			var rot sql.NullTime
			if err := rows.Scan(
				&m.ID, &m.TenantID, &m.Namespace, &m.SecretKey,
				&m.KEKID, &m.KeyVersion, &m.CreatedAt, &m.UpdatedAt, &rot,
			); err != nil {
				return fmt.Errorf("vault: scan metadata: %w", err)
			}
			m.Configured = true
			if rot.Valid {
				t := rot.Time
				m.RotatedAt = &t
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetForRuntime decrypts a secret strictly for internal Core/module server-side runtime execution
// (e.g. outbound SMTP, payment gateway API calls). Never expose this value on HTTP responses.
func (s *Store) GetForRuntime(ctx context.Context, tenantID, namespace, secretKey string) (*SecretValue, error) {
	if err := s.validateDependencies(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(tenantID) == "" {
		return nil, ErrInvalidIdentifier
	}
	if err := validateIdentifiers(namespace, secretKey); err != nil {
		return nil, err
	}

	var env Envelope
	var found bool

	err := rls.WithSystemTx(ctx, s.db, tenantID, &sql.TxOptions{ReadOnly: true}, func(innerCtx context.Context, tx *sql.Tx) error {
		scanErr := tx.QueryRowContext(innerCtx, `
			SELECT kek_id, wrapped_dek, ciphertext
			FROM core.tenant_secrets
			WHERE tenant_id = $1 AND namespace = $2 AND secret_key = $3
			LIMIT 1
		`, tenantID, namespace, secretKey).Scan(&env.KEKID, &env.WrappedDEK, &env.Ciphertext)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return nil
		}
		if scanErr != nil {
			return fmt.Errorf("vault: query secret: %w", scanErr)
		}
		found = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrSecretNotFound
	}

	plaintext, err := s.ring.Open(tenantID, namespace, secretKey, env)
	if err != nil {
		return nil, err
	}
	return &SecretValue{raw: plaintext}, nil
}

// Own returns a secret that the Core has for itself, and makes it the first time. Two servers may get here at once, and
// both return the one that stayed. The policies of the database say which namespaces it may write.
func (s *Store) Own(ctx context.Context, tenantID, namespace, secretKey string, make func() ([]byte, error)) (*SecretValue, error) {
	found, err := s.GetForRuntime(ctx, tenantID, namespace, secretKey)
	if !errors.Is(err, ErrSecretNotFound) {
		return found, err
	}
	plaintext, err := make()
	if err != nil {
		return nil, err
	}
	env, err := s.ring.Seal(tenantID, namespace, secretKey, plaintext)
	if err != nil {
		return nil, err
	}
	if err := rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.tenant_secrets (id, tenant_id, namespace, secret_key, kek_id, wrapped_dek, ciphertext)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (tenant_id, namespace, secret_key) DO NOTHING`,
			sdk.NewID(), tenantID, namespace, secretKey, env.KEKID, env.WrappedDEK, env.Ciphertext)

		return err
	}); err != nil {
		return nil, fmt.Errorf("vault: keep a secret of the Core: %w", err)
	}

	return s.GetForRuntime(ctx, tenantID, namespace, secretKey)
}

// Delete removes a secret from core.tenant_secrets and writes a redacted audit log entry.
func (s *Store) Delete(ctx context.Context, actor *auth.Principal, namespace, secretKey string, opts WriteOptions) error {
	if err := s.validateDependencies(); err != nil {
		return err
	}
	if err := s.authorizeMutation(actor, opts); err != nil {
		return err
	}
	if err := validateIdentifiers(namespace, secretKey); err != nil {
		return err
	}

	auditID, err := auth.NewUUIDv7()
	if err != nil {
		return err
	}

	txCtx := sdk.WithTenantContext(ctx, actor.ToTenantContext())
	return rls.WithTenantTx(txCtx, s.db, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		var deletedID string
		scanErr := tx.QueryRowContext(innerCtx, `
			DELETE FROM core.tenant_secrets
			WHERE tenant_id = $1 AND namespace = $2 AND secret_key = $3
			RETURNING id::text
		`, actor.TenantID, namespace, secretKey).Scan(&deletedID)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrSecretNotFound
		}
		if scanErr != nil {
			return fmt.Errorf("vault: delete secret: %w", scanErr)
		}

		if _, err := tx.ExecContext(innerCtx, `
			INSERT INTO core.audit_logs (
				id, tenant_id, actor_type, actor_user_id,
				is_preview, action, module_id, entity_type, entity_id,
				request_id, ip_address, diff_redacted
			) VALUES (
				$1, $2, 'agency_member', $3,
				FALSE, 'vault.secret.deleted', 'core', 'tenant_secret', $4,
				NULLIF($5, ''), NULLIF($6, '')::inet,
				jsonb_build_object('namespace', $7::text, 'secret_key', $8::text)
			)
		`, auditID, actor.TenantID, actor.UserID, deletedID, opts.RequestID, opts.IPAddress, namespace, secretKey); err != nil {
			return fmt.Errorf("vault: insert delete audit log: %w", err)
		}
		return nil
	})
}

// RotateTenantKEK re-encrypts every secret belonging to actor.TenantID whose kek_id differs
// from the KeyRing's current PrimaryKeyID, generating fresh DEKs and nonces (ADR-07).
func (s *Store) RotateTenantKEK(ctx context.Context, actor *auth.Principal, opts WriteOptions) (int, error) {
	if err := s.validateDependencies(); err != nil {
		return 0, err
	}
	if err := s.authorizeMutation(actor, opts); err != nil {
		return 0, err
	}

	auditID, err := auth.NewUUIDv7()
	if err != nil {
		return 0, err
	}

	type secretRow struct {
		id         string
		namespace  string
		secretKey  string
		kekID      string
		wrappedDEK []byte
		ciphertext []byte
	}

	targetKEK := s.ring.PrimaryKeyID()
	now := s.now()
	rotated := 0

	txCtx := sdk.WithTenantContext(ctx, actor.ToTenantContext())
	err = rls.WithTenantTx(txCtx, s.db, nil, func(innerCtx context.Context, tx *sql.Tx) error {
		rows, qErr := tx.QueryContext(innerCtx, `
			SELECT id::text, namespace, secret_key, kek_id, wrapped_dek, ciphertext
			FROM core.tenant_secrets
			WHERE tenant_id = $1 AND kek_id <> $2
			FOR UPDATE
		`, actor.TenantID, targetKEK)
		if qErr != nil {
			return fmt.Errorf("vault: select secrets for rotation: %w", qErr)
		}

		var pending []secretRow
		for rows.Next() {
			var r secretRow
			if err := rows.Scan(&r.id, &r.namespace, &r.secretKey, &r.kekID, &r.wrappedDEK, &r.ciphertext); err != nil {
				rows.Close()
				return fmt.Errorf("vault: scan rotation row: %w", err)
			}
			pending = append(pending, r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for _, r := range pending {
			plaintext, decErr := s.ring.Open(actor.TenantID, r.namespace, r.secretKey, Envelope{
				KEKID:      r.kekID,
				WrappedDEK: r.wrappedDEK,
				Ciphertext: r.ciphertext,
			})
			if decErr != nil {
				return fmt.Errorf("vault: open secret %s/%s during rotation: %w", r.namespace, r.secretKey, decErr)
			}

			newEnv, sealErr := s.ring.Seal(actor.TenantID, r.namespace, r.secretKey, plaintext)
			clear(plaintext)
			if sealErr != nil {
				return fmt.Errorf("vault: reseal secret %s/%s: %w", r.namespace, r.secretKey, sealErr)
			}

			if _, err := tx.ExecContext(innerCtx, `
				UPDATE core.tenant_secrets
				SET kek_id = $1,
				    key_version = key_version + 1,
				    wrapped_dek = $2,
				    ciphertext = $3,
				    updated_at = $4,
				    rotated_at = $4,
				    updated_by = $5
				WHERE tenant_id = $6 AND id = $7
			`, newEnv.KEKID, newEnv.WrappedDEK, newEnv.Ciphertext, now, actor.UserID, actor.TenantID, r.id); err != nil {
				return fmt.Errorf("vault: update rotated secret: %w", err)
			}
			rotated++
		}

		if rotated > 0 {
			if _, err := tx.ExecContext(innerCtx, `
				INSERT INTO core.audit_logs (
					id, tenant_id, actor_type, actor_user_id,
					is_preview, action, module_id, entity_type,
					request_id, ip_address, diff_redacted
				) VALUES (
					$1, $2, 'agency_member', $3,
					FALSE, 'vault.kek.rotated', 'core', 'tenant_secret',
					NULLIF($4, ''), NULLIF($5, '')::inet,
					jsonb_build_object('target_kek_id', $6::text, 'rotated_count', $7::int)
				)
			`, auditID, actor.TenantID, actor.UserID, opts.RequestID, opts.IPAddress, targetKEK, rotated); err != nil {
				return fmt.Errorf("vault: insert rotation audit log: %w", err)
			}
		}

		return nil
	})
	return rotated, err
}

func (s *Store) validateDependencies() error {
	if s == nil || s.db == nil || s.ring == nil {
		return errors.New("vault: store requires non-nil db and key ring")
	}
	return nil
}

func (s *Store) authorizeMutation(actor *auth.Principal, opts WriteOptions) error {
	if actor == nil || actor.ActorType != sdk.ActorAgencyMember {
		return auth.ErrForbidden
	}
	if actor.IsPreview {
		return auth.ErrPreviewReadOnly
	}
	if !actor.HasPermission(PermissionSecretsManage) {
		return auth.ErrForbidden
	}
	if opts.RequireStepUp {
		window := opts.StepUpMaxAge
		if window <= 0 {
			window = DefaultStepUpWindow
		}
		if !actor.HasRecentStepUp(s.now(), window) {
			return auth.ErrStepUpRequired
		}
	}
	return nil
}

func validateIdentifiers(namespace, secretKey string) error {
	if !validIdentRe.MatchString(namespace) || !validIdentRe.MatchString(secretKey) {
		return ErrInvalidIdentifier
	}
	return nil
}
