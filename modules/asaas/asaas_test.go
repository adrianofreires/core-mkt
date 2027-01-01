package asaas

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// answers is an sdk.GatewayCall that keeps the last request and gives one answer.
type answers struct {
	method, path, sent, answer string
	err                        error
	all                        []string
}

func (a *answers) Do(_ context.Context, method, path string, in, out any) error {
	sent, _ := json.Marshal(in)
	a.method, a.path, a.sent = method, path, string(sent)
	a.all = append(a.all, method+path+a.sent)
	if a.err != nil || out == nil {
		return a.err
	}

	return json.Unmarshal([]byte(a.answer), out)
}

var service = New().(sdk.GatewayProvider).Gateways()[0]

func TestReadingACharge(t *testing.T) {
	for _, one := range []struct {
		why, answer string
		want        sdk.GatewayCharged
	}{
		{"nobody paid", `{"id":"pay_1","externalReference":"a","status":"PENDING","value":100.1,"netValue":98.11,"billingType":"UNDEFINED"}`,
			sdk.GatewayCharged{ID: "pay_1", Ref: "a", State: sdk.GatewayWaits}},
		{"late", `{"id":"pay_1","status":"OVERDUE","value":100,"billingType":"BOLETO"}`, sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayWaits, Way: sdk.PayBoleto}},
		{"a situation that came later", `{"id":"pay_1","status":"NEW_ONE","value":100,"netValue":100}`, sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayHeld, Gross: 100_00}},
		{"Pix", `{"id":"pay_1","status":"RECEIVED","value":94.51,"netValue":92.52,"billingType":"PIX","paymentDate":"2027-01-04","clientPaymentDate":"2027-01-03"}`,
			sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayPaid, Way: sdk.PayPix, Gross: 94_51, Fee: 1_99, PaidOn: "2027-01-03", Day: "2027-01-04"}},
		{"a boleto that the bank confirmed", `{"id":"pay_1","status":"CONFIRMED","value":1000,"netValue":998.01,"billingType":"BOLETO","clientPaymentDate":"2027-01-03","creditDate":"2027-01-05"}`,
			sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayComing, Way: sdk.PayBoleto, Gross: 1000_00, Fee: 1_99, PaidOn: "2027-01-03", Day: "2027-01-05"}},
		{"a card", `{"id":"pay_1","status":"CONFIRMED","value":100,"netValue":96.52,"billingType":"CREDIT_CARD","confirmedDate":"2027-01-03","clientPaymentDate":"2027-01-03","estimatedCreditDate":"2027-02-04","invoiceUrl":"https://asaas/i/1"}`,
			sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayComing, Way: sdk.PayCard, Gross: 100_00, Fee: 3_48, PaidOn: "2027-01-03", Day: "2027-02-04", Page: "https://asaas/i/1"}},
		{"contested", `{"id":"pay_1","status":"CHARGEBACK_REQUESTED","value":10,"netValue":10}`, sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayHeld, Gross: 10_00, Disputed: true}},
		{"it lost", `{"id":"pay_1","status":"AWAITING_CHARGEBACK_REVERSAL","value":10,"netValue":10}`, sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayHeld, Gross: 10_00, Disputed: true}},
		{"parts went back", `{"id":"pay_1","status":"RECEIVED","value":10,"netValue":10,"refunds":[{"status":"DONE","value":1.5},{"status":"DONE","value":2},{"status":"PENDING","value":3},{"status":"CANCELLED","value":4}]}`,
			sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayPaid, Gross: 10_00, Back: 3_50, Moving: 3_00, Denied: 1}},
		{"it went back", `{"id":"pay_1","status":"REFUNDED","value":10,"netValue":10,"refunds":null}`, sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayBack, Gross: 10_00, Back: 10_00}},
		{"somebody deleted it", `{"id":"pay_1","status":"PENDING","value":10,"deleted":true}`, sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayEnded}},
		{"in cash", `{"id":"pay_1","status":"RECEIVED_IN_CASH","value":10}`, sdk.GatewayCharged{ID: "pay_1", State: sdk.GatewayEnded}},
	} {
		if got, err := service.Find(t.Context(), &answers{answer: one.answer}, "pay_1"); err != nil || got != one.want {
			t.Errorf("%s: got %+v, %v", one.why, got, err)
		}
	}
}

