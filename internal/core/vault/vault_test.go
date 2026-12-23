package vault

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"
)

func mustRandomKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, AES256KeySize)
	if _, err := rand.Read(k); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return k
}

func TestEnvelopeSealOpenAndAADAntiTransplant(t *testing.T) {
	k1 := mustRandomKey(t)
	k2 := mustRandomKey(t)

	ring, err := NewKeyRing("v1", map[string][]byte{"v1": k1, "v2": k2})
	if err != nil {
		t.Fatalf("NewKeyRing: %v", err)
	}

	plaintext := []byte("sk_live_very_secret_payment_token")
	env, err := ring.Seal("tenant-a", "mod_billing.asaas", "api_key", plaintext)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if env.KEKID != "v1" {
		t.Fatalf("env.KEKID = %q, want v1", env.KEKID)
	}
	if bytes.Contains(env.Ciphertext, plaintext) {
		t.Fatal("ciphertext must never contain plaintext bytes")
	}

	// Valid decrypt succeeds.
	got, err := ring.Open("tenant-a", "mod_billing.asaas", "api_key", env)
	if err != nil {
		t.Fatalf("Open valid: %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("decrypted = %q, want %q", got, plaintext)
	}

	// Cross-tenant transplant MUST fail AAD verification.
	if _, err := ring.Open("tenant-b", "mod_billing.asaas", "api_key", env); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("cross-tenant Open err = %v, want ErrDecryptFailed", err)
	}

	// Namespace swap MUST fail AAD verification.
	if _, err := ring.Open("tenant-a", "core.smtp", "api_key", env); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("namespace swap Open err = %v, want ErrDecryptFailed", err)
	}

	// Secret key swap MUST fail AAD verification.
	if _, err := ring.Open("tenant-a", "mod_billing.asaas", "webhook_secret", env); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("secret_key swap Open err = %v, want ErrDecryptFailed", err)
	}

	// Ciphertext bit flip MUST fail GCM tag check.
	tampered := env
	tampered.Ciphertext = append([]byte(nil), env.Ciphertext...)
	tampered.Ciphertext[len(tampered.Ciphertext)-1] ^= 0x01
	if _, err := ring.Open("tenant-a", "mod_billing.asaas", "api_key", tampered); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("tampered ciphertext Open err = %v, want ErrDecryptFailed", err)
	}

	// Unknown KEK ID MUST fail.
	unknown := env
	unknown.KEKID = "v99"
	if _, err := ring.Open("tenant-a", "mod_billing.asaas", "api_key", unknown); !errors.Is(err, ErrUnknownKEK) {
		t.Fatalf("unknown KEK Open err = %v, want ErrUnknownKEK", err)
	}
}

func TestParseKeyRingAndRedactedSecretValue(t *testing.T) {
	k1 := mustRandomKey(t)
	k2 := mustRandomKey(t)
	spec := fmt.Sprintf("v2:%s,v1:%s",
		base64.StdEncoding.EncodeToString(k2),
		base64.RawStdEncoding.EncodeToString(k1),
	)

	ring, err := ParseKeyRing(spec, "")
	if err != nil {
		t.Fatalf("ParseKeyRing: %v", err)
	}
	if ring.PrimaryKeyID() != "v2" {
		t.Fatalf("PrimaryKeyID() = %q, want v2", ring.PrimaryKeyID())
	}

	sv := &SecretValue{raw: []byte("do-not-log-this")}
	if sv.String() != "[REDACTED]" || fmt.Sprintf("%v", sv) != "[REDACTED]" {
		t.Fatalf("SecretValue leaked through String(): %q", sv.String())
	}
	if fmt.Sprintf("%#v", sv) != "vault.SecretValue([REDACTED])" {
		t.Fatalf("SecretValue leaked through GoString(): %q", fmt.Sprintf("%#v", sv))
	}
	if string(sv.Bytes()) != "do-not-log-this" {
		t.Fatal("Bytes() did not return expected secret")
	}
	sv.Zero()
	if len(sv.Bytes()) != 0 {
		t.Fatal("Zero() did not wipe SecretValue")
	}
}
