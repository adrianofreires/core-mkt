package feature_test

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/tests"
)

const portalAccesses = portalPath + "/accesses"

// newAccessTeam has the vault, and shows it to the clients.
func newAccessTeam(t *testing.T, with ...laraveltest.Option) *agencyTeam {
	t.Helper()
	a := newPortalTeam(t, append([]laraveltest.Option{vaultOn()}, with...)...)
	a.turnAccesses(true)

	return a
}

func (a *agencyTeam) turnAccesses(on bool) {
	a.t.Helper()
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/accesses", map[string]any{"on": on}).AssertPropMissing("errors.form")
}

// holder invites someone who sees the accesses. Their account has only a password.
func (a *agencyTeam) holder(client, name string) (browser *laraveltest.Client, contact string) {
	a.t.Helper()
	email := strings.ToLower(name) + "@client-" + a.domain
	contact = a.contactOf(client, name, email)

	return a.enters(a.invited(contact, email, map[string]any{"areas": []string{"accesses"}})), contact
}

// protects turns the second factor of a contact on, from the page of the accesses.
func (a *agencyTeam) protects(browser *laraveltest.Client) {
	a.t.Helper()
	secret := a.inPortal(browser, http.MethodPost, portalAccesses+"/protect", nil).AssertInertia("TwoFactorSetup").Prop[string]("secret")
	submit(browser, a.domain, "/auth/portal/two-factor/setup", url.Values{"code": {tests.AppCode(a.t, secret, 0)}}).
		AssertInertia("RecoveryCodes").AssertProp("next", portalAccesses)
}

// asks sends the form of an ask. Without an access, it is about a new one.
func (a *agencyTeam) asks(address string, more map[string]any, contacts ...string) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"name": "Hosting", "kind": "hosting", "url": "painel.example.com", "contacts": idsOf(contacts), "people": []string{}, "note": ""}
	maps.Copy(body, more)

	return a.sendJSON(a.owner, http.MethodPost, address, body)
}

// gives sends the form of the portal, which starts as one with a password.
func (a *agencyTeam) gives(browser *laraveltest.Client, path string, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"way": "password", "username": "aurora.admin", "secrets": map[string]string{"password": trigo}}
	maps.Copy(body, more)

	return a.inPortal(browser, http.MethodPost, path, body)
}

func (a *agencyTeam) toChange(browser *laraveltest.Client, id, password string) *webtest.Response {
	a.t.Helper()

	return a.inPortal(browser, http.MethodPut, portalAccesses+"/"+id+"/password", map[string]any{"secrets": map[string]string{"password": password}})
}

// has is what the client sees, by name.
func (a *agencyTeam) has(browser *laraveltest.Client) map[string]accesses.OutAccess {
	a.t.Helper()
	all := map[string]accesses.OutAccess{}
	for _, one := range a.open(browser, portalAccesses).AssertInertia("PortalAccesses").Prop[[]accesses.OutAccess]("accesses") {
		all[one.Name] = one
	}

	return all
}

func (a *agencyTeam) assertHas(browser *laraveltest.Client, want ...string) {
	a.t.Helper()
	if got := slices.Sorted(maps.Keys(a.has(browser))); !slices.Equal(got, want) {
		a.t.Errorf("the client sees %q, want %q", got, want)
	}
}

// inside is an access as the team sees it.
func (a *agencyTeam) inside(client, name string) (one accesses.Access) {
	a.t.Helper()
	for _, one = range a.open(a.owner, client+"/accesses").Prop[[]accesses.Access]("accesses") {
		if one.Name == name {
			return one
		}
	}
	a.t.Fatalf("the team has no access %q", name)

	return one
}

