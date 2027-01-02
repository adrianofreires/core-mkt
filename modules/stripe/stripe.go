// Package stripe receives cards through Stripe, in many currencies (EM-151). It has no table and never touches the network: it says
// what to ask, and the Core asks it. The addresses and the fields are those of docs.stripe.com, in the version of [version].
package stripe

import (
	"cmp"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strconv"
	"strings"
	"time"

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
		panic(fmt.Errorf("stripe: module.json: %w", err)) // The file is part of the program.
	}

	return m
}

func (m module) Manifest() sdk.Manifest { return m.manifest }

func (module) Migrations() []sdk.Migration { return nil }

func (module) Translations() fs.FS { return texts }

func (module) OnTenantEnable(context.Context, string) error { return nil }

const (
	// version is that of the answers, whatever the account of the agency uses. The code for the browser is of the same one.
	version = "2026-12-16.endive"
	address = "https://api.stripe.com/v1"
	code    = "https://js.stripe.com"
	// reference is how a charge says which one of the Core it is.
	reference = "core_mkt"
)

// currencies are those whose smallest unit is the same here and there. Stripe has more, and some of them, such as COP, count in another way.
var currencies = []string{
	"USD", "EUR", "BRL", "GBP", "CAD", "AUD", "NZD", "CHF", "MXN", "ARS", "CLP", "PEN", "UYU", "PYG", "BOB", "JPY", "SEK", "NOK", "DKK", "PLN", "CZK", "SGD", "HKD", "ILS", "ZAR", "INR", "AED",
}

// isLive reports whether a key is of the real environment. Any other is of the test one, so that nobody charges by mistake.
func isLive(key string) bool {
	_, rest, _ := strings.Cut(key, "_")

	return strings.HasPrefix(rest, "live_")
}

func (module) Gateways() []sdk.Gateway {
	return []sdk.Gateway{{
		ID: "stripe", Name: "Stripe", Currencies: currencies, Ways: []sdk.PayWay{sdk.PayCard},
		Exchanges: true, OnlyToday: true,
		Live: address, Test: address, Headers: map[string]string{"Stripe-Version": version},
		IsTest: func(key string) bool { return !isLive(key) },
		Sign:   func(key string) (string, string) { return "Authorization", "Bearer " + key },
		Inside: &sdk.GatewayInside{
			Kind: sdk.FormStripe, Ways: []sdk.PayWay{sdk.PayCard}, Script: code + "/endive/stripe.js",
			Scripts:  []string{code, "https://*.js.stripe.com"},
			Frames:   []string{code, "https://*.js.stripe.com", "https://hooks.stripe.com"},
			Connects: []string{"https://api.stripe.com"},
			Fits: func(public, key string) bool {
				return strings.HasPrefix(public, "pk_") && isLive(public) == isLive(key)
			},
			Pair: pair,
		},
		Account: account, Listen: listen, Hears: hears, Deafen: deafen, Warned: warned,
		Payer: payer, Charge: charge, Find: find, Cancel: cancel, Show: show, Refund: refund, Ready: ready,
		Again: &sdk.GatewayAgain{Ways: []sdk.PayWay{sdk.PayCard}, Charge: again, Forget: forget},
	}}
}

// form writes the fields of a request, in pairs.
func form(pairs ...string) url.Values {
	fields := url.Values{}
	for at := 0; at+1 < len(pairs); at += 2 {
		fields.Add(pairs[at], pairs[at+1])
	}

	return fields
}

// account says whose key it is. A key with few permissions may not say it, and then the balance tells that it works.
func account(ctx context.Context, call sdk.GatewayCall) (sdk.GatewayAccount, error) {
	var found struct {
		ID       string `json:"id"`
		Email    string `json:"email"`
		Business struct {
			Name string `json:"name"`
		} `json:"business_profile"`
		Settings struct {
			Dashboard struct {
				Name string `json:"display_name"`
			} `json:"dashboard"`
		} `json:"settings"`
	}
	err := call.Do(ctx, "GET", "/account", nil, &found)
	if errors.Is(err, sdk.ErrGatewayKey) {
		return sdk.GatewayAccount{}, call.Do(ctx, "GET", "/balance", nil, nil)
	}

	return sdk.GatewayAccount{Name: cmp.Or(found.Settings.Dashboard.Name, found.Business.Name, found.Email), Document: found.ID}, err
}

