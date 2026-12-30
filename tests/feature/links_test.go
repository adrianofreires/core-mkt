package feature_test

import (
	"context"
	"database/sql"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/provisioning"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	forgotPath      = "/auth/agency/forgot-password"
	resetPath       = "/auth/agency/reset-password"
	invitationPath  = "/auth/agency/invitation"
	invitationsPath = "/app/invitations"
	newPassword     = "a long phrase of mine"
)

var linkToken = regexp.MustCompile(`http://\S+#(\S+)`)

// lastEmail returns the newest e-mail, which must be to the given address, and the token of its link.
func lastEmail(t *testing.T, emails *mailtest.Fake, to string) (*mail.Email, string) {
	t.Helper()
	sent := emails.Emails()
	if len(sent) == 0 {
		t.Fatal("no e-mail was sent")
	}
	email := sent[len(sent)-1]
	if !email.HasTo(to) || len(email.To) != 1 {
		t.Fatalf("the e-mail went to %v, want %s", email.To, to)
	}
	link := linkToken.FindStringSubmatch(email.Text)
	if link == nil {
		t.Fatalf("the e-mail has no link:\n%s", email.Text)
	}

	return email, link[1]
}

func askReset(client *laraveltest.Client, domain, email string) *webtest.Response {
	return client.From("http://"+domain+forgotPath).Post("http://"+domain+forgotPath, url.Values{"email": {email}})
}

// openLink does what the page of a link does in the browser.
func openLink(client *laraveltest.Client, domain, path, token string) *webtest.Response {
	return client.Post("http://"+domain+path+"/open", url.Values{"token": {token}})
}

func submit(client *laraveltest.Client, domain, path string, fields url.Values) *webtest.Response {
	return client.From("http://"+domain+path).Post("http://"+domain+path, fields)
}

func TestAForgottenPasswordIsReplacedOnce(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	oldPassword := tests.NewPassword(t, client, domain)
	signedIn := tests.SignIn(t, client, domain, oldPassword)

	askReset(client.NewBrowser(), domain, "Owner@"+domain).AssertInertia("ForgotPassword")
	email, token := lastEmail(t, emails, "owner@"+domain)
	if email.From.Name != "Acme" || strings.Contains(email.HTML+email.Text+email.Subject, "Core MKT") {
		t.Errorf("the e-mail does not come from the agency: %v\n%s", email.From, email.HTML)
	}

	browser, late := client.NewBrowser(), client.NewBrowser()
	openLink(browser, domain, resetPath, token).AssertInertia("ResetPassword").AssertProp("valid", true).AssertHeader("Cache-Control", "no-store")
	openLink(late, domain, resetPath, token).AssertProp("valid", true)
	submit(browser, domain, resetPath, url.Values{"password": {"too short"}}).
		AssertProp("errors.password", "The password needs at least 12 characters")
	submit(browser, domain, resetPath, url.Values{"password": {newPassword}}).
		AssertInertia("SignIn").AssertProp("status", "Your new password is ready. Sign in with it.")

	// The link is spent, also in a window that had opened it before.
	submit(late, domain, resetPath, url.Values{"password": {"another long phrase"}}).AssertInertia("ResetPassword").AssertProp("valid", false)
	openLink(client.NewBrowser(), domain, resetPath, token).AssertProp("valid", false)

	signedIn.Do(tests.Request(domain, "/app")).AssertInertia("SignIn")
	signIn(client.NewBrowser(), domain, "owner@"+domain, oldPassword).AssertInertia("SignIn")
	tests.SignIn(t, client, domain, newPassword)
	assertAudited(t, domain, "core.auth.password_reset_requested")
	assertAudited(t, domain, "core.auth.password_reset")
}