// The proof of the delivery: a password that the client sends does not come back to the portal in any way, and is nowhere else.
func TestAPasswordNeverComesBackToThePortal(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(web.LogHandler(slog.NewJSONHandler(&logs, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })
	a := newAccessTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.holder(client, "Marina")
	a.protects(marina)
	pin := a.newField(custom.SecretKey, "Support PIN", custom.Text, func(f *custom.Field) { f.Secret, f.InPortal = true, true })
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/fields/"+pin.ID, map[string]any{"on": true}).AssertPropMissing("errors.form")
	secrets := []string{trigo, forno, "exemplo-Nota-73", "exemplo-Pin-52", milho}
	sent := map[string]any{"name": "Hosting", "kind": "hosting", "secrets": map[string]string{"password": trigo, "note": "exemplo-Nota-73", pin.ID: "exemplo-Pin-52"}}

	hides := func(where, text string) {
		t.Helper()
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Errorf("%s has %q", where, secret)
			}
		}
	}
	hides("the answer to a wrong form", a.gives(marina, portalAccesses, map[string]any{"name": "", "secrets": sent["secrets"]}).AssertProp("errors.name", "Fill in this field.").Body)
	hides("the answer to who sent it", a.gives(marina, portalAccesses, sent).AssertProp("status", "The access is kept. The agency can use it now.").Body)
	// One that the agency wrote and the client sees.
	own := a.newAccess(a.owner, client, "Shop", map[string]any{"username": "someone@example.com", "secrets": map[string]string{"password": milho, "note": "exemplo-Nota-73"}})
	a.sendJSON(a.owner, http.MethodPost, own+"/portal", nil).AssertProp("status", "The client sees this access now.")
	hosting := a.has(marina)["Hosting"]
	hides("the answer to a change", a.toChange(marina, hosting.ID, forno).AssertProp("status", "The new password is kept, and the old one was erased from here.").Body)
	a.asks(client+"/accesses/"+hosting.ID+"/ask", nil, contact).AssertPropMissing("errors.contacts")

	letters := a.toClients(soon(), nil)
	if len(letters) != 1 {
		t.Errorf("%d e-mails go, want that of the ask", len(letters))
	}
	for _, letter := range letters {
		for _, item := range letter.Items {
			hides("an e-mail", letter.Summary+item.Text+item.Path)
		}
	}

	viewer := a.previews(a.owner, client, "")
	for _, browser := range []*laraveltest.Client{marina, viewer} {
		for _, path := range []string{portalPath, portalAccesses, portalAccesses + "?open=" + hosting.ID, portalPath + "/account", portalNotices, portalNotices + "/latest"} {
			body := a.open(browser, path).Body
			hides(path, body)
			if strings.Contains(body, "someone@") || strings.Contains(body, "aurora.admin") {
				t.Errorf("%s has a whole username", path)
			}
		}
		// Nor does any address of the team answer them.
		for _, path := range []string{client + "/accesses", client + "/accesses/" + hosting.ID, client + "/accesses/" + hosting.ID + "/log"} {
			hides(path, a.open(browser, path).Body)
		}
		hides("the address that opens one", a.reveal(browser, client+"/accesses/"+hosting.ID, false).Body)
		for _, path := range []string{hosting.ID, hosting.ID + "/password", hosting.ID + "/reveal", hosting.ID + "/log", hosting.ID + "/send"} {
			if page := a.open(browser, portalAccesses+"/"+path); page.Status == http.StatusOK {
				t.Errorf("%s answers %.200s", path, page.Body)
			}
		}
	}
	hides("the log of the server", logs.String())
	assertInNoTable(t, secrets)

	// The agency has all of them.
	if shown := a.see(a.owner, client+"/accesses/"+hosting.ID); shown.Password != forno || shown.Note != "exemplo-Nota-73" || len(shown.Fields) != 1 || shown.Fields[0].Value != "exemplo-Pin-52" {
		t.Errorf("the vault opened %+v", shown)
	}
	if shown := a.see(a.owner, own); shown.Password != milho {
		t.Errorf("the vault opened %+v", shown)
	}
}

