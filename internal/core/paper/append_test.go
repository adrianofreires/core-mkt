package paper

import (
	"bytes"
	"crypto/sha256"
	"os"
	"strings"
	"testing"
)

// The signed document is inside the new file, byte by byte, so its fingerprint may be checked there too.
func TestAppendKeepsTheSignedDocument(t *testing.T) {
	signed, err := DrawText(sample(body + strings.Repeat("<p>Some more text of a contract.</p>", 80)))
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := DrawText(sample("<h2>Signatures</h2><p>Ana <strong>signed</strong>.</p>"))
	if err != nil {
		t.Fatal(err)
	}
	whole, err := Append(signed, sheet)
	if err != nil {
		t.Fatal(err)
	}
	if len(whole) <= len(signed) || sha256.Sum256(whole[:len(signed)]) != sha256.Sum256(signed) {
		t.Error("the document that people signed is not the start of the new file")
	}
	if again, _ := Append(signed, sheet); !bytes.Equal(whole, again) {
		t.Error("the same pages make another file")
	}
	if out := os.Getenv("PAPER_OUT"); out != "" {
		if err := os.WriteFile(out+"/appended.pdf", whole, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAppendRefusesWhatItDoesNotKnow(t *testing.T) {
	good, err := DrawText(sample(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]byte{"empty": nil, "text": []byte("Hello"), "cut": good[:len(good)/2], "no table": bytes.Replace(good, []byte("trailer"), []byte("trailed"), 1)} {
		if _, err := Append(bad, good); err == nil {
			t.Errorf("%s: a file that is no document got pages", name)
		}
		if _, err := Append(good, bad); err == nil {
			t.Errorf("%s: pages that are no document entered", name)
		}
	}
}
