package vault

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Rewrap moves a secret to the primary master key. Only the key of the secret is encrypted again: the
// text stays as it is, byte for byte, so nothing that goes wrong here can lose it. It proves that the old
// envelope opens before, and that the new one opens after.
func (kr *KeyRing) Rewrap(tenantID, namespace, secretKey string, env Envelope) (Envelope, error) {
	if kr == nil {
		return Envelope{}, ErrInvalidKeyRing
	}
	old, ok := kr.keys[env.KEKID]
	if !ok {
		return Envelope{}, ErrUnknownKEK
	}
	dek, err := gcmOpen(old, env.WrappedDEK, BuildDEKAAD(tenantID, namespace, secretKey, env.KEKID))
	if err != nil || len(dek) != AES256KeySize {
		return Envelope{}, ErrDecryptFailed
	}
	defer clear(dek)

	plaintext, err := gcmOpen(dek, env.Ciphertext, BuildSecretAAD(tenantID, namespace, secretKey))
	clear(plaintext)
	if err != nil {
		return Envelope{}, ErrDecryptFailed
	}

	wrapped, err := gcmSeal(kr.keys[kr.primaryKeyID], dek, BuildDEKAAD(tenantID, namespace, secretKey, kr.primaryKeyID))
	if err != nil {
		return Envelope{}, fmt.Errorf("vault: wrap DEK: %w", err)
	}
	next := Envelope{KEKID: kr.primaryKeyID, WrappedDEK: wrapped, Ciphertext: env.Ciphertext}

	plaintext, err = kr.Open(tenantID, namespace, secretKey, next)
	clear(plaintext)
	if err != nil {
		return Envelope{}, err
	}

	return next, nil
}

// place is one table with encrypted secrets. internal/core/accesses and internal/core/twofactor name
// theirs in the same way, and so does check_vault_keys of both deploy scripts.
type place struct {
	table string
	// SQL for the namespace and the key that the secret is tied to. The key also names the row.
	namespace, key string
	// Extra columns of the UPDATE.
	also string
	// Only who sees the whole agency writes core.tenant_secrets: the system only reads it.
	asMember bool
}

var places = []place{
	{table: "core.client_access_secrets", namespace: "'core.client_access'", key: "access_id::text || '.' || slot"},
	{table: "core.user_second_factors", namespace: "'core.second_factor'", key: "user_id::text"},
	{
		table: "core.tenant_secrets", namespace: "namespace", key: "namespace || '/' || secret_key",
		also: ", key_version = key_version + 1, rotated_at = NOW(), updated_at = NOW()", asMember: true,
	},
}

// Rotated counts what [Rotate] did.
type Rotated struct {
	// Moved went to the primary key now. Failed stayed where they were, because no key of the ring opens them.
	Moved, Failed int
}

// Rotate moves every secret of the agencies to the primary master key, a few at a time. Each batch is one
// transaction, and a secret changes in a single UPDATE that keeps its text, so the work can stop at any
// moment and start again: what was moved stays moved, and the rest still opens with the old key. step runs
// after each batch, and an error from it stops the work.
//
// A secret that no key opens stays as it is and is counted: the old key must not leave while one exists.
func Rotate(ctx context.Context, db *sql.DB, ring *KeyRing, tenants []string, batch int, step func(Rotated) error) (Rotated, error) {
	var done Rotated
	if ring == nil {
		return done, ErrInvalidKeyRing
	}
	if batch < 1 {
		batch = 200
	}

	for _, tenant := range tenants {
		for _, p := range places {
			after := ""
			for {
				var (
					moved, failed int
					last          string
				)
				err := p.tx(ctx, db, tenant, func(ctx context.Context, tx *sql.Tx) error {
					var err error
					moved, failed, last, err = p.batch(ctx, tx, ring, tenant, after, batch)

					return err
				})
				if err != nil {
					return done, fmt.Errorf("vault: rotate %s: %w", p.table, err)
				}
				done.Moved += moved
				done.Failed += failed
				if last == "" {
					break
				}
				after = last
				if step != nil {
					if err := step(done); err != nil {
						return done, err
					}
				}
			}
		}
	}

	return done, nil
}

func (p place) tx(ctx context.Context, db *sql.DB, tenant string, fn rls.TxFunc) error {
	if !p.asMember {
		return rls.WithSystemTx(ctx, db, tenant, nil, fn)
	}
	as := sdk.TenantContext{TenantID: tenant, ActorType: sdk.ActorAgencyMember, DataScope: sdk.DataScopeAll}

	return rls.WithTenantTx(sdk.WithTenantContext(ctx, as), db, nil, fn)
}

// batch moves the next secrets after a key, and returns the last key that it read, or "" at the end.
func (p place) batch(ctx context.Context, tx *sql.Tx, ring *KeyRing, tenant, after string, size int) (moved, failed int, last string, err error) {
	type row struct {
		namespace, key string
		sealed         Envelope
	}
	// The lock makes whoever saves the same secret now wait for the end of the batch.
	rows, err := tx.QueryContext(ctx, `
		SELECT `+p.namespace+`, `+p.key+`, kek_id, wrapped_dek, ciphertext FROM `+p.table+`
		WHERE tenant_id = $1 AND kek_id <> $2 AND (`+p.key+`) > $3
		ORDER BY 2 LIMIT $4 FOR UPDATE`, tenant, ring.PrimaryKeyID(), after, size)
	found, err := sdk.Collect(rows, err, func(rows sdk.Scanner, r *row) error {
		return rows.Scan(&r.namespace, &r.key, &r.sealed.KEKID, &r.sealed.WrappedDEK, &r.sealed.Ciphertext)
	})
	if err != nil {
		return 0, 0, "", err
	}

	for _, r := range found {
		last = r.key
		secretKey := r.key
		if p.asMember {
			secretKey = r.key[len(r.namespace)+1:]
		}
		next, err := ring.Rewrap(tenant, r.namespace, secretKey, r.sealed)
		if errors.Is(err, ErrUnknownKEK) || errors.Is(err, ErrDecryptFailed) {
			failed++
			continue
		}
		if err != nil {
			return 0, 0, "", err
		}
		// The text is not in the SET, and the old envelope is in the WHERE: nothing else can have changed.
		result, err := tx.ExecContext(ctx, `
			UPDATE `+p.table+` SET kek_id = $1, wrapped_dek = $2`+p.also+`
			WHERE tenant_id = $3 AND (`+p.key+`) = $4 AND kek_id = $5 AND wrapped_dek = $6 AND ciphertext = $7`,
			next.KEKID, next.WrappedDEK, tenant, r.key, r.sealed.KEKID, r.sealed.WrappedDEK, r.sealed.Ciphertext)
		if err != nil {
			return 0, 0, "", err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return 0, 0, "", errors.Join(err, fmt.Errorf("a secret changed while it was locked (%d rows)", n))
		}
		moved++
	}

	return moved, failed, last, nil
}
