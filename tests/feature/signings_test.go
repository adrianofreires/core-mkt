package feature_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/automations"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/tests"
)

const ruleWaiting = "contracts.contract.waiting"

func (a *agencyTeam) signing(browser *laraveltest.Client, record string) signings.Page {
	a.t.Helper()

	return a.open(browser, record+"?tab=text").AssertInertia("Record").AssertProp("record.tab", "text").Prop[signings.Page]("signing")
}

// versions are those that the history of a contract has, the newest first.
func (a *agencyTeam) versions(contract string) []signings.Version {
	a.t.Helper()

	return a.open(a.owner, contract+"?tab=activity").AssertPropMissing("signing").Prop[[]signings.Version]("versions")
}

// step takes one, over what the page says now unless the body says otherwise.
func (a *agencyTeam) step(browser *laraveltest.Client, record, path string, more map[string]any) *webtest.Response {
	a.t.Helper()
	page := a.signing(a.owner, record)
	body := map[string]any{"seen": page.Seen, "stamp": page.Stamp}
	if path == "/signatures" {
		body["on"], body["place"] = page.Today, "paper"
	}
	for name, value := range more {
		body[name] = value
	}

	return a.sendFrom(browser, record+"?tab=text", http.MethodPost, record+"/signing"+path, body)
}

func (a *agencyTeam) refused(answer *webtest.Response, field, want string) {
	a.t.Helper()
	if errors := answer.Prop[map[string]string]("errors"); !strings.Contains(errors[field], want) || errors[field] == "" {
		a.t.Errorf("the errors are %v, and not %s: %s", errors, field, want)
	}
}

// signs chooses how the agency gets its documents signed, over what is usual.
func (a *agencyTeam) signs(more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"enabled": false, "agency": false, "witness": false, "phrase": "", "remind": 3, "days": 15, "visits": true, "opens": true}
	for name, value := range more {
		body[name] = value
	}

	return a.sendFrom(a.owner, "/app/settings/signing", http.MethodPut, "/app/settings/signing", body)
}

// agreed is a contract with a text, and with Ana of the agency and Joana of the client to sign it.
func (a *agencyTeam) agreed(title string, more url.Values) (contract, client string) {
	a.t.Helper()
	a.signs(map[string]any{"agency": true})
	company := a.newCompany("Aurora Media Ltd "+title, map[string]any{"name": "Aurora " + title})
	a.settle(a.owner, http.MethodPost, company+"/signers", signerOf("Ana Prado", map[string]any{"position": "Partner"}))
	client = a.newClient(a.owner, "Boreal "+title)
	a.newContact(a.owner, client, "Joana")
	fields := url.Values{"company": {idIn(company)}}
	for name, value := range more {
		fields[name] = value
	}
	contract = a.newContract(client, title, fields)
	a.writePaper(a.owner, contract, `<p>For <span data-field="client.name"></span>: <span data-field="values.monthly"></span></p>`, 0).AssertProp("status", "The text was saved.")

	return contract, client
}

func (a *agencyTeam) assertSigning(record, state string, count int, want ...string) {
	a.t.Helper()
	page := a.signing(a.owner, record)
	got := slices.Sorted(slices.Values(page.Steps))
	slices.Sort(want)
	if page.State != state || !slices.Equal(got, want) || page.Now != nil && page.Now.Count != count {
		a.t.Errorf("it is %q with the steps %q, and not %q with %q: %+v", page.State, got, state, want, page.Now)
	}
}

