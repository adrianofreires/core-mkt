package feature_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/reviews"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	portalPieces = portalPath + "/approvals"
	guestPath    = "/g"
)

// newClientReview is an agency that sends its pieces to the clients, also by link.
func newClientReview(t *testing.T) *agencyTeam {
	t.Helper()
	a := newPieceTeam(t, portalIn("on"))
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/approvals", map[string]any{"on": true}).AssertPropMissing("errors.form")
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/links", map[string]any{"on": true}).AssertPropMissing("errors.form")

	return a
}

func (a *agencyTeam) allowsLinks(client string, on bool) *webtest.Response {
	a.t.Helper()

	return a.sendJSON(a.owner, http.MethodPut, client+"/approval-links", map[string]any{"on": on})
}

func (a *agencyTeam) approver(contact string, on bool) *webtest.Response {
	a.t.Helper()

	return a.sendJSON(a.owner, http.MethodPut, contact+"/approver", map[string]any{"on": on})
}

// answersIn is a contact with an account who may approve.
func (a *agencyTeam) answersIn(client, name string) (browser *laraveltest.Client, address string) {
	a.t.Helper()
	email := strings.ToLower(name) + "@client-" + a.domain
	address = a.contactOf(client, name, email)
	browser = a.enters(a.invited(address, email, map[string]any{"areas": []string{"approvals"}}))
	a.approver(address, true).AssertPropMissing("errors.form")

	return browser, address
}

// ready is a piece that the team approved.
func (a *agencyTeam) ready(client, name string, items ...string) string {
	a.t.Helper()
	piece := a.newPiece(a.owner, client, name, version("Caption of "+name, 0, items...), url.Values{"reviewers": {a.member("owner")}})
	a.decide(a.owner, piece, "approve", 1, nil).AssertProp("review.state", "approved")

	return piece
}

func idsOf(contacts []string) (ids []string) {
	for _, one := range contacts {
		_, id, _ := strings.Cut(one, "/contacts/")
		ids = append(ids, id)
	}

	return ids
}

func (a *agencyTeam) sendsOut(piece string, seen int, more map[string]any, contacts ...string) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"to": idsOf(contacts), "seen": seen, "message": "Have a look.", "due": ""}
	for name, value := range more {
		body[name] = value
	}

	return a.sendFrom(a.owner, piece, http.MethodPost, piece+"/client", body)
}

func inPieces(piece string) string { return portalPieces + "/" + idIn(piece) }

func (a *agencyTeam) sheet(browser *laraveltest.Client, address string) reviews.Sheet {
	a.t.Helper()

	return a.open(browser, address).AssertInertia("PortalApproval").Prop[reviews.Sheet]("sheet")
}

func (a *agencyTeam) replies(browser *laraveltest.Client, address, kind string, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"sending": a.sheet(browser, address).Sending, "kind": kind, "reasons": []string{}, "message": ""}
	for name, value := range more {
		body[name] = value
	}

	return a.sendFrom(browser, address, http.MethodPost, address+"/answer", body)
}

func (a *agencyTeam) remarks(browser *laraveltest.Client, address, text string, place any) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(browser, address, http.MethodPost, address+"/notes", map[string]any{"sending": a.sheet(browser, address).Sending, "text": text, "place": place})
}

// linkFor returns the token of a new link.
func (a *agencyTeam) linkFor(piece, contact string) string {
	a.t.Helper()
	answer := a.sendJSON(a.owner, http.MethodPost, piece+"/client/links", map[string]any{"contact": idsOf([]string{contact})[0]}).AssertOK()
	var link struct{ Link string }
	if err := json.Unmarshal([]byte(answer.Body), &link); err != nil || !strings.Contains(link.Link, "/g#") {
		a.t.Fatalf("got %q %v", answer.Body, err)
	}
	_, token, _ := strings.Cut(link.Link, "#")

	return token
}

// atGate sends a form of the page of a link.
func (a *agencyTeam) atGate(browser *laraveltest.Client, path string, fields url.Values) *webtest.Response {
	return browser.From(a.url(guestPath)).Post(a.url(path), fields)
}

