package feature_test

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/catalog"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	contractTemplatesPath = contractsPath + "-templates"
	papersPath            = settingsPath + "/papers"
)

const someText = `<h2>Services</h2><p><span data-field="agency.legal_name"></span> and <span data-field="client.name"></span>, at <span data-field="client.address"></span>.</p>` +
	`<p data-clause="1">Payment</p><p data-clause="2">The client pays <span data-field="values.monthly"></span>, until <span data-field="contract.end"></span>.</p><div data-field="services.table"></div>`

func (a *agencyTeam) paper(browser *laraveltest.Client, contract string) modules.PaperPage {
	a.t.Helper()

	return a.open(browser, contract+"?tab=text").AssertInertia("Record").AssertProp("record.tab", "text").Prop[modules.PaperPage]("text")
}

func (a *agencyTeam) writePaper(browser *laraveltest.Client, contract, text string, seen any) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(browser, contract+"?tab=text", http.MethodPut, contract+"/paper", map[string]any{"text": text, "seen": seen})
}

func valueOf(page modules.PaperPage, name string) string {
	at := slices.IndexFunc(page.Fields, func(field sdk.PaperField) bool { return field.Name == name })
	switch {
	case at < 0:
		return "there is no such field"
	case page.Fields[at].Unused != "":
		return "unused: " + page.Fields[at].Unused
	}

	return page.Fields[at].Value
}

func (a *agencyTeam) assertPaper(contract string, want map[string]string) {
	a.t.Helper()
	page := a.paper(a.owner, contract)
	for name, value := range want {
		if got := valueOf(page, name); got != value {
			a.t.Errorf("%s is %q, and not %q", name, got, value)
		}
	}
}

