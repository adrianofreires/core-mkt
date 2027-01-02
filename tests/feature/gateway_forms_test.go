package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	stripeKey    = "rk_test_invented"
	stripePublic = "pk_test_invented"
)

// stripe stands for the service (EM-151). Everything else goes to the other one.
type stripe struct {
	t       *testing.T
	a       *agencyTeam
	other   *asaas
	key     string
	intents map[string]map[string]any
	once    map[string]string
	order   []string
	hook    map[string]any
	hooks   int
	// customers have the card of each one, or nothing yet, denies says that the bank refuses one without
	// the client there, and down that no answer comes.
	customers map[string]string
	denies    bool
	down      bool
}

func newStripe(t *testing.T) (a *agencyTeam, service *stripe, reals string) {
	t.Helper()
	a, other, _ := newAsaas(t)
	service = &stripe{t: t, a: a, other: other, key: stripeKey, intents: map[string]map[string]any{}, once: map[string]string{}, customers: map[string]string{}}
	other.store.Client.Transport = service

	return a, service, a.newAccount("Stripe", "0 BRL")
}

func (s *stripe) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "api.stripe.com" {
		return s.other.RoundTrip(r)
	}
	say := func(status int, body any) (*http.Response, error) {
		raw, _ := json.Marshal(body)

		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(raw))), Request: r}, nil
	}
	form := url.Values{}
	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		form, _ = url.ParseQuery(string(raw))
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			s.t.Errorf("it is no form: %s", r.Header.Get("Content-Type"))
		}
	}
	if r.Header.Get("Stripe-Version") == "" {
		s.t.Error("a request without the version")
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/"), "/")
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if key == stripePublic && parts[0] == "payment_intents" && r.Method == http.MethodGet {
		if one := s.intents[parts[1]]; one != nil && one["client_secret"] == r.URL.Query().Get("client_secret") {
			return say(http.StatusOK, map[string]any{"id": parts[1]})
		}

		return say(http.StatusNotFound, nil)
	}
	if key != s.key {
		return say(http.StatusUnauthorized, nil)
	}
	switch what := r.Method + " " + parts[0]; {
	case what == "GET account": // A key with few permissions does not say whose it is.
		return say(http.StatusForbidden, nil)
	case what == "GET balance":
		return say(http.StatusOK, map[string]any{})
	case what == "POST webhook_endpoints":
		s.hooks++
		s.hook = map[string]any{"id": fmt.Sprintf("we_%d", s.hooks), "secret": fmt.Sprintf("whsec_%d", s.hooks), "status": "enabled", "url": form.Get("url")}

		return say(http.StatusOK, s.hook)
	case parts[0] == "webhook_endpoints":
		if s.hook == nil || s.hook["id"] != parts[1] {
			return say(http.StatusNotFound, nil)
		}
		if r.Method == http.MethodDelete {
			s.hook = nil
		}

		return say(http.StatusOK, s.hook)
	case what == "POST customers":
		if form.Get("name") != "" || form.Get("email") != "" {
			s.t.Error("the service learns who the client is")
		}
		id := "cus_" + r.Header.Get("Idempotency-Key")
		s.customers[id] = ""

		return say(http.StatusOK, map[string]any{"id": id})
	case what == "DELETE customers":
		if _, ok := s.customers[parts[1]]; !ok {
			return say(http.StatusNotFound, nil)
		}
		delete(s.customers, parts[1])

		return say(http.StatusOK, map[string]any{"deleted": true})
	case what == "GET payment_methods":
		return say(http.StatusOK, map[string]any{"data": []any{}})
	case what == "POST payment_intents" && len(parts) == 1:
		if s.down && form.Get("off_session") == "true" {
			return say(http.StatusServiceUnavailable, nil)
		}
		once := r.Header.Get("Idempotency-Key")
		if id := s.once[once]; once != "" && id != "" {
			return say(http.StatusOK, map[string]any{"id": id, "client_secret": id + "_secret"})
		}
		id := "pi_" + strings.ReplaceAll(sdk.NewID(), "-", "")
		amount, _ := strconv.Atoi(form.Get("amount"))
		s.intents[id] = map[string]any{"id": id, "client_secret": id + "_secret", "status": "requires_payment_method", "amount": amount, "currency": form.Get("currency"), "metadata": map[string]string{"core_mkt": form.Get("metadata[core_mkt]")}}
		if s.once[once] = id; once != "" {
			s.order = append(s.order, id)
		}
		s.intents[id]["setup_future_usage"], s.intents[id]["customer"] = form.Get("setup_future_usage"), form.Get("customer")
		if form.Get("off_session") == "true" {
			if card := s.customers[form.Get("customer")]; card == "" || card != form.Get("payment_method") || form.Get("confirm") != "true" {
				s.t.Errorf("a charge of a card that nobody left: %v", form)
			}
			if s.denies {
				return say(http.StatusPaymentRequired, map[string]any{"error": map[string]any{"type": "card_error", "payment_intent": map[string]any{"id": id}}})
			}
			s.pays(s.intents[id], true)
			said := maps.Clone(s.intents[id])
			said["latest_charge"] = "ch_1" // As the real one, which says more only to who asks.

			return say(http.StatusOK, said)
		}

		return say(http.StatusOK, s.intents[id])
	case what == "POST payment_intents":
		one := s.intents[parts[1]]
		if one["status"] != "requires_payment_method" {
			s.t.Errorf("the Core cancels a charge that is %v", one["status"])
		}
		one["status"] = "canceled"

		return say(http.StatusOK, one)
	case what == "GET payment_intents" && s.intents[parts[1]] != nil:
		return say(http.StatusOK, s.intents[parts[1]])
	case what == "GET disputes":
		return say(http.StatusOK, map[string]any{"data": s.intents[r.URL.Query().Get("payment_intent")]["disputes"]})
	case what == "POST refunds":
		amount, _ := strconv.Atoi(form.Get("amount"))
		s.givesBack(s.intents[form.Get("payment_intent")], amount, 56)

		return say(http.StatusOK, map[string]any{})
	}

	return say(http.StatusNotFound, nil)
}

