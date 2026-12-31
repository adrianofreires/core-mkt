package sdk

import "context"

// Signing lets the team close the text of a record that has a [Paper], and write down who signed it (EM-108). The Core draws
// the PDF once, keeps it with its fingerprint, and has the pages. From the first signature on, nothing about it changes: the
// database refuses it. The module says when each step may happen, and what it means for the record.
type Signing struct {
	// History names the tab of the record that says what happened to each version. Empty puts it below the text. Everything
	// else about who signs is with the text, in [Paper.Tab].
	History string
	// Lock is the turn of whoever changes the record, before any step.
	Lock func(ctx context.Context, tx Tx, id string) error
	// Steps are those that may happen now, such as [SignPrepare], for who may change the record.
	Steps func(ctx context.Context, tx Tx, id string) ([]string, error)
	// Done keeps in the record what a step did. The Core has already kept it, so an error takes both back.
	Done func(ctx context.Context, tx Tx, id string, now Signed) error
	// Files names the record that has the signed PDF among its files. It is nil when that is the record itself.
	Files func(ctx context.Context, tx Tx, id string) (kind, of string, err error)
	// Send is the permission of who sends a version, so that people sign it by a link of their own when the agency allows
	// that (EM-111). It is of the module, and empty for records that people only sign somewhere else.
	Send string
	// Hears are the memberships that hear of what somebody did by their link. The kind of record then has [NoticeStatus].
	Hears func(ctx context.Context, tx Tx, id string) ([]string, error)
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
	// SignSend sends a link to each person, SignMove gives one of them another e-mail, and SignRemind sends it again.
	SignSend   = "send"
	SignMove   = "move"
	SignRemind = "remind"
	// SignAsk says that a person wants another text, and SignAnswer that this one stays.
	SignAsk    = "ask"
	SignAnswer = "answer"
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
	// ByLink says that the person did it, by their own link, and nobody of the agency.
	ByLink bool
}

// SignSteps are the steps of a version that waits for signatures by a link, besides those of what the team tells.
var SignSteps = []string{SignSend, SignMove, SignRemind, SignAsk, SignAnswer}

// SignSeveral is the place of signatures that were not all in the same one.
const SignSeveral = "several"
