package sdk

import (
	"context"
	"slices"
	"strings"
)

// Paying lets a client read a record that asks for money, such as an invoice, on a page of the agency, by a link and without an
// account (EM-148). The module says what the page has, and the Core makes the links, sends the e-mails, and draws it. Whoever
// has [Resource.Write] sends it. The same record needs [Resource.ForClient], which is the PDF of that page.
type Paying struct {
	// Page returns what the client reads now. Nothing of the team goes in it: no note, no reason, and no name of a person. The
	// Core calls it in the language of the client, and then tx is of nobody: what somebody sees does not count.
	Page func(ctx context.Context, tx Tx, id string) (*PayPage, error)
	// Places are where the money of a [Gateway] may go, such as the accounts of the agency, and Paid registers a payment that came
	// by one (EM-149). The Core calls Paid once for each payment, in the name of who connected the service. A [Refusal] says why the
	// payment does not fit the record: then nothing changes, and a person looks at it.
	Places func(ctx context.Context, tx Tx) ([]PayPlace, error)
	Paid   func(ctx context.Context, tx Tx, id string, paid Payment) error
	// Awaits keeps what is not decided yet, such as the money of a card that arrives in a month: the client owes nothing meanwhile.
	// Returned registers money that went back to the client, and may be a Refusal too. A record has the four, or none.
	Awaits   func(ctx context.Context, tx Tx, id string, now PayAwaited) error
	Returned func(ctx context.Context, tx Tx, id string, back PayReturn) error
	// Auto says whether the system sends the page of what it created on its own, and Turn changes it, for whoever sees the whole
	// agency (EM-152). A [Chore] of the module sends them, with [Tx.SendPage]. A record has both, or none.
	Auto func(ctx context.Context, tx Tx) (*ReadyAuto, error)
	Turn func(ctx context.Context, tx Tx, on bool) error
	// Reminds says on which days the system reminds the clients who already received the page, for whoever may choose them, and Remind
	// changes it: without any day it is off (EM-159). A [Chore] of the module sends them, with [Tx.RemindPage]. A record has both, or none.
	Reminds func(ctx context.Context, tx Tx) (*PayReminders, error)
	Remind  func(ctx context.Context, tx Tx, days []int) error
	// Next are the records of what repeats, by [PayAgain.ID], that were due after a day and that still ask for money. An ErrNotFound says that it
	// is over, and then the client is never charged again. Told says what became of an automatic payment, for the history and for who
	// takes care of it (EM-154). A record has both, or none.
	Next func(ctx context.Context, tx Tx, again, after string) ([]string, error)
	Told func(ctx context.Context, tx Tx, id string, what PayAutomatic) error
}

// PayReminders are the days on which the system reminds a client, counted from the one when the record is due: -3 is three days before it,
// and 7 is a week after. Offers are all that an agency may choose. While it is off, Days are those that the screen suggests.
type PayReminders struct {
	ReadyAuto
	Days   []int `json:"days"`
	Offers []int `json:"offers"`
}

// PaySilence is why a client hears nothing more of a record, or empty when they may.
type PaySilence string

// The client never received the page by e-mail, or somebody stopped the link; an automatic payment charges them; a payment that came
// by a service waits for a person; they had an e-mail about it in the last two days; nothing is asked for; or the server has no pages for clients.
const (
	PaySilentUnsent    PaySilence = "unsent"
	PaySilentAutomatic PaySilence = "automatic"
	PaySilentWaits     PaySilence = "waits"
	PaySilentRecent    PaySilence = "recent"
	PaySilentNothing   PaySilence = "nothing"
	PaySilentClosed    PaySilence = "closed"
)

// PayAgain is what a record is one time of, such as an invoice of every month. A client may allow all of them at once.
type PayAgain struct {
	ID string
	// Amount is what one like this asks for when the client pays on time. Yearly is for one that comes back after many months, so
	// that the client hears of it earlier.
	Amount int64
	Yearly bool
	// Last says that there is no next one, so nobody is asked to allow any.
	Last bool
}

// PayAutomatic is what happened to an automatic payment.
type PayAutomatic string

// The client turned it on, somebody turned it off, or the bank refused a charge.
const (
	PayAutoOn     PayAutomatic = "on"
	PayAutoOff    PayAutomatic = "off"
	PayAutoMissed PayAutomatic = "missed"
)

// PayPlace is where money arrives. Only the records of the same company, and in the same currency, go there.
type PayPlace struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Company  string `json:"company"`
	Currency string `json:"currency"`
	// CompanyID is the company that receives.
	CompanyID string `json:"-"`
}

// Payment is money that came by a [Gateway]. Gross is what the client paid on PaidOn, and Fee what the service kept of it. The
// rest was in the place on Day. Settled is what Gross was worth there, when the service exchanged it: then Fee is in that currency.
type Payment struct {
	Place       string
	Gross, Fee  int64
	PaidOn, Day string
	Settled     Money
}

// PayAwaited is money that is not in the balance yet. Day is when it should arrive, or empty for none. Disputed says that the client
// contested the purchase with their bank.
type PayAwaited struct {
	Day      string
	Disputed bool
}

// PayReturn is money that went back to the client today, out of Place. Reason is what a person wrote, for the team alone, and empty
// when nobody asked for it here. Disputed says that the client contested the purchase, and won.
type PayReturn struct {
	Place, Reason string
	Amount        int64
	// Settled is what left Place, when it has another currency.
	Settled  Money
	Disputed bool
}

