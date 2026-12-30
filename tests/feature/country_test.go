package feature_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	lookupsPath = "/app/lookups"
	brazilPath  = "/app/settings/country/brazil"
	company     = `{"updatedAt":"2026-12-02T10:00:00.000Z","taxId":"11222333000181","tradeName":"PADARIA AURORA",
		"status":{"code":"ACTIVE"},"company":{"legalName":"PADARIA AURORA LTDA","members":[{"person":{"name":"SOMEBODY"}}]},
		"address":{"street":"RUA DAS FLORES","number":"80","details":null,"district":"CENTRO","city":"CURITIBA","state":"PR","postalCode":"80000000"},
		"phones":[{"number":"+554130000099"}],"emails":[{"address":"office@example.com"}]}`
)

// outside plays the service that answers about numbers, and remembers what left.
type outside struct {
	mu      sync.Mutex
	answers map[string]string // By the last part of the address.
	down    bool
	asked   []*http.Request
}

func (o *outside) RoundTrip(r *http.Request) (*http.Response, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.asked = append(o.asked, r)
	if o.down {
		return nil, errors.New("no route to host")
	}
	body, known := o.answers[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]]
	status := http.StatusOK
	if !known {
		status = http.StatusNotFound
	}

	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func newBrazil(t *testing.T) (*agencyTeam, *outside) {
	t.Helper()
	service := &outside{answers: map[string]string{
		"11222333000181": company,
		"80000000":       `{"code":"80000000","status":"ACTIVE","street":"Rua das Flores","details":"até 200","district":"Centro","city":"Curitiba","state":"PR"}`,
	}}
	options := bootstrap.Options()
	build := options.Services
	options.Services = func(env *config.Env, app *laravel.App) any {
		all := build(env, app).(*services.Services)
		all.Lookups.Transport = service

		return all
	}

	return newTeamOn(t, tests.NewFrom(t, options, tests.Shared(t))), service
}

func brazilian(kind, name, document string, more ...string) url.Values {
	sent := url.Values{"kind": {kind}, "name": {name}, "country": {"BR"}, "document": {document}}
	for i := 0; i < len(more); i += 2 {
		sent.Set(more[i], more[i+1])
	}

	return sent
}

type looked struct {
	Result string      `json:"result"`
	Found  sdk.Finding `json:"found"`
}

func (a *agencyTeam) lookUp(browser *laraveltest.Client, kind, number string) (answer looked) {
	a.t.Helper()

	res := a.json(browser, lookupsPath, map[string]string{"country": "BR", "kind": kind, "number": number}).AssertOK()
	if err := json.Unmarshal([]byte(res.Body), &answer); err != nil {
		a.t.Fatal(err)
	}

	return answer
}

// Without the module, the Core knows nothing of Brazil.
func TestBrazilStartsOff(t *testing.T) {
	a, service := newBrazil(t)
	a.post(a.owner, clientsPath, brazilian("organization", "Old", "11.222.333/0001-82", "postalCode", "8")).
		AssertInertia("Client").AssertProp("client.document", "11.222.333/0001-82").AssertProp("papers", nil)
	a.open(a.owner, clientsPath+"/new").AssertPropCount("packs", 0)
	a.open(a.owner, brazilPath).AssertNotFound()
	a.open(a.owner, fieldsPath+"?of=core.contact").AssertPropCount("locals", 0)
	a.json(a.owner, lookupsPath, map[string]string{"country": "BR", "kind": "cnpj", "number": "11222333000181"}).AssertNotFound()
	if len(service.asked) > 0 {
		t.Errorf("a module that is off asked %v", service.asked[0].URL)
	}
	a.open(a.owner, modulesPath).AssertProp("modules.1.id", "brazil").AssertProp("modules.1.enabled", false)

	activation(a.owner, a.domain, "brazil", true).AssertProp("status", "Brazil is on. The form of clients already checks CPF and CNPJ, and the national holidays are in the calendar.").
		AssertProp("modules.1.settings", brazilPath)
	// The agency never said its country, and this is the only one that it uses.
	a.open(a.owner, clientsPath+"/new").AssertProp("start.country", "BR").AssertProp("packs.0.code", "BR")
	a.open(a.owner, brazilPath).AssertInertia("SettingsCountry").AssertProp("total", 1).AssertProp("wrong.0.name", "Old").
		AssertProp("on", []any{"cnpj", "cep", "indices"})
	activation(a.owner, a.domain, "brazil", false).AssertProp("status", "Brazil is off. Its data is kept.")
	a.open(a.owner, brazilPath).AssertNotFound()
}

