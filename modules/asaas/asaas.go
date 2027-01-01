// Package asaas receives Pix, boletos, and cards through Asaas (EM-149, EM-150). It has no table and never touches the network: it
// says what to ask, and the Core asks it. The addresses and the fields are those of docs.asaas.com, version 3.
package asaas

import (
	"cmp"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

//go:embed module.json
var manifest []byte

//go:embed lang/*.json
var texts embed.FS

type module struct{ manifest sdk.Manifest }

// New returns the module.
func New() sdk.Module {
	m := module{}
	if err := json.Unmarshal(manifest, &m.manifest); err != nil {
		panic(fmt.Errorf("asaas: module.json: %w", err)) // The file is part of the program.
	}

	return m
}

func (m module) Manifest() sdk.Manifest { return m.manifest }

func (module) Migrations() []sdk.Migration { return nil }

func (module) Translations() fs.FS { return texts }

func (module) OnTenantEnable(context.Context, string) error { return nil }

// liveKey is the start of a key of the real environment. Any other is of the test one, so that nobody charges by mistake.
const liveKey = "$aact_prod_"

func (module) Gateways() []sdk.Gateway {
	return []sdk.Gateway{{
		ID: "asaas", Name: "Asaas", Currencies: []string{"BRL"}, Ways: []sdk.PayWay{sdk.PayPix, sdk.PayBoleto, sdk.PayCard},
		NeedsDocument: true,
		Live:          "https://api.asaas.com/v3", Test: "https://api-sandbox.asaas.com/v3",
		IsTest:  func(key string) bool { return !strings.HasPrefix(key, liveKey) },
		Sign:    func(key string) (string, string) { return "access_token", key },
		Account: account, Listen: listen, Hears: hears, Deafen: deafen, Warned: warned,
		Payer: payer, Charge: charge, Find: find, Cancel: cancel, Show: show,
		Refund: refund, Whole: []sdk.PayWay{sdk.PayBoleto},
	}}
}

func account(ctx context.Context, call sdk.GatewayCall) (sdk.GatewayAccount, error) {
	var found struct {
		Name        string `json:"name"`
		CompanyName string `json:"companyName"`
		Document    string `json:"cpfCnpj"`
	}
	if err := call.Do(ctx, "GET", "/myAccount/commercialInfo/", nil, &found); err != nil {
		return sdk.GatewayAccount{}, err
	}

	return sdk.GatewayAccount{Name: cmp.Or(found.CompanyName, found.Name), Document: found.Document}, nil
}

// events are those that may change what the system knows of a charge.
var events = []string{
	"PAYMENT_CONFIRMED", "PAYMENT_RECEIVED", "PAYMENT_OVERDUE", "PAYMENT_DELETED", "PAYMENT_REFUNDED", "PAYMENT_PARTIALLY_REFUNDED",
	"PAYMENT_REFUND_IN_PROGRESS", "PAYMENT_REFUND_DENIED", "PAYMENT_REPROVED_BY_RISK_ANALYSIS",
	"PAYMENT_CHARGEBACK_REQUESTED", "PAYMENT_CHARGEBACK_DISPUTE", "PAYMENT_AWAITING_CHARGEBACK_REVERSAL",
}

func listen(ctx context.Context, call sdk.GatewayCall, hook sdk.GatewayHook) (sdk.GatewayListening, error) {
	var made struct {
		ID string `json:"id"`
	}
	err := call.Do(ctx, "POST", "/webhooks", map[string]any{
		"name": "Core MKT", "url": hook.URL, "email": hook.Email, "enabled": true, "interrupted": false, "apiVersion": 3,
		"authToken": hook.Secret, "sendType": "NON_SEQUENTIALLY", "events": events,
	}, &made)

	return sdk.GatewayListening{ID: made.ID}, err
}

func hears(ctx context.Context, call sdk.GatewayCall, id string) (bool, error) {
	var hook struct {
		Enabled     bool `json:"enabled"`
		Interrupted bool `json:"interrupted"`
	}
	err := call.Do(ctx, "GET", "/webhooks/"+url.PathEscape(id), nil, &hook)
	if errors.Is(err, sdk.ErrNotFound) {
		return false, nil
	}

	return hook.Enabled && !hook.Interrupted, err
}

func deafen(ctx context.Context, call sdk.GatewayCall, id string) error {
	return gone(call.Do(ctx, "DELETE", "/webhooks/"+url.PathEscape(id), nil, nil))
}

// gone is no mistake for what should not be there.
func gone(err error) error {
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}

	return err
}

