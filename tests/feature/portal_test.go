package feature_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/provisioning"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	portalPath       = "/portal"
	portalSignIn     = "/auth/portal/login"
	portalInvitation = "/auth/portal/invitation"
	portalSettings   = "/app/settings/portal"
)

func portalIn(mode string, testers ...string) laraveltest.Option {
	return laraveltest.Env(map[string]string{"CLIENT_PORTAL": mode, "CLIENT_PORTAL_TESTERS": strings.Join(testers, ", ")})
}

func newPortalTeam(t *testing.T, with ...laraveltest.Option) *agencyTeam {
	t.Helper()
	a := newProjectTeam(t, append([]laraveltest.Option{portalIn("on")}, with...)...)
	a.turnArea(true)

	return a
}

func (a *agencyTeam) turnArea(on bool) *webtest.Response {
	a.t.Helper()

	return a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/brand", map[string]any{"on": on}).AssertPropMissing("errors.form")
}

// contactOf creates a contact with an e-mail, and returns its address inside the page of the client.
func (a *agencyTeam) contactOf(client, name, email string) string {
	a.t.Helper()
	for _, contact := range a.post(a.owner, client+"/contacts", url.Values{"name": {name}, "email": {email}}).AssertInertia("Client").Prop[[]listed]("contacts") {
		if contact.Name == name {
			return client + "/contacts/" + contact.ID
		}
	}
	a.t.Fatalf("%s is not a contact of the client", name)

	return ""
}

func (a *agencyTeam) inviteContact(contact string, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"areas": []string{"brand"}, "note": ""}
	maps.Copy(body, more)

	return a.sendJSON(a.owner, http.MethodPost, contact+"/portal", body)
}

// invited returns the token of the invitation of a contact.
func (a *agencyTeam) invited(contact, email string, more map[string]any) string {
	a.t.Helper()
	a.inviteContact(contact, more).AssertProp("status", "The invitation was sent.")
	_, token := lastEmail(a.t, a.emails, email)

	return token
}

// enters accepts an invitation, which signs the person in.
func (a *agencyTeam) enters(token string) *laraveltest.Client {
	a.t.Helper()
	browser := a.client.NewBrowser()
	openLink(browser, a.domain, portalInvitation, token).AssertInertia("AcceptInvitation")
	submit(browser, a.domain, portalInvitation, url.Values{"password": {newPassword}}).AssertInertia("PortalHome")

	return browser
}

// contact invites someone new, who enters.
func (a *agencyTeam) contact(client, name string) (browser *laraveltest.Client, address string) {
	a.t.Helper()
	email := strings.ToLower(name) + "@client-" + a.domain
	address = a.contactOf(client, name, email)

	return a.enters(a.invited(address, email, nil)), address
}

func (a *agencyTeam) signInPortal(browser *laraveltest.Client, email, password string) *webtest.Response {
	return submit(browser, a.domain, portalSignIn, url.Values{"email": {email}, "password": {password}})
}

// inPortal sends a form of a page of the portal.
func (a *agencyTeam) inPortal(browser *laraveltest.Client, method, path string, body map[string]any) *webtest.Response {
	a.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	request := httptest.NewRequest(method, a.url(path), strings.NewReader(string(raw)))
	request.Header.Set("Content-Type", "application/json")

	return browser.From(a.url(portalPath + "/account")).Do(request)
}

func (a *agencyTeam) accessOf(contact string) (one auth.PortalContact) {
	a.t.Helper()
	client, id, _ := strings.Cut(contact, "/contacts/")
	one = a.open(a.owner, client+"/contacts").AssertInertia("Client").Prop[map[string]auth.PortalContact]("portal.accesses")[id]
	one.Contact = ""

	return one
}

func (a *agencyTeam) assertOut(what string, browser *laraveltest.Client) {
	a.t.Helper()
	if page := a.open(browser, portalPath); !strings.Contains(page.Body, `"component":"SignIn"`) {
		a.t.Errorf("%s: they still see %d %.200s", what, page.Status, page.Body)
	}
}

