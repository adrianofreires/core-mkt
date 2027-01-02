package feature_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

// newSigning is an agency whose clients sign by a link. Only the client signs, as usual.
func newSigning(t *testing.T, with ...laraveltest.Option) *agencyTeam {
	t.Helper()
	a := newContractTeam(t, append([]laraveltest.Option{portalIn("on")}, with...)...)
	a.signs(map[string]any{"enabled": true}).AssertPropMissing("errors.enabled")

	return a
}

func (a *agencyTeam) signStore() *signings.Store {
	return &signings.Store{DB: a.app(), Reg: registry(), Door: portal.Door{Mode: portal.Open, Mails: true}}
}

// toSigners returns the e-mails to who signs that leave at a moment, which the server of e-mail answers with answer.
func (a *agencyTeam) toSigners(now time.Time, answer error) (sent []signings.Letter) {
	a.t.Helper()
	err := a.signStore().Work(a.t.Context(), now, func(_ context.Context, one signings.Letter) error {
		if one.Tenant != a.tenant() {
			return nil
		}
		sent = append(sent, one)

		return answer
	})
	if (err != nil) != (answer != nil && len(sent) > 0) {
		a.t.Errorf("got %v", err)
	}

	return sent
}

func (a *agencyTeam) letter(template string) signings.Letter {
	a.t.Helper()
	sent := a.toSigners(time.Now(), nil)
	if len(sent) != 1 || sent[0].Template != template {
		a.t.Fatalf("want one %s, and got %+v", template, sent)
	}

	return sent[0]
}

// drafted is a contract ready to sign, and pdfOf closes it.
func (a *agencyTeam) drafted(title string, people ...papers.Signer) (contract string) {
	a.t.Helper()
	client := a.newClient(a.owner, "Boreal "+title)
	contact := a.newContact(a.owner, client, "Joana Reis")
	contract = a.newContract(client, title, url.Values{"start": {time.Now().UTC().Format(time.DateOnly)}})
	a.writePaper(a.owner, contract, `<p>For <span data-field="client.name"></span>: <span data-field="values.monthly"></span></p>`, 0).AssertProp("status", "The text was saved.")
	joana := papers.Signer{Side: papers.Client, Contact: idIn(contact), Name: "Joana Reis", Job: "Director", Email: "joana@example.com", Document: "123.456"}
	a.sendFrom(a.owner, contract+"?tab=text", http.MethodPut, contract+"/paper/signers", map[string]any{"signers": append([]papers.Signer{joana}, people...)}).AssertProp("status", "Who signs was saved.")
	a.step(a.owner, contract, "", nil).AssertProp("signing.state", "waiting")

	return contract
}

func links(people ...any) map[string]any {
	all := []map[string]any{}
	for i := 0; i < len(people); i += 2 {
		all = append(all, map[string]any{"person": people[i], "email": people[i+1]})
	}

	return map[string]any{"to": all, "order": "last", "code": false, "until": sdk.AddDays(time.Now().UTC().Format(time.DateOnly), 15), "message": ""}
}

func (a *agencyTeam) sendsLinks(contract string, sending map[string]any) *webtest.Response {
	a.t.Helper()

	return a.step(a.owner, contract, "/sendings", map[string]any{"sending": sending})
}

func tokenOf(link string) string {
	_, token, _ := strings.Cut(link, "#")

	return token
}

// copied asks for a link of a person, as the button does.
func (a *agencyTeam) copied(contract string, person int) string {
	a.t.Helper()
	answer := a.sendJSON(a.owner, http.MethodPost, contract+"/signing/links", map[string]any{"person": person}).AssertOK()
	var said struct{ Link string }
	if err := json.Unmarshal([]byte(answer.Body), &said); err != nil || !strings.Contains(said.Link, "/g/sign#") {
		a.t.Fatalf("got %q %v", answer.Body, err)
	}

	return tokenOf(said.Link)
}

func (a *agencyTeam) guest(token string) *laraveltest.Client {
	a.t.Helper()
	browser := a.client.NewBrowser()
	openLink(browser, a.domain, signings.Path, token).AssertInertia("GuestSign")

	return browser
}