// pair starts a payment that nobody will make, and reads it with the public key, which only works in the same account. It also proves that
// the other key may charge.
func pair(ctx context.Context, call, public sdk.GatewayCall) error {
	var made intent
	fields := form("amount", "100", "currency", "usd", "allowed_payment_method_types[]", "card", "description", "Core MKT")
	if err := call.Do(ctx, "POST", "/payment_intents", sdk.GatewayForm{Fields: fields}, &made); err != nil {
		return err
	}
	at := "/payment_intents/" + url.PathEscape(made.ID)
	read := public.Do(ctx, "GET", at+"?"+form("client_secret", made.Secret).Encode(), nil, nil)
	if err := cancel(ctx, call, made.ID); err != nil {
		return err
	}
	if _, refused := errors.AsType[*sdk.GatewayRefusal](read); refused || errors.Is(read, sdk.ErrGatewayKey) || errors.Is(read, sdk.ErrNotFound) {
		return sdk.ErrGatewayForeign
	}

	return read
}

// events are those that may change what the system knows of a charge.
var events = []string{
	"payment_intent.succeeded", "payment_intent.processing", "payment_intent.canceled", "charge.refunded", "refund.updated", "refund.failed",
	"charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed", "charge.dispute.funds_withdrawn", "charge.dispute.funds_reinstated",
}

const hooks = "/webhook_endpoints"

func listen(ctx context.Context, call sdk.GatewayCall, hook sdk.GatewayHook) (sdk.GatewayListening, error) {
	fields := form("url", hook.URL, "api_version", version, "description", "Core MKT")
	for _, event := range events {
		fields.Add("enabled_events[]", event)
	}
	var made struct {
		ID     string `json:"id"`
		Secret string `json:"secret"`
	}
	err := call.Do(ctx, "POST", hooks, sdk.GatewayForm{Fields: fields}, &made)

	return sdk.GatewayListening{ID: made.ID, Secret: made.Secret}, err
}

func hears(ctx context.Context, call sdk.GatewayCall, id string) (bool, error) {
	var hook struct {
		Status string `json:"status"`
	}
	err := call.Do(ctx, "GET", hooks+"/"+url.PathEscape(id), nil, &hook)
	if errors.Is(err, sdk.ErrNotFound) {
		return false, nil
	}

	return hook.Status == "enabled", err
}

func deafen(ctx context.Context, call sdk.GatewayCall, id string) error {
	err := call.Do(ctx, "DELETE", hooks+"/"+url.PathEscape(id), nil, nil)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}

	return err
}