func (s *stripe) last() map[string]any {
	s.t.Helper()
	if len(s.order) == 0 {
		s.t.Fatal("nobody charged anything")
	}

	return s.intents[s.order[len(s.order)-1]]
}

// pays is what the form of Stripe does. Dollars arrive as reais, at 5.40, and the fee is in reais.
func (s *stripe) pays(one map[string]any, arrived bool) {
	status, amount := "pending", one["amount"].(int)
	if arrived {
		status = "available"
	}
	if one["currency"] == "usd" {
		amount = amount * 54 / 10
	}
	one["status"] = "succeeded"
	if one["setup_future_usage"] == "off_session" { // It keeps the card of who allowed it.
		card := "pm_" + one["id"].(string)
		s.customers[one["customer"].(string)] = card
		one["payment_method"] = map[string]any{"id": card, "card": map[string]any{"brand": "visa", "last4": "4242"}}
	}
	one["latest_charge"] = map[string]any{"amount": one["amount"], "currency": one["currency"], "created": time.Now().Unix(),
		"balance_transaction": map[string]any{"amount": amount, "fee": 10_00, "currency": "brl", "status": status, "available_on": time.Now().Unix()}}
}

func (s *stripe) givesBack(one map[string]any, amount, rate int) {
	charge := one["latest_charge"].(map[string]any)
	left := amount
	if one["currency"] == "usd" {
		left = amount * rate / 10
	}
	before, _ := charge["refunds"].(map[string]any)
	all, _ := before["data"].([]any)
	charge["refunds"] = map[string]any{"data": append(all, map[string]any{"amount": amount, "status": "succeeded", "balance_transaction": map[string]any{"amount": -left, "currency": "brl"}})}
}