func warned(headers map[string][]string, body []byte, secret string) (w sdk.GatewayWarning, err error) {
	token := ""
	for name, values := range headers {
		if strings.EqualFold(name, "asaas-access-token") && len(values) == 1 {
			token = values[0]
		}
	}
	if !sdk.SameSecret(token, secret) {
		return w, sdk.ErrGatewayForeign
	}
	var event struct {
		ID      string `json:"id"`
		Payment struct {
			ID  string `json:"id"`
			Ref string `json:"externalReference"`
		} `json:"payment"`
	}
	if err := json.Unmarshal(body, &event); err != nil || event.ID == "" {
		return w, sdk.ErrGatewayForeign
	}

	return sdk.GatewayWarning{ID: event.ID, Charge: event.Payment.ID, Ref: event.Payment.Ref}, nil
}

// payer keeps Asaas from writing to the client: the agency does it, and Asaas charges for each message.
func payer(ctx context.Context, call sdk.GatewayCall, p sdk.GatewayPayer) (string, error) {
	document := sdk.NumberKey(p.Document)
	if document == "" {
		return "", &sdk.Refusal{Key: "asaas.gateway.no_document"}
	}
	var made struct {
		ID string `json:"id"`
	}
	err := call.Do(ctx, "POST", "/customers", map[string]any{
		"name": p.Name, "cpfCnpj": document, "email": p.Email, "externalReference": p.Ref, "notificationDisabled": true,
	}, &made)
	if refusal, ok := errors.AsType[*sdk.GatewayRefusal](err); ok && refusal.Status == 400 {
		return "", &sdk.Refusal{Key: "asaas.gateway.wrong_payer"}
	}

	return made.ID, err
}

func decimal(minor int64) json.Number { return json.Number(sdk.PointText(minor, 2)) }

func percent(hundredths int64) map[string]any {
	return map[string]any{"value": json.Number(sdk.PointText(hundredths, 2)), "type": "PERCENTAGE"}
}

func charge(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharge) (sdk.GatewayCharged, error) {
	kind := "UNDEFINED" // The client chooses among them, in one charge, so nobody pays twice.
	if len(c.Ways) == 1 {
		kind = map[sdk.PayWay]string{sdk.PayPix: "PIX", sdk.PayBoleto: "BOLETO", sdk.PayCard: "CREDIT_CARD"}[c.Ways[0]]
	}
	about := []rune(c.About)
	// Fine and interest always go, also as zero: without them, Asaas uses those of the account.
	body := map[string]any{
		"customer": c.Payer, "billingType": kind, "value": decimal(c.Amount.AmountMinor), "dueDate": c.Due, "daysAfterDueDateToRegistrationCancellation": 59, "description": string(about[:min(len(about), 500)]),
		"externalReference": c.Ref, "fine": percent(c.Fine), "interest": map[string]any{"value": json.Number(sdk.PointText(c.Interest, 2))},
	}
	if c.Discount > 0 {
		body["discount"] = map[string]any{"value": decimal(c.Discount), "dueDateLimitDays": 0, "type": "FIXED"}
	}
	var made payment
	err := call.Do(ctx, "POST", "/payments", body, &made)

	return made.read(), err
}

type payment struct {
	ID          string      `json:"id"`
	Ref         string      `json:"externalReference"`
	Status      string      `json:"status"`
	Kind        string      `json:"billingType"`
	Value       json.Number `json:"value"`
	Net         json.Number `json:"netValue"`
	PaidOn      string      `json:"paymentDate"`
	SentOn      string      `json:"clientPaymentDate"`
	CreditedOn  string      `json:"creditDate"`
	ConfirmedOn string      `json:"confirmedDate"`
	Deleted     bool        `json:"deleted"`
	Slip        string      `json:"bankSlipUrl"`
	Page        string      `json:"invoiceUrl"`
	ExpectedOn  string      `json:"estimatedCreditDate"`
	Refunds     []struct {
		Status string      `json:"status"`
		Value  json.Number `json:"value"`
	} `json:"refunds"`
}

