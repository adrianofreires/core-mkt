// Package twofactor is the second factor of the team: codes from an authenticator app, recovery codes
// for when the app is lost, and the confirmation of identity before a sensitive action (EM-50).
package twofactor

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	stepSeconds = 30
	// Phones and servers disagree about the time, so the codes just before and after also work.
	stepTolerance = 1
	secretBytes   = 20
)

var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret returns a key for an authenticator app, in the form that people can type.
func NewSecret() string {
	secret := make([]byte, secretBytes)
	_, _ = rand.Read(secret) // Never fails.

	return secretEncoding.EncodeToString(secret)
}

// URI returns the address that an authenticator app reads from the QR code.
func URI(secret, agency, email string) string {
	// Apps split the label at the first colon.
	issuer := strings.ReplaceAll(agency, ":", " ")
	// Some apps show a plus sign for a space.
	query := strings.ReplaceAll(url.Values{"secret": {secret}, "issuer": {issuer}}.Encode(), "+", "%20")

	return "otpauth://totp/" + url.PathEscape(issuer) + ":" + url.PathEscape(email) + "?" + query
}

// Code returns the code that an authenticator app shows at a time (RFC 6238).
func Code(secret string, at time.Time) (string, error) {
	key, err := secretEncoding.DecodeString(secret)
	if err != nil {
		return "", fmt.Errorf("twofactor: decode the secret: %w", err)
	}

	return codeAt(key, step(at)), nil
}

// matchingStep returns the step whose code is the given one, among those later than after.
func matchingStep(secret, code string, now time.Time, after int64) (matched int64, ok bool, err error) {
	key, err := secretEncoding.DecodeString(secret)
	if err != nil {
		return 0, false, fmt.Errorf("twofactor: decode the secret: %w", err)
	}
	for s := step(now) - stepTolerance; s <= step(now)+stepTolerance; s++ {
		if subtle.ConstantTimeCompare([]byte(codeAt(key, s)), []byte(code)) == 1 && s > after {
			return s, true, nil
		}
	}

	return 0, false, nil
}

func step(at time.Time) int64 { return at.Unix() / stepSeconds }

func codeAt(key []byte, step int64) string {
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	number := binary.BigEndian.Uint32(sum[offset:]) & 0x7fffffff

	return fmt.Sprintf("%06d", number%1_000_000)
}