var sixNumbers = regexp.MustCompile(`(?m)^\d{6}$`)

// codeFor returns the last code that went to an address.
func (a *agencyTeam) codeFor(email string) string {
	a.t.Helper()
	sent := a.emails.Emails()
	last := sent[len(sent)-1]
	code := sixNumbers.FindString(last.Text)
	if !last.HasTo(email) || code == "" || !strings.Contains(last.HTML, code) {
		a.t.Fatalf("no code went to %s:\n%s", email, last.Text)
	}

	return code
}

// comesByLink opens a link and types the code.
func (a *agencyTeam) comesByLink(token, email string) *laraveltest.Client {
	a.t.Helper()
	browser := a.client.NewBrowser()
	openLink(browser, a.domain, guestPath, token).AssertInertia("GuestLink").AssertProp("step", "ask")
	a.atGate(browser, guestPath+"/code", nil).AssertInertia("GuestLink").AssertProp("step", "code")
	a.atGate(browser, guestPath+"/enter", url.Values{"code": {a.codeFor(email)}}).AssertInertia("PortalApproval")

	return browser
}

func (a *agencyTeam) reasonOf(name string) string {
	a.t.Helper()
	for _, reason := range a.reasons() {
		if reason.Text == name || name == "" {
			return reason.Value
		}
	}
	a.t.Fatal("no reason", name)

	return ""
}

// reasons are those that whoever reviews may choose.
func (a *agencyTeam) reasons() []sdk.Option {
	a.t.Helper()
	client := a.newClient(a.owner, "Reasons "+sdk.NewID()[30:])
	piece := a.newPiece(a.owner, client, "For its reasons", version("x", 0), url.Values{"reviewers": {a.member("owner")}})

	return a.review(a.owner, piece).Reasons
}