// warned checks the signature of a warning. An old one that somebody sends again is only a hint too, so its time does not matter.
func warned(headers map[string][]string, body []byte, secret string) (w sdk.GatewayWarning, err error) {
	header := ""
	for name, values := range headers {
		if strings.EqualFold(name, "stripe-signature") && len(values) == 1 {
			header = values[0]
		}
	}
	at, signed := "", []string{}
	for one := range strings.SplitSeq(header, ",") {
		switch name, value, _ := strings.Cut(strings.TrimSpace(one), "="); name {
		case "t":
			at = value
		case "v1": // There are two for a day, when somebody changes the secret.
			signed = append(signed, value)
		}
	}
	ours := false
	for _, one := range signed {
		ours = ours || sdk.SignedWith(secret, at+"."+string(body), one)
	}
	if !ours {
		return w, sdk.ErrGatewayForeign
	}
	var event struct {
		ID   string `json:"id"`
		Data struct {
			Object struct {
				ID       string            `json:"id"`
				Kind     string            `json:"object"`
				Intent   string            `json:"payment_intent"`
				Metadata map[string]string `json:"metadata"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &event); err != nil || event.ID == "" {
		return w, sdk.ErrGatewayForeign
	}
	w = sdk.GatewayWarning{ID: event.ID, Charge: event.Data.Object.Intent}
	if event.Data.Object.Kind == "payment_intent" {
		w.Charge, w.Ref = event.Data.Object.ID, event.Data.Object.Metadata[reference]
	}

	return w, nil
}

// payer needs nothing: a card pays without a customer there, and Stripe learns only what the client writes in its own form. Who allows the
// next charges gets one that says nothing about them: see [customer].
func payer(context.Context, sdk.GatewayCall, sdk.GatewayPayer) (string, error) { return "", nil }

func charge(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharge) (sdk.GatewayCharged, error) {
	fields, payer := asked(c), ""
	if c.Keeps != nil {
		var err error
		if payer, err = customer(ctx, call, c.Ref); err != nil {
			return sdk.GatewayCharged{}, err
		}
		fields.Set("customer", payer)
		fields.Set("setup_future_usage", "off_session")
	}
	var made intent
	err := call.Do(ctx, "POST", "/payment_intents", sdk.GatewayForm{Once: c.Ref, Fields: fields}, &made)
	charged := made.read(nil)
	charged.Kept.Payer = payer

	return charged, err
}

func asked(c sdk.GatewayCharge) url.Values {
	about := []rune(c.About)

	return form(
		"amount", strconv.FormatInt(c.Today, 10), "currency", strings.ToLower(c.Amount.Currency), "allowed_payment_method_types[]", "card",
		"description", string(about[:min(len(about), 500)]), "metadata["+reference+"]", c.Ref,
	)
}

const customers = "/customers"

// customer makes one for each yes of a client, so that deleting it erases exactly the card of that yes. Stripe learns no name from here.
func customer(ctx context.Context, call sdk.GatewayCall, ref string) (string, error) {
	var made struct {
		ID string `json:"id"`
	}
	err := call.Do(ctx, "POST", customers, sdk.GatewayForm{Once: ref + "-payer", Fields: form("description", "Core MKT", "metadata["+reference+"]", ref)}, &made)

	return made.ID, err
}

// forget deletes the customer, and Stripe erases the card with it.
func forget(ctx context.Context, call sdk.GatewayCall, kept sdk.GatewayKept) error {
	err := call.Do(ctx, "DELETE", customers+"/"+url.PathEscape(kept.Payer), nil, nil)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}

	return err
}

// ready proves that the key may keep a card, so that no client finds out first that it may not.
func ready(ctx context.Context, call sdk.GatewayCall, _ []sdk.PayWay) error {
	id, err := customer(ctx, call, sdk.NewID())
	if err == nil {
		if err = forget(ctx, call, sdk.GatewayKept{Payer: id}); err == nil {
			err = call.Do(ctx, "GET", "/payment_methods?limit=1", nil, nil)
		}
	}
	if errors.Is(err, sdk.ErrGatewayKey) {
		return &sdk.Refusal{Key: "stripe.gateway.stripe_key_wrong"}
	}

	return err
}

// again charges a card that the client left. When the bank refuses, or wants the client there, the charge ends at once.
func again(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharge, kept sdk.GatewayKept) (sdk.GatewayCharged, error) {
	fields := asked(c)
	fields.Set("customer", kept.Payer)
	fields.Set("payment_method", kept.ID)
	fields.Set("off_session", "true")
	fields.Set("confirm", "true")
	var made struct { // Only [find] reads the rest: here the payment comes as an ID alone.
		ID string `json:"id"`
	}
	err := call.Do(ctx, "POST", "/payment_intents", sdk.GatewayForm{Once: c.Ref, Fields: fields}, &made)
	if refusal, ok := errors.AsType[*sdk.GatewayRefusal](err); ok {
		var said struct {
			Error struct {
				Intent struct {
					ID string `json:"id"`
				} `json:"payment_intent"`
			} `json:"error"`
		}
		if json.Unmarshal(refusal.Body, &said) == nil && said.Error.Intent.ID != "" {
			if failed := cancel(ctx, call, said.Error.Intent.ID); failed != nil && !isRefusal(failed) { // It is already over, or nobody knows.
				return sdk.GatewayCharged{}, failed
			}
		}
	}

	return sdk.GatewayCharged{ID: made.ID}, err
}

func isRefusal(err error) bool {
	_, ok := errors.AsType[*sdk.GatewayRefusal](err)

	return ok
}

// move is what happened to the balance.
type move struct {
	Amount      int64  `json:"amount"`
	Fee         int64  `json:"fee"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
	AvailableOn int64  `json:"available_on"`
}

type intent struct {
	ID       string            `json:"id"`
	Secret   string            `json:"client_secret"`
	Status   string            `json:"status"`
	Metadata map[string]string `json:"metadata"`
	Future   string            `json:"setup_future_usage"`
	Customer string            `json:"customer"`
	Method   json.RawMessage   `json:"payment_method"` // Its ID, or all of it.
	Charge   *struct {
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
		Created  int64  `json:"created"`
		Disputed bool   `json:"disputed"`
		Move     *move  `json:"balance_transaction"`
		Refunds  struct {
			Data []struct {
				Amount int64  `json:"amount"`
				Status string `json:"status"`
				Move   *move  `json:"balance_transaction"`
			} `json:"data"`
		} `json:"refunds"`
	} `json:"latest_charge"`
}

// dispute is a purchase that the client does not recognize. An inquiry, whose status starts with warning, moves no money.
type dispute struct {
	Amount int64  `json:"amount"`
	Status string `json:"status"`
	Moves  []move `json:"balance_transactions"`
}

func (p intent) read(disputes []dispute) sdk.GatewayCharged {
	c := sdk.GatewayCharged{ID: p.ID, Ref: p.Metadata[reference], State: sdk.GatewayHeld, Way: sdk.PayCard}
	switch p.Status {
	case "requires_payment_method", "requires_confirmation", "requires_action":
		c.State = sdk.GatewayWaits
	case "canceled":
		c.State = sdk.GatewayEnded
	}
	if p.Status != "succeeded" || p.Charge == nil {
		return c
	}
	c.Kept = p.kept()
	paid := p.Charge
	c.State, c.Gross, c.PaidAt = sdk.GatewayComing, paid.Amount, time.Unix(paid.Created, 0)
	exchanged := false
	if paid.Move != nil { // It is there some seconds after the payment.
		c.Fee, c.Day = paid.Move.Fee, time.Unix(paid.Move.AvailableOn, 0).UTC().Format(time.DateOnly)
		if exchanged = !strings.EqualFold(paid.Move.Currency, paid.Currency); exchanged {
			c.Settled = sdk.Money{AmountMinor: paid.Move.Amount, Currency: strings.ToUpper(paid.Move.Currency)}
		}
		if paid.Move.Status == "available" {
			c.State = sdk.GatewayPaid
		}
	}
	left := func(m *move) { // What a move took from the balance.
		if exchanged && m != nil {
			c.SettledBack -= m.Amount
		}
	}
	for _, one := range paid.Refunds.Data {
		switch one.Status {
		case "succeeded":
			c.Back += one.Amount
			left(one.Move)
		case "failed", "canceled":
			c.Denied++
		default:
			c.Moving += one.Amount
		}
	}
	for _, one := range disputes {
		switch one.Status {
		case "needs_response", "under_review", "appeal_needs_response", "appeal_under_review":
			c.Disputed = true
		case "lost":
			c.Back = min(c.Gross, c.Back+one.Amount)
			for _, each := range one.Moves {
				left(&each)
			}
		}
	}
	if c.Disputed {
		c.State = sdk.GatewayHeld
	} else if c.Back >= c.Gross {
		c.State = sdk.GatewayBack
	}

	return c
}

// kept is the card of who allowed the next charges.
func (p intent) kept() (k sdk.GatewayKept) {
	var method struct {
		ID   string `json:"id"`
		Card struct {
			Brand string `json:"brand"`
			Last  string `json:"last4"`
		} `json:"card"`
	}
	if p.Future != "off_session" || p.Customer == "" || json.Unmarshal(p.Method, &method) != nil || method.ID == "" {
		return k
	}
	k = sdk.GatewayKept{Payer: p.Customer, ID: method.ID, Label: method.Card.Last}
	if brand := method.Card.Brand; brand != "" {
		name := map[string]string{"amex": "American Express", "diners": "Diners Club", "jcb": "JCB", "unionpay": "UnionPay"}[brand]
		k.Label = cmp.Or(name, strings.ToUpper(brand[:1])+brand[1:]) + " " + method.Card.Last
	}

	return k
}

func find(ctx context.Context, call sdk.GatewayCall, id string) (sdk.GatewayCharged, error) {
	var found intent
	wanted := form("expand[]", "payment_method", "expand[]", "latest_charge.balance_transaction", "expand[]", "latest_charge.refunds.data.balance_transaction").Encode()
	if err := call.Do(ctx, "GET", "/payment_intents/"+url.PathEscape(id)+"?"+wanted, nil, &found); err != nil {
		return sdk.GatewayCharged{}, err
	}
	var all struct {
		Data []dispute `json:"data"`
	}
	if found.Charge != nil && found.Charge.Disputed {
		if err := call.Do(ctx, "GET", "/disputes?"+form("payment_intent", id, "limit", "100").Encode(), nil, &all); err != nil {
			return sdk.GatewayCharged{}, err
		}
	}

	return found.read(all.Data), nil
}

func cancel(ctx context.Context, call sdk.GatewayCall, id string) error {
	err := call.Do(ctx, "POST", "/payment_intents/"+url.PathEscape(id)+"/cancel", sdk.GatewayForm{}, nil)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}

	return err
}

// show returns the secret with which the form of Stripe pays this charge. The number of a card never comes here.
func show(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharged, way sdk.PayWay) (sdk.GatewayShown, error) {
	if way != sdk.PayCard {
		return sdk.GatewayShown{}, sdk.ErrNotFound
	}
	var found intent
	err := call.Do(ctx, "GET", "/payment_intents/"+url.PathEscape(c.ID), nil, &found)
	if err == nil && found.Secret == "" {
		err = sdk.ErrGatewayDown
	}

	return sdk.GatewayShown{Secret: found.Secret}, err
}

func refund(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharged, back sdk.GatewayRefund) (string, error) {
	return "", call.Do(ctx, "POST", "/refunds", sdk.GatewayForm{Fields: form("payment_intent", c.ID, "amount", strconv.FormatInt(back.Amount.AmountMinor, 10))}, nil)
}