func (a *agencyTeam) seesAt(browser *laraveltest.Client) (g signings.Guest) {
	a.t.Helper()

	return a.open(browser, signings.Path).AssertInertia("GuestSign").Prop[signings.Guest]("link")
}

func (a *agencyTeam) assertAt(browser *laraveltest.Client, state string) signings.Guest {
	a.t.Helper()
	got := a.seesAt(browser)
	if got.State != state {
		a.t.Errorf("the link says %q, and not %q", got.State, state)
	}
	if over := slices.Contains([]string{"old", "late", "done"}, state); over && (got.Paper != nil || got.Name != "" || got.Hint != "") {
		a.t.Errorf("a link that is over says %+v", got)
	}

	return got
}

func (a *agencyTeam) says(browser *laraveltest.Client, word string, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"name": "joana  REIS", "document": "123456", "agrees": true, "code": "", "why": ""}
	for name, value := range more {
		body[name] = value
	}

	return a.sendFrom(browser, signings.Path, http.MethodPost, signings.Path+"/"+word, body)
}

// assertHeard reads what the owner heard of the signatures, the newest first.
func (a *agencyTeam) assertHeard(want ...string) {
	a.t.Helper()
	a.relay()
	got := []string{}
	for _, one := range a.received(a.owner) {
		for _, line := range one.Lines {
			got = append(got, strings.TrimPrefix(line.Label, "core.sign.told_")+": "+line.From+", "+one.Title)
		}
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("the owner heard %q, and not %q", got, want)
	}
}

// signatures counts those that stand on every version of a contract.
func (a *agencyTeam) signatures(contract string) int {
	a.t.Helper()
	count, err := strconv.Atoi(a.ask(`SELECT count(*)::text FROM core.signing_events e JOIN core.signings s ON s.id = e.signing_id WHERE e.kind = 'signed' AND s.record_id = '` + idIn(contract) + `'`))
	if err != nil {
		a.t.Fatal(err)
	}

	return count
}

