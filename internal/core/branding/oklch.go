package branding

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// PerceptualLightnessThreshold is the OKLCH lightness threshold locked in docs/design-system.md (v1.0).
// - Colors with L >= 0.72 (genuinely light/neon, e.g. #19EFC7) keep their brand tone and use dark text (#111111).
// - Colors with L < 0.72 (medium/dark, e.g. #059669) lock white text (#FFFFFF) and gently calibrate L down
//   until WCAG 2.1 AA (>= 4.5:1) is reached, preventing the classic "dark text on emerald green" legibility bug.
const (
	PerceptualLightnessThreshold = 0.72
	TargetContrastRatio          = 4.55 // Slight margin over 4.50 to survive 8-bit hex quantization.
)

// AccentPalette contains the server-derived white-label CSS token values injected into app.html (zero FOUC).
type AccentPalette struct {
	InputHex       string
	SolidHex       string
	OnSolidHex     string
	TextLightHex   string
	TextDarkHex    string
	SoftLightCSS   string
	SoftDarkCSS    string
	ContrastRatio  float64
	Calibrated     bool
	OKLCHLightness float64
}

type rgb struct{ r, g, b float64 }

var (
	darkTextRGB  = rgb{17.0 / 255.0, 17.0 / 255.0, 17.0 / 255.0} // #111111
	whiteTextRGB = rgb{1, 1, 1}                                  // #FFFFFF
	lightBaseRGB = rgb{1, 1, 1}                                  // #FFFFFF (--surface-base light)
	darkBaseRGB  = rgb{24.0 / 255.0, 24.0 / 255.0, 24.0 / 255.0} // #181818 (--surface-base dark)
)

// DefaultPalette returns the achromatic default accent when a tenant has not configured a brand color.
func DefaultPalette(darkMode bool) AccentPalette {
	if darkMode {
		return AccentPalette{
			InputHex:      "#F2F2F2",
			SolidHex:      "#F2F2F2",
			OnSolidHex:    "#111111",
			TextLightHex:  "#171717",
			TextDarkHex:   "#F2F2F2",
			SoftLightCSS:  "rgba(23, 23, 23, 0.08)",
			SoftDarkCSS:   "rgba(242, 242, 242, 0.14)",
			ContrastRatio: 16.9,
			Calibrated:    false,
		}
	}
	return AccentPalette{
		InputHex:      "#171717",
		SolidHex:      "#171717",
		OnSolidHex:    "#FFFFFF",
		TextLightHex:  "#171717",
		TextDarkHex:   "#F2F2F2",
		SoftLightCSS:  "rgba(23, 23, 23, 0.08)",
		SoftDarkCSS:   "rgba(242, 242, 242, 0.14)",
		ContrastRatio: 17.93,
		Calibrated:    false,
	}
}

// DeriveAccent computes WCAG AA compliant white-label accent tokens from a 6-digit hex color.
func DeriveAccent(hexColor string) (AccentPalette, error) {
	c, normalized, err := parseHex(hexColor)
	if err != nil {
		return AccentPalette{}, err
	}

	L, C, H := srgbToOKLCH(c)

	var (
		solid      = c
		onSolidHex string
		onSolidRGB rgb
		calibrated bool
	)

	if L >= PerceptualLightnessThreshold {
		onSolidHex = "#111111"
		onSolidRGB = darkTextRGB
		if ContrastRatio(solid, onSolidRGB) < 4.5 {
			solid = calibrateUp(L, C, H, onSolidRGB, TargetContrastRatio)
			calibrated = true
		}
	} else {
		onSolidHex = "#FFFFFF"
		onSolidRGB = whiteTextRGB
		if ContrastRatio(solid, onSolidRGB) < 4.5 {
			solid = calibrateDown(L, C, H, onSolidRGB, TargetContrastRatio)
			calibrated = true
		}
	}

	textLight := c
	if ContrastRatio(textLight, lightBaseRGB) < 4.5 {
		textLight = calibrateDown(L, C, H, lightBaseRGB, TargetContrastRatio)
	}

	textDark := c
	if ContrastRatio(textDark, darkBaseRGB) < 4.5 {
		textDark = calibrateUp(L, C, H, darkBaseRGB, TargetContrastRatio)
	}

	// Quantize to 8-bit hex before computing final contrast ratio so callers get exact rendered contrast.
	solidHex := formatHex(solid)
	solidQuant, _, _ := parseHex(solidHex)

	r8 := int(math.Round(solidQuant.r * 255))
	g8 := int(math.Round(solidQuant.g * 255))
	b8 := int(math.Round(solidQuant.b * 255))

	return AccentPalette{
		InputHex:       normalized,
		SolidHex:       solidHex,
		OnSolidHex:     onSolidHex,
		TextLightHex:   formatHex(textLight),
		TextDarkHex:    formatHex(textDark),
		SoftLightCSS:   fmt.Sprintf("rgba(%d, %d, %d, 0.10)", r8, g8, b8),
		SoftDarkCSS:    fmt.Sprintf("rgba(%d, %d, %d, 0.15)", r8, g8, b8),
		ContrastRatio:  math.Round(ContrastRatio(solidQuant, onSolidRGB)*100) / 100,
		Calibrated:     calibrated,
		OKLCHLightness: math.Round(L*10000) / 10000,
	}, nil
}

