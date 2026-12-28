// Package tests builds the application for feature tests on a throwaway
// database, logged in as erp_app as in production. Logging in as a superuser
// would skip Row-Level Security and hide isolation bugs.
package tests

import (
	"context"
	"crypto/rand"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/twofactor"
)

// Database holds the logins of one throwaway database.
type Database struct {
	// AdminURL is the superuser, whom no policy binds. It is only to prepare a test and to look at the result.
	AdminURL    string
	AppURL      string
	MigratorURL string
	ControlURL  string
}

var (
	sharedOnce sync.Once
	shared     Database
	cleanups   []func()
)

// Main runs the package's tests and then drops the database they shared.
func Main(m *testing.M) {
	code := m.Run()
	for _, cleanup := range cleanups {
		cleanup()
	}
	os.Exit(code)
}

// New returns a client of the application on the migrated database that the
// package's tests share. Writes stay there, so tests use their own agencies.
func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	sharedOnce.Do(func() {
		database, drop := createDatabase(t)
		cleanups = append(cleanups, drop)
		NewOn(t, database).Command("erp:migrate").AssertSuccessful()
		shared = database
	})
	if shared.AppURL == "" {
		t.Fatal("the shared test database could not be prepared: see the first failure")
	}

	return NewOn(t, shared, with...)
}

// NewOn returns a client of the application on the given database.
func NewOn(t testing.TB, database Database, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return NewFrom(t, bootstrap.Options(), database, with...)
}

// NewFrom returns a client of an application described by options, on the given database.
func NewFrom(t testing.TB, options laravel.Options, database Database, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_ENV":                "testing",
			"APP_DEBUG":              "true",
			"BROADCAST_CONNECTION":   "discard",
			"CACHE_STORE":            "memory",
			"DATABASE_CONTROL_URL":   database.ControlURL,
			"DATABASE_MIGRATION_URL": database.MigratorURL,
			"DATABASE_URL":           database.AppURL,
			"DB_CONNECTION":          "",
			"FEATURE_STORE":          "memory",
			"INERTIA_SSR":            "false",
			"MAIL_MAILER":            "log",
			"OTEL_SDK_DISABLED":      "true",
			"QUEUE_CONNECTION":       "sync",
			"SEARCH_ENGINE":          "database",
			"SESSION_DRIVER":         "memory",
			"SMS_SENDER":             "log",
			"VAULT_KEYS":             "test:" + strings.Repeat("A", 43) + "=",
			"WORKFLOW_STORE":         "memory",
		}),
	}, with...)

	return laraveltest.New(t, options, with...)
}

// Shared returns the logins of the database that New uses.
func Shared(t testing.TB) Database {
	t.Helper()
	New(t)

	return shared
}

// NewAgency creates an agency on a domain of its own and returns the domain.
func NewAgency(t testing.TB, client *laraveltest.Client) string {
	t.Helper()

	domain := strings.ToLower(rand.Text()[:12]) + ".agency.test"
	client.CommandArgs([]string{
		"agency:create", "--name", "Acme", "--domain", domain,
		"--owner-name", "Ana", "--owner-email", "owner@" + domain,
	}).AssertSuccessful()

	return domain
}

// Request returns a GET request for a path on a domain.
func Request(domain, path string) *http.Request {
	return httptest.NewRequest(http.MethodGet, "http://"+domain+path, nil)
}

// EmptyDatabase creates a database that has only the roles and schemas of
// database/init, as a new installation does, and drops it after the test.
func EmptyDatabase(t testing.TB) Database {
	t.Helper()

	database, drop := createDatabase(t)
	t.Cleanup(drop)

	return database
}

func createDatabase(t testing.TB) (Database, func()) {
	t.Helper()

	adminURL := os.Getenv("TEST_ADMIN_URL")
	if adminURL == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("CI=true requires TEST_ADMIN_URL to run the feature tests")
		}
		t.Skip("set TEST_ADMIN_URL (or run `make test-feature`) to execute the feature tests")
	}

	defer lockServer(t, adminURL)()

	name := "core_mkt_test_" + strings.ToLower(rand.Text()[:12])
	exec(t, adminURL, "CREATE DATABASE "+name)
	drop := func() {
		admin, err := sql.Open("pgx", adminURL)
		if err != nil {
			return
		}
		defer admin.Close()
		_, _ = admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)")
	}

	bootstrapSQL, err := os.ReadFile(filepath.Join(config.Root(), "database", "init", "01-bootstrap.sql"))
	if err != nil {
		drop()
		t.Fatal(err)
	}
	exec(t, onDatabase(t, adminURL, name, nil), string(bootstrapSQL))

	return Database{
		AdminURL:    onDatabase(t, adminURL, name, nil),
		AppURL:      onDatabase(t, adminURL, name, url.UserPassword("erp_app", "erp_app_dev_only")),
		MigratorURL: onDatabase(t, adminURL, name, url.UserPassword("erp_migrator", "erp_migrator_dev_only")),
		ControlURL:  onDatabase(t, adminURL, name, url.UserPassword("erp_control", "erp_control_dev_only")),
	}, drop
}

