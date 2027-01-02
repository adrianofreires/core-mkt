package feature_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/gateways"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
	"github.com/adrianofreires/core-mkt/tests"
)

const (
	paymentsPath = "/app/settings/payments"
	asaasKey     = "$aact_hmlg_000invented"
)

// asaas stands for the service: it keeps what the Core asked, and a test pays there.
type asaas struct {
	t        *testing.T
	store    *gateways.Store
	key      string
	document string
	status   int // What it answers to everything, or zero.
	payments map[string]map[string]any
	order    []string
	payers   int
	reached  map[string]any // How to reach a client, for the refund of a boleto.
	hooks    map[string]map[string]any
	refusing bool                      // It has no balance to give back.
	keyless  bool                      // The account has no Pix key.
	stuck    bool                      // It gives back, and its answer gets lost.
	allowed  map[string]map[string]any // The authorizations of the automatic Pix (EM-155).
	young    bool                      // The account may not have them.
	says     map[string]string         // What the bank of the client says about a payment, by its ID.
	gone     []string                  // The customers that nobody needs anymore.
	asked    []string
	events   int
}

func (s *asaas) RoundTrip(r *http.Request) (*http.Response, error) {
	say := func(status int, body any) (*http.Response, error) {
		raw, _ := json.Marshal(body)

		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
	}
	if r.URL.Host != "api-sandbox.asaas.com" {
		s.t.Errorf("a test key reached %s", r.URL.Host)
	}
	s.asked = append(s.asked, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/v3"))
	if s.status != 0 {
		return say(s.status, nil)
	}
	if r.Header.Get("access_token") != s.key {
		return say(http.StatusUnauthorized, nil)
	}
	sent := map[string]any{}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&sent)
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/v3"), "/"), "/")
	what := r.Method + " " + parts[0]
	if len(parts) > 1 {
		what = r.Method + " of " + parts[0]
	}
	switch what {
	case "GET myAccount", "GET of myAccount":
		return say(http.StatusOK, map[string]any{"companyName": "Aurora Ltda", "cpfCnpj": s.document})
	case "POST of pix", "GET of pix", "DELETE of pix":
		if parts[1] == "automatic" {
			return s.automatic(r, parts, sent, say)
		}
		keys := 1
		if s.keyless {
			keys = 0
		}

		return say(http.StatusOK, map[string]any{"totalCount": keys})
	case "DELETE of customers":
		s.gone = append(s.gone, parts[1])

		return say(http.StatusOK, nil)
	case "GET payments":
		found := []map[string]any{}
		for _, id := range slices.Backward(s.order) {
			one, q := s.payments[id], r.URL.Query()
			if (q.Get("customer") == "" || one["customer"] == q.Get("customer")) && (q.Get("externalReference") == "" || one["externalReference"] == q.Get("externalReference")) {
				found = append(found, one)
			}
		}

		return say(http.StatusOK, map[string]any{"data": found})
	case "PUT of customers":
		s.reached = sent

		return say(http.StatusOK, sent)
	case "POST customers":
		s.payers++

		return say(http.StatusOK, map[string]any{"id": fmt.Sprintf("cus_%d", s.payers)})
	case "POST webhooks":
		id := sdk.NewID()
		s.hooks[id] = sent

		return say(http.StatusOK, map[string]any{"id": id})
	case "GET of webhooks", "DELETE of webhooks":
		hook := s.hooks[parts[1]]
		if hook == nil {
			return say(http.StatusNotFound, nil)
		}
		if r.Method == http.MethodDelete {
			delete(s.hooks, parts[1])
		}

		return say(http.StatusOK, hook)
	case "POST payments":
		if sent["dueDate"].(string) < inDays(-1) {
			return say(http.StatusBadRequest, nil)
		}
		if by, ok := sent["pixAutomaticAuthorizationId"]; ok && s.allowed[by.(string)]["status"] != "ACTIVE" {
			return say(http.StatusBadRequest, nil)
		}
		id := "pay_" + sdk.NewID()
		sent["id"], sent["status"], sent["netValue"], sent["invoiceUrl"] = id, "PENDING", sent["value"], "https://pays.example/"+id
		s.payments[id], s.order = sent, append(s.order, id)

		return say(http.StatusOK, sent)
	}
	one := s.payments[parts[1]]
	if one == nil {
		return say(http.StatusNotFound, nil)
	}
	switch {
	case r.Method == http.MethodDelete:
		if one["status"] != "PENDING" && one["status"] != "OVERDUE" {
			s.t.Errorf("the Core deletes a charge that is %v", one["status"])
		}
		one["deleted"] = true
	case parts[len(parts)-1] == "refund":
		return s.refunds(one, sent, parts, say)
	case len(parts) == 3 && parts[2] == "pixQrCode":
		return say(http.StatusOK, map[string]any{"payload": "pix-of-" + parts[1], "encodedImage": base64.StdEncoding.EncodeToString([]byte("png"))})
	case len(parts) == 3:
		return say(http.StatusOK, map[string]any{"identificationField": "0001"})
	}

	return say(http.StatusOK, one)
}