func TestAClientSignsByALink(t *testing.T) {
	a := newSigning(t)
	contract := a.drafted("Blog")
	page := a.signing(a.owner, contract)
	if len(page.Now.People) != 1 || page.Send == nil || page.Send.Emails[0] != "joana@example.com" || page.Send.Code || !strings.Contains(page.Send.Mail.Footnote, "{until}") || page.Send.Mail.Subject != "Document to sign: Blog" {
		t.Fatalf("the page has %+v and %+v", page.Now, page.Send)
	}
	a.refused(a.sendsLinks(contract, links(0, "wrong")), "email.0", "")
	sending := links(0, "joana@example.com")
	sending["until"] = "2020-01-01"
	a.refused(a.sendsLinks(contract, sending), "until", "Choose a day")
	a.refused(a.sendsLinks(contract, links()), "to", "Nobody would receive")
	sending = links(0, "joana@example.com")
	sending["message"] = "As we talked about."
	a.sendsLinks(contract, sending).AssertProp("status", "The document was sent. What each person does shows up here.")

	one := a.letter("sign_invite")
	if one.Email != "joana@example.com" || one.Name != "Joana Reis" || one.Document != "Blog" || one.Said != "As we talked about." || !strings.HasPrefix(one.Path, signings.Path+"#") || one.Image == "" || one.File != nil {
		t.Errorf("the e-mail is %+v", one)
	}
	if again := a.toSigners(time.Now(), nil); len(again) != 0 {
		t.Errorf("it went twice: %+v", again)
	}

	// Opening changes nothing, and the token is never in an address.
	joana := a.guest(tokenOf(one.Path))
	sees := a.assertAt(joana, "sign")
	if sees.Name != "Joana Reis" || sees.Document == "" || sees.Code || sees.Phrase == "" || sees.Paper == nil || sees.Paper.Title != "Blog" || sees.Paper.Version != 1 || !sees.Alone {
		t.Errorf("the person sees %+v", sees)
	}
	if file := a.open(joana, signings.Path+"/file").AssertOK(); !strings.HasPrefix(file.Body, "%PDF") {
		t.Errorf("the file is %.20q", file.Body)
	}
	a.sendJSON(joana, http.MethodPost, signings.Path+"/visits", map[string]any{"percent": 40})
	a.open(a.client.NewBrowser(), one.Image).AssertOK()
	track := a.signing(a.owner, contract).Now.People[0].Track
	if track == nil || track.Email != "joana@example.com" || track.Count != 1 || track.Percent != 40 || !track.Now || track.Mails[0].Seen == "" || track.Mails[0].State != "sent" {
		t.Errorf("the team sees %+v", track)
	}

	// What they write has to be what the document says.
	a.refused(a.says(joana, "signatures", map[string]any{"name": "Another"}), "name", "Joana Reis")
	a.refused(a.says(joana, "signatures", map[string]any{"document": "999"}), "document", "not the one")
	a.refused(a.says(joana, "signatures", map[string]any{"agrees": false}), "agrees", "accept the phrase")
	if a.signatures(contract) != 0 {
		t.Fatal("somebody signed")
	}
	a.says(joana, "signatures", nil).AssertProp("link.state", "signed").AssertProp("link.all", true)
	a.assertSigning(contract, "complete", 1, "file")
	page = a.signing(a.owner, contract)
	proof := page.Now.People[0].Proof
	if proof == nil || proof.Name != "joana REIS" || proof.Email != "joana@example.com" || proof.Code || proof.Copied || proof.Sum != page.Now.Sum || proof.IP == "" || proof.Phrase != sees.Phrase || proof.At == "" || page.Now.People[0].Place != "core.signing.place_link" {
		t.Errorf("the proof is %+v", proof)
	}

	// Not twice, and nobody takes it back.
	a.says(joana, "signatures", nil)
	a.says(joana, "refusals", map[string]any{"why": "No"})
	a.step(a.owner, contract, "/voids", map[string]any{"event": page.Now.People[0].Event, "why": "A mistake"}).AssertPropMissing("signing.now.people.0.voided")
	a.assertSigning(contract, "complete", 1, "file")

	// The copy is the same file with one more page, and the person receives it.
	copied := a.letter("sign_copy")
	whole := a.open(a.owner, contract+"/signing/1/signed").AssertOK().Body
	first := a.open(a.owner, contract+"/signing/1/pdf").AssertOK().Body
	if string(copied.File) != whole || !strings.HasPrefix(whole, first) || len(whole) <= len(first) || copied.Path != "" || copied.Image != "" || !strings.HasSuffix(copied.FileName, ".pdf") {
		t.Errorf("the copy has %d bytes, and the file %d: %+v", len(whole), len(first), copied.FileName)
	}
	if got := a.open(joana, signings.Path+"/file").AssertOK().Body; got != whole {
		t.Error("the page of the person has another file")
	}
	a.open(a.owner, contract+"?tab=activity").AssertSee("contracts.activity.by_link_person").AssertSee("contracts.activity.signed_all")
	a.assertHeard("sign: Joana Reis, Blog")
}

// A link that the team copied signs as any other, and the proof says that more people had it.
func TestTheProofSaysWhoCopiedTheLink(t *testing.T) {
	a := newSigning(t)
	contract := a.drafted("Blog")
	a.sendsLinks(contract, links(0, "joana@example.com"))
	mailed := tokenOf(a.letter("sign_invite").Path)
	joana := a.guest(a.copied(contract, 0))
	a.says(joana, "signatures", nil).AssertProp("link.state", "signed")
	if proof := a.signing(a.owner, contract).Now.People[0].Proof; proof == nil || !proof.Copied || proof.Code {
		t.Errorf("the proof is %+v", proof)
	}
	// The link of the e-mail is of the same person, and signs nothing more.
	a.assertAt(a.guest(mailed), "signed")
}

