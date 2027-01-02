package sdk

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/url"
	"slices"
	"time"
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
	// Exchanges says that the service charges in any of those currencies, and gives the agency another one: see
	// [GatewayCharged.Settled]. Then the money may go to an account in another currency than that of the record.
	Exchanges bool
	// OnlyToday says that a charge is of the amount of one day, because the service knows no discount, fine, or interest. The Core makes
	// another one when the amount changes.
	OnlyToday bool
	// Headers go in every request, such as the version of the service.
	Headers map[string]string
	// Inside is the form of the service in the page of the agency, or nil.
	Inside *GatewayInside
	// NeedsDocument says that a client without the number of their company or person cannot pay with it.
	NeedsDocument bool
	// IsTest reports whether a key is of the test environment.
	IsTest func(key string) bool
	// Sign is the header with the key.
	Sign func(key string) (header, value string)
	// Account says whose key it is. An [ErrGatewayKey] says that the service does not accept it.
	Account func(ctx context.Context, call GatewayCall) (GatewayAccount, error)
	// Listen asks the service to warn an address of every change, with a secret that only the two know. Hears reports whether it still
	// does, and Deafen ends it.
	Listen func(ctx context.Context, call GatewayCall, hook GatewayHook) (GatewayListening, error)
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
	// back everything. A [Refusal] says what is missing, before the service hears of anything.
	Refund func(ctx context.Context, call GatewayCall, charge GatewayCharged, refund GatewayRefund) (link string, err error)
	Whole  []PayWay
	// Ready says what the account of the agency still lacks for these ways, as a [Refusal], so that no client finds it first. It may
	// be nil.
	Ready func(ctx context.Context, call GatewayCall, ways []PayWay) error
	// Again charges a client who allowed it once, without them there (EM-154), or is nil.
	Again *GatewayAgain
	// Show returns what the client needs to pay a charge in one way.
	Show func(ctx context.Context, call GatewayCall, charge GatewayCharged, way PayWay) (GatewayShown, error)
}

// GatewayInside is a form that a service draws in the page of the agency, so that a client pays without leaving it, and what they write
// goes only to the service. Nothing is charged before they send it.
type GatewayInside struct {
	// Kind is the form, which the Core knows how to draw.
	Kind string
	Ways []PayWay
	// Script is the address of the code of the service. Scripts, Frames, and Connects are what the page lets it reach, and only the
	// page with the form does.
	Script                    string
	Scripts, Frames, Connects []string
	// Fits reports whether a text looks like the public key that the browser needs, of the same environment as the key. Pair makes
	// sure that both are of the same account, with a call that has the public one.
	Fits func(public, key string) bool
	Pair func(ctx context.Context, call, public GatewayCall) error
}

// GatewayAgain is for a service that keeps how a client paid, so that it may charge the next ones. The Core only does it after the
// client said yes, up to the amount that they read, and after an e-mail about each charge.
type GatewayAgain struct {
	// Ways are those that the service keeps. A charge with [GatewayCharge.Keeps] is how a client allows it.
	Ways []PayWay
	// First and Last are how many days before it is due a charge goes to the service, at the earliest and at the latest, for a bank that has
	// to know it before (EM-155). Without them, the Core charges on the day.
	First, Last int
	// Charge takes the money now, or asks the bank to take it on the day when it is due. The same Ref never charges twice, so the Core asks
	// again when the answer got lost. A [GatewayRefusal] says that the bank refused, and then nothing is left open there.
	Charge func(ctx context.Context, call GatewayCall, charge GatewayCharge, kept GatewayKept) (GatewayCharged, error)
	// Stands reports whether the bank will still take a charge that waits for its day. It may be nil.
	Stands func(ctx context.Context, call GatewayCall, id string) (bool, error)
	// Forget makes the service erase what it kept, and is no mistake when it is already gone.
	Forget func(ctx context.Context, call GatewayCall, kept GatewayKept) error
}

// GatewayYes is what a client allows while they pay. UpTo is the most that each of the next charges may be, About what they are for, and
// Yearly says that they come once a year, and not every month. Who is for a service that needs to know who pays.
type GatewayYes struct {
	UpTo   int64
	About  string
	Yearly bool
	Who    GatewayPayer
}

// GatewayKept is how a service calls a client who allowed the next charges, and what they pay with. Label is what the client knows it
// by, such as "Visa 4242", and a bank has none. None of them is a secret, and none pays without the key of the agency.
type GatewayKept struct{ Payer, ID, Label string }

// FormStripe is the only [GatewayInside.Kind] for now.
const FormStripe = "stripe"

// Draws reports whether a way has a form in the page.
func (g *Gateway) Draws(way PayWay) bool {
	return g.Inside != nil && slices.Contains(g.Inside.Ways, way)
}

