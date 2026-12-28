package messages_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
)

func TestWhatATextMayHave(t *testing.T) {
	raw, err := os.ReadFile("../../../web/ui-kit/testdata/messages.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Why, Template, Locale, Text, Refused, Stored string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, one := range cases {
		template, _ := messages.Find(one.Template)
		text, refusal := template.Read(one.Locale, messages.Text{Subject: "A", Body: one.Text})
		got := ""
		if refusal != nil {
			got = refusal.Key
			if refusal.Field != "body" {
				t.Errorf("%s: refused at %s", one.Why, refusal.Field)
			}
			if _, err := i18n.Core().Translate(one.Locale, refusal.Key, refusal.Values); err != nil {
				t.Errorf("%s: %v", one.Why, err)
			}
		}
		if got != one.Refused || text.Body != one.Stored {
			t.Errorf("%s: got %q and %q, want %q and %q", one.Why, got, text.Body, one.Refused, one.Stored)
		}
		// The subject has the same rules.
		if _, refusal := template.Read(one.Locale, messages.Text{Subject: one.Text, Body: "A"}); (refusal != nil) != (one.Refused != "") {
			t.Errorf("%s: as a subject, got %+v", one.Why, refusal)
		}
	}
}

func TestATextHasALimit(t *testing.T) {
	template, _ := messages.Find(messages.Reset)
	for text, want := range map[messages.Text]string{
		{Subject: strings.Repeat("🙂", messages.MaxSubject), Body: strings.Repeat("é", messages.MaxBody)}: "",
		{Subject: strings.Repeat("a", messages.MaxSubject+1), Body: "a"}:                                 "subject",
		{Subject: "a", Body: strings.Repeat("a", messages.MaxBody+1)}:                                    "body",
	} {
		got := ""
		if _, refusal := template.Read("en", text); refusal != nil {
			got = refusal.Field
		}
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// The original of every e-mail is a text that the agency could have written, in every language.
func TestEveryOriginalIsValid(t *testing.T) {
	for _, template := range messages.Templates {
		for _, locale := range i18n.Core().Locales() {
			original := template.Original(locale)
			shown := template.Shown(locale, original)
			back, refusal := template.Read(locale, shown)
			if refusal != nil || back != original {
				t.Errorf("%s in %s: %+v became %+v (%+v)", template.ID, locale, original, back, refusal)
			}
			examples := template.Examples(locale, "Ana", "Acme")
			if text, ok := template.Write(original, examples); !ok || strings.ContainsAny(text.Subject+text.Body, "{}") || strings.Contains(text.Subject+text.Body, "core.") {
				t.Errorf("%s in %s: got %+v", template.ID, locale, text)
			}
			texts := []string{template.ID, template.ID + "_about", "group_" + template.Group}
			for _, field := range template.Fields {
				if field == "summary" {
					texts = append(texts, template.ID+"_summary")
				} else {
					texts = append(texts, "field_"+field+"_about")
				}
			}
			for _, name := range texts {
				if !i18n.Core().Has("core.messages." + name) {
					t.Errorf("there is no core.messages.%s", name)
				}
			}
			for _, item := range template.Items(locale) {
				if strings.Contains(item, "core.") {
					t.Errorf("%s has no items in %s", template.ID, locale)
				}
			}
		}
	}
}

func TestWrite(t *testing.T) {
	template, _ := messages.Find(messages.Reset)
	values := map[string]any{"name": "{agency}\r\nBcc: x", "agency": "Acme"}
	got, ok := template.Write(messages.Text{Subject: "{name} at {agency}", Body: "Hello,\n{name}"}, values)
	if want := (messages.Text{Subject: "{agency} Bcc: x at Acme", Body: "Hello,\n{agency}\r\nBcc: x"}); !ok || got != want {
		t.Errorf("got %+v", got)
	}
	// Whatever is wrong in the database, the original goes.
	for _, broken := range []messages.Text{
		{}, {Subject: "A"}, {Body: "A"}, {Subject: "A", Body: "{password}"}, {Subject: "A", Body: "<b>B</b>"}, {Subject: "{", Body: "A"}, {Subject: "{name}", Body: "A"},
	} {
		if text, ok := template.Write(broken, map[string]any{"name": "", "agency": "Acme"}); ok {
			t.Errorf("%+v wrote %+v", broken, text)
		}
	}
}

func TestParagraphs(t *testing.T) {
	got := messages.Paragraphs("One\ntwo\n \n\nThree\n")
	if want := [][]string{{"One", "two"}, {"Three"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}
