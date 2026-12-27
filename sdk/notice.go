package sdk

import "context"

// NoticeKind is why someone receives a notice. Each person turns most of them off for themselves.
type NoticeKind string

const (
	// NoticeAssigned is new work: the person now does a record, or is in its team. Nobody turns it off.
	NoticeAssigned NoticeKind = "assigned"
	// NoticeRepeat is a record that a repetition created for the person.
	NoticeRepeat NoticeKind = "repeat"
	// NoticeStatus and NoticeDue are changes to a record that the person does or follows. They join in one
	// notice until the person reads it.
	NoticeStatus NoticeKind = "status"
	NoticeDue    NoticeKind = "due"
	// NoticeDone is the end of a record that the person created.
	NoticeDone NoticeKind = "done"
	// NoticeDeadline is the end of something that the person answers for. It comes from [DayWork.Deadlines],
	// and nobody tells it.
	NoticeDeadline NoticeKind = "deadline"
	// NoticeStage is a stage of a record that ended with something open: see [Stages].
	NoticeStage NoticeKind = "stage"
)

// NoticeKinds are those that a kind of record may declare in [Resource.Notices].
var NoticeKinds = []NoticeKind{NoticeAssigned, NoticeRepeat, NoticeStatus, NoticeDue, NoticeDone, NoticeDeadline, NoticeStage}

// Event is something that happened to a record of the module, for whom it matters: see [Tx.Tell].
type Event struct {
	Notice NoticeKind `json:"notice"`
	Kind   string     `json:"kind"` // Of the record: [Resource.Kind].
	ID     string     `json:"id"`
	// To are memberships. The Core leaves out who did it, who left, who does not see the record, and who does
	// not want to know.
	To []string `json:"to"`
	// Change says what changed, or is nil when the kind says it all.
	Change *Change `json:"change,omitempty"`
}

// Change is what someone did, for a notice. The text of Label receives {count}, and {from} and {to}, which are the
// values as texts: a civil date when Dates, or data such as the name that a status has in the agency. FromLabel and
// ToLabel are keys of texts in place of From and To.
type Change struct {
	Label     string `json:"label"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	FromLabel string `json:"from_label,omitempty"`
	ToLabel   string `json:"to_label,omitempty"`
	Dates     bool   `json:"dates,omitempty"`
	Count     int    `json:"count,omitempty"`
}

// Brief is how the Core names a record outside of its own pages, such as in a notice or in a reminder.
type Brief struct {
	Title string `json:"title"`
	// Place is where it is, such as the project and the client of a task, and may be empty.
	Place string `json:"place,omitempty"`
	// Due is the civil date that its reminders may follow, or empty.
	Due string `json:"due,omitempty"`
}

// Briefs returns those of the records that the person sees, by ID. The Core also asks it whether someone
// sees a record at all, so it must read them with the policies of the person.
type Briefs func(ctx context.Context, tx Tx, ids []string) (map[string]Brief, error)

// DayQuery asks a kind of record for what the summary of the morning of one person has.
type DayQuery struct {
	Today string
	// Deadlines are the civil dates of the end of a project, or alike, that the person wants to know of today.
	Deadlines []string
}

// DayItem is a record with the civil date that it is due on.
type DayItem struct {
	ID  string `json:"id"`
	Due string `json:"due"`
}

// DayWork is what waits for a person. Only what is still open counts.
type DayWork struct {
	// Items are due until tomorrow, the oldest first. The Core counts what is overdue, of today, and of
	// tomorrow.
	Items []DayItem
	// Deadlines end on one of the dates of the question. Each one is a notice.
	Deadlines []DayItem
}

// Chore is something that is due without anyone asking, such as the next task of a repetition. ID is only for
// the module.
type Chore struct {
	ID string
	// By is the membership in whose name it runs: who set it up.
	By string
}

// ChoreRunner is implemented by a module with [Chore]s. The Core asks for them several times in a minute, and
// more than one server may do it at once.
type ChoreRunner interface {
	// Chores returns those that are due on this civil date of the agency. It sees the whole agency.
	Chores(ctx context.Context, tx Tx, today string) ([]Chore, error)
	// RunChore does one, in a transaction of its own. It has to lock what it changes with SKIP LOCKED, and to
	// check again that it is still due: another server may have been faster. It runs with the policies of
	// [Tx.WholeAgency].
	RunChore(ctx context.Context, tx Tx, today, id string) error
}