func TestTheClientSendsWhatTheAgencyAsks(t *testing.T) {
	a := newAccessTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.holder(client, "Marina")
	rafael := a.contactOf(client, "Rafael", "rafael@client-"+a.domain)

	wrong := a.asks(client+"/accesses/asks", map[string]any{"name": " ", "kind": "invented", "onlySome": true, "note": strings.Repeat("a", 501)}, rafael)
	for field, want := range map[string]string{
		"name": "Fill in this field.", "kind": "Choose one of the options.", "contacts": "Choose somebody who has the area Accesses in the portal.", "people": "Choose at least one person.",
	} {
		wrong.AssertProp("errors."+field, want)
	}
	a.asks(client+"/accesses/asks", map[string]any{"note": "To publish the new site.\nBy Friday."}, contact, rafael).AssertProp("status", "The request is in the portal.").
		AssertProp("accesses.0.state", "waiting").AssertProp("accesses.0.ask.contacts", []any{"Marina"}).AssertProp("accesses.0.ask.unready", []any{"Marina"})

	letters := a.toClients(soon(), nil)
	if len(letters) != 1 || letters[0].Template != messages.ClientAccess || len(letters[0].Items) != 1 || letters[0].Items[0].Text != "Hosting" || letters[0].Path != portalAccesses {
		t.Errorf("the e-mails are %+v", letters)
	}
	a.assertTold(marina, "asked_send Hosting")
	a.open(marina, portalPath).AssertProp("asks.0.name", "Hosting").AssertProp("asks.0.ask.note", "To publish the new site.\nBy Friday.")
	hosting := a.has(marina)["Hosting"]
	if hosting.Kept || hosting.Ask == nil || hosting.Ask.What != accesses.AskSend || hosting.URL != "https://painel.example.com" {
		t.Errorf("the client sees %+v", hosting)
	}

	// A password alone does not send one: whoever has stolen it would fill the vault with their own.
	send := portalAccesses + "/" + hosting.ID + "/send"
	a.gives(marina, send, nil).AssertProp("errors.second_factor", "Set up two-step verification before you send passwords.")
	a.protects(marina)
	asSystem(t, a.domain, forgetIdentity)
	a.gives(marina, send, nil).AssertProp("errors.identity", "Confirm that it is you to go on")
	if hosting := a.inside(client, "Hosting"); hosting.State != accesses.Waiting || len(hosting.Kept) != 0 {
		t.Fatalf("the vault has %+v", hosting)
	}
	asSystem(t, a.domain, `UPDATE core.user_sessions SET step_up_verified_at = NOW()`)
	bad := a.gives(marina, send, map[string]any{"username": "", "secrets": map[string]string{}}).AssertProp("errors.username", "Fill in this field.")
	if got := bad.Prop[map[string]string]("errors")["secrets.password"]; got != "Fill in this field." {
		t.Errorf("a missing password says %q", got)
	}
	a.gives(marina, send, map[string]any{"way": "invitation"}).AssertProp("errors.way", "Choose one of the options.") // The agency said no account to invite.

	// The name is that of the ask, whatever the form says.
	a.gives(marina, send, map[string]any{"name": "Another", "kind": "ads"}).AssertProp("status", "The access is kept. The agency can use it now.").AssertPropCount("accesses", 1)
	hosting = a.has(marina)["Hosting"]
	if !hosting.Kept || hosting.Ask != nil || hosting.By != accesses.ByYou || hosting.Username != "au•••••" || hosting.Kind != "hosting" {
		t.Errorf("the client sees %+v", hosting)
	}
	a.gives(marina, send, map[string]any{"secrets": map[string]string{"password": forno}}).
		AssertProp("errors.form", "Something changed here in the meantime. Look at the list before you try again.")
	got := a.inside(client, "Hosting")
	if got.State != accesses.Kept || got.Username != "aurora.admin" || got.Theirs == nil || got.Theirs.Name != "Marina" || !got.InPortal || got.Ask != nil {
		t.Errorf("the team sees %+v", got)
	}
	if shown := a.see(a.owner, client+"/accesses/"+hosting.ID); shown.Password != trigo {
		t.Errorf("the vault opened %+v", shown)
	}
	owner := a.open(a.owner, "/app").Prop[string]("user.name")
	a.expect("the record", a.record(""), []string{owner + " seen Hosting", "Marina stored Hosting", owner + " asked Hosting"})
	// Nothing else to do, so the notice says so and no e-mail goes.
	a.assertTold(marina, "given Hosting")
	a.assertNoMail("it was sent")

	a.relay()
	told := a.received(a.owner)
	if len(told) != 1 || told[0].Kind != notices.AccessSent || told[0].Title != "Aurora" {
		t.Errorf("the team hears %+v", told)
	}
}