func TestPeopleSignAContract(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newContractTeam(t, disk.Env())
	today := time.Now().UTC().Format(time.DateOnly)
	contract, client := a.agreed("Blog", url.Values{"start": {today}})

	// Nothing goes out with something missing, nor something that nobody read.
	a.writePaper(a.owner, contract, `<p><span data-field="client.address"></span></p>`, 1)
	if page := a.signing(a.owner, contract); page.Missing == nil || len(page.Missing.Fields) != 1 || len(page.People) != 2 {
		t.Errorf("the page has %+v", page)
	}
	a.refused(a.step(a.owner, contract, "", nil), "signing", "Something is missing")
	a.writePaper(a.owner, contract, `<p>For <span data-field="client.name"></span>: <span data-field="values.monthly"></span></p>`, 2)
	stamp := a.signing(a.owner, contract).Stamp
	a.sendContract(a.owner, http.MethodPut, contract, contractOf(client, "Blog", url.Values{"revision": {"1"}, "start": {today}, "company": {a.companyOf(contract)}, "deal": {dealOf(nil, monthlyLine("Social media", 5100_00))}}))
	a.refused(a.step(a.owner, contract, "", map[string]any{"stamp": stamp}), "signing", "Something changed")
	a.refused(a.step(a.owner, contract, "", map[string]any{"until": "2020-01-01"}), "until", "Choose a day")
	a.assertSigning(contract, "", 0, "prepare")

	a.step(a.owner, contract, "", map[string]any{"until": sdk.AddDays(today, 15)}).AssertProp("status", "The final PDF is ready. Now people have to sign it.")
	a.assertSigning(contract, "waiting", 0, "sign", "refuse", "reopen")
	if got := a.contracts(a.owner, "?tab=waiting"); !slices.Equal(got, []string{"Blog"}) {
		t.Errorf("the list has %q", got)
	}
	a.refused(a.step(a.owner, contract, "", nil), "signing", "Something changed")

	// The file is always the same, whatever changes later.
	pdf := func(version string) string {
		return a.open(a.owner, contract+"/signing/"+version+"/pdf").AssertOK().Body
	}
	mark := func(file string) string { sum := sha256.Sum256([]byte(file)); return hex.EncodeToString(sum[:]) }
	first, now := pdf("1"), a.signing(a.owner, contract).Now
	if !strings.HasPrefix(first, "%PDF") || now.Sum != mark(first) || now.Number != 1 || now.Until != sdk.AddDays(today, 15) {
		t.Errorf("the version is %+v, and its file %.20q", now, first)
	}
	a.put(a.owner, client, url.Values{"kind": {"organization"}, "name": {"Boreal Studio"}})
	if pdf("1") != first || strings.Contains(a.open(a.owner, contract+"?tab=text").Body, "Boreal Studio</") {
		t.Error("the file changed with the client")
	}
	if text := a.paper(a.owner, contract); text.Edits || text.Locked == "" || valueOf(text, "client.name") != "Boreal Blog" {
		t.Errorf("the text says %q, and it locks for %q", valueOf(text, "client.name"), text.Locked)
	}
	a.writePaper(a.owner, contract, "<p>Another</p>", nil)
	a.open(a.owner, contract+"/asks/sign").AssertNotFound()
	a.sendContract(a.owner, http.MethodPut, contract, contractOf(client, "Blog", url.Values{"revision": {"2"}, "start": {today}, "deal": {dealOf(nil, monthlyLine("Other", 1_00))}}))
	a.form(a.owner, http.MethodDelete, contract, url.Values{"code": {a.open(a.owner, contract).Prop[string]("record.code")}})
	if rows, _ := grid(a.open(a.owner, contract)); !slices.Equal(rows, []string{"Social media bill.month 1 510000 510000"}) && !strings.HasPrefix(strings.Join(rows, ""), "Social media") {
		t.Errorf("the services are %q", rows)
	}

	// Nobody had signed, so it goes back to a draft, and the version stays.
	a.refused(a.step(a.owner, contract, "/refusals", map[string]any{"people": []int{1}}), "why", "Fill in")
	a.step(a.owner, contract, "/refusals", map[string]any{"people": []int{1}, "why": "Wants another day"}).AssertProp("status", "Refusal recorded.")
	a.assertSigning(contract, "refused", 0, "wait", "reopen")
	if got := a.contracts(a.owner, "?tab=waiting"); len(got) != 1 {
		t.Errorf("the list has %q", got)
	}
	a.step(a.owner, contract, "/draft", map[string]any{"why": "The day of the payment"}).AssertProp("status", "It is a draft again. The earlier version is kept.")
	a.open(a.owner, contract+"?tab=activity").AssertProp("record.panels.0.entries.0.label", "contracts.activity.sign_back").AssertProp("record.panels.0.entries.0.values.number", "1")
	a.writePaper(a.owner, contract, `<p>New day. <span data-field="values.monthly"></span></p>`, 3).AssertProp("text.revision", 4)
	a.step(a.owner, contract, "", nil)
	if page := a.signing(a.owner, contract); page.Now.Number != 2 || len(a.versions(contract)) != 2 || a.versions(contract)[1].Current || pdf("1") != first || pdf("2") == first {
		t.Errorf("the page has %+v", page)
	}

	// Wrong answers write nothing.
	for field, wrong := range map[string]map[string]any{
		"people":  {"people": []int{}},
		"on":      {"people": []int{0}, "on": sdk.AddDays(today, 3)},
		"place":   {"people": []int{0}, "place": "govbr"},
		"signing": {"people": []int{0}, "seen": 7},
	} {
		a.refused(a.step(a.owner, contract, "/signatures", wrong), field, "")
	}
	a.refused(a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{0}, "on": sdk.AddDays(today, -9)}), "on", "did not exist")

	// After the first signature nothing changes anymore, and there is no way back to a draft.
	a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{0}}).AssertProp("status", "Signature recorded.")
	a.assertSigning(contract, "waiting", 1, "sign", "refuse", "void", "file")
	a.refused(a.step(a.owner, contract, "/draft", map[string]any{"why": "Changed my mind"}), "signing", "Something changed")
	a.step(a.owner, contract, "/refusals", map[string]any{"people": []int{1}, "why": "No"})
	a.assertSigning(contract, "refused", 1, "wait", "void", "file")
	a.refused(a.step(a.owner, contract, "/draft", map[string]any{"why": "Changed my mind"}), "signing", "Something changed")
	a.writePaper(a.owner, contract, "<p>Another</p>", nil)
	if text := a.paper(a.owner, contract); !strings.Contains(text.Body, "New day") {
		t.Errorf("the text is %s", text.Body)
	}
	a.step(a.owner, contract, "/waiting", nil).AssertProp("status", "It waits for the signatures again. The refusal stays in the history.")

	// The last one makes it count, with the PDF, which nobody deletes.
	other := a.upload(a.owner, files.Tray, a.member("owner"), "notes.txt", "Hello")
	a.refused(a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{1}, "file": other}), "file", "Send a PDF")
	a.assertSigning(contract, "waiting", 1, "sign", "refuse", "void", "file")
	signed := a.upload(a.owner, files.Tray, a.member("owner"), "signed.pdf", "%PDF-1.7 signed")
	a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{1}, "place": "service", "file": signed}).AssertProp("status", "Everyone signed. The contract counts now.")
	a.scan()
	a.assertSigning(contract, "complete", 2, "void", "file")
	page := a.signing(a.owner, contract)
	if len(page.Files) != 1 || page.Files[0].State != "ready" || page.Now.People[1].Place != "core.signing.place_service" || len(page.Now.Log) != 4 {
		t.Errorf("the page has %+v", page)
	}
	a.open(a.owner, contract).AssertProp("record.facts.0.cell.label", "contracts.situation.running").AssertProp("record.facts.1.cell.label", "contracts.state.outside").AssertProp("record.stays", true).AssertPropMissing("record.banners.0")
	browser := a.owner.From(a.url(contract))
	browser.Delete(a.url(filesPath + "/" + signed))
	browser.Put(a.url(filesPath+"/"+signed), url.Values{"name": {"other.pdf"}})
	folder := a.open(a.owner, contract+"?tab=files").Prop[files.Folder]("files")
	if len(folder.Files) != 1 || folder.Files[0].Name != "signed.pdf" || folder.Files[0].Keeps || !folder.Files[0].Signed {
		t.Errorf("the files are %+v", folder.Files)
	}
	a.open(a.owner, filesPath+"/"+signed+"/open").AssertStatus(http.StatusFound)

	// A record that was a mistake is another row, and the contract stops counting until somebody records it again.
	event := page.Now.People[1].Event
	a.refused(a.step(a.owner, contract, "/voids", map[string]any{"event": event}), "why", "Fill in")
	a.step(a.owner, contract, "/voids", map[string]any{"event": event, "why": "It was another contract"}).AssertProp("status", "Record voided. Both stay here.")
	a.refused(a.step(a.owner, contract, "/voids", map[string]any{"event": event, "why": "Again"}), "signing", "Something changed")
	a.assertSigning(contract, "waiting", 1, "sign", "refuse", "void", "file")
	if one := a.signing(a.owner, contract).Now.People[1]; one.On != "" || len(one.Voided) != 1 || one.Voided[0].Why != "It was another contract" {
		t.Errorf("the person is %+v", one)
	}
	a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{1}})
	a.assertSigning(contract, "complete", 2, "void", "file")
	if n := countSeen(t, a.domain, `SELECT count(*) FROM mod_contracts.signatures`); n != 3 {
		t.Errorf("there are %d signatures", n)
	}

	a.theDatabaseKeepsIt(signed)
}

