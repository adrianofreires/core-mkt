package feature_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/corrections"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/tests"
)

// This file has the attacks of the review before the external one (EM-100). Those that go through every address ask the
// application which ones there are, so a new one is in them by itself.

type address struct {
	method, path string
	names        []string
}

// at puts a value in each place of the address.
func (at address) at(value func(name string) string) string {
	path := at.path
	for _, name := range at.names {
		path = strings.Replace(path, "{"+name+"}", value(name), 1)
	}

	return path
}

// leaves reports that an address would take the person of the test out, or their second factor.
func (at address) leaves() bool {
	return strings.HasSuffix(at.path, "/logout") || strings.HasSuffix(at.path, "/leave") || strings.HasSuffix(at.path, "/two-factor") || strings.HasSuffix(at.path, "/setup")
}

// outside are the addresses for whoever is not of the team.
func (a *agencyTeam) outside() (all []address) {
	a.t.Helper()
	var routes []struct {
		URI     string   `json:"uri"`
		Methods []string `json:"methods"`
	}
	if err := json.Unmarshal([]byte(a.client.Command("route:list --json").Stdout), &routes); err != nil {
		a.t.Fatal(err)
	}
	for _, route := range routes {
		if !strings.HasPrefix(route.URI, "/portal") && !strings.HasPrefix(route.URI, "/g") && !strings.HasPrefix(route.URI, "/auth/portal") {
			continue
		}
		one := address{path: route.URI}
		for _, part := range strings.Split(route.URI, "/") {
			if name, ok := strings.CutPrefix(part, "{"); ok {
				one.names = append(one.names, strings.TrimSuffix(name, "}"))
			}
		}
		for _, method := range route.Methods {
			if method != http.MethodHead {
				one.method = method
				all = append(all, one)
			}
		}
	}
	if len(all) < 60 {
		a.t.Fatalf("only %d addresses", len(all))
	}

	return all
}

// attacks sends one request as a script would, without following where it goes.
func (a *agencyTeam) attacks(browser *laraveltest.Client, n int, method, path string, body any) *webtest.Response {
	a.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	request := httptest.NewRequest(method, a.url(path), bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Referer", a.url(portalPath))

	// Each one from another network, so that the limits of attempts do not hide the answer.
	return browser.WithoutRedirects().WithIP(fmt.Sprintf("10.%d.%d.1", n/250%250, n%250)).Do(request)
}

// everyArea is a contact who sees everything that the portal has, and whose account has the second factor.
func (a *agencyTeam) everyArea(client, name string) (browser *laraveltest.Client, contact string) {
	a.t.Helper()
	email := strings.ToLower(name) + "@client-" + a.domain
	contact = a.contactOf(client, name, email)
	browser = a.enters(a.invited(contact, email, map[string]any{"areas": []string{"company", "brand", "projects", "approvals", "accesses", "contracts"}}))
	a.approver(contact, true).AssertPropMissing("errors.form")
	a.protects(browser)

	return browser, contact
}

func newWholePortal(t *testing.T) *agencyTeam {
	t.Helper()
	a := newPieceTeam(t, portalIn("on"), vaultOn())
	for _, area := range []string{"company", "brand", "projects", "approvals", "accesses", "contracts"} {
		a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/"+area, map[string]any{"on": true}).AssertPropMissing("errors.form")
	}
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/links", map[string]any{"on": true}).AssertPropMissing("errors.form")
	a.showsAnnouncements(true)
	a.charges("USD", "BRL", "EUR")
	a.signs(map[string]any{"enabled": true}).AssertPropMissing("errors.enabled")

	return a
}

func (a *agencyTeam) ask(query string) (answer string) {
	a.t.Helper()
	if err := rls.WithSystemTx(a.t.Context(), openAs(a.t, tests.Shared(a.t).AppURL), tenantOf(a.t, a.domain), nil, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, query).Scan(&answer)
	}); err != nil {
		a.t.Fatal(query, err)
	}

	return answer
}