func TestAskingForALinkDoesNotTellWhoHasAnAccount(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain, other := tests.NewAgency(t, client), tests.NewAgency(t, client)
	status := func(email string) string {
		got := askReset(client.NewBrowser(), domain, email).AssertInertia("ForgotPassword").Prop[string]("status")

		return strings.ReplaceAll(got, email, "[email]")
	}

	unknown, elsewhere := status("nobody@"+domain), status("owner@"+other)
	emails.AssertNothingSent()
	if known := status("owner@" + domain); known != unknown || known != elsewhere {
		t.Errorf("the answers differ:\n%s\n%s\n%s", known, unknown, elsewhere)
	}
	lastEmail(t, emails, "owner@"+domain)
}

func TestALinkStopsWorking(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	for name, stop := range map[string]func(domain string){
		"when it expires":            func(domain string) { asSystem(t, domain, `UPDATE core.password_resets SET expires_at = NOW()`) },
		"when a newer one is sent":   func(domain string) { askReset(client.NewBrowser(), domain, "owner@"+domain) },
		"when the password changes":  func(domain string) { tests.NewPassword(t, client, domain) },
		"when the person is stopped": func(domain string) { asSystem(t, domain, `UPDATE core.memberships SET status = 'suspended'`) },
	} {
		t.Run(name, func(t *testing.T) {
			domain := tests.NewAgency(t, client)
			askReset(client.NewBrowser(), domain, "owner@"+domain)
			_, token := lastEmail(t, emails, "owner@"+domain)
			browser := client.NewBrowser()
			openLink(browser, domain, resetPath, token).AssertProp("valid", true)

			stop(domain)
			browser.Do(tests.Request(domain, resetPath)).AssertProp("valid", false)
			submit(browser, domain, resetPath, url.Values{"password": {newPassword}}).AssertInertia("ResetPassword").AssertProp("valid", false)
			signIn(client.NewBrowser(), domain, "owner@"+domain, newPassword).AssertInertia("SignIn")
		})
	}

	// A link of one agency is worth nothing at another, and neither is an invented one.
	first, second := tests.NewAgency(t, client), tests.NewAgency(t, client)
	askReset(client.NewBrowser(), first, "owner@"+first)
	_, token := lastEmail(t, emails, "owner@"+first)
	openLink(client.NewBrowser(), second, resetPath, token).AssertProp("valid", false)
	openLink(client.NewBrowser(), first, resetPath, "invented").AssertProp("valid", false)
	client.NewBrowser().Do(tests.Request(first, resetPath)).AssertProp("valid", false)
}

func TestLinksAreLimitedPerAddress(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	for range 6 {
		askReset(client.NewBrowser(), domain, "owner@"+domain)
	}
	if sent := len(emails.Emails()); sent != 5 {
		t.Errorf("%d e-mails were sent, want 5", sent)
	}
	if got := askReset(client.NewBrowser(), domain, "owner@"+domain).Prop[string]("errors.form"); !strings.Contains(got, "Too many attempts") {
		t.Errorf("got %q", got)
	}
}

// inviteTo invites email as an owner and returns the token of the link.
func inviteTo(t *testing.T, owner *laraveltest.Client, emails *mailtest.Fake, domain, email string) string {
	t.Helper()
	role := owner.Do(tests.Request(domain, invitationsPath)).AssertInertia("Invitations").Prop[string]("roles.0.id")
	submit(owner, domain, invitationsPath, url.Values{"email": {email}, "role": {role}}).AssertInertia("Invitations").
		AssertProp("invitations.0.email", strings.ToLower(email)).AssertProp("invitations.0.sent", true)
	_, token := lastEmail(t, emails, strings.ToLower(email))

	return token
}

