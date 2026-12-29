package branding

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

// The browser shows a gradient before anyone saves it (web/ui-kit/brand.ts), so both follow the same cases.
func TestGradientsFollowTheSharedCases(t *testing.T) {
	text, err := os.ReadFile("../../../web/ui-kit/testdata/gradient.json")
	if err != nil {
		t.Fatal(err)
	}
	type result struct{ Why, Color, Color2, Fill, OnFill, FillDark, OnFillDark string }
	var cases []result
	if err := json.Unmarshal(text, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, want := range cases {
		p, err := Brand{Color: want.Color, Color2: want.Color2}.Palette()
		if err != nil {
			t.Fatal(err)
		}
		if got := (result{want.Why, want.Color, want.Color2, p.light.css(), formatHex(p.light.ink), p.dark.css(), formatHex(p.dark.ink)}); got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}

// Whatever the two colors, the text on the button can be read on all the way, and the button shows on the dark theme.
func TestTheTextOfAnyGradientIsEasyToRead(t *testing.T) {
	var colors []rgb
	for _, r := range []float64{0, 0.33, 0.67, 1} {
		for _, g := range []float64{0, 0.33, 0.67, 1} {
			for _, b := range []float64{0, 0.33, 0.67, 1} {
				colors = append(colors, rgb{r, g, b})
			}
		}
	}
	for _, one := range colors {
		for _, two := range colors {
			light, dark := deriveGradients(one, two)
			for theme, g := range map[string]gradient{"light": light, "dark": dark} {
				lowest := math.Inf(1)
				for step := range 101 {
					lowest = min(lowest, ContrastRatio(between(quantized(g.from), quantized(g.to), float64(step)/100), g.ink))
				}
				if lowest < 4.49 {
					t.Errorf("%s to %s, %s: %.2f", formatHex(one), formatHex(two), theme, lowest)
				}
			}
			if min(ContrastRatio(dark.from, darkBaseRGB), ContrastRatio(dark.to, darkBaseRGB)) < 2.95 {
				t.Errorf("%s to %s disappears on the dark theme: %s", formatHex(one), formatHex(two), dark.css())
			}
		}
	}
}

func TestTheStyleOfAGradient(t *testing.T) {
	css := Parse([]byte(`{"color":"#67ED3F","color2":"#19EFC7"}`)).CSS()
	for _, want := range []string{"--accent-solid:#67ED3F;", "--accent-fill:linear-gradient(135deg,#67ED3F,#19EFC7);--accent-on-fill:#111111;"} {
		if !strings.Contains(css, want) {
			t.Errorf("got %q, want %q in it", css, want)
		}
	}
	if css := Parse([]byte(`{"color":"#67ED3F"}`)).CSS(); !strings.Contains(css, "--accent-fill:#67ED3F;--accent-on-fill:#111111;") || strings.Contains(css, "gradient") {
		t.Errorf("a color alone gives %q", css)
	}
	for _, stored := range []string{`{"color2":"#19EFC7"}`, `{"color":"#67ED3F","color2":"red;}body{display:none"}`} {
		if css := Parse([]byte(stored)).CSS(); css != "" {
			t.Errorf("%q gives %q", stored, css)
		}
	}
}
