// Package i18n translates the texts of the ERP and chooses the language of a request (ADR-04).
package i18n

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/adrianofreires/core-mkt/lang"
)

// Source is the language that every text is written in first.
const Source = "en"

// rtl lists the languages written from right to left.
var rtl = []string{"ar", "fa", "he", "ur"}

// Catalogs holds the texts of each language.
type Catalogs struct {
	locales  []string
	files    map[string][]byte
	messages map[string]map[string]Message
	version  string
}

// Load reads one <locale>.json for each language from dir. It fails unless every language has the
// same keys as the source, with the same arguments, in the ICU subset of [Parse].
func Load(files fs.FS, dir string) (*Catalogs, error) {
	entries, err := fs.Glob(files, path.Join(dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("i18n: %w", err)
	}

	c := &Catalogs{files: map[string][]byte{}, messages: map[string]map[string]Message{}}
	hash := sha256.New()
	for _, name := range entries {
		raw, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, fmt.Errorf("i18n: %w", err)
		}
		var texts map[string]string
		if err := json.Unmarshal(raw, &texts); err != nil {
			return nil, fmt.Errorf("i18n: %s: %w", name, err)
		}
		messages := make(map[string]Message, len(texts))
		for key, text := range texts {
			if strings.TrimSpace(text) == "" {
				return nil, fmt.Errorf("i18n: %s: %s has no text", name, key)
			}
			if messages[key], err = Parse(text); err != nil {
				return nil, fmt.Errorf("i18n: %s: %s: %w", name, key, err)
			}
		}

		locale := strings.TrimSuffix(path.Base(name), ".json")
		c.locales = append(c.locales, locale)
		c.files[locale], c.messages[locale] = raw, messages
		fmt.Fprintf(hash, "%s %d\n%s", locale, len(raw), raw)
	}
	if err := c.checkCoverage(); err != nil {
		return nil, err
	}
	c.version = hex.EncodeToString(hash.Sum(nil))[:16]

	return c, nil
}

func (c *Catalogs) checkCoverage() error {
	source, ok := c.messages[Source]
	if !ok {
		return fmt.Errorf("i18n: the source language %q has no catalog", Source)
	}
	for _, locale := range c.locales {
		for key, message := range source {
			translated, ok := c.messages[locale][key]
			if !ok {
				return fmt.Errorf("i18n: %s has no translation of %s", locale, key)
			}
			if got, want := translated.Arguments(), message.Arguments(); !slices.Equal(got, want) {
				return fmt.Errorf("i18n: %s: %s uses %v, but %s uses %v", locale, key, got, Source, want)
			}
		}
		for key := range c.messages[locale] {
			if _, ok := source[key]; !ok {
				return fmt.Errorf("i18n: %s translates %s, which %s does not have", locale, key, Source)
			}
		}
	}

	return nil
}

// With returns these catalogs together with the lang/<locale>.json of a module. Its texts start with
// the module's id, and a language that it lacks shows them in the source language.
func (c *Catalogs) With(moduleID string, files fs.FS) (*Catalogs, error) {
	module, err := Load(files, "lang")
	if err != nil {
		return nil, fmt.Errorf("module %s: %w", moduleID, err)
	}
	for key := range module.messages[Source] {
		if !strings.HasPrefix(key, moduleID+".") {
			return nil, fmt.Errorf("i18n: module %s: %s must start with %q", moduleID, key, moduleID+".")
		}
	}

	all := &Catalogs{locales: c.locales, files: map[string][]byte{}, messages: map[string]map[string]Message{}}
	hash := sha256.New()
	for _, locale := range c.locales {
		from := locale
		if _, ok := module.files[locale]; !ok {
			from = Source
		}
		all.messages[locale] = maps.Clone(c.messages[locale])
		maps.Copy(all.messages[locale], module.messages[from])

		texts := map[string]string{}
		for _, raw := range [][]byte{c.files[locale], module.files[from]} {
			if err := json.Unmarshal(raw, &texts); err != nil {
				return nil, fmt.Errorf("i18n: %w", err)
			}
		}
		if all.files[locale], err = json.Marshal(texts); err != nil {
			return nil, fmt.Errorf("i18n: %w", err)
		}
		fmt.Fprintf(hash, "%s %d\n%s", locale, len(all.files[locale]), all.files[locale])
	}
	all.version = hex.EncodeToString(hash.Sum(nil))[:16]

	return all, nil
}

// Locales returns the available languages, sorted, such as "en" and "pt-BR".
func (c *Catalogs) Locales() []string { return slices.Clone(c.locales) }

// Version changes whenever any text does.
func (c *Catalogs) Version() string { return c.version }

// File returns the JSON catalog of a language for the browser.
func (c *Catalogs) File(locale string) ([]byte, bool) {
	raw, ok := c.files[locale]

	return raw, ok
}

// Has reports whether a key exists.
func (c *Catalogs) Has(key string) bool {
	_, ok := c.messages[Source][key]

	return ok
}

// Translate writes the text of a key in a language, or in the source language when there is no
// such catalog. Values are strings or integers.
func (c *Catalogs) Translate(locale, key string, values map[string]any) (string, error) {
	if _, ok := c.messages[locale]; !ok {
		locale = Source
	}
	message, ok := c.messages[locale][key]
	if !ok {
		return "", fmt.Errorf("i18n: the key %s does not exist", key)
	}
	text, err := message.Format(locale, values)
	if err != nil {
		return "", fmt.Errorf("%s: %w", key, err)
	}

	return text, nil
}

// Match returns the available language for the first preference that has one: the exact language,
// or another region of it, so that pt-PT reads pt-BR. Without any, it returns the source language.
func (c *Catalogs) Match(preferences ...string) string {
	for _, preference := range preferences {
		wanted := strings.ReplaceAll(preference, "_", "-")
		for _, locale := range c.locales {
			if strings.EqualFold(locale, wanted) {
				return locale
			}
		}
		for _, locale := range c.locales {
			if wanted != "" && strings.EqualFold(base(locale), base(wanted)) {
				return locale
			}
		}
	}

	return Source
}

// Direction returns "rtl" for languages written from right to left, and "ltr" for the others.
func Direction(locale string) string {
	if slices.Contains(rtl, base(locale)) {
		return "rtl"
	}

	return "ltr"
}

func base(locale string) string {
	language, _, _ := strings.Cut(locale, "-")

	return strings.ToLower(language)
}

// Core returns the catalogs of the Core alone. Those of the application, with the texts of its modules,
// come from modules.Registry. CI loads the same files, so an invalid one
// cannot reach a release.
var Core = sync.OnceValue(func() *Catalogs {
	c, err := Load(lang.Core, "core")
	if err != nil {
		panic(err)
	}

	return c
})
