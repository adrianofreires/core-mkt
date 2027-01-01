package sdk

import (
	"context"
	"crypto/subtle"
	"errors"
	"slices"
)

// This file has the services that receive money on the internet for an agency (EM-149). One module describes each of them, and
// the Core does the rest in the same way for all: it keeps the key, makes the requests, receives the warnings, and tells the
// module of a record that its client paid. A gateway never sends the money of the agency anywhere.

// GatewayProvider is a [Module] that knows one service or more.
type GatewayProvider interface {
	Module
	Gateways() []Gateway
}

// PayWay is how a client pays.
type PayWay string

// The ways that a page may offer.
const (
	PayPix    PayWay = "pix"    // A code for the application of a bank, which arrives at once.
	PayBoleto PayWay = "boleto" // A slip with a number, which any bank takes.
	PayCard   PayWay = "card"
)

// Gateway is a service such as Asaas or Stripe. Its module has the texts that
// [Gateway.Texts] lists.
type Gateway struct {
	// ID is such as asaas, and Name the proper name, the same in every language.
	ID, Name string
	// Currencies are those in which it charges, and Ways how a client pays with it.
	Currencies []string
	Ways       []PayWay
	// Live and Test are the addresses of the service, with https. Nothing else is ever asked.
	Live, Test string
	// NeedsDocument says that a client without the number of their company or person cannot pay with it.
	NeedsDocument bool
	// IsTest reports whether a key is of the test environment.
	IsTest func(key string) bool
	// Sign is the header with the key.
	Sign func(key string) (header, value string)
	// Account says whose key it is. An [ErrGatewayKey] says that the service does not accept it.
	Account func(ctx context.Context, call GatewayCall) (GatewayAccount, error)
	// Listen asks the service to warn an address of every change, with a secret that only the two know, and returns the ID of
	// that. Hears reports whether it still does, and Deafen ends it.
	Listen func(ctx context.Context, call GatewayCall, hook GatewayHook) (id string, err error)
	Hears  func(ctx context.Context, call GatewayCall, id string) (bool, error)
	Deafen func(ctx context.Context, call GatewayCall, id string) error
	// Warned checks a warning that came, and says what it is about. It is only a hint: the Core always asks the service what
	// happened, so a false one changes nothing. An [ErrGatewayForeign] says that it did not come from the service.
	Warned func(headers map[string][]string, body []byte, secret string) (GatewayWarning, error)
	// Payer makes the client known to the service, or returns an empty text when it does not need that. A client without what the
	// service asks for gives a [Refusal].
	Payer func(ctx context.Context, call GatewayCall, payer GatewayPayer) (id string, err error)
	// Charge creates a charge, and Find reads it again. Cancel ends one that nobody paid, and is no mistake when it already ended.
	Charge func(ctx context.Context, call GatewayCall, charge GatewayCharge) (GatewayCharged, error)
	Find   func(ctx context.Context, call GatewayCall, id string) (GatewayCharged, error)
	Cancel func(ctx context.Context, call GatewayCall, id string) error
	// Refund gives money back to the client, out of the balance of the agency. Only a person asks for it, and once: the Core never
	// repeats it. The link is a page where the client says where they want the money, or empty. Whole are the ways that only give
	// back everything.
	Refund func(ctx context.Context, call GatewayCall, charge GatewayCharged, amount Money, about string) (link string, err error)
	Whole  []PayWay
	// Show returns what the client needs to pay a charge in one way.
	Show func(ctx context.Context, call GatewayCall, charge GatewayCharged, way PayWay) (GatewayShown, error)
}

// Texts are the keys that the module needs, after its ID: what the service is for, what each way costs, the steps to find the
// key, one in each line, what to check when the service refuses the key, and why it refuses to give money back.
func (g *Gateway) Texts() []string {
	all := []string{}
	for _, name := range []string{"about", "how", "key_wrong", "stays", "refund_refused"} {
		all = append(all, "gateway."+g.ID+"_"+name)
	}
	for _, way := range g.Ways {
		all = append(all, "gateway."+g.ID+"_cost_"+string(way))
	}

	return all
}