func TestTheClientChangesAndErases(t *testing.T) {
	a := newAccessTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.holder(client, "Marina")
	a.protects(marina)
	email := "marina@client-" + a.domain
	a.gives(marina, portalAccesses, map[string]any{"name": "Shop", "kind": "site", "url": "loja.example.com"}).AssertPropMissing("errors.form")
	shop := a.has(marina)["Shop"]
	inside := client + "/accesses/" + shop.ID

	a.toChange(marina, shop.ID, "")
	if n := a.warned(mails.AccessChanged, email); n != 0 {
		t.Errorf("%d warnings went for nothing", n)
	}
	a.asks(inside+"/ask", nil, contact).AssertProp("accesses.0.ask.what", accesses.AskChange)
	a.toChange(marina, shop.ID, forno).AssertProp("accesses.0.ask", nil)
	if shown := a.see(a.owner, inside); shown.Password != forno {
		t.Errorf("the vault opened %+v", shown)
	}
	if n := a.warned(mails.AccessChanged, email); n != 1 {
		t.Errorf("%d warnings went, want one", n)
	}

	a.inPortal(marina, http.MethodDelete, portalAccesses+"/"+shop.ID+"/invitation", nil).AssertSee("Something changed here")
	a.inPortal(marina, http.MethodDelete, portalAccesses+"/"+shop.ID+"/password", nil).AssertProp("status", "The password was erased, and the agency knows about it.").AssertPropCount("accesses", 0)
	a.reveal(a.owner, inside, false).AssertNotFound()
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.client_access_secrets`); n != 0 {
		t.Errorf("the vault keeps %d secrets", n)
	}
	if got := a.inside(client, "Shop"); got.State != accesses.StateGone || got.Theirs == nil || got.Theirs.Deed != accesses.Erased {
		t.Errorf("the team sees %+v", got)
	}
	if n := a.warned(mails.AccessErased, email); n != 1 {
		t.Errorf("%d warnings went, want one", n)
	}
	a.toChange(marina, shop.ID, trigo).AssertSee("Something changed here")

	// The agency may ask for it again.
	a.asks(inside+"/ask", nil, contact).AssertProp("accesses.0.ask.what", accesses.AskSend)
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/invite", map[string]any{"invite": strings.Repeat("a", 201)}).AssertProp("errors.invite", "The text has more than 200 characters.")
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/invite", map[string]any{"invite": " accounts@agency.example.com "}).AssertProp("portal.invite", "accounts@agency.example.com")
	a.open(marina, portalAccesses).AssertProp("form.invite", "accounts@agency.example.com")
	a.gives(marina, portalAccesses+"/"+shop.ID+"/send", map[string]any{"way": "invitation"}).AssertProp("status", "The agency knows about the invitation.")
	got := a.inside(client, "Shop")
	if got.Way != accesses.Invitation || got.Holder != "accounts@agency.example.com" || got.Username != "" || len(got.Kept) != 0 {
		t.Errorf("the team sees %+v", got)
	}
	a.toChange(marina, shop.ID, trigo).AssertSee("Something changed here")
	a.inPortal(marina, http.MethodDelete, portalAccesses+"/"+shop.ID+"/invitation", nil).AssertProp("status", "The agency knows that the invitation is over.")
	a.assertHas(marina)
	if n := a.warned(mails.AccessChanged, email) + a.warned(mails.AccessErased, email); n != 2 {
		t.Errorf("%d warnings went, want two", n)
	}
	a.open(a.owner, client+"/history").AssertProp("history.changes.0.deed", "access_uninvited")
}

func TestWhoReachesTheAccessesInThePortal(t *testing.T) {
	a := newAccessTeam(t)
	client, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	marina, contact := a.holder(client, "Marina")
	rafael, _ := a.contact(client, "Rafael") // Only the brand.
	sofia, _ := a.holder(other, "Sofia")
	for _, browser := range []*laraveltest.Client{marina, sofia} {
		a.protects(browser)
	}
	shop, private := a.newAccess(a.owner, client, "Shop", nil), a.newAccess(a.owner, client, "Private", nil)
	a.sendJSON(a.owner, http.MethodPost, shop+"/portal", nil).AssertPropMissing("errors.form")
	a.assertHas(marina, "Shop")
	a.assertHas(sofia)

	closed := func(what string, browser *laraveltest.Client, access string, status int) {
		t.Helper()
		id := idIn(access)
		for name, res := range map[string]*webtest.Response{
			"change": a.toChange(browser, id, forno), "erase": a.inPortal(browser, http.MethodDelete, portalAccesses+"/"+id+"/password", nil),
			"uninvite": a.inPortal(browser, http.MethodDelete, portalAccesses+"/"+id+"/invitation", nil), "send": a.gives(browser, portalAccesses+"/"+id+"/send", nil),
		} {
			if res.Status != status || strings.Contains(res.Body, "Private") {
				t.Errorf("%s: %s answers %d %.200s", what, name, res.Status, res.Body)
			}
		}
	}
	closed("what is internal", marina, private, http.StatusNotFound)
	closed("another client", sofia, shop, http.StatusNotFound)
	closed("what does not exist", marina, "019b0000-0000-7000-8000-000000000000", http.StatusNotFound)
	closed("without the area", rafael, shop, http.StatusNotFound)
	a.open(rafael, portalAccesses).AssertNotFound().AssertInertia("PortalMissing")
	a.open(rafael, portalPath).AssertPropCount("asks", 0).AssertDontSee("Shop")
	a.gives(rafael, portalAccesses, map[string]any{"name": "New", "kind": "site"}).AssertNotFound()
	a.inPortal(rafael, http.MethodPost, portalAccesses+"/protect", nil).AssertNotFound()

	// A preview sees it, changes nothing, and leaves nothing.
	viewer := a.previews(a.owner, client, "")
	a.assertHas(viewer, "Shop")
	closed("a preview", viewer, shop, http.StatusForbidden)
	if got := a.gives(viewer, portalAccesses, map[string]any{"name": "New", "kind": "site"}); got.Status != http.StatusForbidden {
		t.Errorf("a preview sends with %d", got.Status)
	}
	if shown := a.see(a.owner, shop); shown.Password != trigo {
		t.Errorf("the vault opened %+v", shown)
	}

	// The agency closes it: in one access, for a contact, and for everyone.
	a.remove(a.owner, shop+"/portal").AssertProp("status", "The client no longer sees this access. The agency still has it.")
	a.assertHas(marina)
	closed("taken back", marina, shop, http.StatusNotFound)
	a.sendJSON(a.owner, http.MethodPost, shop+"/portal/undo", nil).AssertProp("status", "It is in the portal again.")
	a.assertHas(marina, "Shop")
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{"brand"}})
	a.open(marina, portalAccesses).AssertNotFound()
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{"accesses"}})
	a.turnAccesses(false)
	a.open(marina, portalAccesses).AssertNotFound()
	closed("the area is off", marina, shop, http.StatusNotFound)
	a.open(a.owner, client+"/accesses").AssertProp("accesses.1.name", "Shop")
}

// Without the vault, the portal has no sign of it.
func TestThePortalWithoutTheVault(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/accesses", map[string]any{"on": true}).AssertNotFound()
	a.open(a.owner, portalSettings).AssertDontSee(`"accesses"`)
	contact := a.contactOf(client, "Marina", "marina@client-"+a.domain)
	marina := a.enters(a.invited(contact, "marina@client-"+a.domain, nil))
	asSystem(t, a.domain, `UPDATE core.portal_accesses SET areas = '{brand,accesses}'`) // They had it before the vault went off.
	a.open(marina, portalPath).AssertProp("portal.areas", []any{"brand"}).AssertPropCount("asks", 0)
	a.open(marina, portalAccesses).AssertNotFound()
	a.gives(marina, portalAccesses, map[string]any{"name": "New", "kind": "site"}).AssertNotFound()
	a.asks(client+"/accesses/asks", nil, contact).AssertNotFound()
}

func TestAskingAgainAndTakingItBack(t *testing.T) {
	a := newAccessTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.holder(client, "Marina")
	a.asks(client+"/accesses/asks", nil, contact).AssertPropMissing("errors.contacts")
	hosting := client + "/accesses/" + a.inside(client, "Hosting").ID

	a.sendJSON(a.owner, http.MethodPost, hosting+"/ask/again", nil).AssertProp("errors.form", "The request went out less than an hour ago. Wait a little before you ask again.")
	hourAgo := func() {
		asSystem(t, a.domain, `UPDATE core.client_access_asks SET asked_at = NOW() - INTERVAL '2 hours'`)
	}
	hourAgo()
	a.sendJSON(a.owner, http.MethodPost, hosting+"/ask/again", nil).AssertProp("status", "The request is in the portal.")
	hourAgo()
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{"brand"}})
	a.sendJSON(a.owner, http.MethodPost, hosting+"/ask/again", nil).AssertProp("errors.form", "Choose somebody who has the area Accesses in the portal.")
	a.assertNoMail("the contact lost the area")
	a.assertTold(marina)
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{"accesses"}})

	// Canceled, it leaves the portal and the page of the team, and may come back for a while.
	page := a.remove(a.owner, hosting+"/ask").AssertProp("status", "The request left the portal.").AssertPropCount("accesses", 0)
	if offer := page.Prop[map[string]string]("offer"); offer["address"] != hosting+"/portal/undo" {
		t.Errorf("it offers %+v", offer)
	}
	a.assertHas(marina)
	a.assertTold(marina)
	a.sendJSON(a.owner, http.MethodPost, hosting+"/portal/undo", nil).AssertPropCount("accesses", 1)
	a.assertHas(marina, "Hosting")

	tidy := func(now time.Time) {
		t.Helper()
		if err := rls.WithSystemTx(t.Context(), a.app(), a.tenant(), nil, func(ctx context.Context, tx *sql.Tx) error {
			return accesses.Tidy(ctx, tx, a.tenant(), now)
		}); err != nil {
			t.Fatal(err)
		}
	}
	tidy(time.Now().Add(100 * time.Hour)) // What still waits stays.
	a.remove(a.owner, hosting+"/ask")
	tidy(time.Now())
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.client_accesses`); n != 1 {
		t.Errorf("there are %d accesses, want the one that may come back", n)
	}
	tidy(time.Now().Add(2 * time.Hour))
	if n := countRows(t, a.domain, `SELECT count(*) FROM core.client_accesses`); n != 0 {
		t.Errorf("there are %d accesses that nobody asks for", n)
	}
	a.sendJSON(a.owner, http.MethodPost, hosting+"/portal/undo", nil).AssertNotFound()

	// Taking an access from the portal takes the ask with it.
	shop := a.newAccess(a.owner, client, "Shop", nil)
	a.asks(shop+"/ask", nil, contact)
	a.assertHas(marina, "Shop")
	a.remove(a.owner, shop+"/portal").AssertProp("accesses.0.ask", nil).AssertProp("accesses.0.inPortal", false)
	a.assertHas(marina)

	// Whoever only sees the passwords asks for nothing.
	bia := a.custodian("bia", "core.accesses.read")
	a.open(bia, client+"/accesses").AssertProp("asking", nil).AssertPropCount("accesses", 1)
	for method, path := range map[string]string{http.MethodPost: shop + "/ask", http.MethodDelete: shop + "/portal"} {
		a.sendJSON(bia, method, path, map[string]any{"contacts": idsOf([]string{contact})}).AssertNotFound()
	}
	// Whoever does not see an access does nothing with it either.
	closed := a.newAccess(a.owner, client, "Closed", map[string]any{"onlySome": true, "people": []string{a.member("bia")}})
	caio := a.custodian("caio", "core.accesses.read", "core.accesses.write")
	a.sendJSON(caio, http.MethodPost, closed+"/ask", map[string]any{"contacts": idsOf([]string{contact})}).AssertNotFound()
	a.sendJSON(caio, http.MethodPost, closed+"/portal", nil).AssertNotFound()
}