func TestChargingSaysEverything(t *testing.T) {
	a := &answers{answer: `{"id":"pay_1","status":"PENDING"}`}
	wanted := sdk.GatewayCharge{Ref: "r", Payer: "cus_1", About: "Fatura 1", Amount: sdk.Money{AmountMinor: 985_05, Currency: "BRL"}, Due: "2027-01-20", Ways: []sdk.PayWay{sdk.PayPix, sdk.PayBoleto}}
	if _, err := service.Charge(t.Context(), a, wanted); err != nil {
		t.Fatal(err)
	}
	// Without a fine or an interest, Asaas would use those of its account, which the invoice does not have.
	want := `{"billingType":"UNDEFINED","customer":"cus_1","daysAfterDueDateToRegistrationCancellation":59,"description":"Fatura 1","dueDate":"2027-01-20","externalReference":"r",` +
		`"fine":{"type":"PERCENTAGE","value":0.00},"interest":{"value":0.00},"value":985.05}`
	if a.sent != want {
		t.Errorf("got %s", a.sent)
	}
	wanted.Ways, wanted.Discount, wanted.Fine, wanted.Interest = wanted.Ways[:1], 10_00, 2_00, 1_00
	if _, err := service.Charge(t.Context(), a, wanted); err != nil {
		t.Fatal(err)
	}
	want = `{"billingType":"PIX","customer":"cus_1","daysAfterDueDateToRegistrationCancellation":59,"description":"Fatura 1","discount":{"dueDateLimitDays":0,"type":"FIXED","value":10.00},` +
		`"dueDate":"2027-01-20","externalReference":"r","fine":{"type":"PERCENTAGE","value":2.00},"interest":{"value":1.00},"value":985.05}`
	if a.sent != want {
		t.Errorf("got %s", a.sent)
	}
}

func TestOnlyTheServiceWarns(t *testing.T) {
	body := []byte(`{"id":"evt_1","event":"PAYMENT_RECEIVED","payment":{"id":"pay_1","externalReference":"r"}}`)
	with := func(token ...string) map[string][]string { return map[string][]string{"Asaas-Access-Token": token} }
	if got, err := service.Warned(with("word"), body, "word"); err != nil || got != (sdk.GatewayWarning{ID: "evt_1", Charge: "pay_1", Ref: "r"}) {
		t.Errorf("got %+v, %v", got, err)
	}
	for why, try := range map[string]struct {
		headers map[string][]string
		body    string
		secret  string
	}{
		"no token":          {nil, string(body), "word"},
		"another token":     {with("words"), string(body), "word"},
		"two tokens":        {with("word", "x"), string(body), "word"},
		"no secret is kept": {with(""), string(body), ""},
		"no event":          {with("word"), `[]`, "word"},
	} {
		if _, err := service.Warned(try.headers, []byte(try.body), try.secret); !errors.Is(err, sdk.ErrGatewayForeign) {
			t.Errorf("%s: got %v", why, err)
		}
	}
}

func TestWhoPays(t *testing.T) {
	a := &answers{answer: `{"id":"cus_1"}`}
	if id, err := service.Payer(t.Context(), a, sdk.GatewayPayer{Ref: "r", Name: "Sol", Document: "11.222.333/0001-81", Email: "a@example.com"}); err != nil || id != "cus_1" ||
		a.sent != `{"cpfCnpj":"11222333000181","email":"a@example.com","externalReference":"r","name":"Sol","notificationDisabled":true}` {
		t.Errorf("got %q, %v, %s", id, err, a.sent)
	}
	for document, want := range map[string]string{"": "asaas.gateway.no_document", "1": "asaas.gateway.wrong_payer"} {
		_, err := service.Payer(t.Context(), &answers{err: &sdk.GatewayRefusal{Status: 400}}, sdk.GatewayPayer{Document: document})
		if refusal, ok := errors.AsType[*sdk.Refusal](err); !ok || refusal.Key != want {
			t.Errorf("%q: got %v", document, err)
		}
	}
}