// previews has the session of the agency in the portal, as a contact or as someone with every area.
func (a *agencyTeam) previews(browser *laraveltest.Client, client, contact string) *laraveltest.Client {
	a.t.Helper()
	raw, _ := json.Marshal(map[string]string{"contact": contact})
	request := httptest.NewRequest(http.MethodPost, a.url(client+"/preview"), strings.NewReader(string(raw)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Inertia", "true")
	answer := browser.From(a.url(client + "/contacts")).Do(request)
	at, err := url.Parse(answer.Header.Get("X-Inertia-Location"))
	if err != nil || at.Fragment == "" || at.Path != "/auth/portal/enter" {
		a.t.Fatalf("the preview answered %d and goes to %q", answer.Status, at)
	}
	viewer := a.client.NewBrowser()
	openLink(viewer, a.domain, at.Path, at.Fragment).AssertInertia("PortalHome").AssertProp("portal.preview", true)
	openLink(a.client.NewBrowser(), a.domain, at.Path, at.Fragment).AssertInertia("PortalEnter")

	return viewer
}

func TestThePortalStaysClosedUntilTheServerOpensIt(t *testing.T) {
	a := newProjectTeam(t)
	client := a.newClient(a.owner, "Aurora")
	contact := a.newContact(a.owner, client, "Marina")

	for _, path := range []string{portalPath, portalPath + "/brand", portalPath + "/account", portalSignIn, portalInvitation, "/auth/portal/forgot-password", "/auth/portal/enter"} {
		a.open(a.client.NewBrowser(), path).AssertNotFound()
		a.open(a.owner, path).AssertNotFound()
	}
	a.open(a.owner, client+"/contacts").AssertProp("portal", nil)
	a.inviteContact(contact, nil).AssertNotFound()
	a.sendJSON(a.owner, http.MethodPost, client+"/preview", map[string]any{}).AssertNotFound()
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/brand", map[string]any{"on": true}).AssertNotFound()
	a.open(a.owner, portalSettings).AssertInertia("SettingsPortal").AssertProp("mode", "off").AssertProp("portal", nil)
}

func TestInTestOnlyWhomTheServerAllowsEnters(t *testing.T) {
	tester := "tester@example.com"
	a := newProjectTeam(t, portalIn("test", " Tester@Example.com ", "other@example.com"))
	client := a.newClient(a.owner, "Aurora")
	a.inviteContact(a.contactOf(client, "Rafael", "rafael@example.com"), nil).
		AssertProp("errors.email", "The portal is being tested. Whoever takes care of the server has not allowed this e-mail yet.")
	browser := a.enters(a.invited(a.contactOf(client, "Marina", tester), tester, nil))
	a.open(browser, portalPath).AssertInertia("PortalHome")
	a.open(a.owner, portalSettings).AssertProp("mode", "test")

	// The server stops allowing them, over the same database: they are out, and cannot come back.
	later := tests.New(t, portalIn("test", "other@example.com"))
	later.From(a.url(portalSignIn)).Post(a.url(portalSignIn), url.Values{"email": {tester}, "password": {newPassword}}).AssertInertia("SignIn")
	opened := tests.New(t, portalIn("on"))
	opened.From(a.url(portalSignIn)).Post(a.url(portalSignIn), url.Values{"email": {tester}, "password": {newPassword}}).AssertInertia("PortalHome")
}

func TestAContactEntersByInvitation(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	email := "marina@client-" + a.domain
	contact := a.contactOf(client, "Marina Costa", email)
	if one := a.accessOf(contact); one.Status != "" {
		t.Errorf("before the invitation: %+v", one)
	}

	token := a.invited(contact, email, map[string]any{"note": "See you on Monday!"})
	letter, _ := lastEmail(t, a.emails, email)
	for _, text := range []string{"Marina", "Aurora", "See you on Monday!", "/auth/portal/invitation#"} {
		if !strings.Contains(letter.Text, text) {
			t.Errorf("the invitation does not have %q:\n%s", text, letter.Text)
		}
	}
	if one := a.accessOf(contact); one.Status != "invited" || !slices.Equal(one.Areas, []string{"brand"}) || one.Until == nil {
		t.Errorf("the invitation is %+v", one)
	}

	// The link of a contact opens nothing of the team, and the other way around.
	openLink(a.client.NewBrowser(), a.domain, invitationPath, token).AssertProp("invitation", nil)
	browser := a.client.NewBrowser()
	openLink(browser, a.domain, portalInvitation, token).AssertProp("invitation.email", email).AssertProp("invitation.client", "Aurora")
	submit(browser, a.domain, portalInvitation, url.Values{"password": {"short"}}).AssertInertia("AcceptInvitation")
	submit(browser, a.domain, portalInvitation, url.Values{"password": {newPassword}}).AssertInertia("PortalHome").
		AssertProp("user.name", "Marina Costa").AssertProp("portal.client", "Aurora").AssertProp("portal.preview", false).AssertPropCount("portal.others", 0)
	openLink(a.client.NewBrowser(), a.domain, portalInvitation, token).AssertProp("invitation", nil)
	if one := a.accessOf(contact); one.Status != "active" || one.Seen == nil {
		t.Errorf("after they entered: %+v", one)
	}
	a.inviteContact(contact, nil).AssertProp("errors.form", "This contact already has access or an open invitation. Open the page again.")
	a.open(a.owner, client+"/history").AssertSee("portal_invited")

	// A password of the portal is not one of the team.
	signIn(a.client.NewBrowser(), a.domain, email, newPassword).AssertInertia("SignIn")
	again := a.client.NewBrowser()
	a.signInPortal(again, email, "another password here").AssertInertia("SignIn")
	a.signInPortal(again, strings.ToUpper(email), newPassword).AssertInertia("PortalHome")
	again.From(a.url(portalPath)).Post(a.url("/auth/portal/logout"), nil).AssertInertia("SignIn")
	a.assertOut("after signing out", again)
	a.open(browser, portalPath).AssertInertia("PortalHome")
}

// The proof of the delivery: a contact finds nothing of another client, not even by changing the address of the page.
func TestAContactFindsNothingOfAnotherClient(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newPortalTeam(t, disk.Env())
	ours, theirs := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	image := func(client string) string {
		id := a.upload(a.owner, clients.BrandKey, client, "logo-of-"+strings.TrimPrefix(client, clientsPath+"/")+".png", picture(t))
		a.scan()
		a.saveBrand(client, "logos", []any{logoOf(id)}).AssertPropMissing("errors.form")

		return id
	}
	mine, foreign := image(ours), image(theirs)
	// Two files of the same client that the page does not show.
	loose := a.upload(a.owner, clients.BrandKey, ours, "draft.png", picture(t))
	private := a.upload(a.owner, "core.client", ours, "contract.png", picture(t))
	a.scan()
	a.saveBrand(ours, "colors", []any{colorOf("Coffee", "#4A2C1D")}).AssertPropMissing("errors.form")
	a.saveBrand(theirs, "colors", []any{colorOf("Ice of Boreal", "#CCEEFF")}).AssertPropMissing("errors.form")
	project := a.newProject(a.owner, "Secret plan", url.Values{"client": {strings.TrimPrefix(ours, clientsPath+"/")}})
	task := a.newTask(a.owner, "Secret task", nil)

	marina, contact := a.contact(ours, "Marina")
	_, otherContact := a.contact(theirs, "Rafael")
	a.showsAnnouncements(true)
	a.announces("Secret rule of the team", map[string]any{"team": everybody()})
	a.announces("News for Boreal", map[string]any{"clients": some("clients", strings.TrimPrefix(theirs, clientsPath+"/"))})
	seen := a.open(marina, portalPath+"/brand").AssertInertia("PortalBrand")
	brand := seen.Prop[seenBrand]("brand")
	if len(brand.Sections.Colors) != 1 || brand.Sections.Colors[0]["name"] != "Coffee" || brand.Client != "Aurora" || brand.Edits || brand.Last != nil || brand.Files.Keeps {
		t.Errorf("the brand is %+v", brand)
	}
	if ids := fileIDs(brand.Files); !slices.Equal(ids, []string{mine}) {
		t.Errorf("the files are %q, want only %s", ids, mine)
	}
	// Nothing says who works at the agency, what it calls the client inside, or that there is another client.
	for _, page := range []string{portalPath, portalPath + "/brand", portalPath + "/account", portalPath + "/notices", portalPath + "/announcements"} {
		a.open(marina, page).AssertOK().AssertDontSee("Boreal").AssertDontSee("Ana").AssertDontSee("owner@").AssertDontSee(theirs).AssertDontSee("Secret").
			AssertPropMissing("menu").AssertPropMissing("searched").AssertProp("unread", float64(0)).AssertPropMissing("hourRights")
	}

	a.open(marina, portalPath+"/brand/files/"+mine+"/open?save").AssertStatus(http.StatusFound)
	for _, id := range []string{foreign, loose, private, "019b0000-0000-7000-8000-000000000000", "x"} {
		for _, what := range []string{"/open", "/open?save", "/picture"} {
			a.open(marina, portalPath+"/brand/files/"+id+what).AssertNotFound()
		}
	}
	// Whatever is of the team asks to sign in there, or does not exist: the session of a contact opens none of it.
	for _, path := range []string{
		"/app", clientsPath, ours, ours + "/brand", ours + "/contacts", theirs, theirs + "/brand", contact, otherContact, project, task, teamPath,
		"/app/announcements", "/app/announcements/all", "/app/settings", portalSettings, "/app/search?q=Boreal", "/app/fonts?q=Lora", ours + "/brand/files/" + mine + "/open", "/app/files/" + mine + "/open",
	} {
		if page := a.open(marina, path); page.Status == http.StatusOK && !strings.Contains(page.Body, `"component":"SignIn"`) {
			t.Errorf("%s answers a contact with %.200s", path, page.Body)
		}
	}
	for _, path := range []string{portalPath + "/clients/" + strings.TrimPrefix(theirs, clientsPath+"/"), portalPath + "/brand/" + strings.TrimPrefix(theirs, clientsPath+"/"), portalPath + "/team"} {
		a.open(marina, path).AssertNotFound().AssertInertia("PortalMissing")
	}
	a.sendJSON(marina, http.MethodPost, portalPath+"/client", map[string]any{"client": strings.TrimPrefix(theirs, clientsPath+"/")}).AssertNotFound()
	a.open(marina, portalPath).AssertProp("portal.client", "Aurora")

	// The session of the team is not one of the portal either.
	a.open(a.owner, portalPath).AssertInertia("SignIn")
}

func fileIDs(folder files.Folder) (ids []string) {
	for _, file := range folder.Files {
		ids = append(ids, file.ID)
	}

	return ids
}

func TestWhatAContactSees(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	a.saveBrand(client, "colors", []any{colorOf("Coffee", "#4A2C1D")}).AssertPropMissing("errors.form")
	browser, contact := a.contact(client, "Marina")
	a.open(browser, portalPath).AssertProp("portal.areas", []any{"brand"})

	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{}}).AssertProp("status", "The access was saved. It is already in effect.")
	a.open(browser, portalPath).AssertPropCount("portal.areas", 0).AssertProp("brand", nil)
	a.open(browser, portalPath+"/brand").AssertNotFound().AssertInertia("PortalMissing").AssertDontSee("Coffee")
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{"brand", "salaries"}}).AssertProp("errors.areas", "Choose one of the options.")
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{"brand"}})
	a.open(browser, portalPath+"/brand").AssertOK()

	// The agency closes the area for every client.
	a.turnArea(false)
	a.open(browser, portalPath+"/brand").AssertNotFound()
	a.open(browser, portalPath).AssertPropCount("portal.areas", 0)
	a.turnArea(true)

	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/welcome", map[string]any{"message": "Welcome!", "email": "not an e-mail", "phone": ""}).AssertProp("errors.email", "Enter a valid email address.")
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/welcome", map[string]any{"message": " Welcome! ", "email": "hello@acme.test", "phone": "+55 11 5555"}).AssertPropMissing("errors.email")
	a.open(browser, portalPath).AssertProp("welcome.message", "Welcome!").AssertProp("welcome.email", "hello@acme.test").AssertProp("welcome.phone", "+55 11 5555")
}

