package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/mail"

	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/tests"
)

// warned counts the warnings of a kind that went to someone.
func (a *agencyTeam) warned(what, to string) (n int) {
	a.t.Helper()
	for _, sent := range a.emails.Sent[mails.Warning]() {
		if sent.Mailable.What == what && sent.Email.HasTo(to) {
			n++
		}
	}

	return n
}

func TestTheVaultWaitsForTheSecondFactor(t *testing.T) {
	const (
		personFirst = "This role opens the passwords of clients. Before receiving it, the person has to turn on two-step verification in their own account."
		roleFirst   = "Somebody with this role has no two-step verification. Before the role opens the passwords of clients, each person has to turn it on in their own account."
	)
	a := newTeamOn(t, tests.New(t, vaultOn()))
	a.join("bia", "Team member")
	a.owner.From(a.url(rolesPath)).Post(a.url(rolesPath), url.Values{
		"name": {"Keeper"}, "dataScope": {"all"}, "permissions[]": {"core.parties.read", "core.accesses.read"},
	}).AssertPropMissing("errors.form").AssertPropMissing("errors.name")
	bia, member := a.member("bia"), a.role("Team member")
	vaultRoles := func() int {
		return countRows(t, a.domain, `
			SELECT count(*) FROM core.memberships m JOIN core.role_permissions rp ON rp.tenant_id = m.tenant_id AND rp.role_id = m.role_id
			WHERE rp.permission_key LIKE 'core.accesses.%' AND m.user_id IN (SELECT id FROM core.users WHERE email LIKE 'bia@%')`)
	}

	// Whoever knows only the password of Bia would set up the second factor in her place, and open the vault.
	for _, role := range []string{"Keeper", "Owner"} {
		a.giveAccess(a.owner, bia, a.role(role), "all").AssertProp("errors.role", personFirst)
	}
	a.owner.From(a.url(rolesPath+"/"+member)).Put(a.url(rolesPath+"/"+member), url.Values{
		"name": {"Team member"}, "dataScope": {"all"}, "permissions[]": {"core.parties.read", "core.accesses.read"},
	}).AssertProp("errors.form", roleFirst)
	if n := vaultRoles(); n != 0 {
		t.Fatalf("Bia got %d permissions of the vault without a second factor", n)
	}
	// A role that nobody without a second factor has changes as before.
	a.owner.From(a.url(rolesPath+"/"+a.role("Keeper"))).Put(a.url(rolesPath+"/"+a.role("Keeper")), url.Values{
		"name": {"Keeper"}, "dataScope": {"all"}, "permissions[]": {"core.parties.read", "core.accesses.read", "core.accesses.write"},
	}).AssertPropMissing("errors.form")

	// She turns it on herself, and hears about it by e-mail. So would she if it were somebody else.
	browser := a.client.NewBrowser()
	signIn(browser, a.domain, a.email("bia"), newPassword).AssertInertia("Home")
	browser.Post(a.url(twoFactorPath), nil).AssertInertia("TwoFactorSetup")
	tests.SetUpTwoFactor(t, browser, a.domain, a.email("bia"))
	if n := a.warned(mails.SecondFactorOn, a.email("bia")); n != 1 {
		t.Errorf("Bia got %d warnings that the second factor is on, want 1", n)
	}
	a.emails.AssertSent[mails.Warning](func(m mails.Warning, email *mail.Email) bool {
		return email.HasTo(a.email("bia")) && strings.Contains(email.Subject, "Two-step verification was turned on") &&
			strings.Contains(email.Text, "If it was not you, somebody knows your password")
	})
	a.giveAccess(a.owner, bia, a.role("Keeper"), "all").AssertPropMissing("errors.role")
	if n := vaultRoles(); n != 2 {
		t.Fatalf("with a second factor, Bia has %d permissions of the vault, want 2", n)
	}

	// Taking it away tells her too, whoever does it.
	a.owner.From(a.url(teamPath+"/"+bia+"/access")).Delete(a.url(teamPath+"/"+bia+"/two-factor")).AssertInertia("Member").AssertProp("member.hasSecondFactor", false)
	if n := a.warned(mails.SecondFactorOff, a.email("bia")); n != 1 {
		t.Errorf("Bia got %d warnings that the second factor is gone, want 1", n)
	}
	a.client.CommandArgs([]string{"user:reset-two-factor", "--domain", a.domain, "--email", a.email("owner")}).AssertSuccessful()
	if n := a.warned(mails.SecondFactorOff, a.email("owner")); n != 1 {
		t.Errorf("the owner got %d warnings after the operator took the second factor away, want 1", n)
	}
}