// refunds gives money back at once, except that of a boleto, which waits for the client.
func (s *asaas) refunds(one, sent map[string]any, parts []string, say func(int, any) (*http.Response, error)) (*http.Response, error) {
	if s.refusing {
		return say(http.StatusBadRequest, nil)
	}
	if parts[2] == "bankSlip" {
		return say(http.StatusOK, map[string]any{"requestUrl": "https://pays.example/back"})
	}
	s.givesBack(one, sent["value"].(float64))
	if s.stuck {
		return say(http.StatusBadGateway, nil)
	}

	return say(http.StatusOK, one)
}

// givesBack is what somebody does on the website of the service, or what the Core asks for.
func (s *asaas) givesBack(one map[string]any, amount float64) {
	done, _ := one["refunds"].([]any)
	one["refunds"] = append(done, map[string]any{"status": "DONE", "value": amount})
	total := 0.0
	for _, each := range one["refunds"].([]any) {
		total += each.(map[string]any)["value"].(float64)
	}
	if total >= one["value"].(float64) {
		one["status"] = "REFUNDED"
	}
}

// last is the charge that came last.
func (s *asaas) last() map[string]any {
	s.t.Helper()
	if len(s.order) == 0 {
		s.t.Fatal("nobody charged anything")
	}

	return s.payments[s.order[len(s.order)-1]]
}

// pays is what a client does in their bank. The fee is always 1.99.
func (s *asaas) pays(one map[string]any, status, kind string, value float64) {
	day := inDays(0)
	one["status"], one["billingType"], one["value"], one["netValue"], one["clientPaymentDate"], one["paymentDate"], one["creditDate"] =
		status, kind, value, json.Number(fmt.Sprintf("%.2f", value-1.99)), day, day, day
}

// newAsaas is an agency with a company, an account of Asaas, and the module of the finances.
func newAsaas(t *testing.T, with ...laraveltest.Option) (a *agencyTeam, service *asaas, account string) {
	t.Helper()
	service = &asaas{t: t, key: asaasKey, document: "11222333000181", payments: map[string]map[string]any{}, hooks: map[string]map[string]any{}, allowed: map[string]map[string]any{}, says: map[string]string{}}
	options := bootstrap.Options()
	build := options.Services
	var all *services.Services
	options.Services = func(env *config.Env, app *laravel.App) any {
		all = build(env, app).(*services.Services)
		all.Gateways.Transport = service

		return all
	}
	a = newTeamOn(t, tests.NewFrom(t, options, tests.Shared(t), append([]laraveltest.Option{portalIn("on")}, with...)...))
	a.charges("BRL", "USD")
	activation(a.owner, a.domain, "finance", true)
	service.store = all.GatewayStore(a.app(), "https://core.example")
	a.newCompany("Aurora Ltda", nil)
	account = a.newAccount("Asaas", "0 BRL")

	return a, service, account
}

func (a *agencyTeam) connects(account string, ways ...string) *webtest.Response {
	a.t.Helper()

	return a.sendFrom(a.owner, paymentsPath, http.MethodPost, paymentsPath+"/asaas", map[string]any{"place": idIn(account), "ways": ways, "secrets": map[string]any{"key": asaasKey}})
}

func (a *agencyTeam) gateways() gateways.Desk {
	a.t.Helper()

	return a.open(a.owner, paymentsPath).AssertInertia("SettingsPayments").Prop[gateways.Desk]("desk")
}

// works is what the worker does in some hours from now.
func (s *asaas) works(a *agencyTeam, hours int) {
	a.t.Helper()
	if err := s.store.Agency(a.t.Context(), a.tenant(), time.Now().Add(time.Duration(hours)*time.Hour)); err != nil {
		a.t.Errorf("the worker: %v", err)
	}
}