// Every address of the portal and of the links, with everything that another client has there: nothing answers, and nothing
// changes. The same with the session of that client in the address of another agency.
func TestNoAddressAnswersAboutAnotherClient(t *testing.T) {
	a := newWholePortal(t)
	ours, theirs := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	marina, _ := a.everyArea(ours, "Marina")
	rafael, contact := a.everyArea(theirs, "Rafael")
	project := a.newProject(a.owner, "Secret project", url.Values{"client": {idIn(theirs)}})
	task := a.newTask(a.owner, "Secret task", url.Values{"relation": {"project:" + idIn(project)}})
	a.shows(project, task)
	a.answers(rafael, task, "Secret message").AssertPropMissing("errors.message")
	file := a.upload(a.owner, taskKey, task, "secret-file.png", picture(t))
	a.scan()
	a.sendJSON(a.owner, http.MethodPut, filesPath+"/"+file+"/shown", map[string]any{"shown": true}).AssertPropMissing("errors.form")
	piece := a.ready(theirs, "Secret piece")
	a.sendsOut(piece, 1, nil, contact).AssertPropMissing("errors.to")
	a.remarks(rafael, inPieces(piece), "Secret note", nil).AssertPropMissing("errors.text")
	a.gives(rafael, portalAccesses, map[string]any{"name": "Secret access", "kind": "hosting"}).AssertPropMissing("errors.name")
	a.announces("Secret announcement", map[string]any{"clients": some("clients", idIn(theirs))})
	contract := a.closed(theirs, "Secret contract", signer(contact, "Rafael", "rafael@client-"+a.domain))
	a.exhibits(contract, false).AssertPropMissing("errors.portal")
	a.sendsLinks(contract, links(0, "rafael@client-"+a.domain)).AssertPropMissing("errors.email.0")
	toSign := a.signsAt(rafael, contract)
	asked := a.corrects(rafael, map[string]string{"legalName": "Secret name"}, nil, "Secret note").Prop[corrections.Page]("company").Asked.ID
	a.publishes(a.owner, theirs, map[string]any{"name": "Secret channel", "url": "secret.example", "inPortal": true}).AssertPropMissing("errors.url")
	for _, client := range []string{ours, theirs} {
		a.sendFrom(a.owner, client+"/channels", http.MethodPut, client+"/channel-filling", map[string]any{"on": true}).AssertProp("channelsOut.fills", true)
	}
	sheet := a.sheet(rafael, inPieces(piece))
	theirIDs := map[string]string{
		"file": file, "note": sheet.Notes[0].ID, "access": a.has(rafael)["Secret access"].ID, "client": idIn(theirs), "contact": idIn(contact),
		"notice": a.ask(`SELECT id::text FROM core.contact_notices LIMIT 1`), "announcement": a.ask(`SELECT id::text FROM core.announcements LIMIT 1`),
		"recipient": idIn(toSign), "paper": idIn(contract), "correction": asked,
		"channel": a.channelsOut(rafael).Channels[0].ID,
	}
	a.open(rafael, clientPage(task)).AssertSee("Secret message") // It is there, for who may see it.
	a.open(rafael, toSign).AssertInertia("PortalSign").AssertSee("Secret contract")
	a.open(rafael, portalFiles+"/"+file+"/open").AssertStatus(http.StatusFound)

	kept := func() (sums []string) {
		for _, table := range []string{
			"client_accesses", "client_access_secrets", "client_access_log", "client_messages", "review_answers", "review_notes", "review_sendings", "attachments",
			"contact_notices", "announcement_people", "portal_accesses", "client_brands", "signings", "signing_events", "sign_recipients",
			"client_corrections", "client_confirmations", "client_channels",
		} {
			sums = append(sums, table+" "+a.ask(`SELECT md5(COALESCE(string_agg(x::text, '|' ORDER BY x::text), '')) FROM core.`+table+` x`))
		}

		return sums
	}
	before := strings.Join(kept(), "\n")
	secrets := []string{"Boreal", "Secret", "secret-file", "Rafael", sheet.Sending}
	n := 0
	try := func(who string, browser *laraveltest.Client, at *agencyTeam) {
		for _, one := range a.outside() {
			if strings.HasPrefix(one.path, "/auth/") || one.path == portalAccesses && one.method == http.MethodPost || one.path == portalCompany+"/corrections" || one.path == portalChannels && one.method == http.MethodPost || one.leaves() {
				continue // These are of who asks.
			}
			for kind, record := range map[string]string{"projects": idIn(project), "tasks": idIn(task), "approvals": idIn(piece), "contracts": idIn(contract)} {
				n++
				path := one.at(func(name string) string {
					switch id, ok := theirIDs[name]; {
					case name == "kind":
						return kind
					case ok:
						return id
					}

					return record
				})
				answer := "approve"
				if !strings.HasSuffix(path, "/answer") {
					answer = kind
				}
				got := at.attacks(browser, n, one.method, path, map[string]any{
					"kind": answer, "key": kind, "id": record, "text": "Attack", "name": "attack.png", "size": 10, "sending": sheet.Sending, "client": idIn(theirs),
					"way": "password", "username": "attack", "why": "Attack", "document": "123456", "agrees": true, "secrets": map[string]string{"password": trigo},
				})
				for _, secret := range secrets {
					if strings.Contains(got.Body, secret) {
						t.Errorf("%s: %s %s answers %d with %q", who, one.method, path, got.Status, secret)
					}
				}
				if strings.Contains(got.Header.Get("Location"), "X-Amz") {
					t.Errorf("%s: %s %s gives an address of the storage", who, one.method, path)
				}
			}
		}
	}
	try("another client", marina, a)
	a.open(marina, portalAccesses).AssertInertia("PortalAccesses")
	try("nobody", a.client.NewBrowser(), a)
	try("the team", a.owner, a)
	other := *a
	other.domain = tests.NewAgency(t, a.client)
	try("the client, at another agency", rafael, &other)
	if after := strings.Join(kept(), "\n"); after != before {
		t.Errorf("something changed:\n%s\n\n%s", before, after)
	}
}

