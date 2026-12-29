package vault

import (
	"bytes"
	"errors"
	"testing"
)

func TestRewrapKeepsTheTextAndChangesTheKey(t *testing.T) {
	key := func(fill byte) []byte { return bytes.Repeat([]byte{fill}, AES256KeySize) }
	old, err := NewKeyRing("k1", map[string][]byte{"k1": key(1)})
	if err != nil {
		t.Fatal(err)
	}
	both, err := NewKeyRing("k2", map[string][]byte{"k1": key(1), "k2": key(2)})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := NewKeyRing("k2", map[string][]byte{"k2": key(2)})
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := old.Seal("tenant", "core.client_access", "access.password", []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}

	moved, err := both.Rewrap("tenant", "core.client_access", "access.password", sealed)
	if err != nil {
		t.Fatal(err)
	}
	if moved.KEKID != "k2" || !bytes.Equal(moved.Ciphertext, sealed.Ciphertext) || bytes.Equal(moved.WrappedDEK, sealed.WrappedDEK) {
		t.Errorf("got the key %q, want k2 with the same text and another wrapped key", moved.KEKID)
	}
	if plain, err := fresh.Open("tenant", "core.client_access", "access.password", moved); err != nil || string(plain) != "secret" {
		t.Errorf("the new key alone gives %q and %v", plain, err)
	}
	if _, err := old.Open("tenant", "core.client_access", "access.password", moved); !errors.Is(err, ErrUnknownKEK) {
		t.Errorf("the old key alone gives %v, want ErrUnknownKEK", err)
	}

	// What does not open is refused, and never wrapped again.
	if _, err := both.Rewrap("tenant", "core.client_access", "other.password", sealed); !errors.Is(err, ErrDecryptFailed) {
		t.Errorf("a secret of another place gives %v, want ErrDecryptFailed", err)
	}
	if _, err := fresh.Rewrap("tenant", "core.client_access", "access.password", sealed); !errors.Is(err, ErrUnknownKEK) {
		t.Errorf("without the old key it gives %v, want ErrUnknownKEK", err)
	}
	broken := sealed
	broken.Ciphertext = append([]byte{}, sealed.Ciphertext...)
	broken.Ciphertext[len(broken.Ciphertext)-1] ^= 1
	if _, err := both.Rewrap("tenant", "core.client_access", "access.password", broken); !errors.Is(err, ErrDecryptFailed) {
		t.Errorf("a damaged text gives %v, want ErrDecryptFailed", err)
	}
}
