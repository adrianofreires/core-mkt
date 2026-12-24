package feature_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/tests"
)

func TestThePageUsesTheLanguageOfTheAgency(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	page := func(locale, accept string) string {
		t.Helper()
		if _, err := openAs(t, tests.Shared(t).ControlURL).Exec(
			`UPDATE core.tenants SET default_locale = $1 WHERE slug = $2`, locale, strings.ReplaceAll(domain, ".", "-"),
		); err != nil {
			t.Fatal(err)
		}
		r := tests.Request(domain, "/")
		r.Header.Set("Accept-Language", accept)
		body := client.Do(r).AssertOK().Body

		return regexp.MustCompile(`<html[^>]*>`).FindString(body)
	}

	for _, test := range []struct{ agency, browser, want string }{
		{"pt-BR", "en", "pt-BR"},
		{"en", "pt-BR", "en"},
		// A language without a catalog falls back to the browser's, then to English.
		{"de", "pt-PT,pt;q=0.9", "pt-BR"},
		{"de", "fr", "en"},
	} {
		want := `<html lang="` + test.want + `" dir="ltr" data-translations="` + catalogURL(test.want) + `">`
		if got := page(test.agency, test.browser); got != want {
			t.Errorf("agency %s, browser %s: got %s, want %s", test.agency, test.browser, got, want)
		}
	}
}

func TestTheCatalogIsKeptForeverOnlyUnderItsOwnVersion(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)

	res := client.Do(tests.Request(domain, catalogURL("pt-BR"))).AssertOK().
		AssertHeader("Content-Type", "application/json").
		AssertHeader("Cache-Control", "public, max-age=31536000, immutable").
		AssertHeaderMissing("Set-Cookie")
	if want, _ := i18n.Core().File("pt-BR"); res.Body != string(want) {
		t.Errorf("got %s", res.Body)
	}

	client.Do(tests.Request(domain, "/i18n/old/pt-BR.json")).AssertOK().AssertHeader("Cache-Control", "no-store")
	client.Do(tests.Request(domain, catalogURL("xx"))).AssertNotFound()
	client.Do(tests.Request(domain, strings.TrimSuffix(catalogURL("en"), ".json"))).AssertNotFound()
	client.Do(tests.Request("unknown.agency.test", catalogURL("en"))).AssertNotFound()
}

// catalogURL is the address of the texts of an application without modules.
func catalogURL(locale string) string {
	return "/i18n/" + i18n.Core().Version() + "/" + locale + ".json"
}

func TestANewLanguageReloadsThePage(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	r := tests.Request(domain, "/")
	r.Header.Set("X-Inertia", "true")
	r.Header.Set("X-Inertia-Version", "/i18n/old/pt-BR.json")

	client.Do(r).AssertStatus(http.StatusConflict).AssertHeaderPresent("X-Inertia-Location")
}

// The database names texts by key, so no compiler notices one that is missing.
func TestEveryTextNamedByTheDatabaseExists(t *testing.T) {
	db := openAs(t, tests.Shared(t).MigratorURL)
	rows, err := db.Query(`SELECT description_key FROM core.permissions
		UNION SELECT description_key FROM core.portal_policy_definitions`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			t.Fatal(err)
		}
		if count++; !i18n.Core().Has(key) {
			t.Errorf("the catalog has no %s", key)
		}
	}
	if err := rows.Err(); err != nil || count == 0 {
		t.Fatalf("got %d keys: %v", count, err)
	}
}
