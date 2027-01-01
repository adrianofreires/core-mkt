package stripe

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// answers is an sdk.GatewayCall that keeps what came, and gives the answer whose start of the request fits.
type answers struct {
	asked []string
	forms []sdk.GatewayForm
	by    map[string]string
	fails map[string]error
}

func (a *answers) Do(_ context.Context, method, path string, in, out any) error {
	said := method + " " + path
	a.asked = append(a.asked, said)
	if form, ok := in.(sdk.GatewayForm); ok {
		a.forms = append(a.forms, form)
	}
	for start, err := range a.fails {
		if strings.HasPrefix(said, start) {
			return err
		}
	}
	for start, answer := range a.by {
		if strings.HasPrefix(said, start) && out != nil {
			return json.Unmarshal([]byte(answer), out)
		}
	}

	return nil
}

var service = New().(sdk.GatewayProvider).Gateways()[0]

func TestReadingACharge(t *testing.T) {
	at := time.Unix(1798848000, 0) // 2027-01-02, and the money on 2027-02-01.
	paid := func(more string) string {
		return `{"id":"pi_1","status":"succeeded","metadata":{"core_mkt":"a"},"latest_charge":{"amount":10000,"currency":"brl","created":1798848000` + more + `}}`
	}
	move := func(status string) string {
		return `,"balance_transaction":{"amount":10000,"fee":438,"currency":"brl","status":"` + status + `","available_on":1801440000}`
	}
	dollars := `,"balance_transaction":{"amount":54000,"fee":3274,"currency":"brl","status":"available","available_on":1801440000}`
	usd := func(more string) string {
		return strings.Replace(paid(dollars+more), `"brl","created"`, `"usd","created"`, 1)
	}
	with := func(change func(*sdk.GatewayCharged)) sdk.GatewayCharged {
		c := sdk.GatewayCharged{ID: "pi_1", Ref: "a", State: sdk.GatewayPaid, Way: sdk.PayCard, Gross: 100_00, Fee: 4_38, PaidAt: at, Day: "2027-02-01"}
		change(&c)

		return c
	}
	real := sdk.Money{AmountMinor: 540_00, Currency: "BRL"}
	for _, one := range []struct {
		why, answer, disputes string
		want                  sdk.GatewayCharged
	}{
		{"nobody paid, or the bank refused", `{"id":"pi_1","status":"requires_payment_method","latest_charge":{"amount":100,"currency":"brl"}}`, "", sdk.GatewayCharged{ID: "pi_1", State: sdk.GatewayWaits, Way: sdk.PayCard}},
		{"the bank asks something", `{"id":"pi_1","status":"requires_action"}`, "", sdk.GatewayCharged{ID: "pi_1", State: sdk.GatewayWaits, Way: sdk.PayCard}},
		{"on its way", `{"id":"pi_1","status":"processing"}`, "", sdk.GatewayCharged{ID: "pi_1", State: sdk.GatewayHeld, Way: sdk.PayCard}},
		{"a situation that came later", `{"id":"pi_1","status":"new_one"}`, "", sdk.GatewayCharged{ID: "pi_1", State: sdk.GatewayHeld, Way: sdk.PayCard}},
		{"cancelled", `{"id":"pi_1","status":"canceled"}`, "", sdk.GatewayCharged{ID: "pi_1", State: sdk.GatewayEnded, Way: sdk.PayCard}},
		{"just now", paid(""), "", with(func(c *sdk.GatewayCharged) { c.State, c.Fee, c.Day = sdk.GatewayComing, 0, "" })},
		{"paid", paid(move("pending")), "", with(func(c *sdk.GatewayCharged) { c.State = sdk.GatewayComing })},
		{"in the balance", paid(move("available")), "", with(func(*sdk.GatewayCharged) {})},
		{"parts went back", paid(move("available") + `,"refunds":{"data":[{"amount":100,"status":"succeeded"},{"amount":200,"status":"pending"},{"amount":300,"status":"failed"}]}`), "",
			with(func(c *sdk.GatewayCharged) { c.Back, c.Moving, c.Denied = 1_00, 2_00, 1 })},
		{"contested", paid(move("available") + `,"disputed":true`), `[{"amount":10000,"status":"needs_response"}]`, with(func(c *sdk.GatewayCharged) { c.State, c.Disputed = sdk.GatewayHeld, true })},
		{"only a question of the bank", paid(move("available") + `,"disputed":true`), `[{"amount":10000,"status":"warning_needs_response"}]`, with(func(*sdk.GatewayCharged) {})},
		{"it won", paid(move("available") + `,"disputed":true`), `[{"amount":10000,"status":"won"}]`, with(func(*sdk.GatewayCharged) {})},
		{"it lost", paid(move("available") + `,"disputed":true`), `[{"amount":10000,"status":"lost"}]`, with(func(c *sdk.GatewayCharged) { c.State, c.Back = sdk.GatewayBack, 100_00 })},
		{"dollars", usd(""), "", with(func(c *sdk.GatewayCharged) { c.Fee, c.Settled = 32_74, real })},
		{"dollars that went back, at another rate", usd(`,"refunds":{"data":[{"amount":10000,"status":"succeeded","balance_transaction":{"amount":-55000,"currency":"brl"}}]}`), "",
			with(func(c *sdk.GatewayCharged) {
				c.State, c.Fee, c.Settled, c.Back, c.SettledBack = sdk.GatewayBack, 32_74, real, 100_00, 550_00
			})},
	} {
		a := &answers{by: map[string]string{"GET /payment_intents": one.answer, "GET /disputes": `{"data":` + one.disputes + `}`}}
		if got, err := service.Find(t.Context(), a, "pi_1"); err != nil || got != one.want {
			t.Errorf("%s: got %+v, %v", one.why, got, err)
		}
		if asks := len(a.asked) > 1; asks != (one.disputes != "") {
			t.Errorf("%s: it asked %v", one.why, a.asked)
		}
	}
}

