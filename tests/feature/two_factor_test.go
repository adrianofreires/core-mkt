package feature_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	challengePath = "/auth/agency/two-factor"
	setupPath     = challengePath + "/setup"
	twoFactorPath = "/app/two-factor"
	identityPath  = "/app/identity"
	wrongCode     = "This code is wrong, expired, or was already used"

	forgetIdentity = `UPDATE core.user_sessions SET step_up_verified_at = NOW() - INTERVAL '11 minutes'`
	makeOrdinary   = `DELETE FROM core.role_permissions rp USING core.permissions p WHERE p.key = rp.permission_key AND p.is_dangerous`
)

func answer(client *laraveltest.Client, domain, code string) *webtest.Response {
	return submit(client, domain, challengePath, url.Values{"code": {code}})
}

func TestAnOwnerWithoutASecondFactorDoesNotPassTheSetup(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	browser := client.NewBrowser()
	signIn(browser, domain, "owner@"+domain, tests.NewPassword(t, client, domain)).
		AssertInertia("TwoFactorSetup").AssertProp("required", true).AssertHeader("Cache-Control", "no-store").AssertPropMissing("user")

	for _, path := range []string{"/app", "/app/sessions", invitationsPath, twoFactorPath, twoFactorPath + "/recovery-codes", challengePath} {
		browser.Do(tests.Request(domain, path)).AssertInertia("TwoFactorSetup")
	}
	for _, path := range []string{invitationsPath, identityPath, twoFactorPath, twoFactorPath + "/recovery-codes"} {
		browser.WithoutRedirects().Post("http://"+domain+path, nil).AssertRedirect(challengePath)
	}
	browser.WithoutRedirects().Delete("http://" + domain + "/app/sessions").AssertRedirect(challengePath)
	browser.GetJSON("http://" + domain + "/app").AssertStatus(http.StatusUnauthorized)

	secret := browser.Do(tests.Request(domain, setupPath)).Prop[string]("secret")
	submit(browser, domain, setupPath, url.Values{"code": {tests.AppCode(t, secret, 5)}}).
		AssertInertia("TwoFactorSetup").AssertProp("errors.code", wrongCode).AssertProp("secret", secret)
	submit(browser, domain, setupPath, url.Values{"code": {tests.AppCode(t, secret, 0)}}).
		AssertInertia("RecoveryCodes").AssertPropCount("codes", 10)
	// They are shown once.
	browser.Do(tests.Request(domain, twoFactorPath+"/recovery-codes")).AssertInertia("TwoFactor").
		AssertProp("enabled", true).AssertProp("recoveryCodesLeft", 10)
	browser.Do(tests.Request(domain, "/app")).AssertInertia("Home")
	assertAudited(t, domain, "core.auth.second_factor_enabled")
}

func TestACodeWorksOnce(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)
	owner := client.NewBrowser()
	signIn(owner, domain, "owner@"+domain, password)
	secret := tests.SetUpTwoFactor(t, owner, domain, "owner@"+domain)
	enter := func() *laraveltest.Client {
		browser := client.NewBrowser()
		signIn(browser.WithoutRedirects(), domain, "owner@"+domain, password).AssertRedirect("/app")
		browser.Do(tests.Request(domain, "/app/sessions")).AssertInertia("TwoFactorChallenge").AssertHeader("Cache-Control", "no-store")

		return browser
	}

	// The next code of the app works on one device only, and so do the codes before it.
	next := tests.AppCode(t, secret, 1)
	first, second := enter(), enter()
	answer(first, domain, next[:3]+" "+next[3:]).AssertInertia("Sessions")
	answer(second, domain, next).AssertInertia("TwoFactorChallenge").AssertProp("errors.code", wrongCode)
	answer(second, domain, tests.AppCode(t, secret, 0)).AssertProp("errors.code", wrongCode)
	// Someone who knows only the password is not one of the owner's sessions.
	owner.Do(tests.Request(domain, "/app/sessions")).AssertPropCount("sessions", 2)

	recovery := tests.RecoveryCode(t, domain, "owner@"+domain)
	answer(second, domain, strings.ToLower(recovery)).AssertInertia("Sessions")
	answer(enter(), domain, recovery).AssertInertia("TwoFactorChallenge").AssertProp("errors.code", wrongCode)
	owner.Do(tests.Request(domain, twoFactorPath)).AssertProp("recoveryCodesLeft", 9)

	for _, action := range []string{"core.auth.second_factor_passed", "core.auth.second_factor_failed", "core.auth.recovery_code_used"} {
		assertAudited(t, domain, action)
	}
}

