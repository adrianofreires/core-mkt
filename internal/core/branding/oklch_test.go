package branding

import "testing"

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