func TestWhatIsGoneIsNoMistake(t *testing.T) {
	gone := &answers{err: sdk.ErrNotFound}
	if err := errors.Join(service.Cancel(t.Context(), gone, "a/b"), service.Deafen(t.Context(), gone, "x")); err != nil {
		t.Error(err)
	}
	if hears, err := service.Hears(t.Context(), gone, "x"); hears || err != nil {
		t.Errorf("got %v, %v", hears, err)
	}
	if hears, err := service.Hears(t.Context(), &answers{answer: `{"enabled":true,"interrupted":true}`}, "x"); hears || err != nil {
		t.Errorf("got %v, %v", hears, err)
	}
	if !service.IsTest("$aact_hmlg_1") || service.IsTest("$aact_prod_1") || !service.IsTest("") {
		t.Error("only a key of the real environment reaches it")
	}
}

func TestGivingBack(t *testing.T) {
	a := &answers{answer: `{"requestUrl":"https://asaas/refund/1","customer":"cus_1"}`}
	back := sdk.GatewayRefund{Amount: sdk.Money{AmountMinor: 10_05, Currency: "BRL"}, About: "Invoice 1"}
	if link, err := service.Refund(t.Context(), a, sdk.GatewayCharged{ID: "pay_1", Way: sdk.PayPix}, back); err != nil || link != "" ||
		a.method+a.path+a.sent != `POST/payments/pay_1/refund{"description":"Invoice 1","value":10.05}` {
		t.Errorf("got %q, %v, %s %s", link, err, a.path, a.sent)
	}
	boleto := sdk.GatewayCharged{ID: "pay_1", Way: sdk.PayBoleto}
	for _, one := range []struct {
		why, want string
		contacts  []sdk.GatewayContact
	}{
		{"nobody", "", nil},
		{"only a landline", "", []sdk.GatewayContact{{Email: "a@example.com", Phone: "(11) 3333-4444"}}},
		{"no e-mail", "", []sdk.GatewayContact{{Phone: "(11) 98765-4321"}}},
		{"another country", "", []sdk.GatewayContact{{Email: "a@example.com", Phone: "+1 415 955 0100"}, {Phone: "+41 98 765 43 21 1"}}},
		{"the first one with both", `{"email":"b@example.com","mobilePhone":"11987654321"}`, []sdk.GatewayContact{{Email: "a@example.com", Phone: "1133334444"}, {Email: "b@example.com", Phone: "+55 (11) 98765-4321"}}},
		{"one of each", `{"email":"b@example.com","mobilePhone":"11987654321"}`, []sdk.GatewayContact{{Phone: "011 98765-4321"}, {Email: "b@example.com", Phone: "1133334444"}}},
	} {
		a.all, back.Contacts = nil, one.contacts
		link, err := service.Refund(t.Context(), a, boleto, back)
		if lacks, ok := errors.AsType[*sdk.Refusal](err); one.want == "" && (!ok || lacks.Key != "asaas.gateway.refund_contact" || a.all != nil) {
			t.Errorf("%s: got %q, %v, %v", one.why, link, err, a.all)
		}
		if one.want != "" && (err != nil || link != "https://asaas/refund/1" || !slices.Equal(a.all, []string{"GET/payments/pay_1null", "PUT/customers/cus_1" + one.want, "POST/payments/pay_1/bankSlip/refund{}"})) {
			t.Errorf("%s: got %q, %v, %v", one.why, link, err, a.all)
		}
	}
}

func TestPixNeedsAKey(t *testing.T) {
	for answer, want := range map[string]bool{`{"totalCount":0}`: false, `{"totalCount":1}`: true, `{}`: true} {
		if err := service.Ready(t.Context(), &answers{answer: answer}, []sdk.PayWay{sdk.PayPix, sdk.PayBoleto}); (err == nil) != want {
			t.Errorf("%s: got %v", answer, err)
		}
	}
	if err := service.Ready(t.Context(), &answers{answer: `{"totalCount":0}`}, []sdk.PayWay{sdk.PayBoleto}); err != nil {
		t.Errorf("a boleto needs no Pix key: %v", err)
	}
	if err := service.Ready(t.Context(), &answers{err: sdk.ErrGatewayDown}, []sdk.PayWay{sdk.PayPix}); err != nil {
		t.Errorf("nobody knows whether there is a key: %v", err)
	}
}
