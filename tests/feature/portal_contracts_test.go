package feature_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/showing"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/sdk"
)

const portalPapers = portalPath + "/contracts"

// inContracts is the address of a contract in the portal.
func inContracts(contract string) string { return portalPapers + "/" + idIn(contract) }

func newPaperPortal(t *testing.T, with ...laraveltest.Option) *agencyTeam {
	t.Helper()
	a := newSigning(t, with...)
	a.opens("contracts", true)

	return a
}

func (a *agencyTeam) opens(area string, on bool) {
	a.t.Helper()
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/areas/"+area, map[string]any{"on": on}).AssertPropMissing("errors.form")
}

// reads invites somebody who sees the contracts of a client.
func (a *agencyTeam) readsContracts(client, name string) (browser *laraveltest.Client, contact, email string) {
	a.t.Helper()
	first, _, _ := strings.Cut(name, " ")
	email = strings.ToLower(first) + "@client-" + a.domain
	contact = a.contactOf(client, name, email)

	return a.enters(a.invited(contact, email, map[string]any{"areas": []string{"contracts"}})), contact, email
}

// closed is a contract that waits for people to sign it, without a link yet.
func (a *agencyTeam) closed(client, title string, people ...papers.Signer) (contract string) {
	a.t.Helper()
	contract = a.newContract(client, title, url.Values{"start": {time.Now().UTC().Format(time.DateOnly)}})
	a.writePaper(a.owner, contract, `<p>For <span data-field="client.name"></span>: <span data-field="values.monthly"></span></p>`, 0).AssertProp("status", "The text was saved.")
	a.sendFrom(a.owner, contract+"?tab=text", http.MethodPut, contract+"/paper/signers", map[string]any{"signers": people}).AssertProp("status", "Who signs was saved.")
	a.step(a.owner, contract, "", nil).AssertProp("signing.state", "waiting")

	return contract
}

func signer(contact, name, email string) papers.Signer {
	return papers.Signer{Side: papers.Client, Contact: idIn(contact), Name: name, Email: email, Document: "123.456"}
}

// exhibits shows a contract in the portal, with an e-mail or without one.
func (a *agencyTeam) exhibits(contract string, mail bool) *webtest.Response {
	a.t.Helper()
	values := url.Values{"mail": {""}}
	if mail {
		values.Set("mail", "1")
	}

	return a.form(a.owner, http.MethodPost, contract+"/actions/portal_show", values)
}

func (a *agencyTeam) assertContracts(browser *laraveltest.Client, want ...string) {
	a.t.Helper()
	got := []string{}
	for _, one := range a.open(browser, portalPapers).AssertInertia("PortalDocuments").Prop[[]sdk.PortalItem]("items") {
		got = append(got, one.Title)
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("the portal has %q, and not %q", got, want)
	}
}

// signsAt is the address where a contact signs a contract, from its page.
func (a *agencyTeam) signsAt(browser *laraveltest.Client, contract string) string {
	a.t.Helper()
	all := a.open(browser, inContracts(contract)).AssertInertia("PortalDocument").Prop[[]signings.Awaits]("item.awaits")
	if len(all) != 1 || all[0].Sign == "" {
		a.t.Fatalf("they do not sign: %+v", all)
	}

	return signings.PortalPath + "/" + all[0].Sign
}

// saysAt sends a word of who signs in the portal.
func (a *agencyTeam) saysAt(browser *laraveltest.Client, at, word string, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"name": "Joana Reis", "document": "123456", "agrees": true, "code": "", "why": ""}
	for name, value := range more {
		body[name] = value
	}

	return a.sendFrom(browser, at, http.MethodPost, at+"/"+word, body)
}

func (a *agencyTeam) writesAbout(contract, text string) *webtest.Response {
	a.t.Helper()

	return a.sendJSON(a.owner, http.MethodPost, "/app/messages", map[string]any{"key": "contracts.contract", "id": idIn(contract), "text": text})
}

