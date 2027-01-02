// Package examplepay is the connector of docs/gateways.md: a small one that works, for a service that does not exist. No installation
// has it. It has no table and never touches the network: it says what to ask, and the Core asks it.
package examplepay

import (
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
		panic(fmt.Errorf("examplepay: module.json: %w", err)) // The file is part of the program.
	}

	return m
}

func (m module) Manifest() sdk.Manifest { return m.manifest }

func (module) Migrations() []sdk.Migration { return nil }

func (module) Translations() fs.FS { return texts }

func (module) OnTenantEnable(context.Context, string) error { return nil }

func (module) Gateways() []sdk.Gateway {
	return []sdk.Gateway{{
		ID: "examplepay", Name: "Example Pay", Currencies: []string{"BRL", "USD", "EUR"}, Ways: []sdk.PayWay{sdk.PayCard},
		OnlyToday: true, // It knows no discount, fine, or interest, so the Core asks for the amount of each day.
		Live:      "https://api.examplepay.test/v1", Test: "https://sandbox.examplepay.test/v1",
		// A key that is not clearly of the real environment is of the test one, so that nobody charges by mistake.
		IsTest:  func(key string) bool { return !strings.HasPrefix(key, "live_") },
		Sign:    func(key string) (string, string) { return "Authorization", "Bearer " + key },
		Account: account, Listen: listen, Hears: hears, Deafen: deafen, Warned: warned,
		Payer: payer, Charge: charge, Find: find, Cancel: cancel, Show: show, Refund: refund,
	}}
}

// account says whose key it is, so that the person sees the name before they connect it.
func account(ctx context.Context, call sdk.GatewayCall) (sdk.GatewayAccount, error) {
	var found struct {
		Name   string `json:"name"`
		Number string `json:"tax_number"`
	}
	err := call.Do(ctx, "GET", "/account", nil, &found)

	return sdk.GatewayAccount{Name: found.Name, Document: found.Number}, err
}

func listen(ctx context.Context, call sdk.GatewayCall, hook sdk.GatewayHook) (sdk.GatewayListening, error) {
	var made struct {
		ID string `json:"id"`
	}
	err := call.Do(ctx, "POST", "/webhooks", map[string]any{"url": hook.URL, "secret": hook.Secret}, &made)

	return sdk.GatewayListening{ID: made.ID}, err
}

func hears(ctx context.Context, call sdk.GatewayCall, id string) (bool, error) {
	var hook struct {
		Active bool `json:"active"`
	}
	err := call.Do(ctx, "GET", "/webhooks/"+url.PathEscape(id), nil, &hook)
	if errors.Is(err, sdk.ErrNotFound) {
		return false, nil
	}

	return hook.Active, err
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

// warned checks the signature of a warning, and says only which charge it is about. The Core asks the service what happened.
func warned(headers map[string][]string, body []byte, secret string) (sdk.GatewayWarning, error) {
	signature := ""
	for name, values := range headers {
		if strings.EqualFold(name, "Example-Signature") && len(values) == 1 {
			signature = values[0]
		}
	}
	var event struct {
		ID     string `json:"id"`
		Charge struct {
			ID  string `json:"id"`
			Ref string `json:"reference"`
		} `json:"charge"`
	}
	if !sdk.SignedWith(secret, string(body), signature) || json.Unmarshal(body, &event) != nil || event.ID == "" {
		return sdk.GatewayWarning{}, sdk.ErrGatewayForeign
	}

	return sdk.GatewayWarning{ID: event.ID, Charge: event.Charge.ID, Ref: event.Charge.Ref}, nil
}

// payer sends nothing, because this service does not need to know the client.
func payer(context.Context, sdk.GatewayCall, sdk.GatewayPayer) (string, error) { return "", nil }

// charged is a charge as the service answers it. The amounts are in the smallest unit of the currency.
type charged struct {
	ID       string `json:"id"`
	Ref      string `json:"reference"`
	Status   string `json:"status"`
	Page     string `json:"page"`
	Amount   int64  `json:"amount"`
	Fee      int64  `json:"fee"`
	Refunded int64  `json:"refunded"`
	PaidOn   string `json:"paid_on"`
	Arrives  string `json:"arrives_on"`
}

// read says what the charge is for the Core. What this code does not know stays held, and waits for somebody.
func (c charged) read() sdk.GatewayCharged {
	found := sdk.GatewayCharged{ID: c.ID, Ref: c.Ref, Way: sdk.PayCard, Page: c.Page, State: sdk.GatewayHeld}
	switch c.Status {
	case "open":
		found.State = sdk.GatewayWaits

		return found
	case "expired", "canceled":
		found.State = sdk.GatewayEnded

		return found
	case "paid":
		found.State = sdk.GatewayComing // The client paid, and the money of a card takes some days.
	case "arrived":
		found.State = sdk.GatewayPaid
	case "refunded":
		found.State = sdk.GatewayBack
	case "disputed":
		found.Disputed = true
	}
	found.Gross, found.Fee, found.Back, found.PaidOn, found.Day = c.Amount, c.Fee, c.Refunded, c.PaidOn, c.Arrives

	return found
}

// charge makes one. The reference lets the Core recognize it in a warning.
func charge(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharge) (sdk.GatewayCharged, error) {
	var made charged
	err := call.Do(ctx, "POST", "/charges", map[string]any{"reference": c.Ref, "description": c.About, "amount": c.Today, "currency": c.Amount.Currency}, &made)

	return made.read(), err
}

func find(ctx context.Context, call sdk.GatewayCall, id string) (sdk.GatewayCharged, error) {
	var found charged
	err := call.Do(ctx, "GET", "/charges/"+url.PathEscape(id), nil, &found)

	return found.read(), err
}

func cancel(ctx context.Context, call sdk.GatewayCall, id string) error {
	return gone(call.Do(ctx, "DELETE", "/charges/"+url.PathEscape(id), nil, nil))
}

// show gives the page of the service where the client writes the number of the card, which never comes here.
func show(_ context.Context, _ sdk.GatewayCall, c sdk.GatewayCharged, _ sdk.PayWay) (sdk.GatewayShown, error) {
	if !strings.HasPrefix(c.Page, "https://") {
		return sdk.GatewayShown{}, sdk.ErrGatewayDown
	}

	return sdk.GatewayShown{Link: c.Page}, nil
}

// refund asks once. When the answer gets lost, the Core finds out with find, and never asks again.
func refund(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharged, back sdk.GatewayRefund) (string, error) {
	return "", call.Do(ctx, "POST", "/charges/"+url.PathEscape(c.ID)+"/refunds", map[string]any{"amount": back.Amount.AmountMinor}, nil)
}