func TestThePasswordAloneCannotReplaceTheSecondFactor(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)

	// The attacker starts the setup before the owner, and tries to finish it later.
	attacker := client.NewBrowser()
	signIn(attacker, domain, "owner@"+domain, password)
	secret := attacker.Do(tests.Request(domain, setupPath)).Prop[string]("secret")
	owner := tests.SignIn(t, client, domain, password)
	submit(attacker, domain, setupPath, url.Values{"code": {tests.AppCode(t, secret, 0)}}).AssertInertia("TwoFactorChallenge")
	answer(attacker, domain, tests.AppCode(t, secret, 0)).AssertProp("errors.code", wrongCode)
	attacker.Do(tests.Request(domain, "/app")).AssertInertia("TwoFactorChallenge")
	owner.Do(tests.Request(domain, "/app")).AssertInertia("Home")

	// Neither can whoever reads the owner's e-mail.
	askReset(client.NewBrowser(), domain, "owner@"+domain)
	_, token := lastEmail(t, emails, "owner@"+domain)
	openLink(attacker, domain, resetPath, token)
	submit(attacker, domain, resetPath, url.Values{"password": {newPassword}}).AssertInertia("SignIn")
	signIn(attacker, domain, "owner@"+domain, newPassword).AssertInertia("TwoFactorChallenge")

	attacker.Post("http://"+domain+"/auth/agency/logout", nil).AssertInertia("SignIn")
	attacker.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")
}

func TestASetupBelongsToOneSession(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)
	token := inviteTo(t, tests.SignIn(t, client, domain, password), emails, domain, "bia@"+domain)

	// Two people use the same browser.
	browser := client.NewBrowser()
	openLink(browser, domain, invitationPath, token)
	submit(browser, domain, invitationPath, url.Values{"name": {"Bia"}, "password": {newPassword}})
	signIn(browser, domain, "bia@"+domain, newPassword)
	seen := browser.Do(tests.Request(domain, setupPath)).Prop[string]("secret")
	signIn(browser, domain, "bia@"+domain, newPassword)
	if browser.Do(tests.Request(domain, setupPath)).Prop[string]("secret") == seen {
		t.Error("the next session got a key that the one before saw")
	}
}

func TestCodesCannotBeGuessed(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)
	tests.SignIn(t, client, domain, password)

	// The limit gives attempts back as time passes, and a slow machine takes that long.
	client.Freeze()
	for i := range 6 {
		browser := client.NewBrowser().WithIP("198.51.100." + string(rune('1'+i)))
		signIn(browser, domain, "owner@"+domain, password).AssertInertia("TwoFactorChallenge")
		res := answer(browser, domain, "000000")
		if i < 5 {
			res.AssertProp("errors.code", wrongCode)
		} else {
			res.AssertProp("errors.form", "Too many attempts. Try again in 1 minute")
		}
	}
}

func TestSensitiveActionsAskWhoIsThere(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	owner := tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))
	inviteTo(t, owner, emails, domain, "bia@"+domain)
	invitation := owner.Do(tests.Request(domain, invitationsPath)).Prop[string]("invitations.0.id")
	sent := len(emails.Emails())
	asSystem(t, domain, forgetIdentity)

	const needed = "Confirm that it is you to go on"
	page := owner.From("http://" + domain + invitationsPath)
	for _, path := range []string{invitationsPath, invitationsPath + "/" + invitation + "/resend", twoFactorPath, twoFactorPath + "/recovery-codes"} {
		page.Post("http://"+domain+path, nil).AssertInertia("Invitations").AssertProp("errors.identity", needed)
	}
	page.Delete("http://"+domain+twoFactorPath).AssertProp("errors.identity", needed)
	if len(emails.Emails()) != sent {
		t.Error("an e-mail left without the confirmation")
	}

	confirm := func(code string) *webtest.Response {
		return page.Post("http://"+domain+identityPath, url.Values{"code": {code}}).AssertInertia("Invitations")
	}
	confirm("000000").AssertProp("errors.code", wrongCode)
	page.Post("http://"+domain+identityPath, url.Values{"password": {"anything"}}).AssertPropMissing("errors.password")
	confirm(tests.RecoveryCode(t, domain, "owner@"+domain)).AssertPropMissing("errors.code")
	page.Post("http://"+domain+invitationsPath+"/"+invitation+"/resend", nil).AssertPropMissing("errors.identity")
	if len(emails.Emails()) != sent+1 {
		t.Error("the confirmed action did not happen")
	}

	// An owner cannot do without it, but can change the app and the codes.
	page.Delete("http://"+domain+twoFactorPath).AssertProp("errors.form", "Your role gives access to sensitive settings, so it cannot be turned off.")
	owner.Post("http://"+domain+twoFactorPath+"/recovery-codes", nil).AssertInertia("RecoveryCodes").AssertPropCount("codes", 10)
}