// What PostgreSQL does not keep is not an error of the server, at any address.
func TestNoAddressFailsWithAWrongText(t *testing.T) {
	a := newWholePortal(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.everyArea(client, "Marina")
	piece := a.ready(client, "Post")
	a.sendsOut(piece, 1, nil, contact)
	contract := a.closed(client, "Blog", signer(contact, "Marina", "marina@client-"+a.domain))
	a.exhibits(contract, false)
	a.sendsLinks(contract, links(0, "marina@client-"+a.domain))
	toSign := idIn(a.signsAt(marina, contract))
	n := 0
	for _, one := range a.outside() {
		if one.leaves() {
			continue
		}
		for _, place := range []string{"x", "%00", "%FF", idIn(piece), toSign, idIn(contract)} {
			for _, value := range []any{"\x00", "a\x00b", "<b>", 7, nil, []any{nil}, map[string]any{"x": nil}} {
				body := map[string]any{}
				for _, name := range []string{
					"client", "code", "contact", "custom", "email", "endpoint", "id", "key", "keys", "kind", "locale", "message", "name", "on", "password", "place", "reasons", "secrets", "sending", "size",
					"seen", "note", "text", "timezone", "token", "url", "username", "way", "why", "document", "agrees", "percent",
				} {
					body[name] = value
				}
				n++
				path := one.at(func(name string) string {
					switch {
					case name == "kind" && place == idIn(contract):
						return "contracts"
					case name == "kind":
						return "approvals"
					}

					return place
				})
				if got := a.attacks(marina, n, one.method, path, body); got.Status >= http.StatusInternalServerError {
					t.Fatalf("%s %s with %q answers %d: %v", one.method, path, value, got.Status, got.Cause)
				}
				if one.method == http.MethodGet {
					break // It has no body.
				}
			}
		}
	}
	a.open(marina, portalPath).AssertInertia("PortalHome")
	for _, path := range []string{"/auth/agency/login", "/auth/agency/forgot-password", portalSignIn} {
		if got := a.attacks(a.client.NewBrowser(), n, http.MethodPost, path, map[string]any{"email": "a\x00b@example.com", "password": "a\x00b"}); got.Status >= http.StatusInternalServerError {
			t.Errorf("%s answers %d: %v", path, got.Status, got.Cause)
		}
	}
}

// Many at once: one answer to a piece, one browser for a code, and one account for an invitation.
func TestOnlyOneWinsARace(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	marina, first := a.answersIn(client, "Marina")
	paulo, second := a.answersIn(client, "Paulo")
	piece := a.ready(client, "Post")
	a.sendsOut(piece, 1, nil, first, second)
	at := inPieces(piece)
	sending := a.sheet(marina, at).Sending
	together := func(many int, fn func(i int)) {
		var all sync.WaitGroup
		for i := range many {
			all.Go(func() { fn(i) })
		}
		all.Wait()
	}
	together(12, func(i int) {
		who, kind := marina, "approve"
		if i%2 == 1 {
			who, kind = paulo, "change"
		}
		a.attacks(who, i, http.MethodPost, at+"/answer", map[string]any{"sending": sending, "kind": kind, "reasons": []string{}, "message": "Text"})
	})
	if answers := a.sheet(marina, at).Answers; len(answers) != 1 {
		t.Errorf("the piece has %d answers", len(answers))
	}

	email := "rita@client-" + a.domain
	rita := a.contactOf(client, "Rita", email)
	a.approver(rita, true)
	a.allowsLinks(client, true)
	reel := a.ready(client, "Reel")
	a.sendsOut(reel, 1, nil, rita)
	browsers := func(path, token string) (all []*laraveltest.Client) {
		for range 6 {
			browser := a.client.NewBrowser()
			openLink(browser, a.domain, path, token)
			all = append(all, browser)
		}

		return all
	}
	by := browsers(guestPath, a.linkFor(reel, rita))
	a.atGate(by[0], guestPath+"/code", nil)
	code := a.codeFor(email)
	together(len(by), func(i int) { a.atGate(by[i], guestPath+"/enter", url.Values{"code": {code}}) })
	if sessions := countRows(t, a.domain, `SELECT COUNT(*) FROM core.guest_sessions`); sessions != 1 {
		t.Errorf("one code opened %d sessions", sessions)
	}

	email = "xavier@client-" + a.domain
	by = browsers(portalInvitation, a.invited(a.contactOf(client, "Xavier", email), email, nil))
	entered := make([]bool, len(by))
	together(len(by), func(i int) {
		entered[i] = strings.Contains(submit(by[i], a.domain, portalInvitation, url.Values{"password": {fmt.Sprint(newPassword, i)}}).Body, "PortalHome")
	})
	if in := strings.Count(fmt.Sprint(entered), "true"); in != 1 {
		t.Errorf("one invitation let %d in", in)
	}
}

// A copy of the cookie of a link does not go on after its owner leaves, nor after the contact has another e-mail.
func TestLeavingALinkEndsIt(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	email := "rafael@client-" + a.domain
	contact := a.contactOf(client, "Rafael", email)
	a.approver(contact, true)
	a.allowsLinks(client, true)
	piece := a.ready(client, "Post")
	a.sendsOut(piece, 1, nil, contact)
	at := guestPath + "/approvals/" + idIn(piece)
	open := func() int {
		return countRows(t, a.domain, `SELECT COUNT(*) FROM core.guest_sessions WHERE revoked_at IS NULL`)
	}

	browser := a.comesByLink(a.linkFor(piece, contact), email)
	if open() != 1 {
		t.Fatal("there is no session")
	}
	a.atGate(browser, guestPath+"/leave", nil)
	if open() != 0 {
		t.Error("the session goes on after they left")
	}

	browser = a.comesByLink(a.linkFor(piece, contact), email)
	a.put(a.owner, contact, url.Values{"name": {"Rafael Lima"}, "email": {strings.ToUpper(email)}}).AssertProp("status", "The contact was saved.")
	a.open(browser, at).AssertInertia("PortalApproval")
	waiting := a.client.NewBrowser()
	openLink(waiting, a.domain, guestPath, a.linkFor(piece, contact))
	a.atGate(waiting, guestPath+"/code", nil)
	code := sixNumbers.FindString(a.emails.Emails()[len(a.emails.Emails())-1].Text)
	a.put(a.owner, contact, url.Values{"name": {"Rafael Lima"}, "email": {"another@client-" + a.domain}}).AssertProp("status", "The contact was saved.")
	a.open(browser, at).AssertInertia("GuestLink")
	a.assertRefused("code", a.atGate(waiting, guestPath+"/enter", url.Values{"code": {code}}))
}

// The account is of the person, so another e-mail in the record takes nobody out, and the agency has to know.
func TestAnotherEMailInTheRecordKeepsTheAccess(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.contact(client, "Marina")
	email := "marina@client-" + a.domain
	a.put(a.owner, contact, url.Values{"name": {"Marina"}, "email": {email}}).AssertProp("status", "The contact was saved.")
	a.put(a.owner, contact, url.Values{"name": {"Paulo"}, "email": {"paulo@client-" + a.domain}}).
		AssertProp("status", "The contact was saved. Their access to the portal is still that of "+email+". If someone else took their place, suspend that access.")
	a.open(marina, portalPath).AssertInertia("PortalHome")
}

func TestAPreviewEndsWithTheClient(t *testing.T) {
	a := newPortalTeam(t)
	client := a.newClient(a.owner, "Aurora")
	keeper := a.custodian("carla", "core.portal.impersonate", "core.portal.contacts.manage")
	carla := a.member("carla")
	a.put(a.owner, client+"/team", url.Values{"team[]": {carla}})
	a.giveAccess(a.owner, carla, a.role("Role of carla"), "assigned_accounts")
	viewer := a.previews(keeper, client, "")
	a.open(viewer, portalPath).AssertInertia("PortalHome")
	a.put(a.owner, client+"/team", url.Values{"none": {"1"}})
	a.open(keeper, client).AssertNotFound()
	a.assertOut("whoever previewed does not see the client any more", viewer)
}