func TestDocumentsOfClientsHaveToCheck(t *testing.T) {
	a, _ := newBrazil(t)
	old := clientsPath + "/" + a.post(a.owner, clientsPath, brazilian("organization", "Old", "11.222.333/0001-82")).Prop[string]("client.id")
	activation(a.owner, a.domain, "brazil", true)

	a.owner.From(a.url(clientsPath+"/new")).Post(a.url(clientsPath), brazilian("organization", "New", "33.444.555/0001-18", "postalCode", "80000")).
		AssertProp("errors.document", "This CNPJ does not check. See whether some character was changed.").
		AssertProp("errors.postalCode", "A CEP has 8 digits.")
	// What is right is written as the country does, and the number of another country is any text.
	a.post(a.owner, clientsPath, brazilian("organization", "Letters", "12abc34501de35", "postalCode", "80000000")).
		AssertProp("client.document", "12.ABC.345/01DE-35").AssertProp("client.address.postalCode", "80000-000").
		AssertProp("papers", map[string]any{"label": "brazil.format.cnpj"})
	a.post(a.owner, clientsPath, brazilian("person", "Lia", "52998224725")).AssertProp("client.document", "529.982.247-25").
		AssertProp("papers.label", "brazil.format.cpf")
	a.owner.From(a.url(clientsPath+"/new")).Post(a.url(clientsPath), brazilian("person", "Lia", "12abc34501de35")).
		AssertProp("errors.document", "This CPF does not check. See whether some digit was changed.")
	a.post(a.owner, clientsPath, brazilian("organization", "Hudson", "00-0000000", "country", "US")).
		AssertProp("client.document", "00-0000000").AssertProp("papers", nil)

	// One that was already wrong stops nothing, until somebody touches it.
	a.open(a.owner, old).AssertProp("papers.notice", "brazil.format.cnpj_notice")
	a.put(a.owner, old, brazilian("organization", "Older", "11222333000182")).AssertProp("client.name", "Older").
		AssertProp("client.document", "11222333000182")
	a.owner.From(a.url(old+"/edit")).Put(a.url(old), brazilian("organization", "Older", "11222333000183")).
		AssertProp("errors.document", "This CNPJ does not check. See whether some character was changed.")
	a.put(a.owner, old, brazilian("organization", "Older", "11222333000181")).AssertProp("client.document", "11.222.333/0001-81").
		AssertProp("papers", map[string]any{"label": "brazil.format.cnpj"})
	a.open(a.owner, brazilPath).AssertProp("total", 0)
}

func TestLookingUpANumber(t *testing.T) {
	a, service := newBrazil(t)
	activation(a.owner, a.domain, "brazil", true)

	got := a.lookUp(a.owner, "cnpj", "11.222.333/0001-81")
	want := sdk.Finding{
		Name: "Padaria Aurora", LegalName: "PADARIA AURORA LTDA", Email: "office@example.com", Phone: "(41) 3000-0099", PostalCode: "80000-000",
		Street: "Rua das Flores", Number: "80", District: "Centro", City: "Curitiba", Region: "PR", Status: "brazil.status.active", Day: "2026-12-02",
	}
	if got.Result != "found" || got.Found != want {
		t.Errorf("the company is %+v", got)
	}
	if got := a.lookUp(a.owner, "cep", "80000-000"); got.Result != "found" || got.Found.Street != "Rua das Flores" || got.Found.Extra != "" {
		t.Errorf("the address is %+v", got)
	}
	if got := a.lookUp(a.owner, "cnpj", "12ABC34501DE35"); got.Result != "missing" {
		t.Errorf("a company that the service does not know is %+v", got)
	}
	service.down = true
	if got := a.lookUp(a.owner, "cnpj", "11222333000181"); got.Result != "down" || got.Found != (sdk.Finding{}) {
		t.Errorf("without the service, the answer is %+v", got)
	}

	// Only the number leaves: nothing says who asks.
	left := []string{}
	for _, request := range service.asked {
		left = append(left, request.Method+" "+request.URL.String())
		for name, value := range request.Header {
			if !slices.Contains([]string{"Accept", "User-Agent"}, name) || strings.Contains(value[0], a.domain) {
				t.Errorf("the request also had %s: %v", name, value)
			}
		}
	}
	if len(left) != 4 || left[0] != "GET https://api.cnpja.com/v2/establishments/11222333000181" || left[1] != "GET https://api.cnpja.com/v2/postal-codes/80000000" {
		t.Errorf("what left is %v", left)
	}

	ask := func(browser *laraveltest.Client, kind, number string) int {
		return a.json(browser, lookupsPath, map[string]string{"country": "BR", "kind": kind, "number": number}).Status
	}
	reader := a.limited("reader", "all")
	a.owner.From(a.url(rolesPath)).Put(a.url(rolesPath+"/"+a.role("Team member")), url.Values{"name": {"Team member"}, "dataScope": {"all"}, "permissions[]": {"core.parties.read"}}).
		AssertPropMissing("errors.form")
	a.put(a.owner, brazilPath, url.Values{"on[]": {"cep"}}).AssertProp("on", []any{"cep"}).AssertProp("status", "Settings saved.")
	a.open(a.owner, clientsPath+"/new").AssertProp("packs.0.lookups", []any{"cep"})
	for name, one := range map[string]struct{ got, want int }{
		"a CPF":                         {ask(a.owner, "cpf", "52998224725"), http.StatusNotFound},
		"what the agency turned off":    {ask(a.owner, "cnpj", "11222333000181"), http.StatusNotFound},
		"a number that does not check":  {ask(a.owner, "cep", "8000"), http.StatusUnprocessableEntity},
		"who may not change the client": {ask(reader, "cep", "80000000"), http.StatusForbidden},
	} {
		if one.got != one.want {
			t.Errorf("%s answered %d, want %d", name, one.got, one.want)
		}
	}
	if len(service.asked) != 4 {
		t.Errorf("%d requests left, want 4", len(service.asked))
	}
	// The choice stays while the module is off.
	activation(a.owner, a.domain, "brazil", false)
	activation(a.owner, a.domain, "brazil", true)
	a.open(a.owner, brazilPath).AssertProp("on", []any{"cep"})
}