// theDatabaseKeepsIt tries, as the system, to change or delete what people signed.
func (a *agencyTeam) theDatabaseKeepsIt(signed string) {
	a.t.Helper()
	db := openAs(a.t, tests.Shared(a.t).AppURL)
	count := func(query string) (n int) {
		if err := rls.WithSystemTx(a.t.Context(), db, tenantOf(a.t, a.domain), nil, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, query).Scan(&n)
		}); err != nil {
			a.t.Fatal(err)
		}

		return n
	}
	total := `SELECT (SELECT count(*) FROM core.signings) * 10000 + (SELECT count(*) FROM core.signing_events) * 100 + (SELECT count(*) FROM core.signed_files)`
	before := count(total)
	if before < 20000 {
		a.t.Fatalf("there is nothing to try: %d", before)
	}
	for _, statement := range []string{
		`UPDATE core.signings SET file = 'x'`,
		`UPDATE core.signings SET sha256 = 'x'`,
		`UPDATE core.signing_events SET why = 'x'`,
		`UPDATE core.signing_events SET signed_on = '2020-01-01'`,
		`UPDATE core.signed_files SET record_id = tenant_id`,
		`DELETE FROM core.signings`,
		`DELETE FROM core.signing_events`,
		`DELETE FROM core.signed_files`,
		`DELETE FROM core.attachments WHERE id = '` + signed + `'`,
		`UPDATE core.attachments SET deleted_at = NOW() WHERE id = '` + signed + `'`,
		`UPDATE core.attachments SET name = 'x.pdf' WHERE id = '` + signed + `'`,
		`UPDATE core.papers SET body = '<p>Other</p>'`,
		`TRUNCATE core.signing_events`,
		`INSERT INTO core.signed_gone (tenant_id, record_key, record_id, ended_on, author_id) SELECT tenant_id, record_key, record_id, '1990-01-01', author_id FROM core.signings LIMIT 1`,
		`INSERT INTO core.signings (id, tenant_id, record_key, record_id, version, file, sha256, people, page, author_id)
			SELECT gen_random_uuid(), tenant_id, record_key, record_id, 9, 'x', encode(sha256('x'), 'hex'), people, page, author_id FROM core.signings LIMIT 1`,
	} {
		var changed int64
		err := rls.WithSystemTx(a.t.Context(), db, tenantOf(a.t, a.domain), nil, func(ctx context.Context, tx *sql.Tx) error {
			result, err := tx.ExecContext(ctx, statement)
			if err == nil {
				changed, err = result.RowsAffected()
			}

			return err
		})
		if err == nil && changed > 0 {
			a.t.Errorf("the database accepted %s", statement)
		}
	}
	if after := count(total); after != before {
		a.t.Errorf("there were %d rows, and now %d", before, after)
	}
}