// PayTerms are what a [Gateway] charges for a record, so that one charge is right on any day until somebody pays it.
type PayTerms struct {
	// Amount is due on Due. Discount is for who pays until then, and Fine and Interest, in hundredths of a percent, for who pays
	// after it. The interest is of a month.
	Amount, Discount int64
	Due              string
	Fine, Interest   int64
	// Stamp changes when the charge that exists is not right anymore. The day alone does not change it.
	Stamp string
}

// PayState is the situation of a [PayPage].
type PayState string

// The situations. Only the first three ask for money.
const (
	PayOpen           PayState = "open"
	PayLate           PayState = "late"
	PayPartly         PayState = "partly"
	PayPaid           PayState = "paid"
	PayReturned       PayState = "returned"
	PayReturnedPartly PayState = "returned_partly"
	PayVoid           PayState = "void"
	PayComing         PayState = "coming"   // The client paid, and the money is on its way.
	PayDisputed       PayState = "disputed" // The client contested the payment.
)

// PayPage is what a client reads of a record. A void one has only the texts.
type PayPage struct {
	// ClientID is whose record it is. It never leaves the server.
	ClientID string `json:"-"`
	// CompanyID is the company of From, and Terms what to charge while there is something to pay. Neither leaves the server.
	CompanyID string   `json:"-"`
	Terms     PayTerms `json:"-"`
	// Again is what the record is one time of, or nil.
	Again *PayAgain `json:"-"`
	// Ways is how this record may be paid by a [Gateway], when somebody chose it for this one alone.
	Ways PayWays `json:"-"`
	// Number is how people call the record, such as "Invoice 12", Title is what it is for, and To is the name of the client.
	Number string `json:"number"`
	Title  string `json:"title"`
	To     string `json:"to"`
	// From is the company that receives the money, and Document its number, for the client to check before they pay.
	From     string   `json:"from"`
	Document string   `json:"document"`
	State    PayState `json:"state"`
	Due      string   `json:"due"`
	Currency string   `json:"currency"`
	// Lines explain Pay, from what was charged to what is left. Pay is what the client sends today, and zero once nothing is left.
	Lines []PayLine `json:"lines"`
	Pay   int64     `json:"pay"`
	// How is what the agency wrote about how to pay, or empty.
	How string `json:"how"`
	// Receipts are the payments that arrived, without what somebody kept on the way.
	Receipts []PayReceipt `json:"receipts"`
}

// PayLine is an amount of a [PayPage]. One that takes from the sum is negative.
type PayLine struct {
	Name   string `json:"name"`
	Amount int64  `json:"amount"`
	Strong bool   `json:"strong"`
}

// PayReceipt is a payment. Amount is what it took from the debt, with the fine and the interest.
type PayReceipt struct {
	Day    string `json:"day"`
	Amount int64  `json:"amount"`
}

// Asks reports whether the client still has something to pay.
func (p *PayPage) Asks() bool {
	return p.Pay > 0 && (p.State == PayOpen || p.State == PayLate || p.State == PayPartly)
}

// PayWays is how one record may be paid, as a FieldPayWays keeps it (EM-158). Empty is what the settings of the agency say, also when they
// change later. Otherwise it has each way, with the ID of the service that receives it when that is not the one of the settings, such as
// "pix,card:<id>". [NoPayWays] is none of them.
type PayWays string

// NoPayWays is a record that no service charges.
const NoPayWays PayWays = "none"

// For reports whether the record may be paid in a way, and by which service. An empty one is that of the settings.
func (w PayWays) For(way PayWay) (service string, ok bool) {
	if w == "" {
		return "", true
	}
	for one := range strings.SplitSeq(string(w), ",") {
		if name, by, _ := strings.Cut(one, ":"); name == string(way) {
			return by, true
		}
	}

	return "", false
}

// PayOffer is a way in which a record may be paid, with its name in the language of who reads. Default is the service that receives it by the settings, or empty for nobody, and
// Options are all that could.
type PayOffer struct {
	Way     PayWay     `json:"way"`
	Name    string     `json:"name"`
	Default string     `json:"default"`
	Options []PayTaker `json:"options"`
}

// PayTaker is a service that receives, and the place where it leaves the money. New says that the agency never chose
// it for this way, so nobody checked whether the account there is ready.
type PayTaker struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Place     string `json:"place"`
	PlaceName string `json:"placeName"`
	New       bool   `json:"new"`
}

// ReadPayWays checks what somebody chose out of some offers, in the order of the offers. What is the same as the settings is empty.
func ReadPayWays(text string, offers []PayOffer) (PayWays, bool) {
	if text == "" {
		return "", true
	}
	chosen, kept, usual := strings.Split(text, ","), []string{}, true
	if text == string(NoPayWays) {
		chosen = nil
	}
	for _, offer := range offers {
		at := slices.IndexFunc(chosen, func(one string) bool {
			way, _, _ := strings.Cut(one, ":")

			return way == string(offer.Way)
		})
		if at < 0 {
			usual = usual && offer.Default == ""

			continue
		}
		_, by, _ := strings.Cut(chosen[at], ":")
		chosen = slices.Delete(chosen, at, at+1)
		if by == offer.Default {
			by = ""
		}
		switch {
		case by == "" && offer.Default == "", by != "" && !slices.ContainsFunc(offer.Options, func(one PayTaker) bool { return one.ID == by }):
			return "", false
		case by == "":
			kept = append(kept, string(offer.Way))
		default:
			kept, usual = append(kept, string(offer.Way)+":"+by), false
		}
	}
	switch {
	case len(chosen) > 0: // Not an offer, or the same one twice.
		return "", false
	case usual:
		return "", true
	case len(kept) == 0:
		return NoPayWays, true
	}

	return PayWays(strings.Join(kept, ",")), true
}
