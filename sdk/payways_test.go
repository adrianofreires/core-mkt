package sdk

import "testing"

func TestReadPayWays(t *testing.T) {
	offers := []PayOffer{
		{Way: PayPix, Default: "a", Options: []PayTaker{{ID: "a"}}},
		{Way: PayBoleto, Options: []PayTaker{{ID: "a"}}},
		{Way: PayCard, Default: "s", Options: []PayTaker{{ID: "a"}, {ID: "s"}}},
	}
	for text, want := range map[string]PayWays{
		"": "", "pix,card": "", "card:s,pix:a": "", "pix": "pix", "card:a,pix": "pix,card:a", "boleto:a": "boleto:a", "none": NoPayWays, "pix,boleto:a,card": "pix,boleto:a,card",
	} {
		if got, ok := ReadPayWays(text, offers); !ok || got != want {
			t.Errorf("%q is %q, %v", text, got, ok)
		}
	}
	for _, text := range []string{"gold", "pix,pix", "boleto", "card:x", "none,pix", "pix,", "card:a:b"} {
		if got, ok := ReadPayWays(text, offers); ok {
			t.Errorf("%q is accepted as %q", text, got)
		}
	}
}

func TestPayWaysFor(t *testing.T) {
	for _, one := range []struct {
		ways PayWays
		way  PayWay
		by   string
		ok   bool
	}{{"", PayCard, "", true}, {NoPayWays, PayCard, "", false}, {"pix,card:a", PayCard, "a", true}, {"pix,card:a", PayPix, "", true}, {"pix,card:a", PayBoleto, "", false}} {
		if by, ok := one.ways.For(one.way); by != one.by || ok != one.ok {
			t.Errorf("%q for %s is %q, %v", one.ways, one.way, by, ok)
		}
	}
}
