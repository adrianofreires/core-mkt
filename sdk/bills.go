package sdk

import "context"

// Bills lets another module charge for what records of this kind sold (EM-131): a contract says what is due, and the finances
// make the invoice. Neither module reads a table of the other one. See [Tx.Bills].
type Bills struct {
	// Sees says who may know the amounts. For the others the module is as if it had no bills.
	Sees func(tx Tx) bool
	// Due returns what the agency charges from a day until another one, of the records that the person sees.
	Due func(ctx context.Context, tx Tx, from, until string) ([]Bill, error)
	// Running has, for each client who pays for a record that runs today, its last day, or an empty text when one of them goes on
	// until somebody ends it (EM-143).
	Running func(ctx context.Context, tx Tx) (map[string]string, error)
	// Ending are the records that run today and end until a day, with what they would charge until then if they went on (EM-144).
	Ending func(ctx context.Context, tx Tx, until string) ([]Ending, error)
}

// Ending is a record that ends soon.
type Ending struct {
	ClientID, CompanyID string
	Currency            string
	Last                string // Its last day.
	Bills               []Bill // Of the periods after it. Nobody owes them.
}

// Bill is one charge of a record. Its Amount is that of the agency, and zero when only the rest of it is due.
type Bill struct {
	// Key is always the same for the same charge, whatever changes in the record later, so that nobody charges it twice.
	Key string
	// Record is the ID of the one that it is of, and Code and Title what people call it.
	Record, Code, Title string
	ClientID, CompanyID string
	Currency            string
	Charge
	// Theirs is money of the client, for the agency to pay something in their name.
	Theirs int64
	// Shares are commissions. Nobody knows their amount before a person writes it.
	Shares []DealLine
	// Fine, Interest, and Discount, for who pays on time, are in hundredths of a percent.
	Fine, Interest, Discount int64
}

// Once says that it is a part of what is charged only one time.
func (b Bill) Once() bool { return b.From == "" }
