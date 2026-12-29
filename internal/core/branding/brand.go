// Package branding turns what an agency chose for its brand into what the pages show.
package branding

import "encoding/json"

// Brand is what an agency chose, in core.tenants.branding.
type Brand struct {
	// Color is #RRGGBB, or empty for the neutral one.
	Color string `json:"color,omitempty"`
	// Color2 is where a gradient ends, or empty for a color alone. Without Color it says nothing.
	Color2 string `json:"color2,omitempty"`
	// Logo is the checksum of its symbol in core.tenant_logos, or empty without one.
	Logo string `json:"logo,omitempty"`
}

// LogoPath serves the symbols, also to whoever has not signed in.
const LogoPath = "/auth/agency/logo"

// Parse reads the brand of an agency. One that it cannot read is the neutral one: a page without the brand
// is better than none.
func Parse(stored []byte) (b Brand) {
	if json.Unmarshal(stored, &b) != nil {
		return Brand{}
	}

	return b
}

// LogoURL is the address of the symbol, or empty without one.
func (b Brand) LogoURL() string {
	if b.Logo == "" {
		return ""
	}

	return LogoPath + "/" + b.Logo
}

// CSS is the style of the brand for the page, or empty for the neutral one.
func (b Brand) CSS() string {
	palette, err := b.Palette()
	if err != nil {
		return ""
	}

	return palette.CSS()
}

// Palette is what the page shows of the colors.
func (b Brand) Palette() (AccentPalette, error) {
	palette, err := DeriveAccent(b.Color)
	if err != nil || b.Color2 == "" {
		return palette, err
	}
	one, _, _ := parseHex(b.Color)
	two, normalized, err := parseHex(b.Color2)
	if err != nil {
		return AccentPalette{}, err
	}
	palette.InputHex2 = normalized
	palette.light, palette.dark = deriveGradients(one, two)

	return palette, nil
}
