package projects

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The screens show the key when a text is missing, and no compiler notices it.
func TestEveryTextExistsInEveryLanguage(t *testing.T) {
	named := map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	keyRe := regexp.MustCompile(`"(projects\.[a-z]+\.[a-z_]+)"`)
	for _, file := range files {
		code, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range keyRe.FindAllStringSubmatch(string(code), -1) {
			named[match[1]] = true
		}
	}
	// These are composed in the code.
	for _, action := range []string{"created", "copied", "edited", "status_changed", "team_changed", "person_added", "person_removed"} {
		named["projects.activity."+action] = true
	}
	if len(named) < 50 {
		t.Fatalf("got only %d keys from the code", len(named))
	}

	languages, err := fs.Glob(texts, "lang/*.json")
	if err != nil || len(languages) < 2 {
		t.Fatalf("got %v, %v", languages, err)
	}
	for _, language := range languages {
		raw, err := texts.ReadFile(language)
		if err != nil {
			t.Fatal(err)
		}
		var catalog map[string]string
		if err := json.Unmarshal(raw, &catalog); err != nil {
			t.Fatal(err)
		}
		for key := range named {
			if catalog[key] == "" {
				t.Errorf("%s has no %s", language, key)
			}
		}
	}
}

func TestACopyLastsAsLongAsTheOriginal(t *testing.T) {
	for _, test := range []struct{ start, due, wantDue string }{
		{"2026-01-10", "2026-01-30", "2026-03-21"},
		{"2026-01-10", "", ""},
		{"", "2026-01-30", ""}, // Nobody knows how long it takes.
	} {
		if start, due := moved(test.start, test.due, "2026-03-01"); start != "2026-03-01" || due != test.wantDue {
			t.Errorf("%+v: got %s to %s", test, start, due)
		}
	}
}