func TestSomeoneNewJoinsTheTeam(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	owner := tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))
	token := inviteTo(t, owner, emails, domain, "Bia@"+domain)

	browser := client.NewBrowser()
	openLink(browser, domain, invitationPath, token).AssertInertia("AcceptInvitation").
		AssertProp("invitation.email", "bia@"+domain).AssertProp("invitation.known", false)
	submit(browser, domain, invitationPath, url.Values{"name": {"  "}, "password": {newPassword}}).AssertProp("errors.name", "The name field is required.")
	submit(browser, domain, invitationPath, url.Values{"name": {"Bia"}, "password": {newPassword}}).AssertInertia("SignIn")

	tests.SignInAs(t, client, domain, "bia@"+domain, newPassword).Do(tests.Request(domain, "/app")).AssertProp("user.name", "Bia")
	openLink(client.NewBrowser(), domain, invitationPath, token).AssertProp("invitation", nil)
	owner.Do(tests.Request(domain, invitationsPath)).AssertPropCount("invitations", 0)
	submit(owner, domain, invitationsPath, url.Values{"email": {"bia@" + domain}, "role": {"any"}}).
		AssertProp("errors.email", "This person is already on the team")
	assertAudited(t, domain, "core.auth.invitation_created")
	assertAudited(t, domain, "core.auth.invitation_accepted")
}

func TestSomeoneFromAnotherAgencyJoinsWithAPasswordOfTheirOwn(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	first, second := tests.NewAgency(t, client), tests.NewAgency(t, client)
	firstPassword := tests.NewPassword(t, client, first)
	owner := tests.SignIn(t, client, second, tests.NewPassword(t, client, second))
	token := inviteTo(t, owner, emails, second, "owner@"+first)

	browser := client.NewBrowser()
	openLink(browser, second, invitationPath, token).AssertProp("invitation.known", true)
	submit(browser, second, invitationPath, url.Values{"name": {"Someone else"}, "password": {newPassword}}).AssertInertia("SignIn")

	// The name is the person's own, and each agency has its password.
	tests.SignInAs(t, client, second, "owner@"+first, newPassword).Do(tests.Request(second, "/app")).AssertProp("user.name", "Ana")
	signIn(client.NewBrowser(), second, "owner@"+first, firstPassword).AssertInertia("SignIn")
	tests.SignIn(t, client, first, firstPassword)
}

func TestAnInvitationStopsWorking(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	owner := tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))
	invitationID := func() string {
		return owner.Do(tests.Request(domain, invitationsPath)).Prop[string]("invitations.0.id")
	}
	opens := func(token string) bool {
		return openLink(client.NewBrowser(), domain, invitationPath, token).Prop[any]("invitation") != nil
	}

	token := inviteTo(t, owner, emails, domain, "caio@"+domain)
	role := owner.Do(tests.Request(domain, invitationsPath)).Prop[string]("roles.0.id")
	submit(owner, domain, invitationsPath, url.Values{"email": {"caio@" + domain}, "role": {role}}).
		AssertProp("errors.email", "This person already has an open invitation. Send it again from the list")

	asSystem(t, domain, `UPDATE core.invitations SET expires_at = NOW()`)
	if opens(token) {
		t.Error("an expired invitation works")
	}
	owner.Do(tests.Request(domain, invitationsPath)).AssertProp("invitations.0.expired", true)

	owner.Post("http://"+domain+invitationsPath+"/"+invitationID()+"/resend", nil).AssertProp("invitations.0.expired", false)
	_, renewed := lastEmail(t, emails, "caio@"+domain)
	if opens(token) || !opens(renewed) {
		t.Error("sending again must replace the link")
	}

	// Whoever had the page open cannot use it after the invitation is cancelled.
	browser := client.NewBrowser()
	openLink(browser, domain, invitationPath, renewed)
	id := invitationID()
	other := tests.NewAgency(t, client)
	stranger := tests.SignIn(t, client, other, tests.NewPassword(t, client, other))
	stranger.Delete("http://" + other + invitationsPath + "/" + id).AssertNotFound()
	stranger.Post("http://"+other+invitationsPath+"/"+id+"/resend", nil).AssertNotFound()
	openLink(stranger.NewBrowser(), other, invitationPath, renewed).AssertProp("invitation", nil)
	owner.Delete("http://"+domain+invitationsPath+"/"+id).AssertPropCount("invitations", 0)
	submit(browser, domain, invitationPath, url.Values{"name": {"Caio"}, "password": {newPassword}}).
		AssertInertia("AcceptInvitation").AssertProp("invitation", nil)
	owner.Delete("http://" + domain + invitationsPath + "/" + id).AssertNotFound()
	assertAudited(t, domain, "core.auth.invitation_revoked")
}