// Texts are the keys that the module needs, after its ID: what the service is for, what each way costs, the steps to find the
// key, one in each line, what to check when the service refuses the key, or the public one, why it refuses to give money back, and why it
// does not let the agency charge again.
func (g *Gateway) Texts() []string {
	all := []string{}
	for _, name := range []string{"about", "how", "key_wrong", "stays", "refund_refused"} {
		all = append(all, "gateway."+g.ID+"_"+name)
	}
	if g.Inside != nil {
		all = append(all, "gateway."+g.ID+"_public_wrong")
	}
	if g.Again != nil {
		all = append(all, "gateway."+g.ID+"_keeps_off")
	}
	for _, way := range g.Ways {
		all = append(all, "gateway."+g.ID+"_cost_"+string(way))
	}

	return all
}

// Keeps reports whether a client who pays in one way may allow the next charges.
func (g *Gateway) Keeps(way PayWay) bool { return g.Again != nil && slices.Contains(g.Again.Ways, way) }

// Charges reports whether the service charges in a currency.
func (g *Gateway) Charges(currency string) bool { return slices.Contains(g.Currencies, currency) }

// SameSecret compares what a warning brought with what the Core told the service, without saying by the time how much of it is right.
// Nothing is the same as an empty one.
func SameSecret(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// SignedWith reports whether a signature, in hexadecimal, is the HMAC-SHA256 of a message with a secret.
func SignedWith(secret, message, signature string) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(message))

	return secret != "" && SameSecret(signature, hex.EncodeToString(mac.Sum(nil)))
}

// Mistakes of a service.
var (
	// ErrGatewayKey says that the service does not accept the key.
	ErrGatewayKey = errors.New("sdk: the service does not accept the key")
	// ErrGatewayDown says that it did not answer, or not as it should. Somebody tries again later.
	ErrGatewayDown = errors.New("sdk: the service does not answer")
	// ErrGatewayKeeps says that the account of the agency may not ask a client to allow the next charges. They still pay this one.
	ErrGatewayKeeps = errors.New("sdk: the service does not let this account charge again")
	// ErrGatewayForeign says that a warning did not come from the service, or that the public key is not of the same account.
	ErrGatewayForeign = errors.New("sdk: this is not of the service")
)

// GatewayCall makes a request to the service, with the key of the agency, which the module never sees.
type GatewayCall interface {
	// Do sends in as JSON, or as a form when it is a [GatewayForm], and reads the answer into out, when there is one. path starts with a slash. The
	// error is ErrGatewayKey, ErrNotFound, ErrGatewayDown, or a [GatewayRefusal].
	Do(ctx context.Context, method, path string, in, out any) error
}

// GatewayForm is for the services that take forms. With Once, which is the same when somebody sends the same request again, the service
// does it only one time.
type GatewayForm struct {
	Fields url.Values
	Once   string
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

// GatewayListening is what the service calls its warnings. Secret is for one that does not take that of the [GatewayHook], and chooses
// another one.
type GatewayListening struct{ ID, Secret string }

// GatewayWarning is something that happened. ID is the same when the service repeats it. Charge is the charge, and Ref how the
// Core calls it: the Core ignores those of what it did not charge. Payer is the [GatewayKept.Payer] of a first payment that says none of
// them, or empty.
type GatewayWarning struct{ ID, Charge, Ref, Payer string }

// GatewayPayer is a client. Ref is how the Core calls it.
type GatewayPayer struct{ Ref, Name, Document, Email string }

// GatewayRefund is what to give back. About is what the client reads next to the money. Contacts are who the service may have to speak
// to: the main contact of the client, and then the client. A module sends one of them only when the service asks for it.
type GatewayRefund struct {
	Amount   Money
	About    string
	Contacts []GatewayContact
}

// GatewayContact is how to reach somebody, as the agency wrote it. Both may be empty.
type GatewayContact struct{ Email, Phone string }

// GatewayCharge is what to charge.
type GatewayCharge struct {
	// Ref is how the Core calls it, and Payer the ID that the service gave to the client.
	Ref, Payer, About string
	Amount            Money
	Due               string
	// Today is what the client pays today, with all of that. It is the whole charge of a service with [Gateway.OnlyToday].
	Today int64
	// Ways are those that the client may choose.
	Ways []PayWay
	// Keeps is there when the client allows the next charges too: see [GatewayAgain]. Then there is a single way.
	Keeps *GatewayYes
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
	// PaidAt is for a service that says the moment and not the day, which the Core finds on the clock of the agency.
	PaidAt time.Time
	// Settled is what Gross was worth in the balance, when the service exchanged it for another currency. Then Fee is in that one
	// too, and SettledBack is what left the balance because of Back. Nobody else ever exchanges anything.
	Settled     Money
	SettledBack int64
	// Disputed says that the client told their bank that they do not recognize the purchase, and that nobody decided yet.
	Disputed bool
	// Back is what went back to the client, Moving what is on its way, and Denied how many times the service gave up.
	Back, Moving int64
	Denied       int
	// Kept is what the service keeps of who allowed the next charges. In one that is paid, its ID says that the yes is in force.
	// Deciding says that the bank of the client did not answer yet, and NotKept that the yes is over, or that it never was.
	Kept              GatewayKept
	Deciding, NotKept bool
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
	// Secret lets the form of [Gateway.Inside] pay this charge, and nothing else.
	Secret string `json:"secret,omitempty"`
}