// The proof of the delivery: the answer keeps who, when, and which version, and nobody can change it.
func TestAnAnswerOfTheClientNeverChanges(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.answersIn(client, "Marina")
	file := a.trayed(a.owner, "post.png", picture(t))
	piece := a.ready(client, "Post", file)

	a.open(marina, inPieces(piece)).AssertNotFound()
	a.assertRefused("to", a.sendsOut(piece, 1, nil))
	a.assertRefused("conflict", a.sendsOut(piece, 2, nil, contact))
	a.assertRefused("due", a.sendsOut(piece, 1, map[string]any{"due": "2020-01-01"}, contact))
	sent := a.sendsOut(piece, 1, nil, contact).AssertProp("status", "Version 1 sent to Marina. The e-mail goes in 5 minutes, with everything that you send until then.").Prop[reviews.Page]("review")
	if sent.State != "client" || len(sent.Client.Missing) != 1 || sent.Client.Missing[0].Link || sent.Client.Sendings[0].Message != "Have a look." || !sent.Client.Withdraws || !sent.Client.Registers || sent.Client.Path != inPieces(piece) {
		t.Fatalf("got %+v", sent.Client)
	}
	// While it waits for the client, the team changes nothing.
	a.assertRefused("contents", a.sendVersion(a.owner, piece, version("Another", 1, file)))
	a.assertRefused("conflict", a.decide(a.owner, piece, "reopen", 1, nil))

	page := a.sheet(marina, inPieces(piece))
	if page.State != "waits" || !page.Turn || !page.Acts || page.Title != "Post" || page.Message != "Have a look." || len(page.Versions) != 1 || page.Versions[0].Caption != "Caption of Post" || page.By != "" {
		t.Fatalf("got %+v", page)
	}
	a.open(marina, portalPath).AssertProp("approvals.0.list.0.title", "Post").AssertProp("approvals.0.kind.path", portalPieces)
	// The menu says how many wait, on every page.
	a.open(marina, portalPath+"/account").AssertProp("portal.works.0.path", portalPieces).AssertProp("portal.works.0.group", "answers").AssertProp("portal.works.0.waiting", 1)
	if answer := a.open(marina, inPieces(piece)+"/files/"+file+"/open"); answer.Status != http.StatusFound && answer.Status != http.StatusSeeOther {
		t.Errorf("the file answers %d", answer.Status)
	}
	a.replies(marina, inPieces(piece), "approve", nil).AssertProp("sheet.state", "approved").AssertProp("sheet.answers.0.mine", true).AssertProp("sheet.answers.0.via", "portal")

	got := a.review(a.owner, piece)
	answer := got.Client.Sendings[0].Answers[0]
	if got.State != "client_approved" || answer.Name != "Marina" || answer.Kind != "approve" || answer.Via != "portal" || len(answer.Fingerprint) != 64 || answer.At == "" || got.Client.Sendings[0].Version != 1 {
		t.Fatalf("got %s %+v", got.State, got.Client)
	}
	if answer.Fingerprint != got.Decisions[0].Fingerprint {
		t.Error("the client answered about something else than the team")
	}

	// Not twice, not from an old page, and nobody takes it back.
	a.assertRefused("conflict", a.sendFrom(marina, inPieces(piece), http.MethodPost, inPieces(piece)+"/answer", map[string]any{"sending": page.Sending, "kind": "change", "message": "No"}))
	a.assertRefused("conflict", a.sendFrom(a.owner, piece, http.MethodDelete, piece+"/client", nil))
	a.sendJSON(a.owner, http.MethodDelete, piece, nil)
	a.open(a.owner, piece).AssertOK()

	// The database refuses it too, also to the Core.
	for _, table := range []string{"review_answers", "review_recipients", "review_sendings", "review_approvers"} {
		column := map[string]string{"review_answers": "message", "review_recipients": "name", "review_sendings": "message", "review_approvers": "relation_type"}[table]
		for _, statement := range []string{"UPDATE core." + table + " SET " + column + " = 'x'", "DELETE FROM core." + table} {
			if table == "review_approvers" && strings.HasPrefix(statement, "DELETE") {
				continue // Whoever stops approving. Their answers stay.
			}
			err := rls.WithSystemTx(t.Context(), a.app(), a.tenant(), nil, func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, statement)

				return err
			})
			if err == nil || !strings.Contains(err.Error(), "permission denied") {
				t.Errorf("%s: got %v", statement, err)
			}
		}
	}
	err := rls.WithSystemTx(t.Context(), a.app(), a.tenant(), nil, func(ctx context.Context, tx *sql.Tx) error {
		done, err := tx.ExecContext(ctx, `UPDATE core.review_sendings SET withdrawn_at = NOW(), withdrawn_by = author_id`)
		if err != nil {
			return err
		}
		if count, _ := done.RowsAffected(); count != 0 {
			t.Error("an answered version was taken back")
		}

		return nil
	})
	if err != nil {
		t.Error(err)
	}
	// Whoever stops approving, or goes away, leaves the answer behind.
	a.approver(contact, false).AssertProp("status", "Marina can no longer approve. What they already answered still counts.")
	if a.review(a.owner, piece).Client.Sendings[0].Answers[0].Name != "Marina" {
		t.Error("the answer went away")
	}
}