// warns sends a warning with the signature of a secret, and returns the answer.
func (s *stripe) warns(one map[string]any, word string) int {
	s.t.Helper()
	at, _ := url.Parse(s.hook["url"].(string))
	s.other.events++
	body, _ := json.Marshal(map[string]any{"id": fmt.Sprintf("evt_%d", s.other.events), "data": map[string]any{"object": map[string]any{"object": "payment_intent", "id": one["id"], "metadata": one["metadata"]}}})
	mac := hmac.New(sha256.New, []byte(word))
	mac.Write([]byte("5." + string(body)))
	request := httptest.NewRequest(http.MethodPost, s.a.url(at.Path), strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Stripe-Signature", "t=5,v1="+hex.EncodeToString(mac.Sum(nil)))

	return s.a.client.NewBrowser().Do(request).Status
}

func (s *stripe) connects(account, key, public string) *webtest.Response {
	s.t.Helper()

	return s.a.sendFrom(s.a.owner, paymentsPath, http.MethodPost, paymentsPath+"/stripe", map[string]any{"place": idIn(account), "ways": []string{"card"}, "public": public, "secrets": map[string]any{"key": key}})
}

func TestConnectingStripe(t *testing.T) {
	a, service, reals := newStripe(t)
	a.refuses(service.connects(reals, "rk_test_other", stripePublic), "key", "did not accept this key")
	for _, public := range []string{"", stripeKey, "pk_live_invented", "pk_test_other"} {
		a.refuses(service.connects(reals, stripeKey, public), "public", "not of the same account")
	}
	for _, one := range service.intents {
		if one["status"] != "canceled" {
			t.Error("trying the keys leaves a charge open")
		}
	}
	service.connects(reals, stripeKey, stripePublic).AssertPropCount("errors", 0)
	service.other.works(a, 2)
	if got := a.gateways().Connected; len(got) != 1 || got[0].Problem != "" || got[0].Provider != "stripe" {
		t.Fatalf("got %+v", got)
	}
	// Stripe chooses the secret of its warnings, and another one when somebody takes them away there.
	one := map[string]any{"id": "pi_1"}
	if yes, no := service.warns(one, "whsec_1"), service.warns(one, "whsec_2"); yes != http.StatusOK || no != http.StatusUnauthorized {
		t.Errorf("got %d and %d", yes, no)
	}
	service.hook["status"] = "disabled"
	service.other.works(a, 4)
	if yes, no := service.warns(one, "whsec_2"), service.warns(one, "whsec_1"); yes != http.StatusOK || no != http.StatusUnauthorized {
		t.Errorf("got %d and %d", yes, no)
	}

	// The key does not say whose it is, and the public one tells that it is the same account.
	id := a.gateways().Connected[0].ID
	service.key = "rk_test_second"
	renew := func(key string) *webtest.Response {
		return a.sendFrom(a.owner, paymentsPath, http.MethodPut, paymentsPath+"/"+id+"/key", map[string]any{"secrets": map[string]any{"key": key}})
	}
	a.refuses(renew("rk_test_third"), "key", "did not accept")
	renew(service.key).AssertPropCount("errors", 0)

	a.sendFrom(a.owner, paymentsPath, http.MethodDelete, paymentsPath+"/"+id, nil).AssertPropCount("errors", 0)
	service.other.works(a, 0)
	var left int
	if err := a.admin().QueryRow(`SELECT COUNT(*) FROM core.tenant_secrets WHERE tenant_id = $1 AND namespace = 'core.gateway'`, a.tenant()).Scan(&left); err != nil || left != 0 || service.hook != nil {
		t.Errorf("the secrets stay: %d, %v, %v", left, err, service.hook)
	}
}

func TestACardInsideThePage(t *testing.T) {
	a, service, reals := newStripe(t)
	sol := a.withDocument("Padaria Sol")
	asks := a.newAccount("Asaas 2", "0 BRL")
	_, before := a.billsBy(sol, reals, "Before", "10", nil)
	if got := a.open(before, paylinks.Path).Header.Get("Content-Security-Policy"); strings.Contains(got, "stripe") {
		t.Errorf("an agency without it lets the page reach it: %s", got)
	}
	service.connects(reals, stripeKey, stripePublic).AssertPropCount("errors", 0)
	a.connects(asks, "pix").AssertPropCount("errors", 0)
	service.other.works(a, 2)

	invoice, browser := a.billsBy(sol, reals, "Site", "1000", url.Values{"due_on": {inDays(-3)}, "fine": {"2"}})
	got := a.offered(browser)
	if !slices.Equal(got.Ways, []string{"pix", "card"}) || got.Form == nil || got.Form.Key != stripePublic || !slices.Equal(got.Form.Ways, []string{"card"}) {
		t.Fatalf("got %+v, %+v", got, got.Form)
	}
	page := a.open(browser, paylinks.Path)
	rules := page.Header.Get("Content-Security-Policy")
	for _, rule := range []string{"script-src 'self' 'nonce-", " https://js.stripe.com https://*.js.stripe.com; style-src", "connect-src 'self'", " https://api.stripe.com; media-src"} {
		if !strings.Contains(rules, rule) {
			t.Errorf("without %q: %s", rule, rules)
		}
	}
	// The first answer says nothing of the link yet, and its rules are those that stay.
	if first := a.client.NewBrowser().Get(a.url(paylinks.Path)).Header.Get("Content-Security-Policy"); !strings.Contains(first, "js.stripe.com") {
		t.Error("the page that opens the link does not let the form in")
	}
	if strings.Contains(a.open(a.owner, paymentsPath).Header.Get("Content-Security-Policy"), "stripe") || strings.Contains(page.Body, stripeKey) {
		t.Error("another page reaches the service, or this one shows the key")
	}

	// Only one of the two can be paid: the code of Pix ends when the client sends the card.
	due := a.paysAt(browser).Pay
	a.choosesWay(browser, "pix").AssertOK()
	pix := service.other.last()
	res := a.choosesWay(browser, "card").AssertOK()
	one := service.last()
	if pix["deleted"] != true || int64(one["amount"].(int)) != due || one["currency"] != "brl" || !strings.Contains(res.Body, one["client_secret"].(string)) {
		t.Errorf("got %v, %v, %s, and the page asks for %d", pix["deleted"], one, res.Body, due)
	}
	a.choosesWay(browser, "card").AssertOK() // The bank refused the first card.
	if len(service.order) != 1 {
		t.Errorf("there are %d charges", len(service.order))
	}
	a.choosesWay(browser, "pix").AssertOK()
	if one["status"] != "canceled" {
		t.Error("the card still pays")
	}
	a.choosesWay(browser, "card").AssertOK()
	one = service.last()

	// The browser asks again after the card, and the page already knows, without any warning.
	service.pays(one, false)
	a.choosesWay(browser, "card").AssertStatus(http.StatusConflict)
	if got := a.paysAt(browser); got.State != sdk.PayComing {
		t.Errorf("got %+v", got)
	}
	a.assertBalances("Asaas 0 BRL, Asaas 2 0 BRL, Stripe 0 BRL")
	service.pays(one, true)
	service.warns(one, service.hook["secret"].(string))
	service.other.works(a, 0)
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_paid")
	a.assertBalances(fmt.Sprintf("Asaas 0 BRL, Asaas 2 0 BRL, Stripe %d BRL", due-10_00))
	if len(a.gateways().Checks) > 0 {
		t.Error("a payment that fits waits for somebody")
	}

	// A service of the country goes first where the two have the same way.
	id := a.gateways().Connected[1].ID
	a.sendFrom(a.owner, paymentsPath, http.MethodPut, paymentsPath+"/"+id, map[string]any{"place": idIn(asks), "ways": []string{"pix", "card"}}).AssertPropCount("errors", 0)
	_, browser = a.billsBy(sol, reals, "Logo", "500", nil)
	if got := a.offered(browser); !slices.Equal(got.Ways, []string{"pix", "card"}) || got.Form != nil {
		t.Errorf("got %+v", got)
	}
}

func TestDollarsThatArriveAsReais(t *testing.T) {
	a, service, reals := newStripe(t)
	abroad := a.newClient(a.owner, "Bright Dental") // Without a number, which Stripe does not need.
	dollars := a.newAccount("Wise", "0 USD")
	service.connects(reals, stripeKey, stripePublic).AssertPropCount("errors", 0)
	service.other.works(a, 2)
	balances := func(usd, brl int) {
		t.Helper()
		a.assertBalances(fmt.Sprintf("Asaas 0 BRL, Stripe %d BRL, Wise %d USD", brl, usd))
	}
	pays := func(title string) (string, map[string]any) {
		invoice, browser := a.billsBy(abroad, dollars, title, "600", nil)
		a.choosesWay(browser, "card").AssertOK()
		one := service.last()
		service.pays(one, true)
		a.choosesWay(browser, "card").AssertStatus(http.StatusConflict)
		if got := a.paysAt(browser); got.State != sdk.PayPaid || got.Receipts[0].Amount != 600_00 {
			t.Errorf("got %+v", got)
		}

		return invoice, one
	}
	invoice, one := pays("Site")
	balances(0, 3240_00-10_00)
	if got := a.payDesk(a.owner, invoice).Payments; len(got) != 1 || got[0].Gross != 600_00 || got[0].Settled != 3240_00 || got[0].SettledIn != "BRL" || got[0].Fee != 10_00 {
		t.Errorf("got %+v", got)
	}

	// A part goes back at the rate of another day, and then the rest.
	a.givesBack(a.owner, invoice, 100_00).AssertPropCount("errors", 0)
	balances(0, 3240_00-10_00-560_00)
	service.givesBack(one, 500_00, 55)
	service.other.works(a, 30)
	balances(0, 3240_00-10_00-560_00-2750_00)
	a.open(a.owner, invoice).AssertSee("finance.invoice.is_returned")
	if len(a.gateways().Checks) > 0 {
		t.Errorf("got %+v", a.gateways().Checks)
	}

	// Taking the payment back takes the exchange and the fee too.
	second, _ := pays("Logo")
	a.resolve(a.owner, second, "unreceive", nil).AssertPropCount("errors", 0)
	balances(0, 3240_00-10_00-560_00-2750_00)

	// An account that is not in the currency of the balance has nobody to trust: a person looks at it.
	_, browser := a.billsBy(abroad, dollars, "Ads", "50", nil)
	a.choosesWay(browser, "card").AssertOK()
	one = service.last()
	service.pays(one, true)
	one["latest_charge"].(map[string]any)["balance_transaction"].(map[string]any)["currency"] = "eur"
	a.choosesWay(browser, "card").AssertStatus(http.StatusConflict)
	if got := a.gateways().Checks; len(got) != 1 || got[0].Why != "finance.invoice.unfit_account" {
		t.Errorf("got %+v", got)
	}
}