// Everything that an attack on a link may try.
func TestNobodySignsWhatTheyShouldNot(t *testing.T) {
	a := newSigning(t)
	other := newSigning(t)
	contract := a.drafted("Blog")
	a.sendsLinks(contract, links(0, "wrong@example.com"))
	wrong := tokenOf(a.letter("sign_invite").Path)
	mistaken := a.guest(wrong)
	a.assertAt(mistaken, "sign")

	// Without a link, with one that does not exist, or at another agency, there is nothing.
	for name, browser := range map[string]*laraveltest.Client{"none": a.client.NewBrowser(), "made up": a.guest(strings.Repeat("x", 43))} {
		if step := a.open(browser, signings.Path).Prop[string]("step"); step == "" {
			t.Errorf("%s: it opens", name)
		}
		a.open(browser, signings.Path+"/file").AssertDontSee("%PDF")
		a.says(browser, "signatures", nil)
	}
	elsewhere := other.client.NewBrowser()
	openLink(elsewhere, other.domain, signings.Path, wrong).AssertProp("step", "dead")

	// The e-mail was wrong. Its link stops at once, also after the right person signs.
	a.step(a.owner, contract, "/emails", map[string]any{"people": []int{0}, "email": "joana@example.com"}).AssertProp("status", "Another link was sent.")
	a.assertAt(mistaken, "old")
	a.says(mistaken, "signatures", nil)
	a.open(mistaken, signings.Path+"/file").AssertDontSee("%PDF")
	right := a.guest(tokenOf(a.letter("sign_invite").Path))
	a.assertAt(right, "sign")

	// The text changes: the link of the version before opens nothing, and signs nothing.
	a.step(a.owner, contract, "/draft", map[string]any{"why": "A new price"}).AssertPropMissing("errors.signing").AssertProp("signing.state", "")
	a.assertAt(right, "old")
	a.says(right, "signatures", nil)
	a.writePaper(a.owner, contract, `<p>Another text</p>`, 1)
	a.step(a.owner, contract, "", nil).AssertProp("signing.now.number", 2)
	a.sendsLinks(contract, links(0, "joana@example.com"))
	a.assertAt(right, "old")
	a.says(right, "signatures", nil)
	if a.signatures(contract) != 0 {
		t.Fatal("somebody signed a version that is no more")
	}
	now := a.guest(tokenOf(a.letter("sign_invite").Path))

	// Two browsers at the same moment: one signature.
	twin := a.guest(a.copied(contract, 0))
	var both sync.WaitGroup
	for _, browser := range []*laraveltest.Client{now, twin} {
		both.Go(func() { a.says(browser, "signatures", nil) })
	}
	both.Wait()
	if n := a.signatures(contract); n != 1 {
		t.Errorf("there are %d signatures", n)
	}
	a.assertAt(mistaken, "old")
	a.assertAt(right, "old")

	// After the last day, a link says only that it is over. The first one is of who signed, and the other of nobody.
	a.assertAt(now, "signed")
	a.asSystem(`UPDATE core.sign_sendings SET expires_on = '2020-01-01'`)
	a.assertAt(now, "done")
	a.open(now, signings.Path+"/file").AssertDontSee("%PDF")

	// The database refuses it too, whatever the program does.
	event := `INSERT INTO core.signing_events (id, tenant_id, signing_id, kind, person, signed_on, place, recipient_id, proof)
		SELECT gen_random_uuid(), e.tenant_id, e.signing_id, 'signed', e.person, e.signed_on, e.place, e.recipient_id, e.proof FROM core.signing_events e WHERE e.kind = 'signed'`
	for what, statement := range map[string]string{
		"a second signature":        event,
		"no proof":                  strings.Replace(event, "e.proof FROM", "NULL FROM", 1),
		"the proof is another file": strings.Replace(event, "e.proof FROM", `e.proof || '{"sum": "x"}' FROM`, 1),
		"undone":                    `INSERT INTO core.signing_events (id, tenant_id, signing_id, kind, voids, why, author_id) SELECT gen_random_uuid(), e.tenant_id, e.signing_id, 'voided', e.id, 'x', s.author_id FROM core.signing_events e JOIN core.signings s ON s.id = e.signing_id WHERE e.kind = 'signed'`,
		"another copy":              `UPDATE core.signed_copies SET file = 'x'`,
		"no copy":                   `DELETE FROM core.signed_copies`,
		"another proof":             `UPDATE core.signing_events SET proof = '{}'`,
		"another person":            `UPDATE core.sign_tokens SET recipient_id = recipient_id`,
	} {
		if err := a.trySystem(statement); err == nil {
			t.Errorf("the database accepted %s", what)
		}
	}
}

func (a *agencyTeam) trySystem(statement string) error {
	return rls.WithSystemTx(a.t.Context(), a.app(), a.tenant(), nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, statement)

		return err
	})
}

func (a *agencyTeam) asSystem(statement string) {
	a.t.Helper()
	if err := a.trySystem(statement); err != nil {
		a.t.Fatal(statement, err)
	}
}