func (a *agencyTeam) companyOf(contract string) (id string) {
	a.t.Helper()
	for _, field := range a.open(a.owner, contract+"/edit").Prop[[]sdk.Field]("fields") {
		if field.Name == "company" && len(field.Value) > 0 {
			id = field.Value[0]
		}
	}

	return id
}

func TestALeadIsAClientOnceEveryoneSigns(t *testing.T) {
	a := newContractTeam(t)
	a.signs(map[string]any{"agency": true})
	company := a.newCompany("Aurora Ltd", nil)
	a.settle(a.owner, http.MethodPost, company+"/signers", signerOf("Ana Prado", nil))
	fields := contractOf("/x/new", "Site", url.Values{"client": {"new"}, "lead_name": {"Lia Souza"}, "lead_email": {"lia@example.com"}, "company": {idIn(company)}})
	contract := contractsPath + "/" + a.sendContract(a.owner, http.MethodPost, contractsPath, fields).AssertInertia("Record").Prop[string]("id")
	a.writePaper(a.owner, contract, "<p>Hello</p>", 0)
	who := a.paper(a.owner, contract).Signers.Agency
	a.sendFrom(a.owner, contract+"?tab=text", http.MethodPut, contract+"/paper/signers", map[string]any{"signers": append(who, papers.Signer{Side: papers.Client, Name: "Lia Souza"})}).AssertProp("record.tab", "text")
	a.step(a.owner, contract, "", nil).AssertProp("signing.state", "waiting")
	a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{0}})
	a.open(a.owner, clientsPath).AssertDontSee("Lia Souza")
	a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{1}}).AssertProp("status", "Everyone signed. The contract counts from 2027-01-15 on.")
	a.open(a.owner, clientsPath).AssertSee("Lia Souza")
}