func TestCustomFieldsOfACountry(t *testing.T) {
	a, _ := newBrazil(t)
	kind := custom.Kind("brazil.cnpj")
	field := custom.Field{Key: "core.client", Name: "Payer", Kind: kind, Options: []custom.Option{}, Default: []string{}, Width: 6}
	a.saveField(http.MethodPost, fieldsPath, field).AssertProp("errors.kind", "Choose one of the options.")
	activation(a.owner, a.domain, "brazil", true)
	a.open(a.owner, fieldsPath+"?of=core.client").AssertProp("locals.0", map[string]any{"kind": "brazil.cnpj", "group": "brazil.module.name"})
	field.Kind = "brazil.nothing"
	a.saveField(http.MethodPost, fieldsPath, field).AssertProp("errors.kind", "Choose one of the options.")
	payer := a.newField("core.client", "Payer", kind, func(f *custom.Field) { f.InList = true })

	a.customer(a.owner, "Wrong", map[string][]string{payer.Input(): {"11222333000182"}}).
		AssertSee("This CNPJ does not check.")
	id := a.customer(a.owner, "Right", map[string][]string{payer.Input(): {"11222333000181"}}).Prop[string]("client.id")
	a.open(a.owner, clientsPath+"/"+id).AssertSee("11.222.333/0001-81")
	for query, want := range map[string]string{"222.333": "Right", "222333": "Right", "999": ""} {
		found := a.list(a.owner, "?"+url.Values{payer.Input(): {query}}.Encode())
		if strings.Join(found, ",") != want {
			t.Errorf("the search for %q found %v", query, found)
		}
	}

	// While the module is off, it is a text, and the field may still change its name.
	activation(a.owner, a.domain, "brazil", false)
	a.open(a.owner, clientsPath+"/"+id).AssertSee("11.222.333/0001-81")
	changed := payer.Field
	changed.Name = "Who pays"
	a.saveField(http.MethodPut, fieldsPath+"/"+payer.ID, changed).AssertProp("status", "The field was saved.")
	a.customer(a.owner, "Text", map[string][]string{payer.Input(): {"anything"}}).AssertProp("client.name", "Text")
}

func (a *agencyTeam) clientID(name string) string {
	a.t.Helper()
	for _, row := range a.open(a.owner, clientsPath).Prop[[]taskRow]("list.rows") {
		if row.Title == name {
			return row.ID
		}
	}
	a.t.Fatalf("there is no client %q", name)

	return ""
}

func TestImportingClientsOfBrazil(t *testing.T) {
	a, _ := newBrazil(t)
	activation(a.owner, a.domain, "brazil", true)
	row := func(name, country, document, code string) importRow {
		values := sdk.Values{"name": {name}, "document": {document}}
		if country != "" {
			values["country"] = []string{country}
		}
		if code != "" {
			values["postal_code"] = []string{code}
		}

		return importRow{Values: values}
	}
	bad, _ := a.bring(a.owner, clientsPath, nil, row("Right", "BR", "11222333000181", ""), row("Wrong", "BR", "11222333000182", "8000"))
	if len(bad.Errors) != 2 || bad.Errors[0].Row != 1 || bad.Errors[0].Message != "The number does not check. See whether some character was changed." {
		t.Errorf("the wrong numbers answered %+v", bad)
	}
	// A spreadsheet loses the zeros that a number starts with, and does not say who is a person.
	got, _ := a.bring(a.owner, clientsPath, nil, row("Company", "BR", "191", ""), row("Person", "BR", "52998224725", "1310100"), row("Abroad", "US", "12-3", "1"))
	if len(got.Errors) != 1 || got.Errors[0].Row != 0 {
		t.Errorf("a number without most of its digits answered %+v", got)
	}
	got, _ = a.bring(a.owner, clientsPath, nil, row("Person", "BR", "52998224725", "1310100"), row("Abroad", "US", "12-3", "1"))
	assertCounts(t, got, "core.client. 2")
	person := a.clientID("Person")
	a.open(a.owner, clientsPath+"/"+person).AssertProp("client.kind", "person").AssertProp("client.document", "529.982.247-25").
		AssertProp("client.address.postalCode", "01310-100")
	a.open(a.owner, clientsPath+"/"+a.clientID("Abroad")).AssertProp("client.document", "12-3").AssertProp("client.kind", "organization")
}
