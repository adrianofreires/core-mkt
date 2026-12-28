package branding

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestDeriveAccentMediumGreenCalibratesForWhiteText(t *testing.T) {
	p, err := DeriveAccent("#059669")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.OnSolidHex != "#FFFFFF" {
		t.Fatalf("OnSolidHex = %s, want #FFFFFF (perceptual L=%.4f < 0.72)", p.OnSolidHex, p.OKLCHLightness)
	}
	if !p.Calibrated {
		t.Fatal("expected #059669 to be calibrated down for WCAG AA with white text")
	}
	if p.ContrastRatio < 4.5 {
		t.Fatalf("ContrastRatio = %.2f, want >= 4.50 (solid=%s)", p.ContrastRatio, p.SolidHex)
	}
}

func TestDeriveAccentNeonCyanUsesDarkTextWithoutCalibration(t *testing.T) {
	p, err := DeriveAccent("#19EFC7")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.OnSolidHex != "#111111" {
		t.Fatalf("OnSolidHex = %s, want #111111 (perceptual L=%.4f >= 0.72)", p.OnSolidHex, p.OKLCHLightness)
	}
	if p.Calibrated {
		t.Fatal("expected #19EFC7 to stay uncalibrated")
	}
	if p.SolidHex != "#19EFC7" {
		t.Fatalf("SolidHex = %s, want #19EFC7", p.SolidHex)
	}
	if p.ContrastRatio < 10.0 {
		t.Fatalf("ContrastRatio = %.2f, want > 10.0", p.ContrastRatio)
	}
}

func TestDeriveAccentAllDifficultColorsMeetWCAGAA(t *testing.T) {
	cases := []string{"#059669", "#EA580C", "#2563EB", "#6E3517", "#19EFC7", "#67ED3F", "#FACC15", "#171717"}
	for _, hex := range cases {
		p, err := DeriveAccent(hex)
		if err != nil {
			t.Fatalf("DeriveAccent(%s) error: %v", hex, err)
		}
		if p.ContrastRatio < 4.5 {
			t.Errorf("%s -> solid=%s on=%s contrast=%.2f < 4.50", hex, p.SolidHex, p.OnSolidHex, p.ContrastRatio)
		}
		tl, _, _ := parseHex(p.TextLightHex)
		if cr := ContrastRatio(tl, lightBaseRGB); cr < 4.5 {
			t.Errorf("%s -> TextLightHex=%s contrast=%.2f < 4.50", hex, p.TextLightHex, cr)
		}
		td, _, _ := parseHex(p.TextDarkHex)
		if cr := ContrastRatio(td, darkBaseRGB); cr < 4.5 {
			t.Errorf("%s -> TextDarkHex=%s contrast=%.2f < 4.50", hex, p.TextDarkHex, cr)
		}
	}
}

// The browser previews a brand with its own code, which reads the same cases.
func TestTheBrowserAndTheServerAgree(t *testing.T) {
	text, err := os.ReadFile("../../../web/ui-kit/testdata/brand.json")
	if err != nil {
		t.Fatal(err)
	}
	type accent struct{ Why, Color, Solid, OnSolid, Text, SolidDark, OnSolidDark, TextDark string }
	var cases []accent
	if err := json.Unmarshal(text, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, want := range cases {
		p, err := DeriveAccent(want.Color)
		if err != nil {
			t.Fatal(err)
		}
		got := accent{want.Why, p.InputHex, p.SolidHex, p.OnSolidHex, p.TextLightHex, p.SolidDarkHex, p.OnSolidDarkHex, p.TextDarkHex}
		if got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}

func TestTheStyleOfABrand(t *testing.T) {
	for _, stored := range []string{``, `{}`, `{"color":""}`, `{"color":"red;}body{display:none"}`, `[]`} {
		if css := Parse([]byte(stored)).CSS(); css != "" {
			t.Errorf("%q gives %q", stored, css)
		}
	}
	css := Parse([]byte(`{"color":"#0F6B5C"}`)).CSS()
	for _, want := range []string{
		`:root:root,:root:root [data-theme="light"]{--accent-solid:#0F6B5C;`,
		`:root:root[data-theme="dark"],:root:root [data-theme="dark"]{--accent-solid:#4F9F8E;`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("got %q, want %q in it", css, want)
		}
	}
}