// CSSVariables returns inline CSS custom property declarations for SSR injection in app.html.
func (p AccentPalette) CSSVariables(darkMode bool) string {
	accentText := p.TextLightHex
	accentSoft := p.SoftLightCSS
	if darkMode {
		accentText = p.TextDarkHex
		accentSoft = p.SoftDarkCSS
	}
	return fmt.Sprintf(
		"--accent-solid:%s;--accent-on-solid:%s;--accent-soft:%s;--accent-text:%s;",
		p.SolidHex, p.OnSolidHex, accentSoft, accentText,
	)
}

func calibrateDown(L, C, H float64, against rgb, target float64) rgb {
	lo, hi := 0.05, L
	for range 28 {
		mid := (lo + hi) / 2
		cand := oklchToSRGB(mid, C, H)
		if ContrastRatio(cand, against) >= target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return oklchToSRGB(lo, C, H)
}

func calibrateUp(L, C, H float64, against rgb, target float64) rgb {
	lo, hi := L, 0.98
	for range 28 {
		mid := (lo + hi) / 2
		cand := oklchToSRGB(mid, C, H)
		if ContrastRatio(cand, against) >= target {
			hi = mid
		} else {
			lo = mid
		}
	}
	return oklchToSRGB(hi, C, H)
}

func parseHex(raw string) (rgb, string, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return rgb{}, "", fmt.Errorf("branding: invalid hex color %q (expected #RRGGBB)", raw)
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return rgb{}, "", fmt.Errorf("branding: invalid hex color %q: %w", raw, err)
	}
	r := float64((v>>16)&0xFF) / 255.0
	g := float64((v>>8)&0xFF) / 255.0
	b := float64(v&0xFF) / 255.0
	return rgb{r, g, b}, "#" + strings.ToUpper(s), nil
}

func formatHex(c rgb) string {
	clamp := func(v float64) int {
		n := int(math.Round(v * 255.0))
		if n < 0 {
			return 0
		}
		if n > 255 {
			return 255
		}
		return n
	}
	return fmt.Sprintf("#%02X%02X%02X", clamp(c.r), clamp(c.g), clamp(c.b))
}

func srgbToLinear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func linearToSRGB(c float64) float64 {
	if c <= 0 {
		return 0
	}
	if c >= 1 {
		return 1
	}
	if c <= 0.0031308 {
		return 12.92 * c
	}
	return 1.055*math.Pow(c, 1.0/2.4) - 0.055
}

func srgbToOKLCH(c rgb) (L, C, H float64) {
	lr, lg, lb := srgbToLinear(c.r), srgbToLinear(c.g), srgbToLinear(c.b)
	l := 0.4122214708*lr + 0.5363325363*lg + 0.0514459929*lb
	m := 0.2119034982*lr + 0.6806995451*lg + 0.1073969566*lb
	s := 0.0883024619*lr + 0.2817188376*lg + 0.6299787005*lb

	l_ := math.Cbrt(l)
	m_ := math.Cbrt(m)
	s_ := math.Cbrt(s)

	L = 0.2104542553*l_ + 0.7936177850*m_ - 0.0040720468*s_
	a := 1.9779984951*l_ - 2.4285922050*m_ + 0.4505937099*s_
	b := 0.0259040371*l_ + 0.7827717662*m_ - 0.8086757660*s_

	C = math.Hypot(a, b)
	H = math.Atan2(b, a) * 180.0 / math.Pi
	if H < 0 {
		H += 360.0
	}
	return L, C, H
}

func oklchToSRGB(L, C, H float64) rgb {
	rad := H * math.Pi / 180.0
	a := C * math.Cos(rad)
	b := C * math.Sin(rad)

	l_ := L + 0.3963377774*a + 0.2158037573*b
	m_ := L - 0.1055613458*a - 0.0638541728*b
	s_ := L - 0.0894841775*a - 1.2914855480*b

	l := l_ * l_ * l_
	m := m_ * m_ * m_
	s := s_ * s_ * s_

	lr := +4.0767416621*l - 3.3077115913*m + 0.2309699292*s
	lg := -1.2684380046*l + 2.6097574011*m - 0.3413193965*s
	lb := -0.0041960863*l - 0.7034186147*m + 1.7076147010*s

	return rgb{linearToSRGB(lr), linearToSRGB(lg), linearToSRGB(lb)}
}

// RelativeLuminance returns WCAG 2.1 relative luminance in [0, 1].
func RelativeLuminance(c rgb) float64 {
	return 0.2126*srgbToLinear(c.r) + 0.7152*srgbToLinear(c.g) + 0.0722*srgbToLinear(c.b)
}

// ContrastRatio returns the WCAG 2.1 contrast ratio between two sRGB colors.
func ContrastRatio(c1, c2 rgb) float64 {
	l1 := RelativeLuminance(c1)
	l2 := RelativeLuminance(c2)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}
