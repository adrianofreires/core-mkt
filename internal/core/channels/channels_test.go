package channels

import (
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestTheAddressOfAChannel(t *testing.T) {
	for _, one := range []struct{ name, text, want string }{
		{"Instagram", "@aurora.cafe", "https://www.instagram.com/aurora.cafe"},
		{"Instagram da loja", " @aurora ", "https://www.instagram.com/aurora"},
		{"TikTok", "@aurora", "https://www.tiktok.com/@aurora"},
		{"YouTube", "@aurora", "https://www.youtube.com/@aurora"},
		{"Instagram", "instagram.com/aurora", "https://instagram.com/aurora"},
		{"Instagram", "https://instagram.com/aurora?x=1", "https://instagram.com/aurora?x=1"},
		{"WhatsApp", "+55 (11) 99999-0000", "https://wa.me/5511999990000"},
		{"WhatsApp", "wa.me/5511999990000", "https://wa.me/5511999990000"},
		// Nobody guesses a country, a network, or what is wrong.
		{"WhatsApp", "(11) 99999-0000", ""},
		{"WhatsApp", "+55", ""},
		{"LinkedIn", "@aurora", ""},
		{"Our shop", "@aurora", ""},
		{"Instagram", "aurora", ""},
		{"Instagram", "@aurora/../x", ""},
		{"Blog", "javascript:alert(1)", ""},
		{"Blog", "https://a@evil.example", ""},
		{"Blog", "", ""},
	} {
		params := Params{Name: one.name, URL: one.text}.clean()
		wrong := params.check()
		if one.want == "" && (len(wrong) != 1 || wrong[0].Field != "url") || one.want != "" && (len(wrong) > 0 || params.URL != one.want) {
			t.Errorf("%s %q gives %q, with %v", one.name, one.text, params.URL, wrong)
		}
	}
	for _, one := range []Params{
		{URL: "a.example"}, {Name: strings.Repeat("a", 61), URL: "a.example"}, {Name: "A\x00", URL: "a.example"}, {Name: "A", URL: "a.example", About: strings.Repeat("a", 201)},
		{Name: "A", URL: "a.example/" + strings.Repeat("a", 300)}, {Name: "A", URL: "a.example/\x00"},
	} {
		if wrong := one.clean().check(); len(wrong) != 1 {
			t.Errorf("%.20q %.20q gives %v", one.Name, one.URL, wrong)
		}
	}
}

// Each network of the form has its own icon.
func TestTheNetworksOfTheForm(t *testing.T) {
	seen := map[sdk.Icon]string{}
	for _, one := range Networks() {
		if one.Icon == "" || seen[one.Icon] != "" {
			t.Errorf("%s has the icon %q, as %s", one.Name, one.Icon, seen[one.Icon])
		}
		seen[one.Icon] = one.Name
	}
}