func TestChangingTheAppEndsTheOtherSessions(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)
	owner, phone := tests.SignIn(t, client, domain, password), tests.SignIn(t, client, domain, password)

	// Nobody can start the setup by its address.
	owner.Do(tests.Request(domain, setupPath)).AssertInertia("TwoFactor")
	secret := owner.Post("http://"+domain+twoFactorPath, nil).AssertInertia("TwoFactorSetup").AssertProp("required", false).Prop[string]("secret")

	asSystem(t, domain, `UPDATE core.user_sessions SET step_up_verified_at = NOW() - INTERVAL '31 minutes'`)
	submit(owner, domain, setupPath, url.Values{"code": {tests.AppCode(t, secret, 0)}}).AssertInertia("TwoFactor").
		AssertProp("errors.form", "The setup took too long. Start it again.")

	asSystem(t, domain, `UPDATE core.user_sessions SET step_up_verified_at = NOW()`)
	old := tests.RecoveryCode(t, domain, "owner@"+domain)
	tests.SetUpTwoFactor(t, owner, domain, "owner@"+domain)
	phone.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")
	owner.Do(tests.Request(domain, "/app")).AssertInertia("Home")
	browser := client.NewBrowser()
	signIn(browser, domain, "owner@"+domain, password)
	answer(browser, domain, old).AssertProp("errors.code", wrongCode)
	assertAudited(t, domain, "core.auth.second_factor_replaced")
}

func TestTheSecondFactorIsOptionalForTheRestOfTheTeam(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)
	asSystem(t, domain, makeOrdinary)

	member, phone := client.NewBrowser(), client.NewBrowser()
	signIn(member, domain, "owner@"+domain, password).AssertInertia("Home").AssertProp("user.hasSecondFactor", false)
	signIn(phone, domain, "owner@"+domain, password).AssertInertia("Home")
	member.Do(tests.Request(domain, twoFactorPath)).AssertProp("enabled", false).AssertProp("required", false)

	// Whoever finds the computer unlocked cannot turn it on with their own phone.
	asSystem(t, domain, forgetIdentity)
	page := member.From("http://" + domain + twoFactorPath)
	page.Post("http://"+domain+twoFactorPath, nil).AssertProp("errors.identity", "Confirm that it is you to go on")
	page.Post("http://"+domain+identityPath, url.Values{"password": {"wrong"}}).AssertProp("errors.password", "The password is wrong")
	page.Post("http://"+domain+identityPath, url.Values{"password": {password}}).AssertInertia("TwoFactor").AssertPropMissing("errors.password")
	member.Post("http://"+domain+twoFactorPath, nil).AssertInertia("TwoFactorSetup")
	tests.SetUpTwoFactor(t, member, domain, "owner@"+domain)

	// It counts at once on every device.
	phone.Do(tests.Request(domain, "/app")).AssertInertia("TwoFactorChallenge")
	member.Delete("http://"+domain+twoFactorPath).AssertInertia("TwoFactor").AssertProp("enabled", false)
	signIn(client.NewBrowser(), domain, "owner@"+domain, password).AssertInertia("Home")

	// So does a role that requires it.
	asSystem(t, domain, `INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope)
		SELECT tenant_id, id, 'core.roles.manage', 'agency' FROM core.roles WHERE actor_scope = 'agency'`)
	member.Do(tests.Request(domain, "/app")).AssertInertia("TwoFactorSetup")
}

func TestTheOperatorResetsALostSecondFactor(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	password := tests.NewPassword(t, client, domain)
	owner := tests.SignIn(t, client, domain, password)
	reset := func(email string) *laraveltest.CommandResult {
		return client.CommandArgs([]string{"user:reset-two-factor", "--domain", domain, "--email", email})
	}

	reset("nobody@" + domain).AssertFailed()
	reset("Owner@" + domain).AssertSuccessful()
	reset("owner@" + domain).AssertFailed()
	owner.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")
	signIn(client.NewBrowser(), domain, "owner@"+domain, password).AssertInertia("TwoFactorSetup")
	assertAudited(t, domain, "core.auth.second_factor_reset")
}

func TestTheDatabaseKeepsNoSecondFactorInTheClear(t *testing.T) {
	client := tests.New(t)
	domain := tests.NewAgency(t, client)
	browser := client.NewBrowser()
	signIn(browser, domain, "owner@"+domain, tests.NewPassword(t, client, domain))
	secret := tests.SetUpTwoFactor(t, browser, domain, "owner@"+domain)
	code := tests.RecoveryCode(t, domain, "owner@"+domain)

	err := rls.WithSystemTx(t.Context(), openAs(t, tests.Shared(t).AppURL), tenantOf(t, domain), nil, func(ctx context.Context, tx *sql.Tx) error {
		var stored string
		err := tx.QueryRowContext(ctx, `
			SELECT encode(f.ciphertext, 'escape') || string_agg(c.code_hash, ' ')
			FROM core.user_second_factors f JOIN core.recovery_codes c USING (tenant_id, user_id) GROUP BY f.ciphertext`).Scan(&stored)
		if strings.Contains(stored, secret) || strings.Contains(stored, strings.ReplaceAll(code, "-", "")) || stored == "" {
			t.Errorf("the database holds %q", stored)
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