func TestTheTextOfAContract(t *testing.T) {
	a := newContractTeam(t)
	company := a.newCompany("Aurora Media Ltd", map[string]any{"name": "Aurora"})
	a.settle(a.owner, http.MethodPost, company+"/signers", signerOf("Ana Prado", map[string]any{"position": "Partner"}))
	client := a.newClient(a.owner, "Boreal")
	contract := a.newContract(client, "Social media 2027", nil)

	page := a.paper(a.owner, contract)
	if page.Body != "" || page.Revision != 0 || !page.Edits || page.State != "contracts.state.draft" || page.Clause != "Clause {number}" {
		t.Errorf("a new contract has %+v", page)
	}
	// What the browser sends is cleaned, and a wrong field is only text.
	a.writePaper(a.owner, contract, someText+`<script>alert(1)</script><p onclick="x()" style="color:red">Last <span data-field="../x">y</span></p>`, 0).
		AssertProp("status", "The text was saved.").AssertProp("text.body", someText+"<p>Last y</p>").AssertProp("text.revision", 1)
	a.assertPaper(contract, map[string]string{
		"agency.legal_name": "Aurora Media Ltd", "agency.signer": "Ana Prado", "client.name": "Boreal", "client.address": "", "values.monthly": "R$ 5,000.00", "values.once": "R$ 2,500.00",
		"values.total": "R$ 62,500.00", "values.total_words": "unused: contracts.paper.without_words", "contract.length": "12 months", "values.fine": "unused: contracts.paper.without_it",
		"services.pieces": "unused: contracts.paper.without_it",
	})

	// Two people do not undo each other, unless one insists. Each text stays, and the same one again is no change.
	if errors := a.writePaper(a.owner, contract, "<p>Mine</p>", 0).Prop[map[string]string]("errors"); errors["conflict"] != "Someone else saved this text meanwhile." {
		t.Errorf("got %v", errors)
	}
	a.writePaper(a.owner, contract, "<p>Mine</p>", nil).AssertProp("text.revision", 2)
	a.writePaper(a.owner, contract, "<p>Mine</p>", 2).AssertProp("text.revision", 2)
	versions := a.open(a.owner, contract+"/paper/versions").AssertOK().Body
	if strings.Count(versions, `"revision"`) != 2 || !strings.Contains(versions, "Last y") {
		t.Errorf("the versions are %s", versions)
	}
	a.open(a.owner, contract+"?tab=activity").AssertProp("record.panels.0.entries.0.label", "contracts.activity.text")
	a.writePaper(a.owner, contract, strings.Repeat("a", sdk.MaxPaper+1), 2).AssertProp("errors.text", "This text is too long.")

	// Without a last day there is no total, and the text says why.
	open := a.newContract(client, "Open", url.Values{"lasts": {"open"}, "end": {""}})
	a.assertPaper(open, map[string]string{"contract.end": "unused: contracts.paper.without_end", "values.total": "unused: contracts.paper.without_end"})

	file := a.open(a.owner, contract+"/paper/pdf").AssertOK()
	if !strings.HasPrefix(file.Body, "%PDF") || !strings.Contains(file.Header.Get("Content-Disposition"), "CTR-") {
		t.Errorf("the PDF is %.40q, as %s", file.Body, file.Header.Get("Content-Disposition"))
	}

	// A copy has the text too, and it goes away with its contract.
	copied := contractsPath + "/" + a.sendContract(a.owner, http.MethodPost, contract+"/copy", contractOf(client, "Copy", nil)).Prop[string]("id")
	if got := a.paper(a.owner, copied); got.Body != "<p>Mine</p>" || got.Revision != 1 {
		t.Errorf("the copy says %+v", got.Text)
	}
	a.form(a.owner, http.MethodDelete, copied, url.Values{"code": {a.open(a.owner, copied).Prop[string]("record.code")}})
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.paper_versions WHERE record_id = '`+idIn(copied)+`'`); n != 0 {
		t.Errorf("%d texts of a contract that is no more", n)
	}
}

func TestWhoSignsAContract(t *testing.T) {
	a := newContractTeam(t)
	a.signs(map[string]any{"agency": true})
	company := a.newCompany("Aurora Ltd", nil)
	a.settle(a.owner, http.MethodPost, company+"/signers", signerOf("Ana Prado", map[string]any{"position": "Partner"}))
	a.settle(a.owner, http.MethodPost, company+"/signers", signerOf("Rui Teles", map[string]any{"signs": false}))
	client := a.newClient(a.owner, "Boreal")
	contact := a.newContact(a.owner, client, "Joana")
	contract := a.newContract(client, "Social media 2027", nil)

	page := a.paper(a.owner, contract)
	if len(page.Signers.Agency) != 1 || page.Signers.Agency[0].Name != "Ana Prado" || len(page.Signers.Client) != 1 || page.Signers.Client[0].Contact != idIn(contact) || len(page.Signers.Colleagues) != 2 {
		t.Fatalf("the usual ones are %+v", page.Signers)
	}
	send := func(browser *laraveltest.Client, signers ...papers.Signer) *webtest.Response {
		return a.sendFrom(browser, contract+"?tab=text", http.MethodPut, contract+"/paper/signers", map[string]any{"signers": signers})
	}
	joana := papers.Signer{Side: papers.Client, Contact: idIn(contact), Name: "Joana", Job: "Director", Email: "joana@example.com", Document: "123"}
	rui := papers.Signer{Side: papers.Agency, Signer: page.Signers.Colleagues[1].ID}
	send(a.owner, rui, joana, papers.Signer{Side: papers.Witness, Name: "Lia"}).AssertProp("status", "Who signs was saved.")
	a.assertPaper(contract, map[string]string{"agency.signer": "Rui Teles", "client.signer": "Joana", "client.signer_position": "Director", "client.signer_document": "123"})
	a.open(a.owner, contract+"?tab=activity").AssertProp("record.panels.0.entries.0.label", "contracts.activity.signers")

	// The next contract of the client already knows them, but not the witness, who is only of this one.
	next := a.paper(a.owner, a.newContract(client, "Next", nil))
	if len(next.Signers.Client) != 1 || next.Signers.Client[0].Document != "123" || next.Signers.Client[0].Job != "Director" || len(next.Signers.Witness) != 0 {
		t.Errorf("the next contract has %+v", next.Signers)
	}

	for name, wrong := range map[string]struct {
		field  string
		signer papers.Signer
	}{
		"nobody":              {"client.0.name", papers.Signer{Side: papers.Client, Name: " "}},
		"a wrong e-mail":      {"client.0.email", papers.Signer{Side: papers.Client, Name: "Joana", Email: "joana"}},
		"another contact":     {"signers", papers.Signer{Side: papers.Client, Name: "Joana", Contact: sdk.NewID()}},
		"someone of no side":  {"signers", papers.Signer{Side: papers.Agency, Signer: sdk.NewID()}},
		"a very long witness": {"witness.0.name", papers.Signer{Side: papers.Witness, Name: strings.Repeat("a", 200)}},
	} {
		if errors := send(a.owner, wrong.signer).Prop[map[string]string]("errors"); errors[wrong.field] == "" {
			t.Errorf("%s: %v", name, errors)
		}
	}
	if errors := send(a.owner, papers.Signer{Side: papers.Witness, Name: "A"}, papers.Signer{Side: papers.Witness, Name: "B"}, papers.Signer{Side: papers.Witness, Name: "C"}).Prop[map[string]string]("errors"); errors["signers"] == "" {
		t.Error("a contract has three witnesses")
	}
}

func TestWhatATextMissesGoesToTheClient(t *testing.T) {
	a := newContractTeam(t)
	a.allowMembers("core.parties.read", "contracts.read", "contracts.values", "contracts.write")
	client := a.newClient(a.owner, "Boreal")
	contract := a.newContract(client, "Social media 2027", nil)
	save := func(browser *laraveltest.Client, body map[string]any) *webtest.Response {
		return a.sendFrom(browser, contract+"?tab=text", http.MethodPut, contract+"/paper/party", body)
	}
	save(a.owner, map[string]any{"legalName": "Boreal Ltd", "document": "99", "address": map[string]any{"street": "Main", "number": "5", "city": "Lisbon"}}).AssertProp("status", "Saved.")
	a.assertPaper(contract, map[string]string{"client.name": "Boreal Ltd", "client.document": "99", "client.address": "Main 5, Lisbon"})
	a.open(a.owner, client).AssertProp("client.legalName", "Boreal Ltd")
	if errors := save(a.owner, map[string]any{"email": "x"}).Prop[map[string]string]("errors"); errors["email"] == "" {
		t.Errorf("got %v", errors)
	}
	// Who writes contracts but not clients reads what is missing, and writes it nowhere.
	bia := a.limited("bia", "all")
	if page := a.paper(bia, contract); page.Client.Edits || page.Client.Document != "" || valueOf(page, "client.document") != "99" {
		t.Errorf("a member has %+v", page.Client)
	}
	save(bia, map[string]any{"document": "1"}).AssertNotFound()
}

func TestAContractForWhoIsNotAClientYet(t *testing.T) {
	a := newContractTeam(t)
	lead := func(more url.Values) url.Values {
		fields := contractOf("/x/new", "Site", url.Values{"client": {"new"}, "lead_name": {"Maré Studio"}, "lead_email": {"mare@example.com"}})
		for name, value := range more {
			fields[name] = value
		}

		return fields
	}
	for field, value := range map[string]string{"lead_name": " ", "lead_email": "mare"} {
		if errors := a.sendContract(a.owner, http.MethodPost, contractsPath, lead(url.Values{field: {value}})).Prop[map[string]string]("errors"); errors[field] == "" {
			t.Errorf("%s: %v", field, errors)
		}
	}
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.party_roles WHERE role_type = 'lead'`); n != 0 {
		t.Errorf("a form that was refused left %d leads", n)
	}
	contract := contractsPath + "/" + a.sendContract(a.owner, http.MethodPost, contractsPath, lead(nil)).AssertInertia("Record").Prop[string]("id")
	a.assertPaper(contract, map[string]string{"client.name": "Maré Studio", "client.email": "mare@example.com"})
	if page := a.paper(a.owner, contract); !page.Client.Lead || !page.Client.Edits {
		t.Errorf("the client is %+v", page.Client)
	}
	a.sendFrom(a.owner, contract+"?tab=text", http.MethodPut, contract+"/paper/party", map[string]any{"document": "77"})
	a.assertPaper(contract, map[string]string{"client.document": "77"})

	// They are nowhere among the clients, and the list of contracts says what they are.
	a.assertList(a.owner, "")
	a.open(a.owner, searchPath+"?q=Mar%C3%A9").AssertDontSee(clientsPath + "/")
	a.open(a.owner, contractsPath).AssertSee("core.leads.lead")
	leadID := a.paper(a.owner, contract).Client.ID
	a.open(a.owner, clientsPath+"/"+leadID).AssertNotFound()

	// Another contract may be about them, and the last one takes them away.
	second := contractsPath + "/" + a.sendContract(a.owner, http.MethodPost, contractsPath, contractOf("/x/"+leadID, "Second", nil)).AssertInertia("Record").Prop[string]("id")
	left := func() int {
		return countSeen(t, a.domain, `SELECT count(*) FROM core.parties WHERE display_name = 'Maré Studio'`)
	}
	a.form(a.owner, http.MethodDelete, contract, url.Values{"code": {a.open(a.owner, contract).Prop[string]("record.code")}})
	if n := left(); n != 1 {
		t.Fatalf("%d leads after the first contract", n)
	}
	a.sendContract(a.owner, http.MethodPut, second, contractOf(a.newClient(a.owner, "Boreal"), "Second", url.Values{"revision": {"1"}})).AssertProp("status", "The contract was saved.")
	if n := left(); n != 0 {
		t.Errorf("%d leads after the last contract", n)
	}
}