// warns sends what the service says about a charge, with the secret that it has.
func (s *asaas) warns(a *agencyTeam, one map[string]any, token string) int {
	a.t.Helper()
	s.events++
	path := ""
	for _, hook := range s.hooks {
		at, _ := url.Parse(hook["url"].(string))
		path = at.Path
		if token == "" {
			token = hook["authToken"].(string)
		}
	}
	about := map[string]any{"id": fmt.Sprintf("evt_%d", s.events), "payment": one}
	if _, ok := one["contractId"]; ok {
		about = map[string]any{"id": about["id"], "authorization": one}
	}
	body, _ := json.Marshal(about)
	request := httptest.NewRequest(http.MethodPost, a.url(path), strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("asaas-access-token", token)

	return a.client.NewBrowser().Do(request).Status
}

func (a *agencyTeam) choosesWay(browser *laraveltest.Client, way string) *webtest.Response {
	a.t.Helper()

	return a.json(browser, paylinks.Path+"/pay", map[string]any{"way": way})
}

func (a *agencyTeam) offered(browser *laraveltest.Client) gateways.Offer {
	a.t.Helper()

	return a.open(browser, paylinks.Path).AssertInertia("GuestInvoice").Prop[gateways.Offer]("offer")
}

// billsBy creates an invoice and opens its page as the client.
func (a *agencyTeam) billsBy(client, account, title, amount string, more url.Values) (string, *laraveltest.Client) {
	a.t.Helper()
	invoice := a.newInvoice(a.owner, billed(client, account, title, amount, more))
	link, _ := a.copiesPay(invoice)

	return invoice, a.payer(link)
}

func (a *agencyTeam) withDocument(name string) string {
	a.t.Helper()
	client := a.newClient(a.owner, name)
	a.numbers(client, "11.222.333/0001-81")

	return client
}

// numbers writes the number of a client.
func (a *agencyTeam) numbers(client, number string) {
	a.t.Helper()
	a.run(`INSERT INTO core.legal_identifiers (id, tenant_id, party_id, country_code, kind, value, is_primary) VALUES ($1, $2, $3, 'BR', 'tax_id', $4, TRUE)`, sdk.NewID(), a.tenant(), idIn(client), number)
}

func TestConnectingAsaas(t *testing.T) {
	a, service, account := newAsaas(t)
	try := func(key string) *webtest.Response {
		return a.sendFrom(a.owner, paymentsPath, http.MethodPost, paymentsPath+"/asaas/key", map[string]any{"secrets": map[string]any{"key": key}})
	}
	for _, key := range []string{"", "wrong", "with space", strings.Repeat("a", 501)} {
		a.refuses(try(key), "key", "did not accept this key")
	}
	service.status = http.StatusBadGateway
	a.refuses(try(asaasKey), "key", "did not answer")
	service.status = 0
	try(asaasKey).AssertPropCount("errors", 0).AssertProp("found.name", "Aurora Ltda").AssertProp("found.test", true)
	if len(a.gateways().Connected) > 0 {
		t.Error("trying a key keeps it")
	}
	a.refuses(a.connects(account), "ways", "at least one")
	a.refuses(a.connects(a.newAccount("Wise", "0 USD"), "pix"), "place", "currency")

	// Whoever decides where the money goes says again who they are.
	asSystem(t, a.domain, forgetIdentity)
	a.connects(account, "pix").AssertProp("errors.identity", "Confirm that it is you to go on")
	a.owner.From(a.url(paymentsPath)).Post(a.url(identityPath), url.Values{"code": {tests.RecoveryCode(t, a.domain, a.email("owner"))}}).AssertPropMissing("errors.code")

	service.keyless = true
	a.refuses(a.connects(account, "boleto", "pix"), "ways", "no Pix key yet")
	service.keyless = false
	page := a.connects(account, "boleto", "pix", "card").AssertPropCount("errors", 0)
	desk := a.gateways()
	if len(desk.Connected) != 1 || !slices.Equal(desk.Connected[0].Ways, []string{"pix", "boleto", "card"}) || !desk.Connected[0].Test || desk.Connected[0].Document != "11222333000181" {
		t.Fatalf("got %+v", desk.Connected)
	}
	if strings.Contains(page.Body, asaasKey) || strings.Contains(a.open(a.owner, paymentsPath).Body, asaasKey) {
		t.Error("the page shows the key")
	}
	a.refuses(a.connects(a.newAccount("Another", "0 BRL"), "pix"), "place", "already has an account")

	// The server of a test has no https, so the service cannot warn it, and the page says so until it does.
	if desk.Connected[0].Problem != "silent" {
		t.Errorf("got %q", desk.Connected[0].Problem)
	}
	service.works(a, 2)
	if got := a.gateways().Connected[0].Problem; got != "" || len(service.hooks) != 1 {
		t.Errorf("got %q, and %d warnings", got, len(service.hooks))
	}
	for _, hook := range service.hooks {
		if !strings.HasPrefix(hook["url"].(string), "https://") || !strings.HasSuffix(hook["url"].(string), "/webhooks/in/asaas/"+desk.Connected[0].ID) || len(hook["authToken"].(string)) != 64 {
			t.Errorf("got %v", hook["url"])
		}
		hook["interrupted"] = true // It stopped after many mistakes, and the worker asks again.
	}
	service.works(a, 4)
	if len(service.hooks) != 1 || a.gateways().Connected[0].Problem != "" {
		t.Errorf("got %v", service.hooks)
	}
	for _, hook := range service.hooks {
		if hook["interrupted"] != false {
			t.Error("the service still does not warn")
		}
	}

	// A key that stops working, and another one of the same account, or not.
	service.key = "$aact_hmlg_second"
	service.works(a, 6)
	if got := a.gateways().Connected[0].Problem; got != "key" {
		t.Errorf("got %q", got)
	}
	one := paymentsPath + "/" + desk.Connected[0].ID
	renew := func() *webtest.Response {
		return a.sendFrom(a.owner, paymentsPath, http.MethodPut, one+"/key", map[string]any{"secrets": map[string]any{"key": service.key}})
	}
	service.document = "99"
	a.refuses(renew(), "key", "another account")
	service.document = "11222333000181"
	renew().AssertPropCount("errors", 0)
	if got := a.gateways().Connected[0].Problem; got != "" {
		t.Errorf("got %q", got)
	}

	// Nobody could check it for hours, so the page does not say that it works, until the service answers. A bad gateway is no answer.
	a.run(`UPDATE core.gateways SET answered_at = NOW() - INTERVAL '4 hours' WHERE tenant_id = $1`, a.tenant())
	if got := a.gateways().Connected[0].Problem; got != "quiet" {
		t.Errorf("got %q", got)
	}
	service.status = http.StatusBadGateway
	if err := service.store.Agency(t.Context(), a.tenant(), time.Now().Add(8*time.Hour)); err == nil || a.gateways().Connected[0].Problem != "quiet" {
		t.Errorf("got %v, and %q", err, a.gateways().Connected[0].Problem)
	}
	service.status = 0
	service.works(a, 10)
	if got := a.gateways().Connected[0].Problem; got != "" {
		t.Errorf("got %q", got)
	}

	// Nobody else reaches it.
	a.allow("Team member", "core.parties.read", "finance.read", "finance.write")
	a.open(a.limited("bia", "all"), paymentsPath).AssertForbidden()

	a.sendFrom(a.owner, paymentsPath, http.MethodDelete, one, nil).AssertPropCount("errors", 0)
	service.works(a, 0)
	var left int
	if err := a.admin().QueryRow(`SELECT COUNT(*) FROM core.tenant_secrets WHERE tenant_id = $1 AND namespace = 'core.gateway'`, a.tenant()).Scan(&left); err != nil || left != 0 || len(service.hooks) != 0 {
		t.Errorf("the key stays: %d, %v, %d warnings", left, err, len(service.hooks))
	}
}

// No installation has APP_URL, and a service only warns an address with https.
func TestAnInstallationHearsTheService(t *testing.T) {
	a, service, account := newAsaas(t, laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_DEBUG": "false", "APP_URL": ""}))
	a.connects(account, "pix").AssertPropCount("errors", 0)
	if got := a.gateways().Connected[0].Problem; got != "" || len(service.hooks) != 1 {
		t.Errorf("got %q, and %d warnings", got, len(service.hooks))
	}
	for _, hook := range service.hooks {
		if got := hook["url"].(string); !strings.HasPrefix(got, "https://"+a.domain+"/webhooks/in/asaas/") {
			t.Errorf("got %s", got)
		}
	}
}

func TestAnInvoiceBecomesPaidOnItsOwn(t *testing.T) {
	a, service, account := newAsaas(t)
	itau := a.newAccount("Itaú", "0 BRL")
	sol := a.withDocument("Padaria Sol")
	a.connects(account, "pix", "boleto").AssertPropCount("errors", 0)
	service.works(a, 2)

	invoice, browser := a.billsBy(sol, itau, "Site", "1000", url.Values{"due_on": {monthBack(-1, 20)}, "discount": {"10"}, "withheld": {"1.5"}})
	if got := a.offered(browser); !slices.Equal(got.Ways, []string{"pix", "boleto"}) || !got.Test || got.Coming || len(service.order) > 0 {
		t.Errorf("got %+v, and %d charges", got, len(service.order))
	}
	due := a.paysAt(browser).Pay
	a.choosesWay(browser, "card").AssertNotFound()
	res := a.choosesWay(browser, "pix").AssertOK()
	one := service.last()
	discount := one["discount"].(map[string]any)["value"].(float64)
	if !strings.Contains(res.Body, "pix-of-"+one["id"].(string)) || one["value"] != 985.0 || int64(one["value"].(float64)*100-discount*100) != due || one["billingType"] != "UNDEFINED" {
		t.Errorf("got %s, %v, and the page asks for %d", res.Body, one, due)
	}
	// The same charge serves both ways, and the page after it.
	a.choosesWay(browser, "boleto").AssertOK()
	a.choosesWay(browser, "pix").AssertOK()
	if len(service.order) != 1 || service.payers != 1 {
		t.Errorf("there are %d charges and %d clients", len(service.order), service.payers)
	}

	service.pays(one, "RECEIVED", "PIX", float64(due)/100)
	if got := service.warns(a, one, strings.Repeat("0", 64)); got != http.StatusUnauthorized {
		t.Errorf("anybody warns: %d", got)
	}
	if got := service.warns(a, map[string]any{"id": "pay_other", "externalReference": "another system"}, ""); got != http.StatusOK {
		t.Errorf("got %d", got)
	}
	for range 2 {
		if got := service.warns(a, one, ""); got != http.StatusOK {
			t.Fatalf("got %d", got)
		}
		service.works(a, 0)
	}
	page := a.paysAt(browser)
	if page.State != sdk.PayPaid || page.Pay != 0 || len(page.Receipts) != 1 || page.Receipts[0].Amount != 900_00 {
		t.Errorf("got %+v", page)
	}
	a.assertBalances(fmt.Sprintf("Asaas %d BRL, Itaú 0 BRL", due-1_99))
	a.choosesWay(browser, "pix").AssertNotFound()
	if !strings.Contains(a.open(a.owner, invoice+"?tab=activity").Body, "finance.activity.received_alone") {
		t.Error("the history does not say how it was paid")
	}
	if len(a.gateways().Checks) > 0 {
		t.Error("a payment that fits waits for somebody")
	}
}

func TestPaymentsOfMoreThanOneKind(t *testing.T) {
	a, service, account := newAsaas(t)
	sol := a.withDocument("Padaria Sol")
	a.connects(account, "pix", "boleto").AssertPropCount("errors", 0)
	service.works(a, 2)
	pay := func(one map[string]any, status, kind string, value float64) {
		service.pays(one, status, kind, value)
		service.warns(a, one, "")
		service.works(a, 0)
	}

	// Late, with the fine in the amount, because the service takes no day that is over.
	_, browser := a.billsBy(sol, account, "Late", "1000", url.Values{"fine": {"2"}, "interest": {"1"}})
	due := a.paysAt(browser).Pay
	a.choosesWay(browser, "boleto").AssertOK().AssertSee("0001")
	one := service.last()
	if one["value"].(float64) != float64(due)/100 || one["dueDate"] != inDays(0) || one["fine"].(map[string]any)["value"] != 0.0 {
		t.Errorf("got %v, and the page asks for %d", one, due)
	}
	// The bank says that somebody paid, and the money comes later.
	pay(one, "CONFIRMED", "BOLETO", float64(due)/100)
	if got, page := a.offered(browser), a.paysAt(browser); page.State != sdk.PayComing || page.Pay != 0 || len(got.Ways) > 0 {
		t.Errorf("got %+v, %+v", got, page)
	}
	a.assertBalances("Asaas 0 BRL")
	a.choosesWay(browser, "pix").AssertNotFound()
	pay(one, "RECEIVED", "BOLETO", float64(due)/100)
	if page := a.paysAt(browser); page.State != sdk.PayPaid {
		t.Errorf("got %+v", page)
	}
	a.assertBalances(fmt.Sprintf("Asaas %d BRL", due-1_99))

	// Somebody paid it in another way, so the charge goes away.
	byHand, browser := a.billsBy(sol, account, "By hand", "500", nil)
	a.choosesWay(browser, "pix").AssertOK()
	one = service.last()
	a.getsPaid(byHand, inDays(0), "500", nil)
	service.works(a, 1)
	if one["deleted"] != true {
		t.Error("the client can still pay what they already paid")
	}

	// It changed while the client had the code: the next one is another charge.
	part, browser := a.billsBy(sol, account, "Part", "300", nil)
	a.choosesWay(browser, "pix").AssertOK()
	one = service.last()
	a.getsPaid(part, inDays(0), "100", url.Values{"rest": {"open"}})
	a.choosesWay(browser, "pix").AssertOK()
	if one["deleted"] != true || service.last()["value"] != 200.0 {
		t.Errorf("got %v and %v", one, service.last())
	}

	// Money for an invoice that somebody cancelled waits for a person, and never enters alone.
	void, browser := a.billsBy(sol, account, "Void", "400", nil)
	a.choosesWay(browser, "pix").AssertOK()
	one = service.last()
	a.resolve(a.owner, void, "void", url.Values{"reason": {"A mistake"}}).AssertPropCount("errors", 0)
	before := a.entries(a.owner, accountsPath)
	pay(one, "RECEIVED", "PIX", 400)
	checks := a.gateways().Checks
	if len(checks) != 1 || checks[0].Client != "Padaria Sol" || checks[0].Gross != 400_00 || checks[0].Href != void || checks[0].Why != "finance.invoice.unfit_void" {
		t.Fatalf("got %+v", checks)
	}
	a.assertBalances(before)
	if waits := a.payDesk(a.owner, void).Waits; len(waits) != 1 || waits[0].Gross != 400_00 {
		t.Errorf("got %+v", waits)
	}
	a.sendFrom(a.owner, paymentsPath, http.MethodDelete, paymentsPath+"/checks/"+checks[0].ID, nil).AssertPropCount("errors", 0)
	if len(a.gateways().Checks) > 0 {
		t.Error("it is still there")
	}
}

func TestWhenTheServiceCannotCharge(t *testing.T) {
	a, service, account := newAsaas(t)
	a.connects(account, "pix").AssertPropCount("errors", 0)
	service.works(a, 2)

	// A client without a number has the other ways of the agency, and the team learns why.
	lua := a.newClient(a.owner, "Oficina Lua")
	invoice, browser := a.billsBy(lua, account, "Logo", "300", nil)
	if got := a.offered(browser); len(got.Ways) > 0 || !a.payDesk(a.owner, invoice).Nameless {
		t.Errorf("got %+v", got)
	}
	a.choosesWay(browser, "pix").AssertNotFound()
	a.numbers(lua, "529.982.247-25")
	if a.payDesk(a.owner, invoice).Nameless {
		t.Error("the team still reads that the number is missing")
	}

	service.status = http.StatusInternalServerError
	a.choosesWay(browser, "pix").AssertStatus(http.StatusBadGateway).AssertSee("error")
	service.status = 0
	a.choosesWay(browser, "pix").AssertOK()

	// An invoice of another currency has nobody to charge it.
	_, abroad := a.billsBy(lua, a.newAccount("Wise", "0 USD"), "Ads", "10", nil)
	if got := a.offered(abroad); len(got.Ways) > 0 {
		t.Errorf("got %+v", got)
	}

	// Whoever disconnects it takes the open charges away at once for the client, and then from the service.
	one := service.last()
	a.sendFrom(a.owner, paymentsPath, http.MethodDelete, paymentsPath+"/"+a.gateways().Connected[0].ID, nil).AssertPropCount("errors", 0)
	if got := a.offered(browser); len(got.Ways) > 0 {
		t.Errorf("got %+v", got)
	}
	a.choosesWay(browser, "pix").AssertNotFound()
	service.works(a, 0)
	if one["deleted"] != true || len(service.hooks) > 0 {
		t.Errorf("the service still has %v", one)
	}
}

func TestTheTeamLooksWithoutCharging(t *testing.T) {
	a, service, account := newAsaas(t)
	a.connects(account, "pix").AssertPropCount("errors", 0)
	invoice := a.newInvoice(a.owner, billed(a.withDocument("Padaria Sol"), account, "Site", "1000", nil))
	got := a.open(a.owner, invoice+"/paying").AssertInertia("GuestInvoice").Prop[gateways.Offer]("offer")
	if !slices.Equal(got.Ways, []string{"pix"}) || len(service.order) > 0 {
		t.Errorf("got %+v, and %d charges", got, len(service.order))
	}
	if desk := a.open(a.owner, invoice).Prop[*modules.PayDesk]("paying"); desk.Nameless || desk.Currency != "BRL" {
		t.Errorf("got %+v", desk)
	}
}

// givesBack asks for a refund, in cents, or for everything with zero.
func (a *agencyTeam) givesBack(by *laraveltest.Client, invoice string, amount int64) *webtest.Response {
	a.t.Helper()
	desk := a.payDesk(a.owner, invoice)
	if len(desk.Payments) == 0 {
		a.t.Fatal("nobody paid anything")
	}

	return a.sendFrom(by, invoice, http.MethodPost, invoice+"/paying/"+desk.Payments[len(desk.Payments)-1].ID+"/refund", map[string]any{"amount": amount, "reason": "It was too much"})
}

func TestTheMoneyOfACardArrivesLater(t *testing.T) {
	a, service, account := newAsaas(t)
	sol := a.withDocument("Padaria Sol")
	a.connects(account, "pix", "card").AssertPropCount("errors", 0)
	service.works(a, 2)
	invoice, browser := a.billsBy(sol, account, "Site", "1000", url.Values{"due_on": {inDays(-3)}})
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_late")
	res := a.choosesWay(browser, "card").AssertOK()
	one := service.last()
	if !strings.Contains(res.Body, "pays.example/"+one["id"].(string)) {
		t.Errorf("got %s", res.Body)
	}
	tells := func(status string) {
		one["status"] = status
		service.warns(a, one, "")
		service.works(a, 0)
	}
	service.pays(one, "", "CREDIT_CARD", 1000)
	one["creditDate"], one["estimatedCreditDate"] = nil, inDays(32)
	tells("AWAITING_RISK_ANALYSIS") // Nobody knows yet, and the client does not pay twice.
	a.choosesWay(browser, "pix").AssertStatus(http.StatusConflict)
	tells("CONFIRMED")
	page := a.open(a.owner, invoice)
	page.AssertSee("finance.invoice.is_coming").AssertSee("finance.invoice.coming_about")
	if strings.Contains(page.Body, "finance.invoice.message_start") || strings.Contains(page.Body, `"ask":"receive"`) || strings.Contains(page.Body, `"ask":"void"`) {
		t.Error("the page still charges the client")
	}
	if got := a.paysAt(browser); got.State != sdk.PayComing || got.Pay != 0 {
		t.Errorf("got %+v", got)
	}
	if got := a.payDesk(a.owner, invoice).Payments; len(got) != 1 || !got[0].Coming || got[0].Gross != 1000_00 || got[0].Fee != 1_99 || got[0].Day != inDays(32) {
		t.Errorf("got %+v", got)
	}
	a.assertBalances("Asaas 0 BRL")
	a.open(a.owner, "/app/finance-invoices?tab=late").AssertDontSee("Site")
	a.open(a.owner, "/app/finance-invoices").AssertSee("Site")

	// The client contests it, and then the agency wins.
	tells("CHARGEBACK_REQUESTED")
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_disputed")
	if got := a.paysAt(browser); got.State != sdk.PayDisputed || got.Pay != 0 {
		t.Errorf("got %+v", got)
	}
	a.refuses(a.givesBack(a.owner, invoice, 0), "amount", "contested")
	one["creditDate"] = inDays(0)
	tells("RECEIVED")
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_paid")
	a.assertBalances("Asaas 99801 BRL")

	// Another time the client wins, and the money goes back.
	tells("CHARGEBACK_DISPUTE")
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_disputed")
	a.assertBalances("Asaas 99801 BRL")
	tells("REFUNDED")
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_returned").AssertSee("contested the purchase and won")
	a.assertBalances("Asaas -199 BRL")
	if len(a.gateways().Checks) > 0 {
		t.Error("it waits for somebody")
	}
}

func TestACardThatNeverArrives(t *testing.T) {
	a, service, account := newAsaas(t)
	sol := a.withDocument("Padaria Sol")
	a.connects(account, "card").AssertPropCount("errors", 0)
	service.works(a, 2)
	invoice, browser := a.billsBy(sol, account, "Site", "1000", nil)
	a.choosesWay(browser, "card").AssertOK()
	one := service.last()
	if one["billingType"] != "CREDIT_CARD" {
		t.Errorf("got %v", one)
	}
	service.pays(one, "CONFIRMED", "CREDIT_CARD", 1000)
	service.warns(a, one, "")
	service.works(a, 0)
	a.refuses(a.givesBack(a.owner, invoice, 100_00), "amount", "only go back whole")
	a.givesBack(a.owner, invoice, 0).AssertPropCount("errors", 0)
	a.open(a.owner, invoice).AssertDontSee("finance.invoice.is_coming")
	if page := a.paysAt(browser); page.Pay == 0 || len(a.payDesk(a.owner, invoice).Payments) != 0 {
		t.Errorf("got %+v, %+v", page, a.payDesk(a.owner, invoice).Payments)
	}
	a.assertBalances("Asaas 0 BRL")
}

func TestGivingMoneyBackByTheService(t *testing.T) {
	a, service, account := newAsaas(t)
	sol := a.withDocument("Padaria Sol")
	a.connects(account, "pix", "boleto").AssertPropCount("errors", 0)
	service.works(a, 2)
	paid := func(title, kind string, amount float64, more url.Values) (string, map[string]any) {
		invoice, browser := a.billsBy(sol, account, title, fmt.Sprint(amount), more)
		a.choosesWay(browser, "pix").AssertOK()
		one := service.last()
		service.pays(one, "RECEIVED", kind, amount)
		service.warns(a, one, "")
		service.works(a, 0)

		return invoice, one
	}
	invoice, one := paid("Site", "PIX", 1000, nil)

	// Nobody does it without the permission of who connects, nor without saying who they are.
	a.allow("Team member", "core.parties.read", "finance.read", "finance.write")
	bia := a.limited("bia", "all")
	if desk := a.open(bia, invoice).Prop[modules.PayDesk]("paying"); desk.Refunds || !a.payDesk(a.owner, invoice).Refunds {
		t.Error("who may give back is wrong")
	}
	a.givesBack(bia, invoice, 0)
	asSystem(t, a.domain, forgetIdentity)
	a.givesBack(a.owner, invoice, 0).AssertProp("errors.identity", "Confirm that it is you to go on")
	if one["refunds"] != nil {
		t.Fatal("somebody gave money back who may not")
	}
	a.owner.From(a.url(paymentsPath)).Post(a.url(identityPath), url.Values{"code": {tests.RecoveryCode(t, a.domain, a.email("owner"))}}).AssertPropMissing("errors.code")

	service.refusing = true
	a.refuses(a.givesBack(a.owner, invoice, 300_00), "amount", "balance there is not enough")
	if got := a.payDesk(a.owner, invoice).Payments[0]; got.Asked != "denied" || got.Back != 0 {
		t.Errorf("got %+v", got)
	}
	service.refusing = false
	a.refuses(a.givesBack(a.owner, invoice, 1000_01), "amount", "more than what is left")
	a.givesBack(a.owner, invoice, 300_00).AssertPropCount("errors", 0)
	a.assertBalances("Asaas 69801 BRL")
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_returned_partly").AssertSee("It was too much")

	// Somebody gives back another part on the website of the service, and its warning may come twice.
	service.givesBack(one, 200)
	for range 2 {
		service.warns(a, one, "")
		service.works(a, 0)
	}
	a.assertBalances("Asaas 49801 BRL")

	// An answer that got lost is not a reason to do it again.
	service.stuck = true
	a.givesBack(a.owner, invoice, 0).AssertPropCount("errors", 0)
	service.stuck = false
	a.assertBalances("Asaas -199 BRL")
	a.refuses(a.givesBack(a.owner, invoice, 0), "amount", "nothing to give back")
	if got := len(one["refunds"].([]any)); got != 3 {
		t.Errorf("there are %d refunds", got)
	}

	// The client of a boleto says first where they want the money.
	invoice, one = paid("Logo", "BOLETO", 500, nil)
	a.refuses(a.givesBack(a.owner, invoice, 100_00), "amount", "only go back whole")
	a.refuses(a.givesBack(a.owner, invoice, 0), "amount", "a mobile phone of Brazil and an e-mail")
	if got := a.payDesk(a.owner, invoice).Payments[0]; got.Asked != "" || service.reached != nil {
		t.Errorf("the service heard of %v, and the page says %+v", service.reached, got)
	}
	a.run(`UPDATE core.parties SET primary_email = 'sol@example.com', primary_phone = '+55 (11) 98765-4321' WHERE tenant_id = $1 AND id = $2`, a.tenant(), idIn(sol))
	a.givesBack(a.owner, invoice, 0).AssertPropCount("errors", 0)
	if service.reached["mobilePhone"] != "11987654321" || service.reached["email"] != "sol@example.com" {
		t.Errorf("got %v", service.reached)
	}
	if got := a.payDesk(a.owner, invoice).Payments[0]; got.Asked != "asked" || got.Link != "https://pays.example/back" || got.Amount != 500_00 {
		t.Errorf("got %+v", got)
	}
	a.refuses(a.givesBack(a.owner, invoice, 0), "amount", "still working")
	one["refunds"] = []any{map[string]any{"status": "CANCELLED", "value": 500.0}}
	service.works(a, 2)
	if got := a.payDesk(a.owner, invoice).Payments[0]; got.Asked != "denied" {
		t.Errorf("got %+v", got)
	}
	a.givesBack(a.owner, invoice, 0).AssertPropCount("errors", 0)
	service.givesBack(one, 500)
	service.works(a, 2)
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_returned")
	a.assertBalances("Asaas -398 BRL")

	// Money of the agency and of the client together: only a person knows which one went back.
	invoice, one = paid("Ads", "PIX", 300, url.Values{"amount": {"200"}, "theirs": {"100"}})
	service.givesBack(one, 50)
	service.works(a, 30)
	if got := a.gateways().Checks; len(got) != 1 || got[0].Why != "finance.invoice.unfit_back" {
		t.Errorf("got %+v", got)
	}

	// Everything is no doubt: each part goes back where it came from.
	invoice, one = paid("Banners", "PIX", 300, url.Values{"amount": {"200"}, "theirs": {"100"}})
	a.givesBack(a.owner, invoice, 0).AssertPropCount("errors", 0)
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_returned")
	a.assertBalances(fmt.Sprintf("Asaas %d BRL", -398-199-199+300_00))
	if one["status"] != "REFUNDED" {
		t.Errorf("got %v", one)
	}
}