func TestTheClientAsksForAChange(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.answersIn(client, "Marina")
	rafael, other := a.answersIn(client, "Rafael")
	piece := a.ready(client, "Post")
	reason := a.reasonOf("")
	a.note(a.owner, piece, "Only for us", map[string]any{"version": 1})
	a.sendsOut(piece, 1, map[string]any{"all": true, "due": "2099-01-05"}, contact, other).AssertProp("status", "Version 1 sent to 2 people. The e-mail goes in 5 minutes, with everything that you send until then.")

	if page := a.open(marina, inPieces(piece)); strings.Contains(page.Body, "Only for us") || strings.Contains(page.Body, a.member("owner")) {
		t.Error("the client reads something of the team")
	}
	if page := a.sheet(marina, inPieces(piece)); page.Due != "2099-01-05" || !slices.Equal(page.Waits, []string{"Marina", "Rafael"}) {
		t.Errorf("got %+v", page.Theirs)
	}
	a.replies(marina, inPieces(piece), "approve", nil).AssertProp("sheet.state", "waits").AssertProp("sheet.turn", false)
	if got := a.review(a.owner, piece); got.State != "client" || got.Client.Withdraws || len(got.Client.Missing) != 1 {
		t.Errorf("one of two approved, and got %s %+v", got.State, got.Client)
	}
	a.assertRefused("reasons", a.replies(rafael, inPieces(piece), "change", nil))
	a.assertRefused("message", a.replies(rafael, inPieces(piece), "change", map[string]any{"reasons": []string{reason}}))
	a.remarks(rafael, inPieces(piece), "The price is old", map[string]any{"caption": true}).AssertProp("sheet.notes.0.text", "The price is old").AssertProp("sheet.notes.0.mine", true)
	a.remarks(rafael, inPieces(piece), "By mistake", nil)
	notes := a.sheet(rafael, inPieces(piece)).Notes
	a.sendFrom(marina, inPieces(piece), http.MethodDelete, inPieces(piece)+"/notes/"+notes[1].ID+"?sending="+a.sheet(rafael, inPieces(piece)).Sending, nil)
	if len(a.sheet(rafael, inPieces(piece)).Notes) != 2 {
		t.Error("someone else deleted a comment")
	}
	a.sendFrom(rafael, inPieces(piece), http.MethodDelete, inPieces(piece)+"/notes/"+notes[1].ID+"?sending="+a.sheet(rafael, inPieces(piece)).Sending, nil).AssertProp("status", "Your comment was deleted.")
	a.replies(rafael, inPieces(piece), "change", map[string]any{"reasons": []string{reason}}).AssertProp("sheet.state", "changes")

	// Marina learns that Rafael asked for a change, and not what they wrote in the answer.
	for _, one := range a.sheet(marina, inPieces(piece)).Answers {
		if one.Name == "Rafael" && (one.Mine || len(one.Reasons) > 0 || one.Fingerprint != "") {
			t.Errorf("Marina reads %+v", one)
		}
	}
	got := a.review(a.owner, piece)
	if got.State != "client_changes" || !got.Sends || len(got.Client.Notes) != 1 || !got.Client.Speaks {
		t.Fatalf("got %s %+v", got.State, got.Client)
	}
	note := piece + "/client/notes/" + got.Client.Notes[0].ID
	a.sendFrom(a.owner, piece, http.MethodPost, note, map[string]any{"text": "We are fixing it"}).AssertPropMissing("errors.text")
	a.sendFrom(a.owner, piece, http.MethodPut, note+"/resolved", map[string]any{"resolved": true}).AssertProp("review.client.notes.0.resolved", true)
	if one := a.sheet(rafael, inPieces(piece)).Notes[0]; len(one.Replies) != 1 || one.Replies[0].Name != "" || one.Replies[0].Text != "We are fixing it" {
		t.Errorf("Rafael reads %+v", one)
	}
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/rules", map[string]any{"names": true})
	if one := a.sheet(rafael, inPieces(piece)).Notes[0]; one.Replies[0].Name == "" {
		t.Error("the agency shows the names, and there is none")
	}

	// The next version is internal until the team sends it too.
	a.sendVersion(a.owner, piece, version("New price", 1)).AssertProp("review.state", "review")
	if page := a.sheet(marina, inPieces(piece)); page.Version != 1 || len(page.Versions) != 1 || page.State != "changes" {
		t.Errorf("the client sees %+v", page)
	}
	a.decide(a.owner, piece, "approve", 2, nil).AssertProp("review.state", "approved")
	a.sendsOut(piece, 2, nil, contact, other).AssertProp("review.state", "client")
	if page := a.sheet(marina, inPieces(piece)); page.Version != 2 || len(page.Versions) != 2 || !page.Turn {
		t.Errorf("the client sees %+v", page)
	}
	// One is enough this time, and the other learns that nothing waits any more.
	a.replies(marina, inPieces(piece), "approve", nil).AssertProp("sheet.state", "approved")
	a.assertRefused("conflict", a.replies(rafael, inPieces(piece), "approve", nil))
}