func TestOnlyWhoManagesTheTeamInvites(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	owner := tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))
	ownerRole := owner.Do(tests.Request(domain, invitationsPath)).Prop[string]("roles.0.id")

	// Someone who manages the team, but holds fewer permissions than the owner.
	managerRole, err := auth.NewUUIDv7()
	if err != nil {
		t.Fatal(err)
	}
	asSystem(t, domain, `INSERT INTO core.roles (id, tenant_id, slug, custom_name, actor_scope) VALUES ($1, $2, 'manager', 'Manager', 'agency')`, managerRole, tenantOf(t, domain))
	asSystem(t, domain, `INSERT INTO core.role_permissions (tenant_id, role_id, permission_key, actor_scope) VALUES ($1, $2, 'core.memberships.manage', 'agency')`, tenantOf(t, domain), managerRole)
	asSystem(t, domain, `UPDATE core.memberships SET role_id = $1`, managerRole)

	owner.Do(tests.Request(domain, invitationsPath)).AssertPropCount("roles", 1).AssertProp("roles.0.name", "Manager")
	submit(owner, domain, invitationsPath, url.Values{"email": {"eva@" + domain}, "role": {ownerRole}}).
		AssertProp("errors.role", "You cannot give this role")

	for _, statement := range []string{
		`UPDATE core.memberships SET data_scope = 'own_only'`,
		`DELETE FROM core.role_permissions WHERE permission_key = 'core.memberships.manage' AND role_id IN (SELECT role_id FROM core.memberships)`,
	} {
		asSystem(t, domain, statement)
		owner.Do(tests.Request(domain, "/app")).AssertProp("user.hasSettings", false)
		owner.Do(tests.Request(domain, invitationsPath)).AssertForbidden()
		submit(owner, domain, invitationsPath, url.Values{"email": {"eva@" + domain}, "role": {managerRole}}).AssertForbidden()
	}
	emails.AssertNotSent[mails.Invitation]()
}

func TestAnInvitationDoesNotUndoASuspension(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	owner := tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))
	join := func() *webtest.Response {
		browser := client.NewBrowser()
		openLink(browser, domain, invitationPath, inviteTo(t, owner, emails, domain, "davi@"+domain))

		return submit(browser, domain, invitationPath, url.Values{"name": {"Davi"}, "password": {newPassword}})
	}
	change := func(status string) {
		asSystem(t, domain, `UPDATE core.memberships m SET status = $1 FROM core.users u WHERE u.id = m.user_id AND u.email LIKE 'davi@%'`, status)
	}
	join().AssertInertia("SignIn")

	change("suspended")
	submit(owner, domain, invitationsPath, url.Values{"email": {"davi@" + domain}, "role": {"any"}}).
		AssertProp("errors.email", "This person is already on the team")

	// Someone who left may come back.
	change("deactivated")
	signIn(client.NewBrowser(), domain, "davi@"+domain, newPassword).AssertInertia("SignIn")
	join().AssertInertia("SignIn")
	signIn(client.NewBrowser(), domain, "davi@"+domain, newPassword).AssertInertia("TwoFactorSetup")
}

func TestWithoutAnEmailServiceTheScreensSaySo(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_DEBUG": "false"}))
	domain := tests.NewAgency(t, client)
	owner := tests.SignIn(t, client, domain, tests.NewPassword(t, client, domain))
	const message = "This installation does not send e-mails yet. Ask whoever takes care of it for help."

	client.Do(tests.Request(domain, forgotPath)).AssertProp("available", false)
	askReset(client, domain, "owner@"+domain).AssertProp("errors.form", message)
	owner.Do(tests.Request(domain, invitationsPath)).AssertProp("available", false)
	submit(owner, domain, invitationsPath, url.Values{"email": {"bia@" + domain}, "role": {"any"}}).AssertProp("errors.form", message)

	client.CommandArgs([]string{"mail:test", "--to", "ana@example.test"}).AssertFailed()
}