// Who of the team hears of the client is who may see that access, and nobody else.
func TestOnlyWhoSeesTheAccessHearsOfTheClient(t *testing.T) {
	a := newAccessTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.holder(client, "Marina")
	a.protects(marina)
	bia := a.custodian("bia", "core.accesses.read")
	caio := a.custodian("caio", "core.accesses.read", "core.accesses.write")
	a.sendJSON(caio, http.MethodPost, client+"/accesses/asks", map[string]any{
		"name": "Hosting", "kind": "hosting", "contacts": idsOf([]string{contact}), "onlySome": true, "people": []string{a.member("caio")},
	}).AssertProp("status", "The request is in the portal.")
	a.gives(marina, portalAccesses+"/"+a.has(marina)["Hosting"].ID+"/send", nil).AssertPropMissing("errors.form")
	a.assertHas(marina, "Hosting")
	a.relay()
	if told := a.received(caio); len(told) != 1 || told[0].Kind != notices.AccessSent {
		t.Errorf("whoever asked hears %+v", told)
	}
	if told := a.received(bia); len(told) != 0 {
		t.Errorf("bia hears %+v", told)
	}
	a.open(bia, client+"/accesses").AssertPropCount("accesses", 0)
}

func TestTheFieldsThatTheClientFillsIn(t *testing.T) {
	a := newAccessTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.holder(client, "Marina")
	a.protects(marina)
	pin := a.newField(custom.SecretKey, "Support PIN", custom.Text, func(f *custom.Field) { f.Secret = true })
	plan := a.newField(custom.SecretKey, "Plan", custom.Text, func(f *custom.Field) { f.Required = true })
	inner := a.newField(custom.SecretKey, "Cost center", custom.Text, nil)

	// Everything starts internal, also for who writes the form by hand.
	a.open(marina, portalAccesses).AssertPropCount("form.secrets", 0).AssertDontSee("Plan").AssertDontSee("Cost center")
	by := map[string]any{
		"name": "Shop", "kind": "site", "secrets": map[string]string{"password": trigo, pin.ID: "9071-pin"},
		"custom": map[string][]string{plan.Input(): {"Gold"}, inner.Input(): {"42"}},
	}
	a.gives(marina, portalAccesses, by).AssertPropMissing("errors.form")
	a.open(a.owner, client+"/accesses").AssertDontSee("Gold").AssertDontSee("\"42\"") // An ID may end with 42.
	if shown := a.see(a.owner, client+"/accesses/"+a.inside(client, "Shop").ID); len(shown.Fields) != 0 {
		t.Errorf("the vault opened %+v", shown)
	}

	for _, field := range []string{pin.ID, plan.ID} {
		a.sendJSON(a.owner, http.MethodPut, portalSettings+"/fields/"+field, map[string]any{"on": true}).AssertPropMissing("errors.form")
	}
	a.asks(client+"/accesses/asks", nil, contact)
	hosting := a.has(marina)["Hosting"].ID
	a.open(marina, portalAccesses).AssertPropCount("form.secrets", 1).AssertPropCount("form.custom."+hosting, 1).AssertDontSee("Cost center")
	missing := a.gives(marina, portalAccesses+"/"+hosting+"/send", map[string]any{"custom": map[string][]string{}})
	if got := missing.Prop[map[string]string]("errors")[plan.Input()]; got == "" {
		t.Errorf("a field that is required may be empty: %.300s", missing.Body)
	}
	a.gives(marina, portalAccesses+"/"+hosting+"/send", by).AssertPropMissing("errors.form")
	if shown := a.see(a.owner, client+"/accesses/"+hosting); len(shown.Fields) != 1 || shown.Fields[0].Value != "9071-pin" {
		t.Errorf("the vault opened %+v", shown)
	}
	page := a.open(marina, portalAccesses).AssertSee("Gold").AssertDontSee("9071-pin").AssertDontSee("Support PIN\",\"cell")
	if strings.Contains(page.Body, "\"42\"") {
		t.Error("the client wrote an internal field")
	}
}
