package sdk

import "context"

// The answers of a statement that no module chooses: to leave a line out, and none yet.
const (
	StatementSkip   = "skip"
	StatementNoIdea = ""
)

// BankStatement compares what a bank says with the records of a kind (EM-124). The browser reads the file of the bank, and only
// its lines arrive. The module says what it knows about each one and suggests an answer, and nothing changes until a person
// confirms.
//
// Its texts are statement, for the button that opens it, and statement_about, which explains it.
type BankStatement struct {
	// Sees says for whom it is. For the others its address answers 404.
	Sees func(tx Tx) bool
	// Accounts lists those that a file may be of. Detail is the code of the currency.
	Accounts func(ctx context.Context, tx Tx) ([]Option, error)
	// Read says what the lines are, and changes nothing. A file that cannot be of the account is a [FieldError].
	Read func(ctx context.Context, tx Tx, file StatementFile) (*StatementReading, error)
	// Save does what a person answered for some lines, by their position. ID names this statement: the same one again does
	// nothing. A [RowError] refuses everything. It returns what it did, one sentence each.
	Save func(ctx context.Context, tx Tx, id string, file StatementFile, answers map[int]string) ([]Notice, error)
	// Past are the statements that somebody may still take back, and Undo takes one back, except for what changed since.
	Past func(ctx context.Context, tx Tx) ([]PastStatement, error)
	Undo func(ctx context.Context, tx Tx, id string) ([]Left, error)
}

// StatementFile is what the browser read. The Core checked its lines.
type StatementFile struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	// Currency and Source, the end of the number of the account, are empty when the file does not say them.
	Currency string          `json:"currency"`
	Source   string          `json:"source"`
	Lines    []StatementLine `json:"lines"`
	// Balance is what the bank says that the account had at the end of BalanceOn, when BalanceOn is not empty.
	Balance   int64  `json:"balance"`
	BalanceOn string `json:"balance_on"`
}

// StatementLine is a movement of the account.
type StatementLine struct {
	Day string `json:"day"`
	// Amount is in minor units, and negative when the money left.
	Amount int64  `json:"amount"`
	Text   string `json:"text"`
	// ID is that of the bank, or empty. Not every bank gives a good one.
	ID string `json:"id"`
}

// StatementState is what the module knows about a line.
type StatementState string

const (
	// StatementNew waits for an answer.
	StatementNew StatementState = "new"
	// StatementThere is certainly a record that exists, which the person may still change.
	StatementThere StatementState = "there"
	// StatementLeft was left out before.
	StatementLeft StatementState = "left"
	// StatementKnown came with another statement, and StatementOut cannot enter. Neither has an answer.
	StatementKnown StatementState = "known"
	StatementOut   StatementState = "out"
)

// StatementMatch is what a module says about a line.
type StatementMatch struct {
	State StatementState `json:"state"`
	// Options are the choices of this line alone, before those that every line has.
	Options []Option `json:"options,omitempty"`
	Answer  string   `json:"answer,omitempty"`
	Why     *Notice  `json:"why,omitempty"`
	// Counted are the answers whose money is already in the balance.
	Counted []string `json:"counted,omitempty"`
	// Alike is the same for lines that probably have the same answer, or is empty.
	Alike string `json:"alike,omitempty"`
}

// StatementReading is what a module says about a file. Lines are in the order of the file.
type StatementReading struct {
	Lines []StatementMatch `json:"lines"`
	// In and Out are the choices of every line, for money that came in and that went out.
	In    []Option `json:"in"`
	Out   []Option `json:"out"`
	Notes []Note   `json:"notes"`
	// Until is the last day of the comparison, and Balance what the records say that the account had then.
	Until    string `json:"until"`
	Balance  int64  `json:"balance"`
	Currency string `json:"currency"`
}

// PastStatement is one that somebody brought. At is an instant.
type PastStatement struct {
	ID      string `json:"id"`
	File    string `json:"file"`
	Account string `json:"account"`
	At      string `json:"at"`
	Lines   int    `json:"lines"`
	Undone  bool   `json:"undone"`
}