func (p payment) read() sdk.GatewayCharged {
	c := sdk.GatewayCharged{ID: p.ID, Ref: p.Ref, State: sdk.GatewayHeld, Link: p.Slip, Page: p.Page, Way: map[string]sdk.PayWay{"PIX": sdk.PayPix, "BOLETO": sdk.PayBoleto, "CREDIT_CARD": sdk.PayCard, "DEBIT_CARD": sdk.PayCard}[p.Kind]}
	switch {
	case p.Deleted, p.Status == "RECEIVED_IN_CASH": // Somebody said in Asaas that they were paid in another way.
		c.State = sdk.GatewayEnded
	case p.Status == "PENDING", p.Status == "OVERDUE":
		c.State = sdk.GatewayWaits
	case p.Status == "RECEIVED":
		c.State = sdk.GatewayPaid
	case p.Status == "CONFIRMED":
		c.State = sdk.GatewayComing
	case p.Status == "REFUNDED":
		c.State = sdk.GatewayBack
	case strings.Contains(p.Status, "CHARGEBACK"):
		c.Disputed = true
	}
	for _, one := range p.Refunds {
		switch one.Status {
		case "DONE":
			c.Back += minor(one.Value)
		case "CANCELLED":
			c.Denied++
		default:
			c.Moving += minor(one.Value)
		}
	}
	if c.State == sdk.GatewayBack { // A purchase that the client contested has no refund in the list.
		c.Back, c.Moving = minor(p.Value), 0
	}
	if c.State != sdk.GatewayWaits && c.State != sdk.GatewayEnded {
		c.Gross = minor(p.Value)
		c.Fee = max(0, c.Gross-minor(p.Net))
		c.Day = cmp.Or(p.CreditedOn, p.ExpectedOn, p.PaidOn, p.ConfirmedOn)
		c.PaidOn = cmp.Or(p.SentOn, p.PaidOn, p.ConfirmedOn, c.Day)
	}

	return c
}

// minor reads a number such as 94.51 as 9451, without ever being a fraction in between.
func minor(n json.Number) int64 {
	money, _ := sdk.ReadMoney(n.String() + " BRL")

	return money.AmountMinor
}

func find(ctx context.Context, call sdk.GatewayCall, id string) (sdk.GatewayCharged, error) {
	var found payment
	err := call.Do(ctx, "GET", "/payments/"+url.PathEscape(id), nil, &found)

	return found.read(), err
}

func cancel(ctx context.Context, call sdk.GatewayCall, id string) error {
	return gone(call.Do(ctx, "DELETE", "/payments/"+url.PathEscape(id), nil, nil))
}

func show(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharged, way sdk.PayWay) (shown sdk.GatewayShown, err error) {
	at := "/payments/" + url.PathEscape(c.ID)
	if way == sdk.PayPix {
		var code struct {
			Image   string `json:"encodedImage"`
			Payload string `json:"payload"`
		}
		err = call.Do(ctx, "GET", at+"/pixQrCode", nil, &code)

		return sdk.GatewayShown{Code: code.Payload, Image: code.Image}, err
	}
	if way == sdk.PayCard { // The number of a card never comes here: the client writes it on the page of Asaas.
		if !strings.HasPrefix(c.Page, "https://") {
			return shown, sdk.ErrGatewayDown
		}

		return sdk.GatewayShown{Link: c.Page}, nil
	}
	if way != sdk.PayBoleto {
		return shown, sdk.ErrNotFound
	}
	var line struct {
		Number string `json:"identificationField"`
	}
	err = call.Do(ctx, "GET", at+"/identificationField", nil, &line)

	return sdk.GatewayShown{Code: line.Number, Link: c.Link}, err
}

// refund gives money back. That of a boleto starts with a page where the client says in which account they want it.
func refund(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharged, amount sdk.Money, about string) (string, error) {
	at := "/payments/" + url.PathEscape(c.ID)
	if c.Way == sdk.PayBoleto {
		var asked struct {
			Link string `json:"requestUrl"`
		}
		err := call.Do(ctx, "POST", at+"/bankSlip/refund", map[string]any{}, &asked)

		return asked.Link, err
	}

	return "", call.Do(ctx, "POST", at+"/refund", map[string]any{"value": decimal(amount.AmountMinor), "description": about}, nil)
}