func TestTheWorkerSendsTheLinks(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)

	askReset(client, domain, "owner@"+domain)
	emails.AssertNothingSent()
	client.Command("queue:work --queue=critical-auth,default --stop-when-empty").AssertSuccessful()
	lastEmail(t, emails, "owner@"+domain)
}

func TestEveryEmailExistsInEveryLanguage(t *testing.T) {
	client := tests.New(t)
	for _, locale := range i18n.Core().Locales() {
		for _, mailable := range []mail.Mailable{
			mails.Test{Locale: locale},
			mails.BackupFailed{What: mails.BackupNotSaved, Locale: locale, Server: "<b>erp</b>"},
			mails.BackupFailed{What: mails.BackupNotSent, Locale: locale, Server: "<b>erp</b>"},
			mails.PasswordReset{URL: "https://erp.test", Reset: &auth.PasswordReset{Token: "tok", Name: "<b>Ana</b>", Agency: "Acme", Locale: locale}},
			mails.Invitation{URL: "https://erp.test", Invitation: &auth.IssuedInvitation{Token: "tok", InvitedBy: "Ana", Agency: "Acme", Locale: locale}},
			mails.Reminder{URL: "https://erp.test", Mail: notices.Mail{Text: "<b>Ana</b>", Agency: "Acme", Locale: locale}},
			mails.Reminder{URL: "https://erp.test", Mail: notices.Mail{Text: "Call", Title: "<b>Ana</b>", From: "Bia", Path: "/x", Agency: "Acme", Locale: locale}},
			mails.Warning{What: mails.SecondFactorOn, To: auth.Warned{Name: "<b>Ana</b>", Agency: "Acme", Locale: locale}},
			mails.Warning{What: mails.SecondFactorOff, To: auth.Warned{Name: "<b>Ana</b>", Agency: "Acme", Locale: locale}},
			mails.Warning{What: mails.ManyPasswords, To: auth.Warned{Name: "<b>Ana</b>", Agency: "Acme", Locale: locale}, Person: "Bia", Opened: 40},
		} {
			email, err := mail.Render(client.Context(), mailable)
			if err != nil {
				t.Fatal(err)
			}
			all := email.Subject + email.HTML + email.Text
			if strings.Contains(all, "core.mail.") || strings.Contains(email.HTML, "<b>Ana") || !strings.Contains(email.HTML, `lang="`+locale+`"`) {
				t.Errorf("%s: got\n%s", locale, all)
			}
		}
	}
}

func TestTheInvitationIsInTheLanguageOfTheAgency(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	agency := agencyOn("convite.agency.test", "convite")
	agency.Locale = "pt-BR"
	database := tests.Shared(t)
	if _, err := provisioning.CreateAgency(t.Context(), openAs(t, database.ControlURL), openAs(t, database.AppURL), agency); err != nil {
		t.Fatal(err)
	}
	askReset(client, agency.Domain, agency.OwnerEmail)
	if email, _ := lastEmail(t, emails, agency.OwnerEmail); !strings.HasPrefix(email.Subject, "Escolha uma nova senha") {
		t.Errorf("got the subject %q", email.Subject)
	}
}

func TestTheDatabaseKeepsNoTokens(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	domain := tests.NewAgency(t, client)
	askReset(client, domain, "owner@"+domain)
	_, token := lastEmail(t, emails, "owner@"+domain)

	err := rls.WithSystemTx(t.Context(), openAs(t, tests.Shared(t).AppURL), tenantOf(t, domain), nil, func(ctx context.Context, tx *sql.Tx) error {
		var stored string
		err := tx.QueryRowContext(ctx, `SELECT token_hash FROM core.password_resets`).Scan(&stored)
		if stored == token || stored != auth.HashToken(token) {
			t.Errorf("the database holds %q", stored)
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
