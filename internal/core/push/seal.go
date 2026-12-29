package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	saltSize = 16
	// padded hides from the service of the browser how long the text is, and with it the kind of the notice.
	padded = 1024
	// recordSize is what RFC 8188 calls rs. There is only one record.
	recordSize = 4096
)

// errKeys refuses the keys of a browser.
var errKeys = errors.New("push: these are not the keys of a browser")

// seal encrypts a message, so that only the browser that made the keys reads it: aes128gcm of RFC 8291.
func seal(message, p256dh, auth []byte) ([]byte, error) {
	own, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, saltSize)
	_, _ = rand.Read(salt) // It never fails.

	return sealWith(own, salt, message, p256dh, auth, padded)
}

func sealWith(own *ecdh.PrivateKey, salt, message, p256dh, auth []byte, length int) ([]byte, error) {
	theirs, err := ecdh.P256().NewPublicKey(p256dh)
	if err != nil || len(auth) != saltSize {
		return nil, errKeys
	}
	shared, err := own.ECDH(theirs)
	if err != nil {
		return nil, errKeys
	}
	public := own.PublicKey().Bytes()
	material, err := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(p256dh)+string(public), sha256.Size)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, material, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, material, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain := append(append(make([]byte, 0, max(length, len(message)+1)), message...), 2) // The mark of the last record.
	for len(plain) < length {
		plain = append(plain, 0)
	}
	if len(plain)+aead.Overhead() > recordSize {
		return nil, fmt.Errorf("push: a message of %d bytes is too long", len(message))
	}
	body := append([]byte{}, salt...)
	body = binary.BigEndian.AppendUint32(body, recordSize)
	body = append(append(body, byte(len(public))), public...)

	return aead.Seal(body, nonce, plain, nil), nil
}

// NewKey makes the key with which an agency signs what it sends (VAPID, RFC 8292).
func NewKey() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}

	return key.Bytes()
}

// PublicKey is what the browser receives, to accept only what comes from this agency.
func PublicKey(raw []byte) (string, error) {
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return "", err
	}
	public, err := key.PublicKey.Bytes()

	return base64.RawURLEncoding.EncodeToString(public), err
}

// passFor is how long a signature lasts. The services accept at most a day.
const passFor = 12 * time.Hour

// pass signs who sends to a service: the address of the agency, which the services ask for to complain.
func pass(raw []byte, service, sender string, now time.Time) (string, error) {
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{"aud": service, "exp": now.Add(passFor).Unix(), "sub": sender})
	if err != nil {
		return "", err
	}
	text := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	public, err := PublicKey(raw)

	return "vapid t=" + text + "." + base64.RawURLEncoding.EncodeToString(signature) + ", k=" + public, err
}