// signCode returns the code that went to the person, or stops the test.
func (a *agencyTeam) signCode(browser *laraveltest.Client) string {
	a.t.Helper()
	a.sendFrom(browser, signings.Path, http.MethodPost, signings.Path+"/code", map[string]any{}).AssertPropMissing("errors.code")

	return a.codeFor("joana@example.com")
}

func TestTheCodeOfASignature(t *testing.T) {
	a := newSigning(t)
	contract := a.drafted("Blog")
	sending := links(0, "joana@example.com")
	sending["code"] = true
	a.sendsLinks(contract, sending)
	joana := a.guest(tokenOf(a.letter("sign_invite").Path))
	if sees := a.assertAt(joana, "sign"); !sees.Code || sees.Locked || sees.Paper == nil || sees.Hint == "" || strings.Contains(sees.Hint, "joana@") {
		t.Errorf("got %+v", sees)
	}

	// Without the code, with a wrong one, with one of before, and with too many tries.
	a.refused(a.says(joana, "signatures", nil), "code", "")
	first := a.signCode(joana)
	a.refused(a.says(joana, "signatures", map[string]any{"code": "abc"}), "code", "")
	second := a.signCode(joana)
	if first != second {
		a.refused(a.says(joana, "signatures", map[string]any{"code": first}), "code", "")
	}
	wrong := "000000"
	if second == wrong {
		wrong = "111111"
	}
	for range 5 {
		a.says(joana, "signatures", map[string]any{"code": wrong})
	}
	a.refused(a.says(joana, "signatures", map[string]any{"code": second}), "code", "")
	if a.signatures(contract) != 0 {
		t.Fatal("somebody signed without the code")
	}
	// Nor does the database let it in.
	err := a.trySystem(`INSERT INTO core.signing_events (id, tenant_id, signing_id, kind, person, signed_on, place, recipient_id, proof)
		SELECT gen_random_uuid(), s.tenant_id, s.id, 'signed', 0, CURRENT_DATE, 'link', r.id, JSONB_BUILD_OBJECT('sum', s.sha256, 'code', false)
		FROM core.signings s JOIN core.sign_sendings d ON d.signing_id = s.id JOIN core.sign_recipients r ON r.sending_id = d.id`)
	if err == nil || !strings.Contains(err.Error(), "asks for a code") {
		t.Errorf("the database says %v", err)
	}
	a.says(joana, "signatures", map[string]any{"code": a.signCode(joana)}).AssertProp("link.state", "signed")
	if proof := a.signing(a.owner, contract).Now.People[0].Proof; proof == nil || !proof.Code {
		t.Errorf("the proof is %+v", proof)
	}

	// An agency that asks for it before the document: nothing of it shows until then.
	a.sendFrom(a.owner, "/app/settings/codes", http.MethodPut, "/app/settings/codes", map[string]any{"codeOpen": true, "codeSign": false, "codePiece": true})
	secret := a.drafted("Secret")
	a.sendsLinks(secret, links(0, "joana@example.com"))
	sent := a.toSigners(time.Now(), nil)
	reader := a.guest(tokenOf(sent[len(sent)-1].Path))
	locked := a.open(reader, signings.Path).AssertDontSee("Secret").AssertDontSee("Joana").AssertProp("link.locked", true)
	if g := locked.Prop[signings.Guest]("link"); g.Paper != nil || g.Phrase != "" {
		t.Errorf("a closed document says %+v", g)
	}
	a.open(reader, signings.Path+"/file").AssertDontSee("%PDF")
	a.says(reader, "signatures", nil)
	if a.signatures(secret) != 0 {
		t.Fatal("somebody signed what they did not open")
	}
	code := a.signCode(reader)
	a.refused(a.sendFrom(reader, signings.Path, http.MethodPost, signings.Path+"/prove", map[string]any{"code": "12"}), "code", "")
	a.sendFrom(reader, signings.Path, http.MethodPost, signings.Path+"/prove", map[string]any{"code": code}).AssertProp("link.locked", false).AssertSee("Secret")
	// Only that browser typed it.
	a.open(a.guest(a.copied(secret, 0)), signings.Path).AssertProp("link.locked", true)
}