// deskOf is what the page of a contract says of the conversation.
func (a *agencyTeam) deskOf(browser *laraveltest.Client, contract string) *showing.Desk {
	a.t.Helper()

	return a.open(browser, contract+"?tab=comments").AssertOK().Prop[*showing.Desk]("portal")
}

func lines(talk *showing.Talk) (all []string) {
	if talk == nil {
		return nil
	}
	for _, one := range talk.Messages {
		all = append(all, one.Name+": "+one.Text+" "+one.Mark)
	}

	return all
}

func (a *agencyTeam) assertTalk(where string, talk *showing.Talk, want ...string) {
	a.t.Helper()
	if got := lines(talk); !slices.Equal(got, want) {
		a.t.Errorf("%s has %q, and not %q", where, got, want)
	}
}

// The proof of the delivery: a contract is internal until somebody shows it, and nobody else ever finds it.
func TestAnInternalContractIsNowhereInThePortal(t *testing.T) {
	a := newPaperPortal(t)
	ours, theirs := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	marina, _, _ := a.readsContracts(ours, "Marina Alves")
	olga, _, _ := a.readsContracts(theirs, "Olga Lima")
	contract, first, today := a.signedContract(ours, "Social media", nil)
	draft := a.newContract(ours, "Hidden draft", nil)
	other, _, _ := a.signedContract(theirs, "Hidden of theirs", nil)
	a.exhibits(other, false).AssertPropMissing("errors.portal")
	a.exhibits(draft, false).AssertProp("errors.portal", "A draft does not appear in the portal. First close the text for signature.")

	missing := func(browser *laraveltest.Client, records ...string) {
		t.Helper()
		for _, record := range records {
			a.open(browser, inContracts(record)).AssertNotFound().AssertInertia("PortalMissing")
			a.open(browser, signedAt(record)).AssertNotFound()
			a.inPortal(browser, http.MethodPost, portalPath+"/messages", map[string]any{"kind": "contracts", "id": idIn(record), "text": "Hello?"}).AssertNotFound()
		}
	}
	missing(marina, contract, draft, other)
	a.assertContracts(marina)
	a.assertNoMail("nobody showed it")
	if desk := a.deskOf(a.owner, contract); desk == nil || desk.Shown || !desk.Papers || desk.ClientName != "Aurora" || len(desk.Readers) != 1 || desk.Talk != nil {
		t.Errorf("the team reads %+v", desk)
	}

	a.exhibits(contract, false).AssertPropMissing("errors.portal")
	a.assertContracts(marina, "Social media")
	missing(marina, draft, other)
	missing(olga, contract, draft)
	page := a.open(marina, inContracts(contract)).AssertOK()
	page.AssertProp("item.state", "running").AssertProp("item.table.table.foot.0.cell.number", 5000_00).AssertProp("item.dates.text", first+".."+sdk.DealEnd(first, 12)).AssertPropCount("item.awaits", 0)
	for _, secret := range []string{"Hidden", "Boreal", "owner@" + a.domain, "Ana Lima", idIn(draft), idIn(other)} {
		if strings.Contains(page.Body, secret) {
			t.Errorf("the page says %q", secret)
		}
	}
	viewer := a.previews(a.owner, ours, "")
	a.assertContracts(viewer, "Social media")

	// What changed since the beginning, without what only the agency knows.
	month := today[:8] + "01"
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"4.55"}, "start": {month}, "source": {"IPCA"}})
	a.resolve(a.owner, contract, "stop", url.Values{"who": {"client"}, "note": {"They want to leave us"}})
	page = a.open(marina, inContracts(contract)).AssertPropCount("item.past", 2).AssertProp("item.table.table.foot.0.cell.number", 5227_50).AssertSee("IPCA").AssertDontSee("They want to leave us")
	page.AssertSee("contracts.portal.at_end_warn")

	// It leaves at once, and with another client it is internal again.
	a.form(a.owner, http.MethodPost, contract+"/actions/portal_hide", nil)
	missing(marina, contract)
	a.assertContracts(marina)
	a.exhibits(contract, false)
	a.opens("contracts", false)
	a.open(marina, portalPapers).AssertNotFound()
	a.opens("contracts", true)
	a.assertContracts(marina, "Social media")
	a.asSystem(`UPDATE mod_contracts.contracts SET client_id = '` + idIn(theirs) + `' WHERE id = '` + idIn(contract) + `'`)
	missing(marina, contract)
	missing(olga, contract)
}