func TestTakingItBackAndAnAnswerFromOutside(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact := a.answersIn(client, "Marina")
	a.join("bia", "Team member")
	bia := a.client.NewBrowser()
	signIn(bia, a.domain, a.email("bia"), newPassword)
	piece := a.newPiece(a.owner, client, "Post", version("Caption", 0), url.Values{"reviewers": {a.member("bia")}})
	a.decide(bia, piece, "approve", 1, nil).AssertProp("review.state", "approved").AssertProp("review.client.sends", false)
	a.sendsOut(piece, 1, nil, contact)
	a.sendFrom(a.owner, piece, http.MethodDelete, piece+"/client", nil).AssertProp("status", "It is no longer with the client.").AssertProp("review.state", "approved")
	a.open(marina, inPieces(piece)).AssertNotFound()
	a.open(marina, portalPieces).AssertProp("list", []any{})

	a.sendsOut(piece, 1, nil, contact)
	id := idsOf([]string{contact})[0]
	register := func(browser *laraveltest.Client, more map[string]any) *webtest.Response {
		body := map[string]any{"contact": id, "kind": "approve", "message": "By telephone: go ahead", "seen": 1}
		for name, value := range more {
			body[name] = value
		}

		return a.sendFrom(browser, piece, http.MethodPost, piece+"/client/answers", body)
	}
	a.assertRefused("message", register(a.owner, map[string]any{"message": ""}))
	a.assertRefused("conflict", register(a.owner, map[string]any{"contact": sdk.NewID()}))
	register(bia, nil).AssertNotFound() // Writes pieces, and does not send them to a client.
	register(a.owner, nil).AssertProp("status", "Answer of Marina registered by you.").AssertProp("review.state", "client_approved").AssertProp("review.client.sendings.1.answers.0.via", "team")
	if one := a.sheet(marina, inPieces(piece)).Answers[0]; one.Via != "team" || !one.Mine || one.Message != "By telephone: go ahead" {
		t.Errorf("Marina reads %+v", one)
	}
}

// Whoever has a link and not the e-mail of the contact learns nothing, and whoever has both answers.
func TestALinkNeedsTheCodeOfTheContact(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora Coffee")
	email := "rafael@client-" + a.domain
	contact := a.contactOf(client, "Rafael", email)
	a.approver(contact, true)
	piece := a.ready(client, "Carousel")
	second := a.ready(client, "Reel")
	internal := a.ready(client, "Internal")

	a.assertRefused("to", a.sendsOut(piece, 1, nil, contact)) // The links of this client are off.
	a.allowsLinks(client, true).AssertProp("status", "The contacts of this client can approve by link.")
	a.sendsOut(piece, 1, nil, contact).AssertProp("review.client.missing.0.link", true)
	a.sendsOut(second, 1, nil, contact)
	token := a.linkFor(piece, contact)

	stranger := a.client.NewBrowser()
	a.open(stranger, guestPath).AssertInertia("GuestLink").AssertProp("step", "again")
	for _, page := range []*webtest.Response{a.open(stranger, guestPath), openLink(stranger, a.domain, guestPath, token)} {
		for _, secret := range []string{"Aurora", "Rafael", "Carousel", email, idIn(piece)} {
			if strings.Contains(page.Body, secret) {
				t.Errorf("the first page says %q", secret)
			}
		}
	}
	a.open(stranger, guestPath).AssertProp("step", "ask").AssertProp("hint", "r•••••@client-"+a.domain)
	for _, address := range []string{guestPath + "/approvals/" + idIn(piece), guestPath + "/approvals/" + idIn(piece) + "/files/" + idIn(piece) + "/open"} {
		a.open(stranger, address).AssertInertia("GuestLink")
	}
	a.atGate(stranger, guestPath+"/enter", url.Values{"code": {"000000"}}).AssertPropMissing("sheet")
	a.open(stranger, guestPath).AssertHeader("X-Robots-Tag", "noindex, nofollow")
	openLink(a.client.NewBrowser(), a.domain, guestPath, "wrong").AssertProp("step", "dead")

	browser := a.comesByLink(token, email)
	at := guestPath + "/approvals/" + idIn(piece)
	page := a.sheet(browser, at)
	if !page.Acts || page.NextUp == nil || page.NextUp.ID != idIn(second) {
		t.Fatalf("got %+v", page)
	}
	a.open(browser, at).AssertProp("guest.name", "Rafael").AssertPropMissing("portal").AssertPropMissing("menu")
	a.open(browser, guestPath+"/approvals/"+idIn(internal)).AssertNotFound()
	if shown := a.open(browser, portalPath); !strings.Contains(shown.Body, `"component":"SignIn"`) {
		t.Error("a link opened the portal")
	}
	a.remarks(browser, at, "Nice", nil).AssertProp("sheet.notes.0.name", "Rafael")
	a.replies(browser, at, "approve", nil).AssertProp("sheet.state", "approved").AssertProp("sheet.answers.0.via", "link")
	a.replies(browser, guestPath+"/approvals/"+idIn(second), "approve", nil).AssertProp("sheet.state", "approved")
	if one := a.review(a.owner, piece).Client.Sendings[0].Answers[0]; one.Via != "link" || one.Name != "Rafael" {
		t.Errorf("got %+v", one)
	}

	// Turning the links off ends every one of them at once, also for who is in.
	a.allowsLinks(client, false)
	a.open(browser, at).AssertInertia("GuestLink").AssertProp("step", "dead")
	openLink(a.client.NewBrowser(), a.domain, guestPath, token).AssertProp("step", "dead")
	a.allowsLinks(client, true)
	openLink(a.client.NewBrowser(), a.domain, guestPath, token).AssertProp("step", "dead")
}

