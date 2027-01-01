package finance

import "testing"

func TestAWordOfATitle(t *testing.T) {
	for _, c := range []struct{ text, from, to, want string }{
		{"Social media, março de 2027", "Março", "Abril", "Social media, abril de 2027"},
		{"MARÇO", "março", "abril", "Abril"},
		{"Março 2027", "março", "abril", "Abril 2027"},
		{"Marching band, march", "march", "april", "Marching band, april"},
		{"Maio e maioria", "maio", "junho", "Junho e maioria"},
		{"Summary", "mar", "apr", ""},
		{"Nothing here", "", "x", ""},
	} {
		got, found := swapWord(c.text, c.from, c.to)
		if c.want == "" && (found || got != c.text) || c.want != "" && got != c.want {
			t.Errorf("%q gives %q", c.text, got)
		}
	}
}
