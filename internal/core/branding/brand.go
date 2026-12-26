// Package branding turns what an agency chose for its brand into what the pages show.
package branding

import "encoding/json"

// Brand is what an agency chose, in core.tenants.branding.
type Brand struct {
	// Color is #RRGGBB, or empty for the neutral one.
	Color string `json:"color,omitempty"`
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
	palette, err := DeriveAccent(b.Color)
	if err != nil {
		return ""
	}

	return palette.CSS()
}