func TestTheCodesOfALink(t *testing.T) {
	a := newClientReview(t)
	client := a.newClient(a.owner, "Aurora")
	email := "rafael@client-" + a.domain
	contact := a.contactOf(client, "Rafael", email)
	a.approver(contact, true)
	a.allowsLinks(client, true)
	piece := a.ready(client, "Post")
	a.sendsOut(piece, 1, nil, contact)
	token := a.linkFor(piece, contact)
	browser := a.client.NewBrowser()
	openLink(browser, a.domain, guestPath, token)
	ask := func() *webtest.Response { return a.atGate(browser, guestPath+"/code", nil) }
	try := func(code string) *webtest.Response {
		return a.atGate(browser, guestPath+"/enter", url.Values{"code": {code}})
	}
	wrong := func(code string) string {
		if code == "111111" {
			return "222222"
		}

		return "111111"
	}
	ask()
	first := a.codeFor(email)
	try(wrong(first)).AssertProp("errors.code", "This code does not match. Check that it is the one in the latest e-mail.")
	ask().AssertProp("status", "We sent another code.")
	if second := a.codeFor(email); second != first {
		a.assertRefused("code", try(first)) // Only the last one works.
	}
	for range 5 {
		try(wrong(a.codeFor(email)))
	}
	try(a.codeFor(email)).AssertProp("errors.code", "Too many wrong codes. Ask for another one.")
	for range 3 {
		ask().AssertPropMissing("errors.code")
	}
	ask().AssertProp("errors.code", "We have already sent several codes. Wait an hour, or ask the agency for a new link.")
	try(a.codeFor(email)).AssertInertia("PortalApproval")

	// Whoever stops approving is out, and so is a contact who went away.
	at := guestPath + "/approvals/" + idIn(piece)
	a.approver(contact, false)
	a.open(browser, at).AssertInertia("GuestLink")
}

