package i18n

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/adrianofreires/core-mkt/lang"
)

func TestTheCatalogsAreComplete(t *testing.T) {
	c, err := Load(lang.Core, "core")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.Locales(), " "); got != "en pt-BR" {
		t.Errorf("got the languages %s", got)
	}
}

// The browser runs the same cases in web/ui-kit/i18n.test.ts.
func TestFormatWritesTheSameTextAsTheBrowser(t *testing.T) {
	raw, err := os.ReadFile("testdata/conformance.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Locale, Message, Want string
		Values                map[string]any
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		for name, value := range c.Values {
			if number, ok := value.(float64); ok {
				c.Values[name] = int(number)
			}
		}
		message, err := Parse(c.Message)
		if err != nil {
			t.Error(err)
			continue
		}
		if got, err := message.Format(c.Locale, c.Values); err != nil || got != c.Want {
			t.Errorf("%s %q: got %q, %v, want %q", c.Locale, c.Message, got, err, c.Want)
		}
	}
}

func TestParseRejectsWhatIsOutsideTheSubset(t *testing.T) {
	for _, text := range []string{
		"{", "}", "{}", "{name", "a } b", "{a b}", "{n, number}", "{d, date, short}", "{n, selectordinal, other {x}}",
		"{n, plural, one {x}}", "{n, plural, offset:1 other {x}}", "{n, plural, dozen {x} other {y}}",
		"{n, plural, one {x} one {y} other {z}}", "{n, plural, other x}", "{k, select, a {x}}", "{k, select, =1 {x} other {y}}",
		"{n, plural, other {x}", "'{name}'", "it''s", "{n, plural other {x}}",
	} {
		if _, err := Parse(text); err == nil {
			t.Errorf("%q: got no error", text)
		}
	}
}

func TestFormatReportsBadValues(t *testing.T) {
	message, err := Parse("{count, plural, other {#}}")
	if err != nil {
		t.Fatal(err)
	}
	for _, values := range []map[string]any{nil, {"count": "3"}, {"count": -1}, {"count": 1.5}} {
		if got, err := message.Format("en", values); err == nil {
			t.Errorf("%v: got %q and no error", values, got)
		}
	}
}

func TestLoadRejectsIncompleteCatalogs(t *testing.T) {
	const source = `{"a.b": "Hello, {name}", "a.c": "Bye"}`
	for name, translated := range map[string]string{
		"missing key":    `{"a.b": "Olá, {name}"}`,
		"extra key":      `{"a.b": "Olá, {name}", "a.c": "Tchau", "a.d": "?"}`,
		"other argument": `{"a.b": "Olá, {nome}", "a.c": "Tchau"}`,
		"empty text":     `{"a.b": "Olá, {name}", "a.c": " "}`,
		"bad syntax":     `{"a.b": "Olá, {name", "a.c": "Tchau"}`,
	} {
		files := fstest.MapFS{"x/en.json": {Data: []byte(source)}, "x/pt-BR.json": {Data: []byte(translated)}}
		if _, err := Load(files, "x"); err == nil {
			t.Errorf("%s: got no error", name)
		}
	}
	if _, err := Load(fstest.MapFS{"x/pt-BR.json": {Data: []byte(source)}}, "x"); err == nil {
		t.Error("no source: got no error")
	}
}

func TestMatchFollowsTheOrderOfPreference(t *testing.T) {
	c, err := Load(lang.Core, "core")
	if err != nil {
		t.Fatal(err)
	}
	for want, preferences := range map[string][][]string{
		"pt-BR": {{"pt-BR"}, {"pt_BR"}, {"pt-PT", "en"}, {"", "pt"}, {"fr", "pt-br"}},
		"en":    {{}, {""}, {"fr"}, {"en-GB", "pt-BR"}},
	} {
		for _, p := range preferences {
			if got := c.Match(p...); got != want {
				t.Errorf("Match(%q) = %s, want %s", p, got, want)
			}
		}
	}
}

func TestDirection(t *testing.T) {
	if Direction("pt-BR") != "ltr" || Direction("ar-EG") != "rtl" {
		t.Error("want pt-BR from the left and ar-EG from the right")
	}
}

func TestTheFrameworksMessagesAreTranslated(t *testing.T) {
	raw, err := lang.Framework.ReadFile("pt_BR.json")
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]any
	if err := json.Unmarshal(raw, &texts); err != nil {
		t.Fatal(err)
	}
	for key, text := range texts {
		if text == "" {
			t.Errorf("%q has no translation", key)
		}
	}
}