// Whoever does not see the values learns how the signature is going, and nothing else about it.
func TestTheSignatureForWhoDoesNotSeeTheValues(t *testing.T) {
	a := newContractTeam(t)
	a.allow("Team member", "core.parties.read", "contracts.read")
	bia := a.limited("bia", "all")
	contract, _ := a.agreed("Blog", nil)
	a.open(bia, contract+"?tab=text").AssertProp("record.tab", "overview").AssertPropMissing("signing")
	a.step(a.owner, contract, "", nil)
	a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{0}})
	a.step(a.owner, contract, "/refusals", map[string]any{"people": []int{1}, "why": "It costs 5000 a month"})
	page := a.open(bia, contract).AssertProp("record.facts.1.cell.label", "contracts.state.refused")
	for _, tab := range page.Prop[[]sdk.Tab]("record.tabs") {
		a.open(bia, contract+"?tab="+tab.Name).AssertPropMissing("text").AssertPropMissing("signing").AssertPropMissing("versions").AssertDontSee("5000 a month")
	}
	a.open(bia, contract+"/signing/1/pdf").AssertNotFound()
	for _, path := range []string{"", "/signatures", "/voids", "/refusals", "/waiting", "/draft", "/files"} {
		a.step(bia, contract, path, map[string]any{"people": []int{1}, "why": "x"}).AssertNotFound()
	}
	a.assertSigning(contract, "refused", 1, "wait", "void", "file")

	// Whoever sees them without changing contracts takes no step.
	a.allow("Team member", "core.parties.read", "contracts.read", "contracts.values")
	if page := a.signing(bia, contract); len(page.Steps) > 0 || page.Now.Sum == "" || page.Tray != nil {
		t.Errorf("the page has %+v", page)
	}
	a.open(bia, contract+"/signing/1/pdf").AssertOK()
	a.step(bia, contract, "/waiting", nil).AssertNotFound()
	a.assertSigning(contract, "refused", 1, "wait", "void", "file")

	// Another agency has nothing of it.
	other := newContractTeam(t)
	other.open(other.owner, contract+"/signing/1/pdf").AssertNotFound()
	other.sendFrom(other.owner, contractsPath, http.MethodPost, contract+"/signing/signatures", map[string]any{"seen": 2, "people": []int{1}}).AssertNotFound()
}