func TestWhoLosesTheAccessLeavesAtOnce(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	browser, contact := a.contact(client, "Marina")
	email := "marina@client-" + a.domain
	in := func() { a.signInPortal(browser, email, newPassword).AssertInertia("PortalHome") }

	a.sendJSON(a.owner, http.MethodPost, contact+"/portal/suspension", nil).AssertProp("status", "The access was suspended. The e-mail that was waiting to go was canceled.")
	a.assertOut("suspended", browser)
	a.signInPortal(browser, email, newPassword).AssertInertia("SignIn")
	// A new password does not bring them back.
	before := len(a.emails.Emails())
	submit(a.client.NewBrowser(), a.domain, "/auth/portal/forgot-password", url.Values{"email": {email}})
	if len(a.emails.Emails()) != before {
		t.Error("someone suspended received a link")
	}
	a.remove(a.owner, contact+"/portal/suspension").AssertProp("status", "The person can enter again. What happened meanwhile does not go by e-mail.")
	in()

	a.post(a.owner, client+"/archive", nil)
	a.assertOut("client archived", browser)
	a.signInPortal(browser, email, newPassword).AssertInertia("SignIn")
	a.remove(a.owner, client+"/archive")
	in()

	a.remove(a.owner, contact).AssertPropCount("contacts", 0)
	a.assertOut("contact removed", browser)
	a.signInPortal(browser, email, newPassword).AssertInertia("SignIn")
}

