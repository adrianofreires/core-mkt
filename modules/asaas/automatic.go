package asaas

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the automatic Pix (EM-155). One code pays the first invoice and asks the bank of the client to allow the next ones, which
// Asaas calls an authorization. Its ID is a UUID, and that of a payment is not, so the ID of a charge says which of the two it is.

// Asaas takes each charge between 10 and 2 days with work before it is due. These count every day, and even the longest holidays of the
// banks leave 2 with work in the last one.
const first, last = 8, 6

// automaticEvents are those that may change what the client allowed, or a charge by it.
var automaticEvents = []string{
	"PIX_AUTOMATIC_RECURRING_AUTHORIZATION_ACTIVATED", "PIX_AUTOMATIC_RECURRING_AUTHORIZATION_CANCELLED",
	"PIX_AUTOMATIC_RECURRING_AUTHORIZATION_EXPIRED", "PIX_AUTOMATIC_RECURRING_AUTHORIZATION_REFUSED",
	"PIX_AUTOMATIC_RECURRING_PAYMENT_INSTRUCTION_REFUSED", "PIX_AUTOMATIC_RECURRING_PAYMENT_INSTRUCTION_CANCELLED",
}

const (
	authorizations = "/pix/automatic/authorizations"
	instructions   = "/pix/automatic/paymentInstructions"
	// codeLasts is for how many seconds a client may pay the first code. Its amount is that of one day.
	codeLasts = 24 * 60 * 60
)

type authorization struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Payer   string `json:"customerId"`
	Payload string `json:"payload"`
	Image   string `json:"encodedImage"`
}

// live reports whether the client may still allow it, or already did.
func (a authorization) live() bool { return a.Status == "CREATED" || a.Status == "ACTIVE" }

func (a authorization) kept() sdk.GatewayKept {
	return sdk.GatewayKept{Payer: a.Payer, ID: a.ID}
}

// allow makes the code. The client gets a customer of their own there, because the first payment comes without our reference, and the
// customer is what says which yes it is of.
func allow(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharge) (made sdk.GatewayCharged, err error) {
	who, err := payer(ctx, call, c.Keeps.Who)
	if err != nil {
		return made, err
	}
	every := "MONTHLY"
	if c.Keeps.Yearly {
		every = "ANNUALLY"
	}
	var a authorization
	err = call.Do(ctx, "POST", authorizations, map[string]any{
		"customerId": who, "contractId": strings.ReplaceAll(c.Ref, "-", ""), "description": cut(c.Keeps.About, 35), "frequency": every, "startDate": c.Due,
		// The bank does not let the client choose a limit under what they allowed here, or the next charge would fail.
		"minLimitValue": decimal(c.Keeps.UpTo), "paymentCreationMode": "MANUAL", "retryPolicy": "NOT_ALLOWED",
		"immediateQrCode": map[string]any{"expirationSeconds": codeLasts, "originalValue": decimal(c.Today), "description": cut(c.About, 140)},
	}, &a)
	if _, refused := errors.AsType[*sdk.GatewayRefusal](err); refused || errors.Is(err, sdk.ErrGatewayKey) {
		err = errors.Join(sdk.ErrGatewayKeeps, call.Do(ctx, "DELETE", customers+url.PathEscape(who), nil, nil))
	}
	a.Payer = who

	return sdk.GatewayCharged{ID: a.ID, State: sdk.GatewayWaits, Kept: a.kept()}, err
}

func cut(text string, most int) string {
	letters := []rune(text)

	return string(letters[:min(len(letters), most)])
}

func authorized(ctx context.Context, call sdk.GatewayCall, id string) (a authorization, err error) {
	err = call.Do(ctx, "GET", authorizations+"/"+url.PathEscape(id), nil, &a)

	return a, err
}

const customers = "/customers/"

type payments struct {
	Data []payment `json:"data"`
}

