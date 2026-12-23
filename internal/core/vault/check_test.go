package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestCheckOpensTheSamples(t *testing.T) {
	ring := func(id string, fill byte) *KeyRing {
		keys, err := NewKeyRing(id, map[string][]byte{id: bytes.Repeat([]byte{fill}, AES256KeySize)})
		if err != nil {
			t.Fatal(err)
		}

		return keys
	}
	sealed, err := ring("k1", 1).Seal("tenant", "core.second_factor", "person", []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	sample, err := json.Marshal(Sample{"tenant", "core.second_factor", "person", sealed.KEKID, sealed.WrappedDEK, sealed.Ciphertext})
	if err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct {
		keys    *KeyRing
		samples string
		want    error
	}{
		"nothing encrypted":    {ring("k2", 2), "", nil},
		"the right key":        {ring("k1", 1), string(sample) + "\n" + string(sample), nil},
		"another key":          {ring("k2", 1), string(sample), ErrUnknownKEK},
		"a mistake in the key": {ring("k1", 2), string(sample), ErrDecryptFailed},
		"a mistake at the end": {ring("k1", 1), string(sample) + strings.Replace(string(sample), "person", "other", 1), ErrDecryptFailed},
	} {
		if err := test.keys.Check(strings.NewReader(test.samples)); !errors.Is(err, test.want) {
			t.Errorf("%s: got %v, want %v", name, err, test.want)
		}
	}
	if ring("k1", 1).Check(strings.NewReader(`{"tenant_id":`)) == nil {
		t.Error("accepted an incomplete sample")
	}
}