func TestAnInvitationToThePortalStopsWorking(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	email := "marina@client-" + a.domain
	contact := a.contactOf(client, "Marina", email)
	first := a.invited(contact, email, nil)
	works := func(token string) bool {
		return !strings.Contains(openLink(a.client.NewBrowser(), a.domain, portalInvitation, token).Body, `"invitation":null`)
	}

	canceled := a.remove(a.owner, contact+"/portal/invitation").AssertProp("status", "The invitation was canceled.")
	if works(first) || a.accessOf(contact).Status != "none" {
		t.Error("a canceled invitation still works")
	}
	a.post(a.owner, canceled.Prop[string]("offer.address"), nil).AssertProp("status", "The invitation works again.")
	if !works(first) {
		t.Error("after undoing, the link does not work")
	}

	a.sendJSON(a.owner, http.MethodPost, contact+"/portal/invitation", nil).AssertPropMissing("errors.form")
	_, second := lastEmail(t, a.emails, email)
	if works(first) || !works(second) {
		t.Error("only the newest link must work")
	}
	a.run(`UPDATE core.invitations SET expires_at = NOW() - INTERVAL '1 minute' WHERE email = $1`, email)
	if works(second) || a.accessOf(contact).Status != "expired" {
		t.Errorf("an old invitation is %+v", a.accessOf(contact))
	}
	a.sendJSON(a.owner, http.MethodPost, contact+"/portal/invitation", nil)
	_, third := lastEmail(t, a.emails, email)
	a.enters(third)
}

