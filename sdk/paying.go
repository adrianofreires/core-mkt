package sdk

import "context"

// Paying lets a client read a record that asks for money, such as an invoice, on a page of the agency, by a link and without an
// account (EM-148). The module says what the page has, and the Core makes the links, sends the e-mails, and draws it. Whoever
// has [Resource.Write] sends it. The same record needs [Resource.ForClient], which is the PDF of that page.
type Paying struct {
	// Page returns what the client reads now. Nothing of the team goes in it: no note, no reason, and no name of a person. The
	// Core calls it in the language of the client, and then tx is of nobody: what somebody sees does not count.
	Page func(ctx context.Context, tx Tx, id string) (*PayPage, error)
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
)

// PayPage is what a client reads of a record. A void one has only the texts.
type PayPage struct {
	// ClientID is whose record it is. It never leaves the server.
	ClientID string `json:"-"`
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