func TestPeopleSignAnAddendum(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newContractTeam(t, disk.Env())
	today := time.Now().UTC().Format(time.DateOnly)
	contract, _ := a.agreed("Blog", url.Values{"start": {sdk.AddMonths(today[:8]+"01", -3, 0)}, "at_end": {"renew"}, "adjust": {"index"}, "adjust_name": {"IPCA"}, "adjust_months": {"12"}})
	a.step(a.owner, contract, "", nil)
	a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{0, 1}}).AssertProp("status", "Everyone signed. The contract counts now.")

	add := func() string {
		answer := a.form(a.owner, http.MethodPost, addendaPath, url.Values{"contract": {idIn(contract)}, "revision": {"0"}, "currency": {"BRL"}, "start": {today[:8] + "01"},
			"end": {a.lastDay(contract)}, "deal": {dealOf(nil, monthlyLine("Social media", 6000_00))}})

		return addendaPath + "/" + answer.AssertInertia("Record").Prop[string]("id")
	}
	addendum := add()
	a.writePaper(a.owner, addendum, "<p>More posts</p>", 0)
	a.step(a.owner, addendum, "", nil).AssertProp("signing.state", "waiting")
	a.assertWorth(contract, today, 5000_00)
	a.open(a.owner, contract).AssertSee("contracts.banner.waiting")
	// What it says is about the contract as it is, so nothing else changes that meanwhile.
	for _, name := range []string{"adjust", "renew"} {
		a.open(a.owner, contract+"/asks/"+name).AssertNotFound()
	}
	a.open(a.owner, addendaPath+"/new?contract="+idIn(contract)).AssertNotFound()
	a.open(a.owner, addendum+"/edit").AssertNotFound()
	a.form(a.owner, http.MethodDelete, addendum, nil)
	signed := a.upload(a.owner, files.Tray, a.member("owner"), "addendum.pdf", "%PDF-1.7 addendum")
	a.step(a.owner, addendum, "/signatures", map[string]any{"people": []int{0, 1}, "file": signed})
	a.assertWorth(contract, today, 6000_00)
	if got := namesOf(a.open(a.owner, contract+"?tab=files").Prop[files.Folder]("files")); !slices.Equal(got, []string{"addendum.pdf"}) {
		t.Errorf("the contract has the files %q", got)
	}
	event := a.signing(a.owner, addendum).Now.People[1].Event
	a.step(a.owner, addendum, "/voids", map[string]any{"event": event, "why": "Wrong page"})
	a.assertWorth(contract, today, 5000_00)

	// Somebody refuses after another person signed: it is over, and another one takes its place.
	a.step(a.owner, addendum, "/refusals", map[string]any{"people": []int{1}, "why": "Too much"})
	a.assertSigning(addendum, "refused", 1, "wait", "void", "file")
	another := add()
	if another == addendum {
		t.Fatal("it is the same addendum")
	}
	a.assertSigning(addendum, "refused", 1, "file")
	a.form(a.owner, http.MethodDelete, addendum, nil)
	a.open(a.owner, addendum).AssertOK()
	a.assertWorth(contract, today, 5000_00)
}

func (a *agencyTeam) lastDay(contract string) string {
	a.t.Helper()
	start := ""
	for _, field := range a.open(a.owner, contract+"/edit").Prop[[]sdk.Field]("fields") {
		if field.Name == "start" && len(field.Value) > 0 {
			start = field.Value[0]
		}
	}
	if start == "" { // The page of a signed contract does not say it.
		start = sdk.AddMonths(time.Now().UTC().Format(time.DateOnly)[:8]+"01", -3, 0)
	}

	return sdk.DealEnd(start, 12)
}