func TestOnePersonWithTwoClients(t *testing.T) {
	a := newPortalTeam(t)
	first, second := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	browser, one := a.contact(first, "Marina")
	email := "marina@client-" + a.domain
	two := a.contactOf(second, "Marina C.", email)
	token := a.invited(two, email, nil)

	// They already have a password here, so the link only adds the client.
	link := a.client.NewBrowser()
	openLink(link, a.domain, portalInvitation, token).AssertProp("invitation.hasPassword", true).AssertProp("invitation.client", "Boreal")
	submit(link, a.domain, portalInvitation, url.Values{"password": {"a password of someone else"}}).AssertInertia("SignIn")
	a.signInPortal(a.client.NewBrowser(), email, "a password of someone else").AssertInertia("SignIn")
	if others := a.accessOf(one).Others; !slices.Equal(others, []string{"Boreal"}) {
		t.Errorf("the other clients are %q", others)
	}

	others := a.open(browser, portalPath).AssertProp("portal.client", "Aurora").Prop[[]listed]("portal.others")
	if len(others) != 1 || others[0].Name != "Boreal" {
		t.Fatalf("the others are %v", others)
	}
	a.sendJSON(browser, http.MethodPost, portalPath+"/client", map[string]any{"client": others[0].ID}).AssertInertia("PortalHome").AssertProp("portal.client", "Boreal")
	a.open(browser, portalPath).AssertProp("portal.client", "Boreal")

	// Suspending the access to one leaves the other alone.
	a.sendJSON(a.owner, http.MethodPost, two+"/portal/suspension", nil)
	a.assertOut("suspended in one", browser)
	a.signInPortal(browser, email, newPassword).AssertInertia("PortalHome").AssertProp("portal.client", "Aurora").AssertPropCount("portal.others", 0)
	a.sendJSON(browser, http.MethodPost, portalPath+"/client", map[string]any{"client": others[0].ID}).AssertNotFound()

	// Who sees only one of the clients does not learn of the other.
	bia := a.limited("bia", "assigned_accounts")
	a.put(a.owner, first+"/team", url.Values{"team[]": {a.member("bia")}}).AssertPropMissing("errors.form")
	id := one[strings.LastIndex(one, "/")+1:]
	a.remove(a.owner, two+"/portal/suspension")
	if got := a.open(bia, first+"/contacts").AssertDontSee("Boreal").Prop[map[string]auth.PortalContact]("portal.accesses")[id]; got.Status != "active" || len(got.Others) != 0 {
		t.Errorf("a colleague learns of %+v", got)
	}
}

func TestNobodyIsOfTheTeamAndAContact(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	a.inviteContact(a.contactOf(client, "Ana", "owner@"+a.domain), nil).
		AssertProp("errors.email", "This e-mail belongs to someone on the team, and the same person cannot be on the team and a contact of a client.")
	_, _ = a.contact(client, "Marina")
	submit(a.owner, a.domain, invitationsPath, url.Values{"email": {"marina@client-" + a.domain}, "role": {a.role("Team member")}}).
		AssertProp("errors.email", "This e-mail already belongs to a contact who enters the portal. Use another one for the team.")
	// Two contacts of a client do not share an e-mail.
	a.inviteContact(a.contactOf(client, "Rafael", "marina@client-"+a.domain), nil).
		AssertProp("errors.email", "Another contact of this client already uses this e-mail in the portal.")
	// One without an e-mail receives it in the invitation, and in the record.
	silent := a.contactOf(client, "Otavio", "")
	a.inviteContact(silent, map[string]any{"email": "wrong"}).AssertProp("errors.email", "Type a valid e-mail. The invitation goes there.")
	a.invited(silent, "otavio@example.com", map[string]any{"email": "Otavio@example.com"})
	a.open(a.owner, client+"/contacts").AssertSee("otavio@example.com")
}