// Charges reports whether the service charges in a currency.
func (g *Gateway) Charges(currency string) bool { return slices.Contains(g.Currencies, currency) }

// SameSecret compares what a warning brought with what the Core told the service, without saying by the time how much of it is right.
// Nothing is the same as an empty one.
func SameSecret(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// Mistakes of a service.
var (
	// ErrGatewayKey says that the service does not accept the key.
	ErrGatewayKey = errors.New("sdk: the service does not accept the key")
	// ErrGatewayDown says that it did not answer, or not as it should. Somebody tries again later.
	ErrGatewayDown = errors.New("sdk: the service does not answer")
	// ErrGatewayForeign says that a warning did not come from the service.
	ErrGatewayForeign = errors.New("sdk: the warning is not of the service")
)

// GatewayCall makes a request to the service, with the key of the agency, which the module never sees.
type GatewayCall interface {
	// Do sends in as JSON, when there is one, and reads the answer into out, when there is one. path starts with a slash. The
	// error is ErrGatewayKey, ErrNotFound, ErrGatewayDown, or a [GatewayRefusal].
	Do(ctx context.Context, method, path string, in, out any) error
}

// GatewayRefusal is a request that the service understood and refused.
type GatewayRefusal struct {
	// Status is that of HTTP, and Body the answer. It may have data of a client, so it never goes to a log.
	Status int
	Body   []byte
}

func (*GatewayRefusal) Error() string { return "sdk: the service refused the request" }

// GatewayAccount is whose key it is.
type GatewayAccount struct {
	Name     string `json:"name"`
	Document string `json:"document"`
}

// GatewayHook is where the service warns.
type GatewayHook struct{ URL, Email, Secret string }

// GatewayWarning is something that happened. ID is the same when the service repeats it. Charge is the charge, and Ref how the
// Core calls it: the Core ignores those of what it did not charge.
type GatewayWarning struct{ ID, Charge, Ref string }

// GatewayPayer is a client. Ref is how the Core calls it.
type GatewayPayer struct{ Ref, Name, Document, Email string }

// GatewayCharge is what to charge.
type GatewayCharge struct {
	// Ref is how the Core calls it, and Payer the ID that the service gave to the client.
	Ref, Payer, About string
	Amount            Money
	Due               string
	// Ways are those that the client may choose.
	Ways []PayWay
	// Discount is for who pays until Due, and Fine and Interest, in hundredths of a percent, for who pays after it. The interest
	// is of a month.
	Discount       int64
	Fine, Interest int64
}

// GatewayState is the situation of a charge.
type GatewayState string

// The situations. Nobody paid one that waits, so anything that the module does not know is [GatewayHeld].
const (
	GatewayWaits GatewayState = "waits"
	// GatewayPaid is money that is in the balance of the agency, and GatewayComing that the client paid and that is still to come.
	GatewayPaid   GatewayState = "paid"
	GatewayComing GatewayState = "coming"
	GatewayBack   GatewayState = "back" // All of it went back to the client.
	GatewayEnded  GatewayState = "ended"
	GatewayHeld   GatewayState = "held" // The service is looking at it, such as at a card that the client contested.
)

// GatewayCharged is a charge as the service says it is.
type GatewayCharged struct {
	ID, Ref string
	State   GatewayState
	Way     PayWay
	// Gross is what the client paid, and Fee what the service kept of it. PaidOn is when the client paid, and Day when the money
	// reached the balance, or will reach it.
	Gross, Fee  int64
	PaidOn, Day string
	// Disputed says that the client told their bank that they do not recognize the purchase, and that nobody decided yet.
	Disputed bool
	// Back is what went back to the client, Moving what is on its way, and Denied how many times the service gave up.
	Back, Moving int64
	Denied       int
	// Link is the PDF of a boleto, and Page where the client pays with a card. Both are of the service, or empty.
	Link, Page string
}

// GatewayShown is what a client needs to pay.
type GatewayShown struct {
	// Code is what they copy: that of Pix, or the number of a boleto. A card has none.
	Code string `json:"code"`
	// Image is a PNG of the code, in base64, or empty.
	Image string `json:"image,omitempty"`
	// Link is a page or a PDF of the service, or empty.
	Link string `json:"link,omitempty"`
}
