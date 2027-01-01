package sdk

import (
	"context"
	"strings"
)

// The answers of a statement that no module chooses: to leave a line out, and none yet.
const (
	StatementSkip   = "skip"
	StatementNoIdea = ""
)

// StatementMany starts an answer that is many records at once, such as a payment for three invoices. See [StatementSeveral].
const StatementMany = "many:"

// StatementSeveral is an answer with many records. When together they are not worth what the line has, it also says why.
type StatementSeveral struct {
	// Parts are values of [StatementPart].
	Parts []string
	// Less is the value of the [StatementGap] that explains why less money moved, and Which the part that it is about.
	Less, Which string
	// More is the answer, one of [StatementPool.More], for the money that moved besides the parts.
	More string
}

// ReadSeveral reads an answer that [StatementSeveral.Answer] wrote. The browser writes the same.
func ReadSeveral(answer string) (s StatementSeveral, ok bool) {
	rest, ok := strings.CutPrefix(answer, StatementMany)
	if !ok {
		return s, false
	}
	parts, why, _ := strings.Cut(rest, "|")
	if parts == "" {
		return s, false
	}
	s.Parts = strings.Split(parts, ",")
	if more, found := strings.CutPrefix(why, "more="); found {
		s.More = more
	} else if less, found := strings.CutPrefix(why, "less="); found {
		s.Less, s.Which, _ = strings.Cut(less, "=")
	}

	return s, true
}

// Answer writes it as one text. No value of a part, a gap, or an answer may have a comma, a bar, or an equals sign.
func (s StatementSeveral) Answer() string {
	text := StatementMany + strings.Join(s.Parts, ",")
	if s.More != "" {
		return text + "|more=" + s.More
	}
	if s.Less != "" {
		text += "|less=" + s.Less
		if s.Which != "" {
			text += "=" + s.Which
		}
	}

	return text
}

// BankStatement compares what a bank says with the records of a kind (EM-125). The browser reads the file of the bank, and only
// its lines arrive. The module says what it knows about each one and suggests an answer, and nothing changes until a person
// confirms.
//
// Its texts are statement, for the button that opens it, and statement_about, which explains it. For money that came in and that went
// out, statement_many_in and statement_many_out are the choice of many records for one line, and statement_which_in and
// statement_which_out the question about which ones.
type BankStatement struct {
	// Sees says for whom it is. For the others its address answers 404.
	Sees func(tx Tx) bool
	// Accounts lists those that a file may be of. Detail is the code of the currency.
	Accounts func(ctx context.Context, tx Tx) ([]Option, error)
	// Read says what the lines are, and changes nothing. A file that cannot be of the account is a [FieldError].
	Read func(ctx context.Context, tx Tx, file StatementFile) (*StatementReading, error)
	// Pool has the records that the only line of a file may be together with others. The person adds them up.
	Pool func(ctx context.Context, tx Tx, file StatementFile) (*StatementPool, error)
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
	// Again are the answers that other lines may have too, such as an invoice that somebody pays in two times.
	Again []string `json:"again,omitempty"`
	// Parts are those of Answer, when it is a [StatementSeveral].
	Parts []StatementPart `json:"parts,omitempty"`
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

// StatementPart is a record that a line may be together with others.
type StatementPart struct {
	Value string `json:"value"`
	Text  string `json:"text"`
	// Detail says more about it, and Group is whose it is, by which the person may filter.
	Detail string `json:"detail,omitempty"`
	Group  string `json:"group,omitempty"`
	// Amount is what it moves, never negative.
	Amount int64 `json:"amount"`
	// Counted says that its money is already in the balance.
	Counted bool `json:"counted,omitempty"`
	// Gaps are the reasons for less money that it may have, by [StatementGap.Value]. One with an amount above zero is only for
	// exactly that amount.
	Gaps map[string]int64 `json:"gaps,omitempty"`
}

// StatementGap is a reason for less money than what the parts are worth. It is a choice when some part has it in Gaps and, when
// they say amounts, when these add up to what is missing.
type StatementGap struct {
	Value string `json:"value"`
	// Label and Hint are keys of texts. Hint says what the reason does.
	Label string `json:"label"`
	Hint  string `json:"hint"`
	// Which asks which part it is about.
	Which bool `json:"which,omitempty"`
}

// StatementPool is what a line may be.
type StatementPool struct {
	Parts []StatementPart `json:"parts"`
	Gaps  []StatementGap  `json:"gaps"`
	// More are the answers for money that moved besides the parts.
	More []Option `json:"more"`
}
