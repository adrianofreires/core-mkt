package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultPBKDF2Iterations follows OWASP 2023 guidance for PBKDF2-HMAC-SHA256.
	DefaultPBKDF2Iterations = 600000
	defaultSaltBytes        = 16
	defaultKeyBytes         = 32
)

// NewUUIDv7 generates a time-ordered RFC 9562 UUIDv7 using crypto/rand without external dependencies.
func NewUUIDv7() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("auth: read random bytes for uuidv7: %w", err)
	}

	ms := uint64(time.Now().UTC().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)

	// Version 7 (0111) in top 4 bits of byte 6.
	b[6] = (b[6] & 0x0f) | 0x70
	// RFC 4122/9562 variant (10xx) in top 2 bits of byte 8.
	b[8] = (b[8] & 0x3f) | 0x80

	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		binary.BigEndian.Uint32(b[0:4]),
		binary.BigEndian.Uint16(b[4:6]),
		binary.BigEndian.Uint16(b[6:8]),
		binary.BigEndian.Uint16(b[8:10]),
		b[10:16],
	), nil
}

// GenerateOpaqueToken creates a URL-safe random bearer/cookie/handoff token and its SHA-256 hex hash.
// Only the hash should be stored in PostgreSQL.
func GenerateOpaqueToken(numBytes int) (rawToken string, tokenHash string, err error) {
	if numBytes < 32 {
		numBytes = 32
	}
	buf := make([]byte, numBytes)
	if _, err = rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("auth: generate opaque token: %w", err)
	}
	rawToken = base64.RawURLEncoding.EncodeToString(buf)
	tokenHash = HashToken(rawToken)
	return rawToken, tokenHash, nil
}

// HashToken returns the lowercase SHA-256 hex digest of a raw token.
func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// PasswordHasher hashes and verifies user passwords using stdlib PBKDF2-HMAC-SHA256.
type PasswordHasher struct {
	Iterations int
}

// NewPasswordHasher constructs a PasswordHasher using OWASP-recommended PBKDF2 iterations.
func NewPasswordHasher(iterations int) *PasswordHasher {
	if iterations <= 0 {
		iterations = DefaultPBKDF2Iterations
	}
	return &PasswordHasher{Iterations: iterations}
}

// Hash encodes a password into `$pbkdf2-sha256$i=<iter>$<salt_b64>$<dk_b64>`.
func (h *PasswordHasher) Hash(password string) (string, error) {
	if password == "" {
		return "", errors.New("auth: password cannot be empty")
	}
	iter := h.Iterations
	if iter <= 0 {
		iter = DefaultPBKDF2Iterations
	}

	salt := make([]byte, defaultSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: generate password salt: %w", err)
	}

	dk := pbkdf2HMACSHA256([]byte(password), salt, iter, defaultKeyBytes)
	return fmt.Sprintf("$pbkdf2-sha256$i=%d$%s$%s",
		iter,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

// Verify compares a plaintext password against a stored PBKDF2-HMAC-SHA256 hash in constant time.
func (h *PasswordHasher) Verify(password, encoded string) bool {
	if password == "" || encoded == "" {
		return false
	}
	parts := strings.Split(encoded, "$")
	// Format: "", "pbkdf2-sha256", "i=<iter>", "<salt>", "<dk>"
	if len(parts) != 5 || parts[0] != "" || parts[1] != "pbkdf2-sha256" {
		return false
	}
	if !strings.HasPrefix(parts[2], "i=") {
		return false
	}
	iter, err := strconv.Atoi(strings.TrimPrefix(parts[2], "i="))
	if err != nil || iter < 1 || iter > 5000000 {
		return false
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(salt) < 8 {
		return false
	}
	expectedDK, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expectedDK) < 16 {
		return false
	}

	actualDK := pbkdf2HMACSHA256([]byte(password), salt, iter, len(expectedDK))
	return subtle.ConstantTimeCompare(actualDK, expectedDK) == 1
}

// pbkdf2HMACSHA256 implements RFC 2898 / RFC 8018 PBKDF2 with HMAC-SHA256 using only Go stdlib.
func pbkdf2HMACSHA256(password, salt []byte, iter, keyLen int) []byte {
	hashLen := sha256.Size
	numBlocks := (keyLen + hashLen - 1) / hashLen

	dk := make([]byte, 0, numBlocks*hashLen)
	var blockIndex [4]byte

	for block := 1; block <= numBlocks; block++ {
		binary.BigEndian.PutUint32(blockIndex[:], uint32(block))

		prf := hmac.New(sha256.New, password)
		prf.Write(salt)
		prf.Write(blockIndex[:])
		u := prf.Sum(nil)

		t := make([]byte, hashLen)
		copy(t, u)

		for i := 2; i <= iter; i++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for j := 0; j < hashLen; j++ {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}

	return dk[:keyLen]
}
