package sdk

import "context"

// Ready has records that the system prepared and that nobody made yet, such as the invoices of a month (EM-131). None exists
// until a person checks it and confirms. It needs the permission Write.
//
// Its texts are ready, for the button that opens it, ready_about, which explains it, ready_waiting, with count and month, for the
// line above the list, ready_none, with month, and ready_make and ready_done, with count.
type Ready struct {
	// Sees says for whom it is. For the others its address answers 404.
	Sees func(tx Tx) bool
	// Waiting counts those that are worth a look now, and says of which month, such as 2027-01-01.
	Waiting func(ctx context.Context, tx Tx) (count int, month string, err error)
	// Look prepares those of a month, and changes nothing. A month that it does not offer is the usual one.
	Look func(ctx context.Context, tx Tx, month string) (*ReadyPage, error)
	// Save makes those that a person confirmed, all or none. A [RowError] has the position of the answer.
	Save func(ctx context.Context, tx Tx, month string, answers []ReadyAnswer) error
	// Turn lets the system make on its own what a person has already checked before, with a [Chore] of the module, or is nil. It
	// starts off, and people choose it in the settings. Its texts are ready_auto and ready_auto_about, which says what still waits for a person.
	Turn func(ctx context.Context, tx Tx, on bool) error
}

// ReadyAuto says whether the system makes some of them on its own, who turned it on, and the civil date of the agency on which they did.
type ReadyAuto struct {
	On    bool   `json:"on"`
	By    string `json:"by"`
	Since string `json:"since"`
}

// ReadyPage has what is ready in a month. Out are those that somebody left out before.
type ReadyPage struct {
	Month  string      `json:"month"`
	Months []Option    `json:"months"`
	Items  []ReadyItem `json:"items"`
	Out    []ReadyItem `json:"out"`
	// Auto is nil for who may not turn it on or off.
	Auto *ReadyAuto `json:"auto"`
}

// ReadyItem is a record that does not exist yet.
type ReadyItem struct {
	ID string `json:"id"`
	// Seen is the same while nothing that the person reads changed.
	Seen   string   `json:"seen"`
	For    string   `json:"for"`
	Title  string   `json:"title"`
	Amount Cell     `json:"amount"`
	Lines  []Notice `json:"lines"`
	// Fields are what the person may change. One that is required and empty keeps the record out until somebody fills it in.
	Fields []Field `json:"fields"`
	// Adds are the names of the fields whose amounts, in the currency of Amount, the record adds to it.
	Adds []string `json:"adds,omitempty"`
	// Blocked says why nobody can confirm it yet.
	Blocked *Notice `json:"blocked,omitempty"`
}

// What a person decides about a [ReadyItem].
const (
	ReadyMake  = "make"
	ReadyLeave = "leave"
	ReadyBring = "bring" // Back from those left out.
)

// ReadyAnswer is what a person decided about one. The Core checked Values with the fields of the item.
type ReadyAnswer struct {
	ID     string `json:"id"`
	Seen   string `json:"seen"`
	Does   string `json:"does"`
	Values Values `json:"values"`
}