func (a *agencyTeam) contractTemplates() []sdk.Template {
	a.t.Helper()

	return a.open(a.owner, contractTemplatesPath).AssertInertia("Templates").Prop[[]sdk.Template]("list")
}

func TestTheTemplatesOfContracts(t *testing.T) {
	a := newContractTeam(t)
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, map[string]any{"includes": "Texts"})
	service := a.open(a.owner, servicesPath).Prop[[]catalog.Item]("services")[0].ID
	form := a.open(a.owner, contractTemplatesPath+"/contracts/new").AssertInertia("Template")
	if paper := form.Prop[[]sdk.Field]("fields")[3].Paper; paper == nil || len(paper.Fields) < 30 || slices.ContainsFunc(paper.Fields, func(field sdk.PaperField) bool { return field.Value != "" || field.Unused != "" }) {
		t.Errorf("the editor of a template has %+v", paper)
	}
	kind := form.Prop[[]sdk.Field]("fields")[1].Options[1].Value
	create := func(name string) *webtest.Response {
		return a.form(a.owner, http.MethodPost, contractTemplatesPath+"/contracts", url.Values{"name": {name}, "type": {kind}, "services": {service}, "text": {someText}})
	}
	create("Monthly").AssertProp("status", "The template “Monthly” was saved. What exists did not change.")
	create(" monthly ").AssertProp("errors.name", "There is already a template with this name.")
	template := a.contractTemplates()[0]

	// The form of a new contract takes what the template has, with the price of today.
	a.saveServiceTo(a.owner, http.MethodPut, servicesPath+"/"+service, map[string]any{"prices": []sdk.Money{{AmountMinor: 2222_00, Currency: "USD"}}})
	fields := a.open(a.owner, contractsPath+"/new?template="+template.ID).Prop[[]sdk.Field]("fields")
	deal := fields[slices.IndexFunc(fields, func(field sdk.Field) bool { return field.Name == "deal" })].Value[0]
	if !strings.Contains(deal, "222200") || !strings.Contains(deal, "SEO") {
		t.Errorf("the deal is %s", deal)
	}
	client := a.newClient(a.owner, "Boreal")
	contract := a.newContract(client, "SEO 2027", url.Values{"template": {template.ID}, "type": {kind}})
	if got := a.paper(a.owner, contract); got.Body != someText {
		t.Errorf("the text is %s", got.Body)
	}
	if details := a.contractTemplates()[0].Details; details[len(details)-1].Values["count"] != float64(1) {
		t.Errorf("the template says %+v", details)
	}

	// A contract becomes a template, and either one changes without the other.
	a.writePaper(a.owner, contract, "<p>Other</p>", 1)
	a.form(a.owner, http.MethodPost, contract+"/actions/template_keep", url.Values{"name": {"Kept"}}).AssertProp("status", "Template saved. It is in Settings, Contract templates.")
	a.open(a.owner, contract+"/paper/models").AssertSee(`Kept`).AssertSee("Other")
	a.form(a.owner, http.MethodDelete, contractTemplatesPath+"/contracts/"+template.ID, nil)
	a.owner.From(a.url(contractTemplatesPath)).Post(a.url(contractTemplatesPath+"/contracts/"+a.contractTemplates()[0].ID+"/copy"), nil)
	names := []string{}
	for _, one := range a.contractTemplates() {
		names = append(names, one.Name)
	}
	if want := []string{"Copy of Kept", "Kept"}; !slices.Equal(names, want) {
		t.Errorf("the templates are %q", names)
	}
	if got := a.paper(a.owner, contract); got.Body != "<p>Other</p>" {
		t.Errorf("the contract says %s", got.Body)
	}
	if errors := a.sendContract(a.owner, http.MethodPost, contractsPath, contractOf(client, "Gone", url.Values{"template": {template.ID}})).Prop[map[string]string]("errors"); errors["template"] == "" {
		t.Errorf("got %v", errors)
	}

	// Only who has the permission opens them.
	bia := a.limited("bia", "all")
	a.open(bia, contractTemplatesPath).AssertNotFound()
	a.open(bia, contractTemplatesPath+"/contracts/new").AssertNotFound()
}

