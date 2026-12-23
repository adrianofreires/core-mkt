package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Sample is one encrypted secret read from a database, with the names that the vault tied it to.
type Sample struct {
	TenantID   string `json:"tenant_id"`
	Namespace  string `json:"namespace"`
	SecretKey  string `json:"secret_key"`
	KEKID      string `json:"kek_id"`
	WrappedDEK []byte `json:"wrapped_dek"`
	Ciphertext []byte `json:"ciphertext"`
}

// Check decrypts every sample of a stream of JSON objects, whose bytes are in base64, and returns an
// error at the first one that these keys do not open. It reveals no secret.
func (kr *KeyRing) Check(samples io.Reader) error {
	decoder := json.NewDecoder(samples)
	for {
		var s Sample
		err := decoder.Decode(&s)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("vault: read the samples: %w", err)
		}

		plaintext, err := kr.Open(s.TenantID, s.Namespace, s.SecretKey, Envelope{KEKID: s.KEKID, WrappedDEK: s.WrappedDEK, Ciphertext: s.Ciphertext})
		clear(plaintext)
		switch {
		case errors.Is(err, ErrUnknownKEK):
			return fmt.Errorf("the master key %q is missing: %w", s.KEKID, err)
		case err != nil:
			return fmt.Errorf("the master key %q has the right name, but the wrong value: %w", s.KEKID, err)
		}
	}
}