func TestSomeoneWhoOpensManyPasswordsIsStopped(t *testing.T) {
	a := newTeamOn(t, tests.New(t, vaultOn()))
	client := a.newClient(a.owner, "Aurora")
	access := a.newAccess(a.owner, client, "Instagram", nil)
	// What the record would have after so many passwords, without waiting for the limit of each minute.
	opened := func(times int, ago string) {
		t.Helper()
		asSystem(t, a.domain, `
			INSERT INTO core.client_access_log (id, tenant_id, party_id, access_id, access_name, deed, only_some, actor_type, user_id, created_at)
			SELECT gen_random_uuid(), a.tenant_id, a.party_id, a.id, a.name, 'seen', FALSE, 'agency_member', u.id, NOW() - $2::interval
			FROM core.client_accesses a, core.users u, generate_series(1, $1::int) WHERE u.email LIKE 'owner@%'`, times, ago)
	}
	lines := func() int {
		return countRows(t, a.domain, `SELECT count(*) FROM core.client_access_log WHERE deed IN ('seen', 'copied')`)
	}

	opened(accesses.RevealsWorthAWarning-2, "10 minutes")
	a.see(a.owner, access)
	if n := a.warned(mails.ManyPasswords, a.email("owner")); n != 0 {
		t.Fatalf("the owners got %d warnings before the limit", n)
	}
	// The owners hear once, and the person goes on.
	a.see(a.owner, access)
	a.see(a.owner, access)
	if n := a.warned(mails.ManyPasswords, a.email("owner")); n != 1 {
		t.Fatalf("the owners got %d warnings, want 1", n)
	}
	a.emails.AssertSent[mails.Warning](func(m mails.Warning, email *mail.Email) bool {
		return m.What == mails.ManyPasswords && m.Opened == accesses.RevealsWorthAWarning && strings.Contains(email.Text, "40 times in the last hour") &&
			!strings.Contains(email.Text, trigo) && !strings.Contains(email.Text, "Instagram")
	})

	// At the limit of the day the vault stops, says why, and writes nothing.
	opened(accesses.DailyReveals-lines(), "20 hours")
	before := lines()
	for _, copied := range []bool{false, true} {
		a.reveal(a.owner, access, copied).AssertStatus(http.StatusUnprocessableEntity).AssertDontSee(trigo).
			AssertSee("You opened many passwords in the last 24 hours")
	}
	if after := lines(); after != before {
		t.Errorf("a refusal left %d lines in the record", after-before)
	}
	// It is by person, and what is older than a day no longer counts.
	if shown := a.see(a.custodian("bia", "core.accesses.read"), access); shown.Password != trigo {
		t.Errorf("Bia got %+v", shown)
	}
}

func TestAnAccessRefusesWhatTheDatabaseCannotKeep(t *testing.T) {
	const refused = "This text has a character that cannot be kept. Type it again."
	a := newTeamOn(t, tests.New(t, vaultOn()))
	client := a.newClient(a.owner, "Aurora")

	for field, body := range map[string]map[string]any{
		"name":             {"name": "Insta\x00gram"},
		"username":         {"username": "padaria\x00"},
		"secrets.note":     {"secrets": map[string]string{"password": trigo, "note": "a\x00b"}},
		"secrets.password": {"secrets": map[string]string{"password": "a\x00b"}},
	} {
		res := a.keepAccess(a.owner, http.MethodPost, client+"/accesses", body)
		if got := res.Prop[map[string]string]("errors")[field]; res.Status != http.StatusOK || got != refused {
			t.Errorf("%s: got %d and %q, want the refusal", field, res.Status, got)
		}
	}
	if names := a.accesses(a.owner, client); len(names) != 0 {
		t.Errorf("got %d accesses, want none", len(names))
	}
}
