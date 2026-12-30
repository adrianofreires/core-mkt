package sdk

import "context"

// Signing lets the team close the text of a record that has a [Paper], and write down who signed it (EM-108). The Core draws
// the PDF once, keeps it with its fingerprint, and has the pages. From the first signature on, nothing about it changes: the
// database refuses it. The module says when each step may happen, and what it means for the record.
type Signing struct {
	// Tab is the one of the record that the Core fills in. Whoever does not pass [Paper.Sees] may have it too, and then reads
	// only who signs and who already did.
	Tab string
	// Lock is the turn of whoever changes the record, before any step.
	Lock func(ctx context.Context, tx Tx, id string) error
	// Steps are those that may happen now, such as [SignPrepare], for who may change the record.
	Steps func(ctx context.Context, tx Tx, id string) ([]string, error)
	// Done keeps in the record what a step did. The Core has already kept it, so an error takes both back.
	Done func(ctx context.Context, tx Tx, id string, now Signed) error
	// Files names the record that has the signed PDF among its files. It is nil when that is the record itself.
	Files func(ctx context.Context, tx Tx, id string) (kind, of string, err error)
}

// The steps of a [Signing].
const (
	// SignPrepare closes the text and draws the PDF.
	SignPrepare = "prepare"
	// SignPerson says that somebody signed, and SignVoid that saying so was a mistake.
	SignPerson = "sign"
	SignVoid   = "void"
	// SignRefuse says that somebody does not want to sign, and SignWait goes on waiting after it.
	SignRefuse = "refuse"
	SignWait   = "wait"
	// SignReopen gives the text back to who writes it. The Core refuses it once somebody signed.
	SignReopen = "reopen"
	// SignFile keeps the PDF with the signatures.
	SignFile = "file"
)

// The states of a version that people sign.
const (
	SignDraft    = ""
	SignWaiting  = "waiting"
	SignRefused  = "refused"
	SignComplete = "complete"
)

// Signed is a version of a record after a step.
type Signed struct {
	Step, State string
	// Version counts from one, and Count is how many of the People signed.
	Version, Count, People int
	// Until is when the team wanted to have them all, or empty.
	Until string
	// On is the day of the last signature, Place where they were, and Names who signed, each one with their side.
	On, Place string
	Names     []string
	// Who is the person that the step was about, and Why the reason that somebody wrote.
	Who, Why string
}

// SignSeveral is the place of signatures that were not all in the same one.
const SignSeveral = "several"
