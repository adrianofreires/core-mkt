package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// AES256KeySize is the mandatory 256-bit key length for Master KEKs and per-secret DEKs.
	AES256KeySize = 32
	gcmNonceSize  = 12
)

var (
	ErrInvalidKeyRing    = errors.New("vault: invalid master key ring")
	ErrUnknownKEK        = errors.New("vault: unknown master key id")
	ErrDecryptFailed     = errors.New("vault: envelope decryption or AAD authentication failed")
	ErrInvalidIdentifier = errors.New("vault: invalid secret namespace or key")
	ErrSecretNotFound    = errors.New("vault: secret not found")
)

// Envelope holds the AES-256-GCM wrapped per-secret DEK and the AES-256-GCM encrypted payload.
type Envelope struct {
	KEKID      string
	WrappedDEK []byte
	Ciphertext []byte
}

// KeyRing stores one or more 256-bit Master KEKs enabling zero-downtime key rotation (ADR-07).
type KeyRing struct {
	primaryKeyID string
	keys         map[string][]byte
}

// NewKeyRing validates and clones a set of 32-byte AES-256 Master KEKs.
func NewKeyRing(primaryKeyID string, keys map[string][]byte) (*KeyRing, error) {
	primaryKeyID = strings.TrimSpace(primaryKeyID)
	if primaryKeyID == "" || len(keys) == 0 {
		return nil, ErrInvalidKeyRing
	}

	cloned := make(map[string][]byte, len(keys))
	for id, raw := range keys {
		cleanID := strings.TrimSpace(id)
		if cleanID == "" || len(raw) != AES256KeySize {
			return nil, fmt.Errorf("%w: key %q must be %d bytes", ErrInvalidKeyRing, id, AES256KeySize)
		}
		buf := make([]byte, AES256KeySize)
		copy(buf, raw)
		cloned[cleanID] = buf
	}

	if _, ok := cloned[primaryKeyID]; !ok {
		return nil, fmt.Errorf("%w: primary key %q missing", ErrInvalidKeyRing, primaryKeyID)
	}

	return &KeyRing{
		primaryKeyID: primaryKeyID,
		keys:         cloned,
	}, nil
}

// ParseKeyRing parses an environment string formatted as "v2:<base64>,v1:<base64>".
// The first entry is used as the active primary KEK unless primaryOverride is non-empty.
func ParseKeyRing(spec, primaryOverride string) (*KeyRing, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, ErrInvalidKeyRing
	}

	entries := strings.Split(spec, ",")
	keys := make(map[string][]byte, len(entries))
	firstID := ""

	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, b64, ok := strings.Cut(entry, ":")
		if !ok {
			return nil, ErrInvalidKeyRing
		}
		id = strings.TrimSpace(id)
		b64 = strings.TrimSpace(b64)
		raw, err := decodeBase64Key(b64)
		if err != nil {
			return nil, fmt.Errorf("%w: decode %q: %v", ErrInvalidKeyRing, id, err)
		}
		if firstID == "" {
			firstID = id
		}
		keys[id] = raw
	}

	primary := strings.TrimSpace(primaryOverride)
	if primary == "" {
		primary = firstID
	}
	return NewKeyRing(primary, keys)
}

func decodeBase64Key(s string) ([]byte, error) {
	if raw, err := base64.StdEncoding.DecodeString(s); err == nil {
		return raw, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

// PrimaryKeyID returns the identifier of the active KEK used for new writes and rotations.
func (kr *KeyRing) PrimaryKeyID() string {
	if kr == nil {
		return ""
	}
	return kr.primaryKeyID
}

// BuildSecretAAD constructs a length-prefixed canonical AAD binding a ciphertext strictly
// to its (tenant_id, namespace, secret_key) tuple (ADR-07 anti-transplant defense).
func BuildSecretAAD(tenantID, namespace, secretKey string) []byte {
	return encodeAAD("core-mkt:vault-payload:v1", tenantID, namespace, secretKey)
}

// BuildDEKAAD binds a wrapped DEK strictly to (tenant_id, namespace, secret_key, kek_id).
func BuildDEKAAD(tenantID, namespace, secretKey, kekID string) []byte {
	return encodeAAD("core-mkt:vault-dek:v1", tenantID, namespace, secretKey, kekID)
}

func encodeAAD(parts ...string) []byte {
	var b strings.Builder
	for i, part := range parts {
		if i > 0 {
			b.WriteByte('|')
		}
		b.WriteString(strconv.Itoa(len(part)))
		b.WriteByte(':')
		b.WriteString(part)
	}
	return []byte(b.String())
}

// Seal encrypts plaintext with a fresh random 256-bit DEK and wraps that DEK under the active Master KEK.
func (kr *KeyRing) Seal(tenantID, namespace, secretKey string, plaintext []byte) (Envelope, error) {
	if kr == nil {
		return Envelope{}, ErrInvalidKeyRing
	}
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(namespace) == "" || strings.TrimSpace(secretKey) == "" {
		return Envelope{}, ErrInvalidIdentifier
	}
	kek, ok := kr.keys[kr.primaryKeyID]
	if !ok {
		return Envelope{}, ErrUnknownKEK
	}

	dek := make([]byte, AES256KeySize)
	defer clear(dek)
	if _, err := rand.Read(dek); err != nil {
		return Envelope{}, fmt.Errorf("vault: generate DEK: %w", err)
	}

	ciphertext, err := gcmSeal(dek, plaintext, BuildSecretAAD(tenantID, namespace, secretKey))
	if err != nil {
		return Envelope{}, fmt.Errorf("vault: seal payload: %w", err)
	}

	wrappedDEK, err := gcmSeal(kek, dek, BuildDEKAAD(tenantID, namespace, secretKey, kr.primaryKeyID))
	if err != nil {
		return Envelope{}, fmt.Errorf("vault: wrap DEK: %w", err)
	}

	return Envelope{
		KEKID:      kr.primaryKeyID,
		WrappedDEK: wrappedDEK,
		Ciphertext: ciphertext,
	}, nil
}

// Open unwraps the per-secret DEK using env.KEKID and decrypts env.Ciphertext,
// authenticating both layers against (tenant_id, namespace, secret_key).
func (kr *KeyRing) Open(tenantID, namespace, secretKey string, env Envelope) ([]byte, error) {
	if kr == nil {
		return nil, ErrInvalidKeyRing
	}
	kek, ok := kr.keys[env.KEKID]
	if !ok {
		return nil, ErrUnknownKEK
	}

	dek, err := gcmOpen(kek, env.WrappedDEK, BuildDEKAAD(tenantID, namespace, secretKey, env.KEKID))
	if err != nil {
		return nil, ErrDecryptFailed
	}
	defer clear(dek)

	if len(dek) != AES256KeySize {
		return nil, ErrDecryptFailed
	}

	plaintext, err := gcmOpen(dek, env.Ciphertext, BuildSecretAAD(tenantID, namespace, secretKey))
	if err != nil {
		return nil, ErrDecryptFailed
	}
	return plaintext, nil
}

func gcmSeal(key, plaintext, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcmNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, plaintext, aad), nil
}

func gcmOpen(key, sealed, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcmNonceSize+aead.Overhead() {
		return nil, ErrDecryptFailed
	}
	nonce := sealed[:gcmNonceSize]
	ciphertext := sealed[gcmNonceSize:]
	return aead.Open(nil, nonce, ciphertext, aad)
}
