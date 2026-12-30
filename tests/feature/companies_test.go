package feature_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/companies"
)

const companiesPath = settingsPath + "/companies"

func companyOf(legalName string, more map[string]any) map[string]any {
	body := map[string]any{"name": "", "legalName": legalName, "country": "", "document": "", "records": []any{}, "email": "", "phone": "",
		"postalCode": "", "street": "", "number": "", "extra": "", "district": "", "city": "", "region": ""}
	for name, value := range more {
		body[name] = value
	}

	return body
}

func signerOf(name string, more map[string]any) map[string]any {
	body := map[string]any{"member": "", "name": name, "position": "", "email": "", "signs": true, "until": "", "document": "", "identityCard": "",
		"identityIssuer": "", "nationality": "", "maritalStatus": "", "profession": "", "address": ""}
	for name, value := range more {
		body[name] = value
	}

	return body
}

func (a *agencyTeam) settle(browser *laraveltest.Client, method, path string, body map[string]any) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(browser, companiesPath, method, path, body)
}

// newCompany returns the address of the company.
func (a *agencyTeam) newCompany(legalName string, more map[string]any) string {
	a.t.Helper()

	return companiesPath + "/" + a.settle(a.owner, http.MethodPost, companiesPath, companyOf(legalName, more)).
		AssertInertia("SettingsCompany").Prop[companies.Company]("company").ID
}