// One person asks for a change: everybody else waits until the agency answers.
func TestAPersonAsksForAChange(t *testing.T) {
	a := newSigning(t)
	contract := a.drafted("Blog", papers.Signer{Side: papers.Client, Name: "Rui Reis", Email: "rui@example.com"})
	a.sendsLinks(contract, links(0, "joana@example.com", 1, "rui@example.com"))
	sent := a.toSigners(time.Now(), nil)
	if len(sent) != 2 {
		t.Fatalf("got %+v", sent)
	}
	joana, rui := a.guest(tokenOf(sent[0].Path)), a.guest(tokenOf(sent[1].Path))
	if sees := a.assertAt(joana, "sign"); sees.Name != "Joana Reis" {
		joana, rui = rui, joana
	}
	a.refused(a.says(joana, "asks", nil), "why", "Fill in")
	a.says(joana, "asks", map[string]any{"why": "The price is wrong <script>"}).AssertProp("link.state", "asked")
	a.assertAt(rui, "paused")
	a.says(rui, "signatures", map[string]any{"name": "Rui Reis"})
	if a.signatures(contract) != 0 {
		t.Error("somebody signed while the agency had to answer")
	}
	page := a.signing(a.owner, contract)
	if page.Links == nil || page.Links.Ask == nil || page.Links.Ask.Name != "Joana Reis" || page.Links.AskOf != 0 || !slices.Contains(page.Steps, "answer") || !slices.Contains(page.Steps, "reopen") {
		t.Fatalf("the team sees %+v with %q", page.Links, page.Steps)
	}
	a.refused(a.step(a.owner, contract, "/answers", map[string]any{"people": []int{0}}), "why", "Fill in")
	a.step(a.owner, contract, "/answers", map[string]any{"people": []int{0}, "why": "It is the one we talked about."}).AssertProp("status", "The answer was sent. The document waits for the signatures again.")
	if one := a.letter("sign_answer"); one.Email != "joana@example.com" || one.Said != "It is the one we talked about." {
		t.Errorf("the answer is %+v", one)
	}
	a.assertAt(rui, "sign")
	a.says(joana, "refusals", map[string]any{"why": "Too much"}).AssertProp("link.state", "refused")
	a.assertAt(rui, "paused")
	a.says(rui, "signatures", map[string]any{"name": "Rui Reis"})
	page = a.signing(a.owner, contract)
	if a.signatures(contract) != 0 || page.State != "refused" || !strings.Contains(page.Now.Refusal.Why, "Too much") {
		t.Errorf("it is %q with %+v", page.State, page.Now.Refusal)
	}
	a.assertHeard("ask: Joana Reis, Blog", "refuse: Joana Reis, Blog")
}

func TestRemindingWhoHasNotSigned(t *testing.T) {
	a := newSigning(t)
	contract := a.drafted("Blog")
	a.sendsLinks(contract, links(0, "joana@example.com"))
	a.letter("sign_invite")
	var sent time.Time // The days count from the one of the e-mail, also when the test goes past midnight.
	if err := a.admin().QueryRow(`SELECT MAX(created_at) FROM core.sign_mails WHERE tenant_id = $1`, a.tenant()).Scan(&sent); err != nil {
		t.Fatal(err)
	}
	at := func(days, hour int) time.Time {
		day := sent.UTC().AddDate(0, 0, days)

		return time.Date(day.Year(), day.Month(), day.Day(), hour, 5, 0, 0, time.UTC)
	}
	count := func(when time.Time) int { return len(a.toSigners(when, nil)) }
	if n := count(at(2, 9)) + count(at(3, 8)); n != 0 {
		t.Errorf("%d went too early", n)
	}
	// Two days without opening it: whoever answers for the contract hears, once.
	a.assertHeard("unopened: Joana Reis, Blog")
	for i, day := range []int{3, 6, 9} {
		if n := count(at(day, 9)); n != 1 {
			t.Errorf("reminder %d: %d went", i+1, n)
		}
		if n := count(at(day, 9)) + count(at(day+1, 9)); n != 0 {
			t.Errorf("reminder %d: %d more went", i+1, n)
		}
	}
	if n := count(at(12, 9)); n != 0 {
		t.Error("it went a fourth time")
	}
	a.assertHeard("unopened: Joana Reis, Blog")
}