func TestChargingSaysEverything(t *testing.T) {
	a := &answers{by: map[string]string{"POST /payment_intents": `{"id":"pi_1","status":"requires_payment_method"}`}}
	got, err := service.Charge(t.Context(), a, sdk.GatewayCharge{Ref: "a", About: "Invoice 12: Site", Amount: sdk.Money{AmountMinor: 100_00, Currency: "USD"}, Today: 102_00})
	if want := "allowed_payment_method_types%5B%5D=card&amount=10200&currency=usd&description=Invoice+12%3A+Site&metadata%5Bcore_mkt%5D=a"; err != nil || got.ID != "pi_1" || a.forms[0].Fields.Encode() != want || a.forms[0].Once != "a" {
		t.Errorf("got %+v, %v, %+v", got, err, a.forms)
	}
	if _, err := service.Refund(t.Context(), a, sdk.GatewayCharged{ID: "pi_1"}, sdk.GatewayRefund{Amount: sdk.Money{AmountMinor: 50, Currency: "USD"}}); err != nil || a.forms[1].Fields.Encode() != "amount=50&payment_intent=pi_1" {
		t.Errorf("got %v, %+v", err, a.forms)
	}
	// The smallest unit of each currency has to be that of Stripe.
	for _, code := range service.Currencies {
		whole := slices.Contains([]string{"CLP", "PYG", "JPY"}, code)
		if places := sdk.CurrencyPlaces(code); places != 2 && !whole || whole && places != 0 {
			t.Errorf("%s has %d places", code, places)
		}
	}
}

func TestWarnings(t *testing.T) {
	sign := func(body, secret string) map[string][]string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte("17." + body))

		return map[string][]string{"Stripe-Signature": {"t=17,v1=00,v1=" + hex.EncodeToString(mac.Sum(nil)) + ",v0=1"}}
	}
	for body, want := range map[string]sdk.GatewayWarning{
		`{"id":"evt_1","data":{"object":{"id":"pi_1","object":"payment_intent","metadata":{"core_mkt":"a"}}}}`: {ID: "evt_1", Charge: "pi_1", Ref: "a"},
		`{"id":"evt_2","data":{"object":{"id":"dp_1","object":"dispute","payment_intent":"pi_1"}}}`:            {ID: "evt_2", Charge: "pi_1"},
		`{"id":"evt_3","data":{"object":{"id":"re_1","object":"refund","payment_intent":null}}}`:               {ID: "evt_3"},
	} {
		if got, err := service.Warned(sign(body, "whsec_1"), []byte(body), "whsec_1"); err != nil || got != want {
			t.Errorf("got %+v, %v", got, err)
		}
		for _, headers := range []map[string][]string{sign(body, "whsec_2"), sign(body+" ", "whsec_1"), nil, {"Stripe-Signature": {""}}} {
			if _, err := service.Warned(headers, []byte(body), "whsec_1"); !errors.Is(err, sdk.ErrGatewayForeign) {
				t.Errorf("%v: got %v", headers, err)
			}
		}
		if _, err := service.Warned(sign(body, ""), []byte(body), ""); !errors.Is(err, sdk.ErrGatewayForeign) {
			t.Error("a connection without a secret believes anybody")
		}
	}
}

func TestBothKeysAreOfOneAccount(t *testing.T) {
	inside := service.Inside
	for _, one := range []struct {
		public, key string
		want        bool
	}{{"pk_test_1", "rk_test_1", true}, {"pk_live_1", "sk_live_1", true}, {"pk_test_1", "rk_live_1", false}, {"rk_test_1", "rk_test_1", false}, {"", "rk_test_1", false}} {
		if got := inside.Fits(one.public, one.key); got != one.want {
			t.Errorf("%+v: got %v", one, got)
		}
	}
	made := map[string]string{"POST /payment_intents": `{"id":"pi_1","client_secret":"pi_1_secret"}`}
	for _, one := range []struct {
		why  string
		read error
		want error
	}{{"the same", nil, nil}, {"another", sdk.ErrNotFound, sdk.ErrGatewayForeign}, {"wrong", sdk.ErrGatewayKey, sdk.ErrGatewayForeign}, {"down", sdk.ErrGatewayDown, sdk.ErrGatewayDown}} {
		call, public := &answers{by: made}, &answers{fails: map[string]error{"GET": one.read}}
		if err := inside.Pair(t.Context(), call, public); !errors.Is(err, one.want) || call.asked[len(call.asked)-1] != "POST /payment_intents/pi_1/cancel" {
			t.Errorf("%s: got %v, %v", one.why, err, call.asked)
		}
	}
	// A key with few permissions does not say whose it is, and still works.
	quiet := &answers{fails: map[string]error{"GET /account": sdk.ErrGatewayKey}}
	if got, err := service.Account(t.Context(), quiet); err != nil || got.Name != "" {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := service.Account(t.Context(), &answers{fails: map[string]error{"GET": sdk.ErrGatewayKey}}); !errors.Is(err, sdk.ErrGatewayKey) {
		t.Errorf("got %v", err)
	}
}
