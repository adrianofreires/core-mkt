package feature_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/provisioning"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const loginPath = "/auth/agency/login"

func signIn(client *laraveltest.Client, domain, email, password string) *webtest.Response {
	return client.From("http://"+domain+loginPath).
		Post("http://"+domain+loginPath, url.Values{"email": {email}, "password": {password}})
}

// asSystem runs a statement inside the agency on domain, as the Core does.
func asSystem(t *testing.T, domain, statement string, args ...any) {
	t.Helper()
	tenantID := tenantOf(t, domain)
	err := rls.WithSystemTx(t.Context(), openAs(t, tests.Shared(t).AppURL), tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, statement, args...)
		if err != nil {
			return err
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			t.Errorf("no row changed: %s", statement)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// assertAudited reads the audit trail as the team does.
func assertAudited(t *testing.T, domain, action string) {
	t.Helper()
	ctx := sdk.WithTenantContext(t.Context(), sdk.TenantContext{TenantID: tenantOf(t, domain), ActorType: sdk.ActorAgencyMember, DataScope: sdk.DataScopeAll})
	err := rls.WithTenantTx(ctx, openAs(t, tests.Shared(t).AppURL), nil, func(ctx context.Context, tx *sql.Tx) error {
		var count int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM core.audit_logs WHERE action = $1`, action).Scan(&count)
		if err == nil && count == 0 {
			t.Errorf("the audit trail has no %s", action)
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func tenantOf(t *testing.T, domain string) string {
	t.Helper()

	return tenantIn(t, tests.Shared(t), domain)
}

func tenantIn(t *testing.T, database tests.Database, domain string) (id string) {
	t.Helper()
	err := openAs(t, database.ControlURL).QueryRow(`SELECT tenant_id FROM core.tenant_domains WHERE hostname = $1`, domain).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}

	return id
}

func TestTheTeamSignsInAndOut(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)

	client.Do(tests.Request(domain, "/")).AssertInertia("SignIn").AssertTitle("Sign in · Acme").AssertHeader("Cache-Control", "no-store")
	client.WithoutRedirects().Do(tests.Request(domain, "/app/sessions?from=mail")).AssertRedirect(loginPath)

	// E-mails ignore case, and the person lands on the page they asked for first.
	res := signIn(client.WithoutRedirects(), domain, "OWNER@"+domain, password).AssertRedirect("/app/sessions?from=mail")
	cookie := res.Cookie("coremkt_session")
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Domain != "" || cookie.Path != "/" {
		t.Fatalf("got the cookie %v", cookie)
	}
	// Only the password is not enough for an owner.
	client.Do(tests.Request(domain, "/app")).AssertInertia("TwoFactorSetup")
	tests.SetUpTwoFactor(t, client, domain, "owner@"+domain)
	client.Do(tests.Request(domain, "/app")).AssertOK().AssertInertia("Home").
		AssertProp("user.email", "owner@"+domain).AssertHeader("Cache-Control", "no-store")
	client.Do(tests.Request(domain, loginPath)).AssertInertia("Home")

	client.Post("http://"+domain+"/auth/agency/logout", nil).AssertInertia("SignIn")
	client.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")

	// A copy of the cookie is worth nothing after signing out.
	stolen := client.NewBrowser()
	stolen.SetCookie(cookie.Name, cookie.Value)
	stolen.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")

	for _, action := range []string{"core.auth.signed_in", "core.auth.signed_out", "core.auth.password_set"} {
		assertAudited(t, domain, action)
	}
}

func TestTheSessionCookieIsLockedToTheHostOverHTTPS(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"TRUSTED_PROXIES": "10.0.0.0/8"})).WithIP("10.0.0.7").
		WithHeader("X-Forwarded-Proto", "https")
	domain := tests.NewAgency(t, client)

	res := signIn(client.WithoutRedirects(), domain, "owner@"+domain, tests.NewPassword(t, client, domain))
	if cookie := res.Cookie("__Host-coremkt_session"); cookie == nil || !cookie.Secure || cookie.Domain != "" || cookie.Path != "/" {
		t.Errorf("got the cookie %v", cookie)
	}
}

func TestARefusalDoesNotTellWhoHasAnAccount(t *testing.T) {
	client := tests.New(t)
	domain, other := tests.NewAgency(t, client), tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)
	const message = "The e-mail or the password is wrong"

	signIn(client.NewBrowser(), domain, "owner@"+domain, "wrong").AssertInertia("SignIn").AssertProp("errors.form", message)
	signIn(client.NewBrowser(), domain, "nobody@"+domain, "wrong").AssertProp("errors.form", message)
	// This owner never got a password.
	signIn(client.NewBrowser(), other, "owner@"+other, password).AssertProp("errors.form", message)
	// This one belongs to another agency.
	signIn(client.NewBrowser(), other, "owner@"+domain, password).AssertProp("errors.form", message)
	assertAudited(t, domain, "core.auth.sign_in_failed")
}

func TestRepeatedAttemptsAreRefused(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)

	// The limit gives attempts back as time passes, and a slow machine takes that long.
	client.Freeze()
	for range 5 {
		signIn(client, domain, "owner@"+domain, "wrong").AssertProp("errors.form", "The e-mail or the password is wrong")
	}
	signIn(client, domain, "owner@"+domain, password).AssertInertia("SignIn").
		AssertProp("errors.form", "Too many attempts. Try again in 1 minute")

	// Whoever attacks from elsewhere does not lock the owner out.
	signIn(client.NewBrowser().WithIP("198.51.100.7"), domain, "owner@"+domain, password).AssertInertia("TwoFactorSetup")
}

func TestAnAccountIsProtectedFromManyNetworks(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	attempt := func(network int) string {
		browser := client.NewBrowser().WithIP(fmt.Sprintf("198.51.100.%d", network))

		return signIn(browser, domain, "owner@"+domain, "wrong").Prop[string]("errors.form")
	}

	// The limit gives an attempt back every 72 seconds, and a slow machine takes that long.
	client.Freeze()
	for i := range 50 {
		if got := attempt(i / 5); strings.Contains(got, "Too many") {
			t.Fatalf("attempt %d: got %q", i+1, got)
		}
	}
	if got := attempt(200); !strings.Contains(got, "Too many") {
		t.Errorf("got %q, want a refusal", got)
	}
}

func TestAnEndedSessionStopsAtOnce(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)
	desk, phone, tablet := tests.SignIn(t, client, domain, password), tests.SignIn(t, client, domain, password), tests.SignIn(t, client, domain, password)

	type session struct {
		ID      string `json:"id"`
		Current bool   `json:"current"`
	}
	current := func(browser *laraveltest.Client) string {
		for _, s := range browser.Do(tests.Request(domain, "/app/sessions")).AssertPropCount("sessions", 3).Prop[[]session]("sessions") {
			if s.Current {
				return s.ID
			}
		}
		t.Fatal("no session is the current one")

		return ""
	}

	desk.Delete("http://"+domain+"/app/sessions/"+current(phone)).AssertInertia("Sessions").AssertPropCount("sessions", 2)
	phone.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")
	tablet.Do(tests.Request(domain, "/app")).AssertInertia("Home")

	desk.Delete("http://"+domain+"/app/sessions").AssertPropCount("sessions", 1)
	tablet.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")
	desk.Do(tests.Request(domain, "/app")).AssertInertia("Home")

	// Nobody can end, or learn about, a session of someone else.
	other := tests.NewAgency(t, client)
	stranger := tests.SignIn(t, client, other, tests.NewPassword(t, client, other))
	id := desk.Do(tests.Request(domain, "/app/sessions")).Prop[[]session]("sessions")[0].ID
	stranger.Delete("http://" + other + "/app/sessions/" + id).AssertNotFound()
	stranger.Delete("http://" + other + "/app/sessions/not-an-id").AssertNotFound()
	desk.Do(tests.Request(domain, "/app")).AssertInertia("Home")

	// A new password ends every session.
	tests.NewPassword(t, client, domain)
	desk.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")
}

func TestASessionStopsWithItsOwnerOrItsTime(t *testing.T) {
	client := tests.New(t)
	for name, statement := range map[string]string{
		"suspended": `UPDATE core.memberships SET status = 'suspended'`,
		"idle":      `UPDATE core.user_sessions SET last_active_at = NOW() - INTERVAL '25 hours'`,
		"expired":   `UPDATE core.user_sessions SET expires_at = NOW()`,
	} {
		t.Run(name, func(t *testing.T) {
			domain := tests.NewAgency(t, client)
			browser := tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))
			asSystem(t, domain, statement)
			browser.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")
		})
	}
}

func TestOneAgencyDoesNotOpenAnother(t *testing.T) {
	client := tests.New(t)
	first, second := tests.NewAgency(t, client), agencyOn("shared-owner.agency.test", "shared-owner")
	second.OwnerEmail = "owner@" + first
	second.Locale = "pt-BR"
	database := tests.Shared(t)
	if _, err := provisioning.CreateAgency(t.Context(), openAs(t, database.ControlURL), openAs(t, database.AppURL), second); err != nil {
		t.Fatal(err)
	}
	password := tests.NewPassword(t, client, first)

	// The same person has a password for each agency (EM-44), and reads the refusal in its language.
	signIn(client.NewBrowser(), second.Domain, "owner@"+first, password).
		AssertProp("errors.form", "O e-mail ou a senha está errado")
	// The test browser sends its cookies to any host. A real one would not.
	tests.SignIn(t, client, first, password).Do(tests.Request(second.Domain, "/app")).AssertInertia("SignIn")
}

func TestThePortalHasNoPagesYet(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	if _, err := openAs(t, tests.Shared(t).ControlURL).Exec(`UPDATE core.tenant_domains SET host_scope = 'portal_only' WHERE hostname = $1`, domain); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/app", loginPath} {
		client.Do(tests.Request(domain, path)).AssertNotFound()
	}
}

func TestTheSetPasswordCommandReportsMistakes(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)

	client.CommandArgs([]string{"user:password", "--domain", "unknown.agency.test", "--email", "owner@" + domain}).AssertFailed()
	client.CommandArgs([]string{"user:password", "--domain", domain, "--email", "nobody@" + domain}).AssertFailed()
}