func TestAReminderByHand(t *testing.T) {
	a := newSigning(t)
	contract := a.drafted("Blog")
	a.sendsLinks(contract, links(0, "joana@example.com"))
	a.refused(a.step(a.owner, contract, "/reminders", map[string]any{"people": []int{0}}), "signing", "already on its way")
	a.letter("sign_invite")
	a.asSystem(`UPDATE core.sign_mails SET created_at = NOW() - INTERVAL '1 day'`)
	a.step(a.owner, contract, "/reminders", map[string]any{"people": []int{0}}).AssertProp("status", "The reminder was sent.")
	joana := a.guest(tokenOf(a.letter("sign_reminder").Path))

	// An agency that turns it off stops the links, and what waits to go. Turning it on again brings them back.
	a.signs(map[string]any{"enabled": false})
	if step := a.open(joana, signings.Path).Prop[string]("step"); step == "" {
		t.Errorf("the link still opens")
	}
	a.says(joana, "signatures", nil)
	if a.signatures(contract) != 0 {
		t.Error("somebody signed in an agency that turned it off")
	}
	a.signs(map[string]any{"enabled": true})
	a.assertAt(joana, "sign")
}

// Ana signs for the agency with her account, after the client, and only what she read.
func TestTheAgencySignsInTheSystem(t *testing.T) {
	a := newSigning(t)
	a.signs(map[string]any{"enabled": true, "agency": true})
	company := a.newCompany("Aurora Ltd", nil)
	a.settle(a.owner, http.MethodPost, company+"/signers", signerOf("Ana Prado", map[string]any{"member": a.member("owner"), "position": "Partner"}))
	client := a.newClient(a.owner, "Boreal")
	a.newContact(a.owner, client, "Joana Reis")
	contract := a.newContract(client, "Blog", url.Values{"company": {idIn(company)}})
	a.writePaper(a.owner, contract, "<p>Hello</p>", 0)
	a.step(a.owner, contract, "", nil).AssertProp("signing.state", "waiting")
	people := a.signing(a.owner, contract).Now.People
	place := slices.IndexFunc(people, func(one signings.Person) bool { return one.Side == papers.Client })
	if len(people) != 2 || place < 0 {
		t.Fatalf("who signs is %+v", people)
	}
	a.refused(a.sendsLinks(contract, links(0, "a@example.com", 1, "b@example.com")), "signing", "Something changed")
	a.sendsLinks(contract, links(place, "joana@example.com")).AssertProp("status", "The document was sent. What each person does shows up here.")
	joana := a.guest(tokenOf(a.letter("sign_invite").Path))
	a.open(a.owner, "/app/to-sign").AssertInertia("ToSign").AssertProp("waiting", []any{}).AssertProp("toSign", 0)
	id := a.ask(`SELECT id::text FROM core.signings`)
	a.open(a.owner, "/app/to-sign/"+id).AssertNotFound()
	a.says(joana, "signatures", map[string]any{"name": "Joana Reis", "document": ""}).AssertProp("link.state", "signed").AssertProp("link.all", false)

	// Now it is her turn. Somebody else of the team finds nothing, whatever they may do.
	a.open(a.owner, "/app/to-sign").AssertProp("waiting.0.title", "Blog").AssertProp("waiting.0.read", false).AssertProp("toSign", 1)
	bia := a.limited("bia", "all")
	a.open(bia, "/app/to-sign").AssertProp("waiting", []any{})
	a.open(bia, "/app/to-sign/"+id).AssertNotFound()
	sign := func() *webtest.Response {
		return a.sendFrom(a.owner, "/app/to-sign", http.MethodPost, "/app/to-sign", map[string]any{"signings": []string{id}, "agrees": true})
	}
	// Bia has no second factor, so a password alone does not sign.
	a.sendFrom(bia, "/app/to-sign", http.MethodPost, "/app/to-sign", map[string]any{"signings": []string{id}, "agrees": true})
	if n := a.signatures(contract); n != 1 {
		t.Fatalf("%d signatures", n)
	}
	a.refused(sign(), "signing", "Open and read")
	a.open(a.owner, "/app/to-sign/"+id).AssertInertia("ToSignOne").AssertProp("link.paper.title", "Blog")
	sign().AssertProp("status", "You signed the document.").AssertProp("waiting", []any{})
	a.assertSigning(contract, "complete", 2, "file")
	for _, one := range a.signing(a.owner, contract).Now.People {
		if one.Proof == nil || one.Side == papers.Agency != one.Proof.SecondFactor {
			t.Errorf("the proof of %s is %+v", one.Name, one.Proof)
		}
	}
	if one := a.letter("sign_copy"); one.Email != "joana@example.com" {
		t.Errorf("the copy went to %s", one.Email)
	}
	sign()
	a.assertSigning(contract, "complete", 2, "file")
}

