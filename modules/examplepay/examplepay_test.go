package examplepay

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// answers is an sdk.GatewayCall that keeps the last request and gives one answer, so no test reaches the network.
type answers struct{ asked, answer string }

func (a *answers) Do(_ context.Context, method, path string, in, out any) error {
	sent, _ := json.Marshal(in)
	a.asked = method + " " + path + " " + string(sent)
	if out == nil {
		return nil
	}

	return json.Unmarshal([]byte(a.answer), out)
}

var service = New().(sdk.GatewayProvider).Gateways()[0]

// Write one case for each situation of your service, with the answer of its documentation.
func TestReadingACharge(t *testing.T) {
	for _, one := range []struct {
		why, answer string
		want        sdk.GatewayCharged
	}{
		{"nobody paid", `{"id":"ch_1","reference":"a","status":"open","amount":10000,"page":"https://pay.examplepay.test/1"}`,
			sdk.GatewayCharged{ID: "ch_1", Ref: "a", Way: sdk.PayCard, State: sdk.GatewayWaits, Page: "https://pay.examplepay.test/1"}},
		{"paid, and the money is still to come", `{"id":"ch_1","status":"paid","amount":10000,"fee":350,"paid_on":"2027-01-04","arrives_on":"2027-02-03"}`,
			sdk.GatewayCharged{ID: "ch_1", Way: sdk.PayCard, State: sdk.GatewayComing, Gross: 10000, Fee: 350, PaidOn: "2027-01-04", Day: "2027-02-03"}},
		{"in the balance", `{"id":"ch_1","status":"arrived","amount":10000,"fee":350,"paid_on":"2027-01-04","arrives_on":"2027-02-03"}`,
			sdk.GatewayCharged{ID: "ch_1", Way: sdk.PayCard, State: sdk.GatewayPaid, Gross: 10000, Fee: 350, PaidOn: "2027-01-04", Day: "2027-02-03"}},
		{"given back", `{"id":"ch_1","status":"refunded","amount":10000,"refunded":10000}`,
			sdk.GatewayCharged{ID: "ch_1", Way: sdk.PayCard, State: sdk.GatewayBack, Gross: 10000, Back: 10000}},
		{"contested", `{"id":"ch_1","status":"disputed","amount":10000}`, sdk.GatewayCharged{ID: "ch_1", Way: sdk.PayCard, State: sdk.GatewayHeld, Gross: 10000, Disputed: true}},
		{"over", `{"id":"ch_1","status":"expired"}`, sdk.GatewayCharged{ID: "ch_1", Way: sdk.PayCard, State: sdk.GatewayEnded}},
		{"something new", `{"id":"ch_1","status":"sleeping"}`, sdk.GatewayCharged{ID: "ch_1", Way: sdk.PayCard, State: sdk.GatewayHeld}},
	} {
		if got, err := service.Find(t.Context(), &answers{answer: one.answer}, "ch_1"); err != nil || got != one.want {
			t.Errorf("%s: got %+v, %v", one.why, got, err)
		}
	}
}

func TestWhatItCharges(t *testing.T) {
	call := &answers{answer: `{"id":"ch_1","status":"open"}`}
	_, err := service.Charge(t.Context(), call, sdk.GatewayCharge{Ref: "a", About: "Invoice 1", Amount: sdk.Money{AmountMinor: 10000, Currency: "USD"}, Today: 10200})
	if want := `POST /charges {"amount":10200,"currency":"USD","description":"Invoice 1","reference":"a"}`; err != nil || call.asked != want {
		t.Errorf("got %s, %v", call.asked, err)
	}
}

func TestOnlyTheServiceWarns(t *testing.T) {
	body := []byte(`{"id":"evt_1","charge":{"id":"ch_1","reference":"a"}}`)
	mac := hmac.New(sha256.New, []byte("word"))
	mac.Write(body)
	headers := map[string][]string{"example-signature": {hex.EncodeToString(mac.Sum(nil))}}
	if got, err := service.Warned(headers, body, "word"); err != nil || got != (sdk.GatewayWarning{ID: "evt_1", Charge: "ch_1", Ref: "a"}) {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := service.Warned(headers, append(body, ' '), "word"); !errors.Is(err, sdk.ErrGatewayForeign) {
		t.Errorf("a warning that somebody changed: %v", err)
	}
}