// A contact, in the portal or by a link, reads the pieces that went to their client, and nothing else.
func TestAContactReachesNoOtherTableOfTheApprovals(t *testing.T) {
	a := newClientReview(t)
	client, elsewhere := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	marina, contact := a.answersIn(client, "Marina")
	olga, theirs := a.answersIn(elsewhere, "Olga")
	piece, foreign := a.ready(client, "Post"), a.ready(elsewhere, "Foreign")
	a.ready(client, "Internal")
	a.sendsOut(piece, 1, nil, contact)
	a.sendsOut(foreign, 1, nil, theirs)
	a.assertRefused("to", a.sendsOut(a.ready(client, "Other"), 1, nil, theirs))

	a.open(marina, inPieces(foreign)).AssertNotFound()
	a.open(olga, inPieces(piece)).AssertNotFound()
	sending := a.sheet(marina, inPieces(piece)).Sending
	for _, path := range []string{"/answer", "/notes"} {
		a.inPortal(olga, http.MethodPost, inPieces(piece)+path, map[string]any{"sending": sending, "kind": "approve", "text": "x"}).AssertNotFound()
	}
	if got := a.open(marina, portalPieces).AssertInertia("PortalApprovals").Prop[[]reviews.Theirs]("list"); len(got) != 1 || got[0].Title != "Post" {
		t.Errorf("Marina sees %+v", got)
	}

	rows, err := a.admin().QueryContext(t.Context(), `SELECT format('%I.%I', schemaname, tablename) FROM pg_tables WHERE schemaname = 'mod_approvals' AND tablename <> 'schema_migrations'`)
	tables, err := sdk.Collect(rows, err, func(row sdk.Scanner, name *string) error { return row.Scan(name) })
	if err != nil || len(tables) < 3 {
		t.Fatal(tables, err)
	}
	for _, actor := range []sdk.ActorType{sdk.ActorClientUser, sdk.ActorGuestToken} {
		who := sdk.TenantContext{TenantID: a.tenant(), ActorType: actor, DataScope: sdk.DataScopeOwnOnly, PartyID: idIn(client)}
		if actor == sdk.ActorClientUser {
			who.UserID, who.MembershipID = sdk.NewID(), sdk.NewID()
		}
		for _, table := range append(tables, "core.review_versions", "core.review_items", "core.review_decisions", "core.review_sendings", "core.review_recipients", "core.review_answers", "core.review_notes", "core.review_approvers", "core.comments", "core.attachments") {
			want, got := 0, 0
			if table == "mod_approvals.pieces" {
				want = 1
			}
			if err := rls.WithTenantTx(sdk.WithTenantContext(t.Context(), who), a.app(), nil, func(ctx context.Context, tx *sql.Tx) error {
				if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&got); err != nil {
					return err
				}
				if table != "mod_approvals.pieces" {
					return nil
				}
				done, err := tx.ExecContext(ctx, `UPDATE mod_approvals.pieces SET name = 'x'`)
				if err != nil {
					return err
				}
				if count, _ := done.RowsAffected(); count != 0 {
					t.Errorf("%s changed a piece", actor)
				}

				return nil
			}); err != nil {
				t.Fatal(actor, table, err)
			}
			if got != want {
				t.Errorf("%s reads %d rows of %s, want %d", actor, got, table, want)
			}
		}
	}

	// Hiding the area hides every piece at once, and it comes back.
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/approvals", map[string]any{"on": false})
	a.open(marina, inPieces(piece)).AssertNotFound()
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/approvals", map[string]any{"on": true})
	// Whoever looks as the client answers nothing.
	viewer := a.previews(a.owner, client, idsOf([]string{contact})[0])
	if page := a.sheet(viewer, inPieces(piece)); page.Acts || !page.Turn {
		t.Errorf("the preview has %+v", page)
	}
	if a.inPortal(viewer, http.MethodPost, inPieces(piece)+"/answer", map[string]any{"sending": sending, "kind": "approve"}).Status < 400 {
		t.Error("a preview answered")
	}
	if a.review(a.owner, piece).State != "client" {
		t.Error("a preview changed something")
	}
}

// Without the module there is nothing to approve, so nothing of the portal speaks about it.
func TestNobodyChoosesWhoApprovesWithoutTheModule(t *testing.T) {
	a := newProjectTeam(t, portalIn("on"))
	client := a.newClient(a.owner, "Aurora")
	areas := func() (here, everywhere []string) {
		return a.open(a.owner, client+"/contacts").Prop[[]string]("portal.areas"), a.open(a.owner, portalSettings).Prop[[]string]("allAreas")
	}
	if here, everywhere := areas(); slices.Contains(here, "approvals") || slices.Contains(everywhere, "approvals") || !slices.Contains(here, "brand") || !slices.Contains(here, "projects") {
		t.Errorf("without the module, got %v and %v", here, everywhere)
	}
	activation(a.owner, a.domain, "approvals", true)
	if here, everywhere := areas(); !slices.Contains(here, "approvals") || !slices.Contains(everywhere, "approvals") {
		t.Errorf("with the module, got %v and %v", here, everywhere)
	}
}