func TestTheFirstCompanyIsTheWholePage(t *testing.T) {
	a := newTeam(t)
	a.open(a.owner, companiesPath).AssertInertia("SettingsCompany").AssertProp("company", nil).AssertProp("listed", false).
		AssertPropCount("uses", 0).AssertPropCount("packs", 0)
	a.settle(a.owner, http.MethodPost, companiesPath, companyOf(" ", nil)).AssertProp("errors.legalName", "Write the legal name.")
	a.settle(a.owner, http.MethodPost, companiesPath, companyOf("Aurora Ltd", map[string]any{"email": "nobody"})).AssertPropMissing("company.id")

	first := a.newCompany("  Aurora Ltd ", map[string]any{
		"document": " VAT 1-2 ", "country": "PT", "records": []any{map[string]any{"name": " City ", "number": "9"}, map[string]any{"name": " ", "number": ""}},
	})
	page := a.open(a.owner, companiesPath).AssertProp("listed", false).AssertProp("company.default", true).
		AssertProp("company.name", "Aurora Ltd").AssertProp("company.document", "VAT 1-2")
	if got := page.Prop[companies.Company]("company"); !slices.Equal(got.Records, []companies.Record{{Name: "City", Number: "9"}}) {
		t.Errorf("the registrations are %v", got.Records)
	}
	a.settle(a.owner, http.MethodPut, first, companyOf("Aurora Ltd", map[string]any{"records": []any{map[string]any{"name": "City", "number": ""}}})).
		AssertProp("errors", map[string]any{"records.0": "Fill in the name and the number."})
	a.settle(a.owner, http.MethodPut, first, companyOf("Aurora Media Ltd", map[string]any{"name": "Aurora", "document": "VAT 1-2", "country": "PT"})).
		AssertProp("status", "The company was saved.").AssertProp("company.legalName", "Aurora Media Ltd")
	// The history has the names of the fields, and never what somebody wrote.
	if got := auditDiff(t, a.domain, "core.companies.changed"); got != `{"fields": ["legal_name", "name", "records"]}` {
		t.Errorf("the history has %s", got)
	}
	a.settle(a.owner, http.MethodPut, first, companyOf("Aurora Media Ltd", map[string]any{"name": "Aurora", "document": "VAT 1-2", "country": "PT"}))
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.audit_logs WHERE action = 'core.companies.changed'`); n != 1 {
		t.Errorf("saving the same again made %d entries", n)
	}
}

func TestTheListOfCompanies(t *testing.T) {
	a := newTeam(t)
	first := a.newCompany("Aurora Ltd", map[string]any{"document": "12-3"})
	a.open(a.owner, companiesPath+"/new").AssertProp("listed", true).AssertProp("start.name", "")
	a.settle(a.owner, http.MethodPost, companiesPath, companyOf("Other Ltd", map[string]any{"document": "123"})).
		AssertProp("errors.document", "Another company already has this number. See the archived ones too.")
	second := a.newCompany("Boreal Ltd", nil)
	a.open(a.owner, second).AssertProp("listed", true).AssertProp("company.default", false)

	list := func() string {
		var lines []string
		for _, one := range a.open(a.owner, companiesPath).AssertInertia("SettingsCompanies").Prop[[]struct {
			Name     string `json:"name"`
			Default  bool   `json:"default"`
			Archived bool   `json:"archived"`
		}]("companies") {
			lines = append(lines, fmt.Sprintf("%s %t %t", one.Name, one.Default, one.Archived))
		}

		return strings.Join(lines, ", ")
	}
	assert := func(want string) {
		t.Helper()
		if got := list(); got != want {
			t.Errorf("the list is %q, want %q", got, want)
		}
	}
	assert("Aurora Ltd true false, Boreal Ltd false false")
	// The default one stays in use.
	a.settle(a.owner, http.MethodPost, first+"/archive", nil).AssertProp("errors.form", "To archive this company, make another one the default first.")
	a.settle(a.owner, http.MethodPost, second+"/default", nil).AssertProp("status", "The default company changed.")
	assert("Boreal Ltd true false, Aurora Ltd false false")
	a.settle(a.owner, http.MethodPost, first+"/archive", nil).AssertProp("status", "The company was archived.")
	assert("Boreal Ltd true false, Aurora Ltd false true")
	a.settle(a.owner, http.MethodPost, first+"/default", nil).AssertProp("errors.form", "Bring the company back before making it the default.")
	a.settle(a.owner, http.MethodDelete, first+"/archive", nil).AssertProp("status", "The company is back in the choices.")
	assert("Boreal Ltd true false, Aurora Ltd false false")
	for _, action := range []string{"created", "default", "archived", "restored"} {
		assertAudited(t, a.domain, "core.companies."+action)
	}
}

// Two people who create the first company at the same time leave one default.
func TestThereIsAlwaysOneDefaultCompany(t *testing.T) {
	a := newTeam(t)
	var wait sync.WaitGroup
	for i := range 4 {
		wait.Go(func() {
			a.settle(a.owner, http.MethodPost, companiesPath, companyOf(fmt.Sprintf("Company %d", i), nil))
		})
	}
	wait.Wait()
	for query, want := range map[string]int{
		`SELECT count(*) FROM core.companies`:                  4,
		`SELECT count(*) FROM core.companies WHERE is_default`: 1,
	} {
		if n := countRows(t, a.domain, query); n != want {
			t.Errorf("%s: %d, want %d", query, n, want)
		}
	}
}

func TestWhoSignsForACompany(t *testing.T) {
	a := newTeam(t)
	a.join("bia", "Team member")
	path := a.newCompany("Aurora Ltd", nil)
	a.open(a.owner, path).AssertProp("uses.5", map[string]any{"name": "signer", "value": "", "signer": "", "optional": false}).AssertPropCount("team", 2)
	bia := a.member("bia")
	const secret = "PERSONAL-77"
	page := a.settle(a.owner, http.MethodPost, path+"/signers", signerOf("Bia Lima", map[string]any{"member": bia, "document": secret, "position": "Partner"})).
		AssertProp("status", "The representative was saved.")
	signer := page.Prop[companies.Company]("company").Signers[0]
	if signer.Name != "Bia Lima" || signer.Member != bia || signer.Gone || signer.Expired {
		t.Errorf("the signer is %+v", signer)
	}
	address := path + "/signers/" + signer.ID
	a.settle(a.owner, http.MethodPost, path+"/signers", signerOf("Bia again", map[string]any{"member": bia})).
		AssertProp("errors.member", "This person is already a representative of the company.")
	a.settle(a.owner, http.MethodPost, path+"/signers", signerOf("", nil)).AssertProp("status", nil)
	a.settle(a.owner, http.MethodPut, address, signerOf("Bia Lima", map[string]any{"member": bia, "until": "soon"})).AssertProp("errors.until", "Choose a date.")

	// Whose time is over does not come in a new contract.
	a.settle(a.owner, http.MethodPut, address, signerOf("Bia Lima", map[string]any{"member": bia, "document": secret, "until": "2020-01-31"})).
		AssertProp("company.signers.0.expired", true).AssertPropCount("uses", 6)
	a.settle(a.owner, http.MethodPut, address, signerOf("Bia Lima", map[string]any{"member": bia, "document": secret})).AssertPropCount("uses", 12)

	// Somebody who loses the access stays, and says so, until the agency changes it.
	asSystem(t, a.domain, `UPDATE core.memberships SET status = 'suspended' WHERE id = $1`, bia)
	a.open(a.owner, path).AssertProp("company.signers.0.gone", true).AssertPropCount("team", 1)
	a.settle(a.owner, http.MethodPut, address, signerOf("Bia Souza", map[string]any{"member": bia, "document": secret})).
		AssertProp("company.signers.0.name", "Bia Souza").AssertProp("company.signers.0.gone", true)
	a.settle(a.owner, http.MethodPost, path+"/signers", signerOf("Bia", map[string]any{"member": "0190a000-0000-7000-8000-000000000001"})).
		AssertProp("errors.member", "This person has no access now. Choose another one.")

	// Nothing of a person is in the trail, which nobody can erase, and removing them leaves nothing behind.
	if n := countSeen(t, a.domain, `SELECT count(*) FROM core.audit_logs WHERE diff_redacted::text ~ 'PERSONAL|Bia'`); n != 0 {
		t.Errorf("%d entries of the trail have personal data", n)
	}
	a.settle(a.owner, http.MethodDelete, address, nil).AssertProp("status", "The representative was removed.").AssertPropCount("company.signers", 0)
	a.settle(a.owner, http.MethodDelete, address, nil).AssertNotFound()
	for _, action := range []string{"added", "changed", "removed"} {
		assertAudited(t, a.domain, "core.companies.signer_"+action)
	}
}

func TestOnlyWhoManagesTheAgencyReachesItsCompanies(t *testing.T) {
	a, b := newTeam(t), newTeam(t)
	path := a.newCompany("Aurora Ltd", nil)
	signer := path + "/signers/" + a.settle(a.owner, http.MethodPost, path+"/signers", signerOf("Lia", nil)).Prop[companies.Company]("company").Signers[0].ID
	other := b.newCompany("Boreal Ltd", nil)
	admin := a.joinAndSignIn("bia", "Administrator")
	for _, one := range []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodPut, path, companyOf("Mine", nil)},
		{http.MethodPost, path + "/default", nil},
		{http.MethodPost, path + "/archive", nil},
		{http.MethodDelete, path + "/archive", nil},
		{http.MethodPost, path + "/signers", signerOf("Me", nil)},
		{http.MethodPut, signer, signerOf("Me", nil)},
		{http.MethodDelete, signer, nil},
	} {
		a.settle(admin, one.method, one.path, one.body).AssertForbidden()
		b.settle(b.owner, one.method, one.path, one.body).AssertNotFound()
	}
	a.open(admin, companiesPath).AssertForbidden()
	a.open(admin, path).AssertForbidden()
	a.settle(admin, http.MethodPost, companiesPath, companyOf("Mine", nil)).AssertForbidden()
	b.open(b.owner, path).AssertNotFound()
	// A signer goes only through its own company.
	b.settle(b.owner, http.MethodDelete, other+strings.TrimPrefix(signer, path), nil).AssertNotFound()
	a.open(a.owner, companiesPath+"/nothing").AssertNotFound()
	a.open(a.owner, path).AssertProp("company.legalName", "Aurora Ltd").AssertPropCount("company.signers", 1)
}

func TestTheNumbersOfACompanyInBrazil(t *testing.T) {
	a, _ := newBrazil(t)
	// Written before the module, which then stops nothing until somebody touches it.
	path := a.newCompany("Aurora Ltda", map[string]any{"country": "BR", "document": "11.222.333/0001-82"})
	signer := path + "/signers/" + a.settle(a.owner, http.MethodPost, path+"/signers", signerOf("Lia", nil)).Prop[companies.Company]("company").Signers[0].ID
	activation(a.owner, a.domain, "brazil", true)
	a.open(a.owner, path).AssertProp("packs.0.identityCard", "brazil.identity.rg")
	a.settle(a.owner, http.MethodPut, path, companyOf("Aurora Mídia Ltda", map[string]any{"country": "BR", "document": "11.222.333/0001-82"})).
		AssertProp("company.legalName", "Aurora Mídia Ltda")
	a.settle(a.owner, http.MethodPut, path, companyOf("Aurora", map[string]any{"country": "BR", "document": "11222333000183", "postalCode": "80"})).
		AssertProp("errors.document", "This CNPJ does not check. See whether some character was changed.").
		AssertProp("errors.postalCode", "A CEP has 8 digits.")
	a.settle(a.owner, http.MethodPut, path, companyOf("Aurora", map[string]any{"country": "BR", "document": "12abc34501de35", "postalCode": "80000000"})).
		AssertProp("company.document", "12.ABC.345/01DE-35").AssertProp("company.postalCode", "80000-000")

	a.settle(a.owner, http.MethodPut, signer, signerOf("Lia", map[string]any{"document": "52998224726"})).
		AssertProp("errors.document", "This CPF does not check. See whether some digit was changed.")
	page := a.settle(a.owner, http.MethodPut, signer, signerOf("Lia", map[string]any{"document": "52998224725", "identityCard": "1.234", "identityIssuer": "SSP/SC"})).
		AssertProp("company.signers.0.document", "529.982.247-25")
	if uses := page.Prop[[]companies.Use]("uses"); !slices.ContainsFunc(uses, func(use companies.Use) bool {
		return use.Name == "identity_card" && use.Value == "1.234 SSP/SC" && use.Optional
	}) {
		t.Errorf("a contract uses %+v", uses)
	}
	// Who manages the agency looks a company up, also without changing clients.
	if got := a.lookUp(a.owner, "cnpj", "11.222.333/0001-81"); got.Result != "found" {
		t.Errorf("the company is %+v", got)
	}
}