// firstOf is the payment of the first code, or nil. Ours have a reference, and it has none.
func firstOf(ctx context.Context, call sdk.GatewayCall, who string) (*payment, error) {
	var all payments
	if err := call.Do(ctx, "GET", "/payments?"+url.Values{"customer": {who}, "limit": {"100"}}.Encode(), nil, &all); err != nil {
		return nil, err
	}
	for i := range all.Data {
		if all.Data[i].Ref == "" {
			return &all.Data[i], nil
		}
	}

	return nil, nil
}

// findAllowed reads the first payment, and what the bank of the client said about the next ones, which comes after it.
func findAllowed(ctx context.Context, call sdk.GatewayCall, id string) (found sdk.GatewayCharged, err error) {
	a, err := authorized(ctx, call, id)
	if err != nil {
		return found, err
	}
	paid, err := firstOf(ctx, call, a.Payer)
	if err != nil {
		return found, err
	}
	if paid != nil {
		found = paid.read()
	}
	if paid == nil || found.State == sdk.GatewayWaits {
		found = sdk.GatewayCharged{ID: id, State: sdk.GatewayWaits, Way: sdk.PayPix}
		if !a.live() {
			found.State = sdk.GatewayEnded
		}

		return found, nil
	}
	switch a.Status {
	case "ACTIVE":
		found.Kept = a.kept()
	case "CREATED":
		found.Deciding = true
	default:
		found.NotKept = true
	}

	return found, nil
}

func showAllowed(ctx context.Context, call sdk.GatewayCall, id string) (sdk.GatewayShown, error) {
	a, err := authorized(ctx, call, id)
	if err == nil && a.Payload == "" {
		err = sdk.ErrGatewayDown
	}

	return sdk.GatewayShown{Code: a.Payload, Image: a.Image}, err
}

// again asks the bank of the client to pay on the day when the charge is due. Asaas does not recognize a request that comes twice, so this
// looks for the first one.
func again(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharge, kept sdk.GatewayKept) (sdk.GatewayCharged, error) {
	var all payments
	if err := call.Do(ctx, "GET", "/payments?"+url.Values{"externalReference": {c.Ref}}.Encode(), nil, &all); err != nil {
		return sdk.GatewayCharged{}, err
	}
	if len(all.Data) > 0 {
		return all.Data[0].read(), nil
	}
	var made payment
	err := call.Do(ctx, "POST", "/payments", map[string]any{
		"customer": kept.Payer, "billingType": "PIX", "value": decimal(c.Today), "dueDate": c.Due, "description": cut(c.About, 500),
		"externalReference": c.Ref, "pixAutomaticAuthorizationId": kept.ID, "fine": percent(0), "interest": map[string]any{"value": 0},
	}, &made)

	return made.read(), err
}

// stands looks at what the bank of the client said. It may take a moment to say the first thing.
func stands(ctx context.Context, call sdk.GatewayCall, id string) (bool, error) {
	var said struct {
		Data []struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := call.Do(ctx, "GET", instructions+"?"+url.Values{"paymentId": {id}}.Encode(), nil, &said); err != nil {
		return false, err
	}
	for _, one := range said.Data {
		if one.Status != "REFUSED" && one.Status != "CANCELLED" {
			return true, nil
		}
	}

	return len(said.Data) == 0, nil
}

// forget ends the authorization, and with it whatever the bank was about to pay. A customer who never paid goes too, and one who did stays,
// because their payments are of the accounts of the agency.
func forget(ctx context.Context, call sdk.GatewayCall, kept sdk.GatewayKept) error {
	a, err := authorized(ctx, call, kept.ID)
	if err != nil {
		return gone(err)
	}
	if a.live() {
		if err := gone(call.Do(ctx, "DELETE", authorizations+"/"+url.PathEscape(kept.ID), nil, nil)); err != nil {
			return err
		}
	}
	var all payments
	if err := call.Do(ctx, "GET", "/payments?"+url.Values{"customer": {a.Payer}, "limit": {"1"}}.Encode(), nil, &all); err != nil || len(all.Data) > 0 {
		return err
	}

	return gone(call.Do(ctx, "DELETE", customers+url.PathEscape(a.Payer), nil, nil))
}
