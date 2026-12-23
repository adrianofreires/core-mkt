package feature_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/tests"
)

func TestOnlyDomainsOfActiveAgenciesAnswer(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)

	client.Do(tests.Request(domain, "/")).AssertOK()
	client.Do(tests.Request(domain, "/no-such-page")).AssertNotFound()
	for _, path := range []string{"/", "/favicon.ico", "/no-such-page", "/portal"} {
		client.Do(tests.Request("unknown.agency.test", path)).AssertNotFound().
			AssertHeader("Cache-Control", "no-store").AssertHeaderMissing("Set-Cookie")
	}
	client.Do(tests.Request("127.0.0.1", "/")).AssertNotFound()

	control := openAs(t, tests.Shared(t).ControlURL)
	if _, err := control.Exec(`UPDATE core.tenants SET status = 'suspended' WHERE slug = $1`, strings.ReplaceAll(domain, ".", "-")); err != nil {
		t.Fatal(err)
	}
	client.Do(tests.Request(domain, "/")).AssertNotFound()
}

func TestCertificatesAreOnlyForDomainsOfActiveAgencies(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	// The proxy asks under the name of the container.
	ask := func(domain string) *webtest.Response {
		return client.Do(tests.Request("app:8000", "/certificates/allowed?domain="+domain)).
			AssertHeader("Cache-Control", "no-store").AssertHeaderMissing("Set-Cookie")
	}

	ask(domain).AssertOK()
	for _, refused := range []string{"unknown.agency.test", "sub." + domain, "127.0.0.1", ""} {
		ask(refused).AssertNotFound()
	}

	control := openAs(t, tests.Shared(t).ControlURL)
	if _, err := control.Exec(`UPDATE core.tenants SET status = 'suspended' WHERE slug = $1`, strings.ReplaceAll(domain, ".", "-")); err != nil {
		t.Fatal(err)
	}
	ask(domain).AssertNotFound()
}

func TestScreensLinkToTheSourceCode(t *testing.T) {
	official := tests.New(t)
	official.Do(tests.Request(tests.NewAgency(t, official), "/auth/agency/login")).AssertOK().
		AssertSeeHTML("https://github.com/adrianofreires/core-mkt")

	changed := tests.New(t, laraveltest.Env(map[string]string{"SOURCE_URL": "https://git.example.com/our-core"}))
	changed.Do(tests.Request(tests.NewAgency(t, changed), "/auth/agency/login")).AssertOK().
		AssertSeeHTML("https://git.example.com/our-core")
}

func TestTheForwardedHostNeedsATrustedProxy(t *testing.T) {
	domain := tests.NewAgency(t, tests.New(t))
	forwarded := func(client *laraveltest.Client) *http.Request {
		r := tests.Request("proxy.internal", "/")
		r.Header.Set("X-Forwarded-Host", domain)
		r.Header.Set("X-Forwarded-Proto", "https")

		return r
	}

	stranger := tests.New(t).WithIP("203.0.113.9")
	stranger.Do(forwarded(stranger)).AssertNotFound().AssertHeaderMissing("Strict-Transport-Security")

	proxy := tests.New(t, laraveltest.Env(map[string]string{"TRUSTED_PROXIES": "10.0.0.0/8"})).WithIP("10.0.0.7")
	proxy.Do(forwarded(proxy)).AssertOK().AssertHeaderPresent("Strict-Transport-Security")
}

func TestEveryResponseCarriesTheSecurityHeaders(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)

	for _, target := range [][2]string{{domain, "/"}, {domain, "/missing"}, {domain, "/favicon.ico"}, {"unknown.agency.test", "/"}, {"127.0.0.1", "/ready"}} {
		res := client.Do(tests.Request(target[0], target[1])).
			AssertHeader("X-Frame-Options", "DENY").
			AssertHeader("X-Content-Type-Options", "nosniff").
			AssertHeader("Referrer-Policy", "same-origin").
			AssertHeaderContains("Content-Security-Policy", "default-src 'self'")
		if policy := res.Header.Get("Content-Security-Policy"); strings.Contains(policy, "unsafe") {
			t.Errorf("%v: the policy allows unsafe code: %s", target, policy)
		}
	}
}

func TestInlineTagsCarryANewNonceEachTime(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	nonce := regexp.MustCompile(`'nonce-([^']+)'`)

	seen := map[string]bool{}
	for range 2 {
		res := client.Do(tests.Request(domain, "/")).AssertOK()
		found := nonce.FindStringSubmatch(res.Header.Get("Content-Security-Policy"))
		if found == nil || seen[found[1]] {
			t.Fatalf("got nonce %v, want a new one", found)
		}
		seen[found[1]] = true
		res.AssertSeeHTML(`<meta property="csp-nonce" nonce="` + found[1] + `">`)
	}
}

func TestReadinessFollowsTheDatabase(t *testing.T) {
	database := tests.EmptyDatabase(t)
	client := tests.NewOn(t, database)

	client.Get("/up").AssertOK()
	client.Get("/ready").AssertStatus(http.StatusServiceUnavailable)
	client.Get("/").AssertStatus(http.StatusServiceUnavailable)

	client.Command("erp:migrate").AssertSuccessful()
	client.Get("/ready").AssertOK()
	client.Do(tests.Request(tests.NewAgency(t, client), "/")).AssertOK()

	// One missing Core migration is enough to refuse traffic.
	if _, err := openAs(t, database.MigratorURL).Exec(`DELETE FROM core.schema_migrations WHERE version = '0011'`); err != nil {
		t.Fatal(err)
	}
	tests.NewOn(t, database).Get("/ready").AssertStatus(http.StatusServiceUnavailable)
}

func TestNothingIsServedWithoutTheMasterKey(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"VAULT_KEYS": ""}))

	client.Get("/up").AssertOK()
	client.Get("/ready").AssertStatus(http.StatusServiceUnavailable)
}

func TestReadinessFailsWithoutTheDatabase(t *testing.T) {
	database := tests.Shared(t)
	database.AppURL = "postgres://erp_app@127.0.0.1:1/none?sslmode=disable"
	client := tests.NewOn(t, database)

	client.Get("/up").AssertOK()
	client.Get("/ready").AssertStatus(http.StatusServiceUnavailable)
}

func TestTheRequestLogNamesTheAgencyAndHidesThePath(t *testing.T) {
	var logs bytes.Buffer
	// The server makes the application's logger the default one.
	previous := slog.Default()
	slog.SetDefault(slog.New(web.LogHandler(slog.NewJSONHandler(&logs, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	logs.Reset()

	client.Do(tests.Request(domain, "/g/secret-token?email=ana@example.test")).AssertNotFound()

	if strings.Contains(logs.String(), "secret-token") || strings.Contains(logs.String(), "ana@example.test") {
		t.Errorf("the log holds data of the request: %s", logs.String())
	}
	var line map[string]any
	for text := range strings.Lines(logs.String()) {
		if err := json.Unmarshal([]byte(text), &line); err == nil && line["msg"] == "Request handled." {
			break
		}
	}
	if line["msg"] != "Request handled." || line["status"] != float64(404) {
		t.Fatalf("got no request line: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "tenant_id") {
		t.Errorf("the line does not name the agency: %s", logs.String())
	}
}
