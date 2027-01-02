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
	"slices"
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
		Refund: refund, Ready: ready, Whole: []sdk.PayWay{sdk.PayBoleto},
		Again: &sdk.GatewayAgain{Ways: []sdk.PayWay{sdk.PayPix}, First: first, Last: last, Charge: again, Stands: stands, Forget: forget},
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
	body := map[string]any{
		"name": "Core MKT", "url": hook.URL, "email": hook.Email, "enabled": true, "interrupted": false, "apiVersion": 3,
		"authToken": hook.Secret, "sendType": "NON_SEQUENTIALLY", "events": slices.Concat(events, automaticEvents),
	}
	err := call.Do(ctx, "POST", "/webhooks", body, &made)
	if _, refused := errors.AsType[*sdk.GatewayRefusal](err); refused { // An account without the automatic Pix may not hear of it.
		body["events"] = events
		err = call.Do(ctx, "POST", "/webhooks", body, &made)
	}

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
			ID    string `json:"id"`
			Ref   string `json:"externalReference"`
			Payer string `json:"customer"`
		} `json:"payment"`
		Instruction struct {
			Payment string `json:"paymentId"`
		} `json:"paymentInstruction"`
		Authorization struct {
			ID string `json:"id"`
		} `json:"authorization"`
	}
	if err := json.Unmarshal(body, &event); err != nil || event.ID == "" {
		return w, sdk.ErrGatewayForeign
	}

	w = sdk.GatewayWarning{ID: event.ID, Charge: cmp.Or(event.Payment.ID, event.Instruction.Payment, event.Authorization.ID), Ref: event.Payment.Ref}
	if w.Ref == "" { // The code of an authorization makes one without a reference.
		w.Payer = event.Payment.Payer
	}

	return w, nil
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
	if c.Keeps != nil {
		return allow(ctx, call, c)
	}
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
	if sdk.IsID(id) {
		return findAllowed(ctx, call, id)
	}
	var found payment
	err := call.Do(ctx, "GET", "/payments/"+url.PathEscape(id), nil, &found)

	return found.read(), err
}

func cancel(ctx context.Context, call sdk.GatewayCall, id string) error {
	if sdk.IsID(id) {
		return forget(ctx, call, sdk.GatewayKept{ID: id})
	}

	return gone(call.Do(ctx, "DELETE", "/payments/"+url.PathEscape(id), nil, nil))
}

func show(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharged, way sdk.PayWay) (shown sdk.GatewayShown, err error) {
	if sdk.IsID(c.ID) {
		return showAllowed(ctx, call, c.ID)
	}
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

// refund gives money back. That of a boleto starts with a page where the client says in which account they want it, and Asaas only makes
// it for a client with a mobile phone and an e-mail. It gets them here, because nothing else needs the phone.
func refund(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharged, back sdk.GatewayRefund) (string, error) {
	at := "/payments/" + url.PathEscape(c.ID)
	if c.Way != sdk.PayBoleto {
		return "", call.Do(ctx, "POST", at+"/refund", map[string]any{"value": decimal(back.Amount.AmountMinor), "description": back.About}, nil)
	}
	phone, email := "", ""
	for _, one := range back.Contacts {
		if number := mobile(one.Phone); number != "" && one.Email != "" {
			phone, email = number, one.Email // Both of the same person, when somebody has the two.

			break
		} else if phone = cmp.Or(phone, number); email == "" {
			email = one.Email
		}
	}
	if phone == "" || email == "" {
		return "", &sdk.Refusal{Key: "asaas.gateway.refund_contact"}
	}
	var paid struct {
		Customer string `json:"customer"`
	}
	if err := call.Do(ctx, "GET", at, nil, &paid); err != nil {
		return "", err
	}
	if err := call.Do(ctx, "PUT", "/customers/"+url.PathEscape(paid.Customer), map[string]any{"mobilePhone": phone, "email": email}, nil); err != nil {
		return "", err
	}
	var asked struct {
		Link string `json:"requestUrl"`
	}
	err := call.Do(ctx, "POST", at+"/bankSlip/refund", map[string]any{}, &asked)

	return asked.Link, err
}

// mobile is a mobile phone of Brazil as Asaas takes it, without the code of the country, or an empty text.
func mobile(phone string) string {
	digits := strings.Map(func(c rune) rune {
		if c < '0' || c > '9' {
			return -1
		}

		return c
	}, phone)
	if len(digits) == 13 {
		digits = strings.TrimPrefix(digits, "55")
	}
	digits = strings.TrimPrefix(digits, "0")
	if len(digits) != 11 || digits[2] != '9' || strings.HasPrefix(strings.TrimSpace(phone), "+") && !strings.HasPrefix(strings.TrimSpace(phone), "+55") {
		return ""
	}

	return digits
}

// ready looks for a Pix key, without which Asaas makes no code. A key that may not read them says nothing about it.
func ready(ctx context.Context, call sdk.GatewayCall, ways []sdk.PayWay) error {
	if !slices.Contains(ways, sdk.PayPix) {
		return nil
	}
	var found struct {
		Total *int `json:"totalCount"`
	}
	if err := call.Do(ctx, "GET", "/pix/addressKeys?status=ACTIVE&limit=1", nil, &found); err == nil && found.Total != nil && *found.Total == 0 {
		return &sdk.Refusal{Key: "asaas.gateway.no_pix_key"}
	}

	return nil
}
