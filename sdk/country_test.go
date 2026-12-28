package sdk

import (
	"encoding/json"
	"os"
	"testing"
)

func TestFormats(t *testing.T) {
	raw, err := os.ReadFile("../web/ui-kit/testdata/formats.json") // The browser reads it too.
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Formats map[string]Format
		Cases   []struct{ Why, Format, Text, Write, Check, Restore string }
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("there are no cases")
	}
	for _, c := range file.Cases {
		format := file.Formats[c.Format]
		if got := format.Write(c.Text); got != c.Write {
			t.Errorf("%s: it writes %q, not %q", c.Why, got, c.Write)
		}
		if got, ok := format.Check(c.Text); got != c.Check || ok != (c.Check != "") {
			t.Errorf("%s: it checks as %q, not %q", c.Why, got, c.Check)
		}
		if got, ok := format.Restore(c.Text); got != c.Restore || ok != (c.Restore != "") {
			t.Errorf("%s: it restores %q, not %q", c.Why, got, c.Restore)
		}
	}
	if kind := file.Formats["digits"].Kind(); kind != "digits" {
		t.Errorf("the kind is %q", kind)
	}
}