// Somebody without contracts.send, or without the values, sends nothing and receives no link.
func TestWhoSendsAContract(t *testing.T) {
	a := newSigning(t)
	contract := a.drafted("Blog")
	a.sendsLinks(contract, links(0, "joana@example.com"))
	a.allow("Team member", "core.parties.read", "contracts.read", "contracts.values", "contracts.write")
	bia := a.limited("bia", "all")
	page := a.signing(bia, contract)
	if page.Send != nil || slices.Contains(page.Steps, "send") || slices.Contains(page.Steps, "remind") || slices.Contains(page.Steps, "move") {
		t.Errorf("whoever may not send has %q", page.Steps)
	}
	for path, body := range map[string]map[string]any{"/sendings": {"sending": links(0, "x@example.com")}, "/reminders": {"people": []int{0}}, "/emails": {"people": []int{0}, "email": "x@example.com"}, "/answers": {"people": []int{0}, "why": "x"}} {
		a.step(bia, contract, path, body).AssertProp("status", nil)
	}
	if got := a.sendJSON(bia, http.MethodPost, contract+"/signing/links", map[string]any{"person": 0}); strings.Contains(got.Body, "#") {
		t.Errorf("a link went to %q", got.Body)
	}
	if sent := a.toSigners(time.Now(), nil); len(sent) != 1 || sent[0].Email != "joana@example.com" {
		t.Errorf("the e-mails are %+v", sent)
	}
}

// Without the settings, or with the server closed, everything goes on by hand.
func TestSigningByALinkStartsOff(t *testing.T) {
	a := newContractTeam(t, portalIn("on"))
	contract := a.drafted("Blog")
	if page := a.signing(a.owner, contract); page.Send != nil || slices.Contains(page.Steps, "send") {
		t.Errorf("an agency that did not turn it on has %q", page.Steps)
	}
	a.refused(a.sendsLinks(contract, links(0, "joana@example.com")), "signing", "")
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.signings`); n != 0 {
		t.Error("the team reads the table")
	}
	a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{0}})
	a.assertSigning(contract, "complete", 1, "void", "file")

	closed := newContractTeam(t, portalIn("off"))
	closed.refused(closed.signs(map[string]any{"enabled": true}), "enabled", "cannot send links")
	closed.open(closed.owner, "/app/settings/signing").AssertInertia("SettingsSigning").AssertProp("portal", false).AssertProp("signing.enabled", false)
}

// The time to keep a contract is over: what people signed by a link goes with it, and nothing of it stays.
func TestAnOldContractSignedByALinkGoesAway(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newSigning(t, disk.Env())
	contract := a.drafted("Blog")
	a.sendsLinks(contract, links(0, "joana@example.com"))
	a.says(a.guest(tokenOf(a.letter("sign_invite").Path)), "signatures", nil)
	a.letter("sign_copy")
	a.asSystem(`INSERT INTO core.paper_looks (tenant_id, keep_years) VALUES ('` + a.tenant() + `', 5) ON CONFLICT (tenant_id) DO UPDATE SET keep_years = 5`)
	a.asSystem(`INSERT INTO core.signed_gone (tenant_id, record_key, record_id, ended_on, author_id) SELECT tenant_id, record_key, record_id, '2010-01-01', author_id FROM core.signings`)
	a.asSystem(`DELETE FROM core.signings`)
	for _, table := range []string{"signings", "signing_events", "sign_sendings", "sign_recipients", "sign_tokens", "signed_copies", "sign_mails", "sign_visits", "sign_reads"} {
		if n := a.ask(`SELECT count(*)::text FROM core.` + table); n != "0" {
			t.Errorf("core.%s still has %s", table, n)
		}
	}
}