func TestThePaperOfTheDocuments(t *testing.T) {
	a := newContractTeam(t)
	save := func(browser *laraveltest.Client, fields url.Values, files ...webtest.File) *webtest.Response {
		sent := url.Values{"place": {"center"}, "numbers": {"plain"}, "everyPage": {"1"}, "justified": {"0"}, "footer": {"aurora.example"}, "removeLogo": {"0"}}
		for name, value := range fields {
			sent[name] = value
		}

		return browser.From(a.url(papersPath)).Upload(a.url(papersPath), sent, files...)
	}
	a.open(a.owner, papersPath).AssertInertia("SettingsPapers").AssertProp("look.place", "start").AssertProp("look.logo", "")
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewNRGBA(image.Rect(0, 0, 2400, 400))); err != nil {
		t.Fatal(err)
	}
	page := save(a.owner, nil, webtest.File{Field: "file", Name: "logo.png", Content: file.Bytes()}).AssertProp("status", "The paper of the documents was saved.").
		AssertProp("look.place", "center").AssertProp("look.numbers", "plain").AssertProp("look.everyPage", true).AssertProp("look.justified", false).AssertProp("look.footer", "aurora.example")
	logo := page.Prop[string]("look.logo")
	drawn, err := png.Decode(strings.NewReader(a.open(a.owner, logo).AssertOK().Body))
	if err != nil || drawn.Bounds().Dx() != papers.LogoWidth || drawn.Bounds().Dy() != 200 {
		t.Errorf("the logo is %v: %v", drawn, err)
	}
	save(a.owner, url.Values{"footer": {strings.Repeat("a", papers.MaxFooter+1)}}).AssertProp("errors.footer", "Write up to 160 characters.")
	save(a.owner, url.Values{"numbers": {"roman"}}).AssertProp("errors.place", "Choose one of the options.")
	save(a.owner, nil).AssertProp("look.logo", logo) // Without a file it stays.

	client := a.newClient(a.owner, "Boreal")
	contract := a.newContract(client, "Social media 2027", nil)
	a.writePaper(a.owner, contract, someText, 0)
	if got := a.paper(a.owner, contract).Look; got.Logo != logo || got.Place != "center" {
		t.Errorf("the contract has %+v", got)
	}
	a.open(a.owner, contract+"/paper/pdf").AssertOK()
	save(a.owner, url.Values{"removeLogo": {"1"}}).AssertProp("look.logo", "")
	a.open(a.owner, logo).AssertNotFound()

	bia := a.limited("bia", "all")
	a.open(bia, papersPath).AssertForbidden()
	save(bia, nil).AssertForbidden()
}