// lockServer waits for its turn to prepare a database, and returns the function
// that ends it. Roles belong to the whole server, so parts of the suite that run
// at the same time can't create them together.
func lockServer(t testing.TB, adminURL string) func() {
	t.Helper()

	admin, err := sql.Open("pgx", adminURL)
	if err != nil {
		t.Fatalf("preparing the test database: %v", err)
	}
	// The lock belongs to one connection, and closing it releases the lock.
	admin.SetMaxOpenConns(1)
	if _, err := admin.Exec("SELECT pg_advisory_lock(hashtext('core_mkt_tests'))"); err != nil {
		_ = admin.Close()
		t.Fatalf("preparing the test database: %v", err)
	}

	return func() { _ = admin.Close() }
}

// onDatabase returns the admin's URL pointed at another database, as another
// user when one is given.
func onDatabase(t testing.TB, adminURL, name string, user *url.Userinfo) string {
	t.Helper()

	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal("TEST_ADMIN_URL is not a URL")
	}
	u.Path = "/" + name
	if user != nil {
		u.User = user
		query := u.Query()
		query.Set("search_path", "framework")
		u.RawQuery = query.Encode()
	}

	return u.String()
}

func exec(t testing.TB, databaseURL, statement string) {
	t.Helper()

	conn, err := sql.Open("pgx", databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := conn.ExecContext(ctx, statement); err != nil {
		t.Fatalf("preparing the test database: %v", err)
	}
}

// NewPassword gives the owner of the agency on domain a new password.
func NewPassword(t testing.TB, client *laraveltest.Client, domain string) string {
	t.Helper()

	result := client.CommandArgs([]string{"user:password", "--domain", domain, "--email", "owner@" + domain}).AssertSuccessful()

	return strings.TrimSpace(result.Stdout)
}

// SignIn opens a session for the owner of the agency on domain, in a browser of its own.
func SignIn(t testing.TB, client *laraveltest.Client, domain, password string) *laraveltest.Client {
	t.Helper()

	return SignInAs(t, client, domain, "owner@"+domain, password)
}

// recoveryCodes holds the unused recovery codes of each person that SetUpTwoFactor served.
var recoveryCodes sync.Map

// SignInAs opens a session for a team member whose role requires a second factor, which it sets up
// the first time. Later it spends a recovery code, because a code of the app works once.
func SignInAs(t testing.TB, client *laraveltest.Client, domain, email, password string) *laraveltest.Client {
	t.Helper()

	browser := client.NewBrowser()
	res := browser.Post("http://"+domain+"/auth/agency/login", url.Values{"email": {email}, "password": {password}}).AssertOK()
	if _, known := recoveryCodes.Load(domain + email); known {
		res.AssertInertia("TwoFactorChallenge")
		browser.Post("http://"+domain+"/auth/agency/two-factor", url.Values{"code": {RecoveryCode(t, domain, email)}})
	} else {
		SetUpTwoFactor(t, browser, domain, email)
	}
	browser.Do(Request(domain, "/app")).AssertInertia("Home")

	return browser
}

// SetUpTwoFactor turns on the second factor of the person who has just signed in, and returns the
// secret of the authenticator app.
func SetUpTwoFactor(t testing.TB, browser *laraveltest.Client, domain, email string) string {
	t.Helper()

	setup := "http://" + domain + "/auth/agency/two-factor/setup"
	secret := browser.Get(setup).AssertInertia("TwoFactorSetup").Prop[string]("secret")
	codes := browser.Post(setup, url.Values{"code": {AppCode(t, secret, 0)}}).AssertInertia("RecoveryCodes").Prop[[]string]("codes")
	recoveryCodes.Store(domain+email, codes)

	return secret
}

// AppCode returns what the authenticator app shows some 30-second steps from now.
func AppCode(t testing.TB, secret string, steps int) string {
	t.Helper()

	code, err := twofactor.Code(secret, time.Now().Add(time.Duration(steps)*30*time.Second))
	if err != nil {
		t.Fatal(err)
	}

	return code
}

// RecoveryCode spends a recovery code of the person.
func RecoveryCode(t testing.TB, domain, email string) string {
	t.Helper()

	stored, _ := recoveryCodes.Load(domain + email)
	codes, _ := stored.([]string)
	if len(codes) == 0 {
		t.Fatalf("%s has no recovery codes", email)
	}
	recoveryCodes.Store(domain+email, codes[1:])

	return codes[0]
}
