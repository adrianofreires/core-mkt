package branding

import (
	"errors"
	"strings"
	"testing"
)

func TestRenderSSRStyleTagDeterministicAndSafe(t *testing.T) {
	tag, err := RenderSSRStyleTag(map[string]string{
		"--brand-on-accent": "oklch(0.18 0.02 220)",
		"--brand-accent":    "oklch(0.84 0.14 176)",
	})
	if err != nil {
		t.Fatalf("RenderSSRStyleTag error: %v", err)
	}

	want := `<style id="core-mkt-brand-tokens">:root{--brand-accent:oklch(0.84 0.14 176);--brand-on-accent:oklch(0.18 0.02 220);}</style>`
	if tag != want {
		t.Fatalf("got %q, want %q", tag, want)
	}

	empty, err := RenderSSRStyleTag(nil)
	if err != nil || empty != "" {
		t.Fatalf("empty RenderSSRStyleTag = (%q, %v), want (\"\", nil)", empty, err)
	}
}

func TestRenderSSRStyleTagBlocksCSSInjection(t *testing.T) {
	badCases := []map[string]string{
		{"brand-accent": "red"},
		{"--brand-accent": "red; }</style><script>alert(1)</script>"},
		{"--brand-accent": "url(https://evil.test/x.css)"},
		{"--brand-accent": ""},
	}
	for _, vars := range badCases {
		if out, err := RenderSSRStyleTag(vars); !errors.Is(err, ErrInvalidCSS) {
			t.Errorf("RenderSSRStyleTag(%v) = (%q, %v), want ErrInvalidCSS", vars, out, err)
		}
	}

	if !strings.HasPrefix("--brand-accent", "--") {
		t.Fatal("sanity check")
	}
}