func TestOnlyWhoMayInvitesContacts(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	_, contact := a.contact(client, "Marina")
	waiting := a.newContact(a.owner, client, "Rafael")
	bia := a.limited("bia", "all")

	a.open(bia, client+"/contacts").AssertProp("portal.invites", false).AssertProp("portal.previews", false)
	a.open(bia, portalSettings).AssertNotFound()
	for _, try := range []struct{ method, path string }{
		{http.MethodPost, waiting + "/portal"}, {http.MethodPut, contact + "/portal"}, {http.MethodPost, waiting + "/portal/invitation"},
		{http.MethodDelete, waiting + "/portal/invitation"}, {http.MethodPost, waiting + "/portal/invitation/undo"}, {http.MethodPost, contact + "/portal/suspension"},
		{http.MethodDelete, contact + "/portal/suspension"}, {http.MethodDelete, contact + "/portal/two-factor"}, {http.MethodPost, client + "/preview"},
		{http.MethodPut, portalSettings + "/areas/brand"}, {http.MethodPut, portalSettings + "/second-factor"}, {http.MethodPut, portalSettings + "/welcome"},
	} {
		if got := a.sendJSON(bia, try.method, try.path, map[string]any{}); got.Status != http.StatusNotFound {
			t.Errorf("%s %s answered %d", try.method, try.path, got.Status)
		}
	}
	if one := a.accessOf(contact); one.Status != "active" {
		t.Errorf("the contact is %+v", one)
	}

	// Someone with the permission, but who does not see the client.
	keeper := a.custodian("carla", "core.portal.contacts.manage", "core.portal.impersonate")
	a.giveAccess(a.owner, a.member("carla"), a.role("Role of carla"), "own_only")
	a.sendJSON(keeper, http.MethodPost, contact+"/portal/suspension", nil).AssertNotFound()
	a.sendJSON(keeper, http.MethodPost, client+"/preview", map[string]any{}).AssertNotFound()
	if one := a.accessOf(contact); one.Status != "active" {
		t.Errorf("the contact is %+v", one)
	}
}

func TestSeeingAsAClient(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	a.saveBrand(client, "colors", []any{colorOf("Coffee", "#4A2C1D")}).AssertPropMissing("errors.form")
	marina, contact := a.contact(client, "Marina")
	id := contact[strings.LastIndex(contact, "/")+1:]
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{}})
	seen := a.accessOf(contact).Seen
	noticed := func() int { return countRows(t, a.domain, `SELECT COUNT(*) FROM core.notifications`) }
	notices := noticed()

	// With every area, and as the contact, who now has none.
	whole := a.previews(a.owner, client, "")
	a.open(whole, portalPath).AssertProp("user.name", "").AssertProp("portal.areas", []any{"brand"})
	a.open(whole, portalPath+"/brand").AssertSee("Coffee")
	viewer := a.previews(a.owner, client, id)
	a.open(viewer, portalPath).AssertProp("user.name", "Marina").AssertProp("user.email", "").AssertPropCount("portal.areas", 0)
	a.open(viewer, portalPath+"/brand").AssertNotFound()
	a.assertOut("a new preview ends the one before", whole)

	// It changes nothing, and does not see what is only of the person.
	a.open(viewer, portalPath+"/account").AssertProp("own", nil)
	a.open(viewer, portalPath+"/two-factor").AssertNotFound()
	for _, try := range []struct{ method, path string }{
		{http.MethodPut, portalPath + "/account"}, {http.MethodPost, portalPath + "/account/password"}, {http.MethodDelete, portalPath + "/account/sessions"},
		{http.MethodPost, portalPath + "/client"}, {http.MethodPost, portalPath + "/two-factor"},
	} {
		if got := a.sendJSON(viewer, try.method, try.path, map[string]any{"name": "Changed"}); got.Status != http.StatusForbidden {
			t.Errorf("%s %s answered %d in a preview", try.method, try.path, got.Status)
		}
	}
	a.open(viewer, "/app").AssertInertia("SignIn")
	if now := a.accessOf(contact).Seen; seen == nil || now == nil || !now.Equal(*seen) {
		t.Errorf("a preview changed when the contact was last there: %v, %v", seen, now)
	}
	if noticed() != notices {
		t.Error("a preview left notices")
	}
	a.open(marina, portalPath).AssertProp("user.name", "Marina").AssertProp("portal.preview", false)

	// It ends with the button, and with the access of whoever asked for it.
	request := httptest.NewRequest(http.MethodPost, a.url("/auth/portal/preview/exit"), nil)
	request.Header.Set("X-Inertia", "true")
	if back := viewer.From(a.url(portalPath)).Do(request).Header.Get("X-Inertia-Location"); !strings.HasSuffix(back, client+"/contacts") {
		t.Errorf("the preview goes back to %q", back)
	}
	a.assertOut("after the exit", viewer)
	keeper := a.custodian("carla", "core.portal.impersonate", "core.portal.contacts.manage")
	viewer = a.previews(keeper, client, "")
	a.sendJSON(a.owner, http.MethodPost, teamPath+"/"+a.member("carla")+"/suspension", nil)
	a.assertOut("whoever previewed was suspended", viewer)
}