// With the module Brazil, the documents have their names, and an amount has its words.
func TestTheTextOfAContractInBrazil(t *testing.T) {
	a := newContractTeam(t)
	activation(a.owner, a.domain, "brazil", true)
	a.run(`UPDATE core.tenants SET default_locale = 'pt-BR', country_code = 'BR' WHERE id = $1`, a.tenant())
	client := a.newClient(a.owner, "Boreal")
	contract := a.newContract(client, "Redes", nil)
	page := a.paper(a.owner, contract)
	if got := valueOf(page, "values.monthly_words"); got != "cinco mil reais" {
		t.Errorf("the words are %q", got)
	}
	if got := valueOf(page, "values.monthly"); got != "R$ 5.000,00" {
		t.Errorf("the amount is %q", got)
	}
	at := slices.IndexFunc(page.Fields, func(field sdk.PaperField) bool { return field.Name == "client.document" })
	if page.Clause != "Cláusula {number}ª" || page.Fields[at].Of != "brazil.format.cnpj" {
		t.Errorf("the text has %q and %+v", page.Clause, page.Fields[at])
	}
	lead := contractOf("/x/new", "Site", url.Values{"client": {"new"}, "lead_name": {"Maré"}, "lead_email": {"mare@example.com"}, "lead_document": {"11.222.333/0001-82"}})
	if errors := a.sendContract(a.owner, http.MethodPost, contractsPath, lead).Prop[map[string]string]("errors"); errors["lead_document"] == "" {
		t.Errorf("got %v", errors)
	}
	lead.Set("lead_document", "11222333000181")
	made := contractsPath + "/" + a.sendContract(a.owner, http.MethodPost, contractsPath, lead).AssertInertia("Record").Prop[string]("id")
	a.assertPaper(made, map[string]string{"client.document": "11.222.333/0001-81"})
}