// An agency keeps what people signed for as long as it says, and then only an owner lets go of one.
func TestForHowLongAnAgencyKeepsAContract(t *testing.T) {
	disk := tests.NewDisk(t)
	a := newContractTeam(t, disk.Env())
	keep := func(years string) {
		t.Helper()
		sent := url.Values{"place": {"start"}, "numbers": {"words"}, "everyPage": {"1"}, "justified": {"1"}, "footer": {""}, "removeLogo": {"0"}, "keep": {years}}
		a.owner.From(a.url(papersPath)).Upload(a.url(papersPath), sent)
	}
	old, client := a.agreed("Old", url.Values{"start": {"2018-01-01"}})
	a.step(a.owner, old, "", nil)
	signed := a.upload(a.owner, files.Tray, a.member("owner"), "signed.pdf", "%PDF-1.7 signed")
	a.step(a.owner, old, "/signatures", map[string]any{"people": []int{0, 1}, "file": signed})
	a.scan()
	today := time.Now().UTC().Format(time.DateOnly)
	newer := a.newContract(client, "Newer", url.Values{"start": {sdk.AddMonths(today, -24, 0)}})
	a.resolve(a.owner, newer, "sign", url.Values{"names": {"Ana"}, "signed_on": {sdk.AddMonths(today, -24, 0)}})
	remove := func(browser *laraveltest.Client, contract string) {
		t.Helper()
		a.form(browser, http.MethodDelete, contract, url.Values{"code": {a.open(a.owner, contract).Prop[string]("record.code")}})
	}

	remove(a.owner, old) // Always is what every agency starts with.
	a.open(a.owner, old).AssertProp("record.stays", true)
	keep("10")
	remove(a.owner, old)
	a.open(a.owner, old).AssertProp("record.stays", true)
	keep("7")
	a.open(a.owner, papersPath).AssertProp("look.keep", 10)
	keep("5")
	a.allow("Team member", "core.parties.read", "contracts.read", "contracts.values", "contracts.write", "contracts.delete")
	bia := a.limited("bia", "all")
	a.open(bia, old).AssertProp("record.stays", true)
	remove(bia, old)
	a.open(a.owner, old).AssertPropMissing("record.stays")
	a.open(a.owner, newer).AssertProp("record.stays", true)
	remove(a.owner, newer)
	a.open(a.owner, newer).AssertOK()
	remove(a.owner, old)
	a.open(a.owner, old).AssertNotFound()
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.audit_logs WHERE action LIKE '%deleted%' AND entity_id = '`+idIn(old)+`'`); n == 0 {
		t.Error("the audit trail does not say who deleted it")
	}
}

func TestARuleForSignaturesThatStopped(t *testing.T) {
	a := newContractTeam(t)
	// The rules run on days with work, so the last day is the first one of them: today is already over for them on a weekend.
	last := workday(t, 0)
	after := last.AddDate(0, 0, 1)
	for after.Weekday() == time.Saturday || after.Weekday() == time.Sunday {
		after = after.AddDate(0, 0, 1)
	}
	contract, _ := a.agreed("Blog", nil)
	short, _ := a.agreed("Short", nil)
	a.step(a.owner, contract, "", nil)
	a.step(a.owner, short, "", map[string]any{"until": last.Format(time.DateOnly)})
	if one := a.rule(ruleWaiting); !one.Enabled || one.Settings.Days != 7 || one.Settings.Repeat != automations.Weekly {
		t.Errorf("the rule is %+v", one)
	}
	a.agenda(last)
	got := a.ruled(a.owner)
	if slices.ContainsFunc(got, func(one string) bool { return strings.HasPrefix(one, "waiting") }) {
		t.Errorf("got %q", got)
	}
	a.agenda(after)
	if got := a.ruled(a.owner); !slices.Contains(got, "waiting 1: Short") {
		t.Errorf("got %q", got)
	}
	a.agenda(workday(t, 12))
	if got := a.ruled(a.owner); !slices.ContainsFunc(got, func(one string) bool { return strings.HasPrefix(one, "waiting 2: ") }) {
		t.Errorf("got %q", got)
	}
	a.open(a.owner, contractsPath+"/overview").AssertSee("contracts.overview.wait_waiting")
}

// gov.br is of the module for Brazil, and what somebody recorded with it keeps its name when the module is off.
func TestAPlaceOfACountryToSign(t *testing.T) {
	a := newContractTeam(t)
	contract, _ := a.agreed("Blog", nil)
	a.step(a.owner, contract, "", nil)
	places := func() (all []string) {
		for _, one := range a.signing(a.owner, contract).Places {
			all = append(all, one.Value)
		}

		return all
	}
	if got := places(); !slices.Equal(got, []string{"paper", "service", "other"}) {
		t.Errorf("the places are %q", got)
	}
	activation(a.owner, a.domain, "brazil", true)
	if got := places(); !slices.Contains(got, "govbr") {
		t.Errorf("the places are %q", got)
	}
	a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{0}, "place": "govbr"}).AssertProp("status", "Signature recorded.")
	activation(a.owner, a.domain, "brazil", false)
	if got := a.signing(a.owner, contract).Now.People[0].Place; got != "brazil.sign.govbr" {
		t.Errorf("the place is %q", got)
	}
	a.refused(a.step(a.owner, contract, "/signatures", map[string]any{"people": []int{1}, "place": "govbr"}), "place", "")
}