func TestTheLogoOfTheClientInThePortal(t *testing.T) {
	a := newPortalTeam(t)
	client, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	marina, _ := a.contact(client, "Marina")
	a.open(marina, portalPath).AssertProp("portal.logo", "")

	a.owner.From(a.url(client)).Upload(a.url(client+"/logo"), url.Values{}, webtest.File{Field: "logo", Name: "logo.png", Content: tinyPNG(t, 300, 200)}).
		AssertProp("status", "The logo was saved.")
	logo := a.open(marina, portalPath).Prop[string]("portal.logo")
	a.open(marina, logo).AssertOK().AssertHeader("Content-Type", "image/png")
	// It is of the company, so whoever sees the portal as a client sees it too.
	viewer := a.previews(a.owner, client, "")
	a.open(viewer, portalPath).AssertProp("portal.logo", logo)
	a.open(viewer, logo).AssertOK()

	rafael, _ := a.contact(other, "Rafael")
	a.open(rafael, portalPath).AssertProp("portal.logo", "")
	a.open(rafael, logo).AssertNotFound()
	a.open(a.client.NewBrowser(), logo).AssertInertia("SignIn")
}

func TestTheAccountOfAContact(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	browser, contact := a.contact(client, "Marina")
	email := "marina@client-" + a.domain
	account := portalPath + "/account"
	a.open(browser, account).AssertInertia("PortalAccount").AssertProp("own.profile.name", "Marina").AssertPropCount("own.devices", 1)

	a.inPortal(browser, http.MethodPut, account, map[string]any{"name": " ", "locale": "en", "timeZone": "UTC"}).AssertInertia("PortalAccount").AssertProp("own.profile.name", "Marina")
	a.inPortal(browser, http.MethodPut, account, map[string]any{"name": "Marina C.", "locale": "pt-BR", "timeZone": "Europe/Lisbon", "photo": "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG(t, 300, 200))}).
		AssertProp("own.profile.name", "Marina C.").AssertProp("own.profile.locale", "pt-BR").AssertProp("user.timeZone", "Europe/Lisbon")
	photo := a.open(browser, account).Prop[string]("own.photo")
	a.open(browser, photo).AssertOK().AssertHeader("Content-Type", "image/png")
	stranger, _ := a.contact(client, "Rafael")
	a.open(stranger, photo).AssertNotFound()

	// The face of the menu, on every page, and only for them: whoever previews cannot open it.
	a.open(browser, portalPath).AssertProp("user.photo", photo)
	a.open(stranger, portalPath).AssertProp("user.photo", "")
	a.open(a.previews(a.owner, client, contact[strings.LastIndex(contact, "/")+1:]), portalPath).AssertProp("user.photo", "")

	other := a.client.NewBrowser()
	a.signInPortal(other, email, newPassword).AssertInertia("PortalHome")
	a.open(browser, account).AssertPropCount("own.devices", 2)
	a.inPortal(browser, http.MethodDelete, account+"/sessions", nil).AssertPropCount("own.devices", 1)
	a.assertOut("signed out from another device", other)

	// Another password, with a link that is only of the portal.
	a.inPortal(browser, http.MethodPost, account+"/password", nil).AssertPropMissing("errors.form")
	letter, token := lastEmail(t, a.emails, email)
	if !strings.Contains(letter.Text, "/auth/portal/reset-password#") {
		t.Errorf("the link goes to the team:\n%s", letter.Text)
	}
	openLink(a.client.NewBrowser(), a.domain, resetPath, token).AssertProp("valid", false)
	openLink(other, a.domain, "/auth/portal/reset-password", token).AssertProp("valid", true)
	submit(other, a.domain, "/auth/portal/reset-password", url.Values{"password": {"another phrase of mine"}}).AssertInertia("SignIn")
	a.assertOut("after a new password", browser)
	a.signInPortal(browser, email, newPassword).AssertInertia("SignIn")
	a.signInPortal(browser, email, "another phrase of mine").AssertInertia("PortalHome")
}

func TestTheSecondFactorOfAContact(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	browser, contact := a.contact(client, "Marina")
	email := "marina@client-" + a.domain
	const setup = "/auth/portal/two-factor/setup"

	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/second-factor", map[string]any{"on": true}).AssertProp("portal.secondFactor", true)
	secret := a.open(browser, portalPath).AssertInertia("TwoFactorSetup").AssertProp("required", true).Prop[string]("secret")
	a.open(browser, portalPath+"/brand").AssertInertia("TwoFactorSetup")
	submit(browser, a.domain, setup, url.Values{"code": {tests.AppCode(t, secret, 0)}}).AssertInertia("RecoveryCodes").AssertProp("next", portalPath+"/brand")
	a.open(browser, portalPath).AssertInertia("PortalHome").AssertProp("user.hasSecondFactor", true)

	again := a.client.NewBrowser()
	a.signInPortal(again, email, newPassword).AssertInertia("TwoFactorChallenge")
	a.open(again, portalPath+"/brand").AssertInertia("TwoFactorChallenge")
	submit(again, a.domain, "/auth/portal/two-factor", url.Values{"code": {tests.AppCode(t, secret, 1)}}).AssertInertia("PortalBrand")

	// They lost the phone, and the agency removes it.
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/second-factor", map[string]any{"on": false})
	if !a.accessOf(contact).HasSecondFactor {
		t.Error("the page of the client does not say that they have a second factor")
	}
	a.remove(a.owner, contact+"/portal/two-factor").AssertProp("status", "The two-step verification was removed.")
	a.assertOut("after the reset", again)
	a.signInPortal(again, email, newPassword).AssertInertia("PortalHome").AssertProp("user.hasSecondFactor", false)
}

func TestThePortalOnADomainOfItsOwn(t *testing.T) {
	a := newPortalTeam(t)
	other := newProjectTeam(t)
	control := openAs(t, tests.Shared(t).ControlURL)
	domain := "clients." + a.domain

	for name, one := range map[string]struct {
		agency, portal string
		want           error
	}{
		"no such agency":           {"nobody.test", domain, provisioning.ErrNoAgency},
		"the domain of the agency": {a.domain, a.domain, provisioning.ErrDomainTaken},
		"that of another agency":   {a.domain, other.domain, provisioning.ErrDomainTaken},
	} {
		if err := provisioning.SetPortalDomain(t.Context(), control, one.agency, one.portal); !errors.Is(err, one.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if err := provisioning.SetPortalDomain(t.Context(), control, a.domain, domain+":8000"); err == nil {
		t.Error("a port entered the domain")
	}
	for range 2 {
		if err := provisioning.SetPortalDomain(t.Context(), control, a.domain, strings.ToUpper(domain)); err != nil {
			t.Fatal(err)
		}
	}
	// The domain of the portal is not one of a team, nor may another agency take it.
	if err := provisioning.SetPortalDomain(t.Context(), control, domain, "again."+domain); !errors.Is(err, provisioning.ErrNoAgency) {
		t.Errorf("the domain of the portal as that of a team: got %v", err)
	}
	if err := provisioning.SetPortalDomain(t.Context(), control, other.domain, domain); !errors.Is(err, provisioning.ErrDomainTaken) {
		t.Errorf("another agency: got %v", err)
	}

	client := a.newClient(a.owner, "Aurora")
	email := "marina@client-" + a.domain
	contact := a.contactOf(client, "Marina", email)
	a.inviteContact(contact, nil).AssertProp("status", "The invitation was sent.")
	sent, token := lastEmail(t, a.emails, email)
	if !strings.Contains(sent.Text, "//"+domain+portalInvitation+"#") {
		t.Fatalf("the invitation goes to another address:\n%s", sent.Text)
	}
	browser := a.client.NewBrowser()
	openLink(browser, domain, portalInvitation, token).AssertInertia("AcceptInvitation")
	submit(browser, domain, portalInvitation, url.Values{"password": {newPassword}}).AssertInertia("PortalHome")

	browser.Get("http://" + domain + "/").AssertInertia("PortalHome")
	for _, path := range []string{"/app", "/app/clients", "/auth/agency/login", client} {
		browser.Get("http://" + domain + path).AssertNotFound()
	}
}
