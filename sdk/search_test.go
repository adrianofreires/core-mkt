package sdk

import (
	"strings"
	"testing"
)

func TestTheExcerptShowsTheWords(t *testing.T) {
	long := strings.Repeat("antes disso ", 40) + "a Coleção de verão 🚀 " + strings.Repeat("depois disso ", 40)
	for _, test := range []struct {
		text, search, want string
	}{
		{"  um   texto\ncurto ", "nada", "um texto curto"},
		{long, "colecao", "antes disso antes disso a Coleção de verão 🚀 depois"},
		{long, "nada", "antes disso antes"},
		{long + "fim", "FIM", "depois disso fim"},
		{strings.Repeat("x", 500), "xxx", "xxx"},
		{strings.Repeat("İ", 200) + " alvo", "alvo", "alvo"},
	} {
		got := Excerpt(test.text, Words(test.search))
		if !strings.Contains(got, test.want) || len([]rune(got)) > excerptLength+2 {
			t.Errorf("%q in %q: got %q", test.search, test.text, got)
		}
	}
}