func signedAt(contract string) string {
	return portalPath + "/signed/contracts/" + idIn(contract) + "/" + idIn(contract)
}

// A contact who reached the database would find only what both sides agreed on, and could not write anything.
func TestAContactReachesNoOtherTableOfTheContracts(t *testing.T) {
	a := newPaperPortal(t)
	client := a.newClient(a.owner, "Aurora")
	contract, _, _ := a.signedContract(client, "Social media", nil)
	a.newContract(client, "Draft", nil)
	a.exhibits(contract, false)
	a.writesAbout(contract, "Hello!")
	who := sdk.TenantContext{TenantID: a.tenant(), ActorType: sdk.ActorClientUser, DataScope: sdk.DataScopeOwnOnly, PartyID: idIn(client), UserID: sdk.NewID(), MembershipID: sdk.NewID()}
	as := func(fn func(ctx context.Context, tx *sql.Tx) error) error {
		return rls.WithTenantTx(sdk.WithTenantContext(t.Context(), who), a.app(), nil, fn)
	}
	rows, err := a.admin().QueryContext(t.Context(), `SELECT format('%I.%I', schemaname, tablename) FROM pg_tables WHERE schemaname = 'mod_contracts' AND tablename <> 'schema_migrations'`)
	tables, err := sdk.Collect(rows, err, func(row sdk.Scanner, name *string) error { return row.Scan(name) })
	if err != nil || len(tables) < 10 {
		t.Fatal(tables, err)
	}
	agreed := []string{"contracts", "contract_lines", "installments", "terms", "term_lines", "term_installments", "signatures"}
	for _, table := range append(tables, "core.client_messages", "core.papers", "core.paper_versions", "core.signings", "core.signing_events", "core.sign_recipients", "core.signed_copies", "core.companies") {
		got := 0
		if err := as(func(ctx context.Context, tx *sql.Tx) error {
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&got); err != nil {
				return err
			}
			name, ours := strings.CutPrefix(table, "mod_contracts.")
			switch {
			case table == "mod_contracts.contracts" && got != 1:
				t.Errorf("a contact reads %d contracts", got)
			case got != 0 && (!ours || !slices.Contains(agreed, name)):
				t.Errorf("a contact reads %d rows of %s", got, table)
			}
			for _, change := range []string{`DELETE FROM ` + table, `UPDATE ` + table + ` SET tenant_id = tenant_id`} {
				if _, err := tx.ExecContext(ctx, `SAVEPOINT try`); err != nil {
					return err
				}
				if done, err := tx.ExecContext(ctx, change); err == nil {
					if n, _ := done.RowsAffected(); n != 0 {
						t.Errorf("%s changed %d rows", change, n)
					}
				}
				if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT try`); err != nil {
					return err
				}
			}

			return nil
		}); err != nil {
			t.Fatal(table, err)
		}
	}
}

func TestAClientSignsInThePortal(t *testing.T) {
	a := newPaperPortal(t)
	client := a.newClient(a.owner, "Aurora")
	joana, contact, email := a.readsContracts(client, "Joana Reis")
	rui, _, _ := a.readsContracts(client, "Rui Reis")
	contract := a.closed(client, "Blog", signer(contact, "Joana Reis", email))
	a.exhibits(contract, false)

	// Without a sending there is nothing to sign, and with one only who signs has the button.
	a.open(joana, inContracts(contract)).AssertPropCount("item.awaits", 0)
	a.sendsLinks(contract, links(0, email))
	a.letter("sign_invite")
	at := a.signsAt(joana, contract)
	home := a.open(joana, portalPath).AssertPropCount("documents", 1)
	if one := home.Prop[[]signings.Awaits]("documents")[0]; one.Title != "Blog" || signings.PortalPath+"/"+one.Sign != at {
		t.Errorf("the first page has %+v", one)
	}
	a.assertTold(joana, "signs Blog", "shown Blog")
	a.open(rui, portalPath).AssertPropCount("documents", 0)
	theirs := a.open(rui, inContracts(contract)).AssertOK().Prop[[]signings.Awaits]("item.awaits")
	if len(theirs) != 1 || theirs[0].Sign != "" || !slices.Equal(theirs[0].Names, []string{"Joana Reis"}) || theirs[0].Paper == nil {
		t.Fatalf("who does not sign reads %+v", theirs)
	}

	// Nobody else reaches it: not another contact, nor who sees the portal as them, nor whoever has no session.
	general := a.previews(a.owner, client, "")
	a.open(general, portalPath).AssertOK().AssertPropCount("documents", 0)
	a.open(general, inContracts(contract)).AssertOK().AssertPropCount("item.awaits", 1)
	a.open(general, at).AssertNotFound()
	viewer := a.previews(a.owner, client, idIn(contact)) // It ends the other one.
	a.open(viewer, at).AssertInertia("PortalSign")
	for name, browser := range map[string]*laraveltest.Client{"another contact": rui, "a preview": viewer} {
		for _, word := range []string{"signatures", "refusals", "asks", "talks"} {
			a.saysAt(browser, at, word, map[string]any{"why": "No"})
		}
		if a.signatures(contract) != 0 || a.signing(a.owner, contract).Now.Refusal != nil {
			t.Fatalf("%s did it", name)
		}
	}
	a.open(rui, at).AssertNotFound().AssertInertia("PortalMissing")
	a.open(rui, at+"/file").AssertNotFound()
	a.open(a.client.NewBrowser(), at).AssertInertia("SignIn")
	a.assertTalk("the contract", a.deskOf(a.owner, contract).Talk)

	// The page and its rules are those of the link.
	sees := a.open(joana, at).AssertInertia("PortalSign").AssertProp("path", at).AssertProp("back", inContracts(contract)).Prop[signings.Guest]("link")
	if sees.State != "sign" || sees.Name != "Joana Reis" || sees.Paper == nil || sees.Phrase == "" || sees.Talk == nil || !sees.Talk.Writes {
		t.Errorf("she sees %+v", sees)
	}
	a.sendJSON(joana, http.MethodPost, at+"/visits", map[string]any{"percent": 70})
	if track := a.signing(a.owner, contract).Now.People[0].Track; track == nil || track.Percent != 70 {
		t.Errorf("the team sees %+v", track)
	}
	a.saysAt(joana, at, "signatures", map[string]any{"name": "Another"}).AssertInertia("PortalSign").AssertPropMissing("link.signed")
	a.saysAt(joana, at, "signatures", nil).AssertInertia("PortalSign").AssertProp("link.state", "signed")
	proof := a.signing(a.owner, contract).Now.People[0].Proof
	if proof == nil || !proof.Portal || proof.Email != email || proof.IP == "" {
		t.Errorf("the proof is %+v", proof)
	}
	a.saysAt(joana, at, "signatures", nil)
	if n := a.signatures(contract); n != 1 {
		t.Errorf("there are %d signatures", n)
	}

	// The PDF with the signatures is there for both, and for nobody of another client.
	whole := a.open(a.owner, contract+"/signing/1/signed").AssertOK().Body
	for _, browser := range []*laraveltest.Client{joana, rui, viewer} {
		a.open(browser, inContracts(contract)).AssertProp("item.paper.ready", true).AssertPropCount("item.awaits", 0)
		if got := a.open(browser, signedAt(contract)).AssertOK().Body; got != whole {
			t.Error("the portal has another file")
		}
	}
	olga, _, _ := a.readsContracts(a.newClient(a.owner, "Boreal"), "Olga Lima")
	a.open(olga, signedAt(contract)).AssertNotFound()
	a.open(joana, portalPath).AssertPropCount("documents", 0)

	// Whoever loses the area loses the page to sign too.
	second := a.closed(client, "Website", signer(contact, "Joana Reis", email))
	a.exhibits(second, false)
	a.sendsLinks(second, links(0, email))
	at = a.signsAt(joana, second)
	a.form(a.owner, http.MethodPost, second+"/actions/portal_hide", nil)
	a.open(joana, at).AssertNotFound()
	a.saysAt(joana, at, "signatures", nil)
	a.exhibits(second, false)
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{}})
	a.open(joana, at).AssertNotFound()
	a.saysAt(joana, at, "signatures", nil)
	if n := a.signatures(second); n != 0 {
		t.Errorf("she signed %d without the area", n)
	}
}

// One conversation, whether the client writes by the link or in the portal, and only who signs for the client is in it.
func TestTheConversationAboutAContract(t *testing.T) {
	a := newPaperPortal(t)
	client := a.newClient(a.owner, "Aurora")
	joana, contact, email := a.readsContracts(client, "Joana Reis")
	contract := a.closed(client, "Blog", signer(contact, "Joana Reis", email), papers.Signer{Side: papers.Witness, Name: "Rui Reis", Email: "rui@example.com"})
	if desk := a.deskOf(a.owner, contract); desk == nil || desk.Talk != nil {
		t.Errorf("there is a conversation with nobody: %+v", desk)
	}
	a.writesAbout(contract, "Hello?").AssertProp("errors.message", "This is internal now, so the client would not see it. Open the page again.")
	sending := links(0, email, 1, "rui@example.com")
	sending["order"] = signings.Together
	a.sendsLinks(contract, sending)
	a.toSigners(time.Now(), nil)
	link, witness := a.guest(a.copied(contract, 0)), a.guest(a.copied(contract, 1))

	// A question stops nothing.
	a.refused(a.says(link, "talks", map[string]any{"why": " "}), "why", "Fill in")
	a.says(link, "talks", map[string]any{"why": "How many <b>posts</b>?"}).AssertProp("link.state", "sign")
	a.assertAt(witness, "sign")
	if sees := a.seesAt(witness); sees.Talk != nil {
		t.Errorf("a witness reads %+v", sees.Talk)
	}
	a.says(witness, "talks", map[string]any{"why": "Me too"})
	a.says(witness, "asks", map[string]any{"why": "Me too"})
	a.assertAt(link, "sign")
	desk := a.deskOf(a.owner, contract)
	a.assertTalk("the team", desk.Talk, "Joana Reis: How many <b>posts</b>? ")
	if len(desk.Links) != 1 || desk.Links[0].Asks || !desk.Talk.Writes {
		t.Errorf("who writes by a link: %+v", desk.Links)
	}

	// Nobody sees it in the portal, so the answer goes by e-mail, once, and without its text.
	a.writesAbout(contract, "Twelve a month.").AssertPropMissing("errors.message")
	a.writesAbout(contract, "And two reels.").AssertPropMissing("errors.message")
	if one := a.letter("sign_talk"); one.Email != email || one.Said != "" || !strings.HasPrefix(one.Path, signings.Path+"#") {
		t.Errorf("the e-mail is %+v", one)
	}

	// To ask for a change stops the signatures until the team answers.
	a.says(link, "asks", map[string]any{"why": "Without reels, please."}).AssertProp("link.state", "asked")
	a.assertAt(witness, "paused")
	if desk = a.deskOf(a.owner, contract); len(desk.Links) != 1 || !desk.Links[0].Asks {
		t.Errorf("nobody asks: %+v", desk.Links)
	}
	a.step(a.owner, contract, "/answers", map[string]any{"people": []int{0}, "why": "The reels stay."}).AssertPropMissing("errors.why")
	a.assertAt(link, "sign")
	talk := []string{
		"Joana Reis: How many <b>posts</b>? ", "Ana" + ": Twelve a month. ", "Ana" + ": And two reels. ",
		"Joana Reis: Without reels, please. asks", "Ana" + ": The reels stay. keeps",
	}
	a.assertTalk("the team", a.deskOf(a.owner, contract).Talk, talk...)

	// The same conversation is in the portal, and what she writes there is on the link.
	a.exhibits(contract, false)
	a.toSigners(time.Now(), nil)
	a.toClients(soon(), nil)
	a.inPortal(joana, http.MethodPost, portalPath+"/messages", map[string]any{"kind": "contracts", "id": idIn(contract), "text": "Fine."}).AssertPropMissing("errors.message")
	talk = append(talk, "Joana Reis: Fine. ")
	a.assertTalk("the team", a.deskOf(a.owner, contract).Talk, talk...)
	for i := range talk { // The agency did not ask to show who writes.
		talk[i] = strings.TrimPrefix(talk[i], "Ana")
	}
	a.assertTalk("the portal", a.open(joana, inContracts(contract)).Prop[*showing.Talk]("talk"), talk...)
	a.assertTalk("the link", a.seesAt(link).Talk, talk...)

	// Now she hears of an answer in the portal, and not twice.
	a.writesAbout(contract, "Great!").AssertPropMissing("errors.message")
	if sent := a.toSigners(time.Now(), nil); len(sent) != 0 {
		t.Errorf("she hears twice: %+v", sent)
	}
	if sent := a.toClients(soon(), nil); len(sent) != 1 || sent[0].Email != email {
		t.Errorf("the portal sent %+v", sent)
	}
	// A message that is a part of what happened stays.
	for _, one := range a.deskOf(a.owner, contract).Talk.Messages {
		if one.Mark == showing.MarkKeeps {
			a.remove(a.owner, "/app/messages/"+one.ID).AssertNotFound()
		}
	}

	at := a.signsAt(joana, contract)
	a.saysAt(joana, at, "refusals", map[string]any{"why": "Too much"}).AssertProp("link.state", "refused")
	if page := a.signing(a.owner, contract); page.State != "refused" || a.signatures(contract) != 0 {
		t.Errorf("it is %q", page.State)
	}
	a.open(joana, inContracts(contract)).AssertProp("item.state", "ended")
}

// Whoever does not see the values of a contract does not read what the client wrote about them, nor writes to the client.
func TestTheConversationForWhoDoesNotSeeTheValues(t *testing.T) {
	a := newPaperPortal(t)
	a.allow("Team member", "core.parties.read", "contracts.read")
	bia := a.limited("bia", "all")
	client := a.newClient(a.owner, "Aurora")
	contract := a.closed(client, "Blog", papers.Signer{Side: papers.Client, Name: "Joana Reis", Email: "joana@example.com"})
	a.sendsLinks(contract, links(0, "joana@example.com"))
	link := a.guest(a.copied(contract, 0))
	a.says(link, "talks", map[string]any{"why": "Why 3210?"})
	for _, tab := range []string{"", "?tab=comments", "?tab=activity"} {
		a.open(bia, contract+tab).AssertOK().AssertDontSee("3210")
	}
	if desk := a.deskOf(bia, contract); desk != nil {
		t.Errorf("she reads %+v", desk)
	}
	a.sendJSON(bia, http.MethodPost, "/app/messages", map[string]any{"key": "contracts.contract", "id": idIn(contract), "text": "Hi"}).AssertNotFound()
	a.form(bia, http.MethodPost, contract+"/actions/portal_show", nil)
	if desk := a.deskOf(a.owner, contract); desk.Shown || len(desk.Talk.Messages) != 1 {
		t.Errorf("she did it: %+v", desk)
	}
}

// What a client hears of a contract: that it is there, that its value changed, and that it ends. No e-mail has an amount.
func TestWhatAClientHearsOfAContract(t *testing.T) {
	a := newPaperPortal(t)
	client := a.newClient(a.owner, "Aurora")
	marina, contact, email := a.readsContracts(client, "Marina Alves")
	contract, first, today := a.signedContract(client, "Social media", url.Values{"at_end": {"warn"}})
	month := today[:8] + "01"
	mail := func(kind string) {
		t.Helper()
		sent := a.toClients(soon(), nil)
		if len(sent) != 1 || sent[0].Email != email {
			t.Fatalf("%s: got %+v", kind, sent)
		}
		for _, item := range sent[0].Items {
			if all := fmt.Sprint(item); strings.Contains(all, "5,") || strings.Contains(all, "5.") {
				t.Errorf("the e-mail has an amount: %q", all)
			}
		}
	}

	a.exhibits(contract, true)
	mail("shown")
	a.assertTold(marina, "shown Social media")
	a.form(a.owner, http.MethodPost, contract+"/actions/portal_hide", nil)
	a.exhibits(contract, false)
	a.assertNoMail("the box was empty")

	// The change of the value goes only when the person asks for it.
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"2"}, "start": {month}})
	a.assertNoMail("nobody asked to tell the client")
	a.resolve(a.owner, contract, "undo", nil)
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"3"}, "start": {month}, "tell": {"1"}}).AssertPropMissing("errors.percent")
	mail("amount")
	if told := a.told(marina); told[0] != "amount Social media" {
		t.Errorf("the bell says %q", told)
	}

	// The end is off until the agency turns it on, and each last day is told once.
	end := sdk.DealEnd(first, 12)
	near, _ := time.Parse(time.DateOnly, sdk.AddDays(end, -10))
	a.agenda(near)
	a.assertNoMail("the e-mail about the end is off")
	settings := a.open(a.owner, portalSettings).Prop[map[string]bool]("mails")
	if len(settings) != 3 || settings["client_ending"] || !settings["client_document"] || !settings["client_amount"] {
		t.Errorf("the settings say %v", settings)
	}
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/mails/client_ending", map[string]any{"on": true}).AssertProp("mails.client_ending", true)
	a.sendJSON(a.owner, http.MethodPut, portalSettings+"/mails/client_news", map[string]any{"on": false}).AssertNotFound()
	early, _ := time.Parse(time.DateOnly, sdk.AddDays(end, -40))
	a.agenda(early)
	a.assertNoMail("it is too early")
	a.agenda(near)
	mail("ending")
	a.agenda(near.AddDate(0, 0, 1))
	a.assertNoMail("they know already")

	// Whoever loses the area stops receiving at once.
	a.form(a.owner, http.MethodPost, contract+"/actions/portal_hide", nil)
	a.exhibits(contract, true)
	a.sendJSON(a.owner, http.MethodPut, contact+"/portal", map[string]any{"areas": []string{}})
	a.assertNoMail("she lost the area")
}

// A document that asks for the code asks for it in the portal too, however the person came in.
func TestTheCodeInThePortal(t *testing.T) {
	a := newPaperPortal(t)
	client := a.newClient(a.owner, "Aurora")
	joana, contact, email := a.readsContracts(client, "Joana Reis")
	contract := a.closed(client, "Blog", signer(contact, "Joana Reis", email))
	a.exhibits(contract, false)
	sending := links(0, email)
	sending["code"] = true
	a.sendsLinks(contract, sending)
	at := a.signsAt(joana, contract)
	a.saysAt(joana, at, "signatures", nil)
	a.saysAt(joana, at, "signatures", map[string]any{"code": "000000"})
	if a.signatures(contract) != 0 {
		t.Fatal("she signed without the code")
	}
	a.sendFrom(joana, at, http.MethodPost, at+"/code", map[string]any{}).AssertInertia("PortalSign").AssertPropMissing("errors.code")
	a.saysAt(joana, at, "signatures", map[string]any{"code": a.codeFor(email)}).AssertProp("link.state", "signed")
	if proof := a.signing(a.owner, contract).Now.People[0].Proof; proof == nil || !proof.Code || !proof.Portal {
		t.Errorf("the proof is %+v", proof)
	}
}
