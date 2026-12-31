package sdk

import "context"

// Portal shows records of a kind to the client that they are for, in the Client Portal (EM-90). Everything starts
// internal: a person of the agency shows each record, and may take it back. The Core has the pages, the button, the
// conversation, and the files, and asks the module what the client sees.
//
// List and Open run as the contact: core.rls_actor() is 'client_user', and core.rls_party_id() is the client. The policies
// of the module decide what is theirs, so neither may use [Tx.WholeAgency]. Whatever they do not find answers 404.
type Portal struct {
	// Area is the part of the portal that has these records. The agency opens it to its clients.
	Area string
	// Path is the address below /portal.
	Path string
	// Holds is another kind of this module, with a Portal too, whose records are inside these ones. The client then reads
	// how many of those ended, and not the situation of this one.
	Holds string
	// Permission is what a person needs to show a record, to hide it, and to write to the client.
	Permission string
	// Views says what the client sees of these records, for whoever sees them. One that no client could see may be missing.
	Views func(ctx context.Context, tx Tx, ids ...string) (map[string]PortalView, error)
	// Show lets the client of a record see it, or not any more, and returns its name. ErrUnchanged says that it already
	// was so, and a [FieldError] why it cannot be.
	Show func(ctx context.Context, tx Tx, id string, shown bool) (title string, err error)
	// List returns what the client sees.
	List func(ctx context.Context, tx Tx, q PortalQuery) (*PortalList, error)
	// Open returns one of them.
	Open func(ctx context.Context, tx Tx, id string) (*PortalItem, error)
	// Crowd has the memberships that hear from the client. With it, a record has a conversation with the client, and files
	// for them, or it is nil. It runs as the system.
	Crowd func(ctx context.Context, tx Tx, id string) ([]string, error)
	// Papers says that the records are documents that people sign, such as contracts (EM-113). The client then reads what
	// Open returns, downloads what everyone signed, and signs what waits for them. They write about one whatever the agency
	// chose for the others, and send no files. Show receives one record at a time, never many.
	Papers bool
	// Sees reports whether the person may read what a client wrote about a record that they see. Without it, they may.
	Sees func(tx Tx) bool
}

// Reads reports whether the person may read the conversation with the client.
func (p *Portal) Reads(tx Tx) bool { return p.Sees == nil || p.Sees(tx) }

// Exchanges reports whether the team and the client send files to each other about a record.
func (p *Portal) Exchanges() bool { return p.Crowd != nil && !p.Papers }

// PortalView is what the client sees of a record, for the team.
type PortalView struct {
	// Client is the ID of who the record is for, or empty when it is for no client.
	Client string `json:"client,omitempty"`
	// Marked says that somebody showed it to that client, and Shown that the client sees it now. It is only Marked while
	// what it is inside of is internal, which Inside names. Its ID is empty for whoever does not see that.
	Marked bool   `json:"marked"`
	Shown  bool   `json:"shown"`
	Inside *Whole `json:"inside,omitempty"`
	// State is what the client reads of its situation.
	State PortalState `json:"state,omitempty"`
	// Parts counts the records inside it, and Seen those of them that the client sees.
	Parts int `json:"parts,omitzero"`
	Seen  int `json:"seen,omitzero"`
	// Since is the civil date on which somebody showed it, for a kind with Papers.
	Since string `json:"since,omitempty"`
	// Why is the key of what keeps anybody from showing it now, or empty.
	Why string `json:"why,omitempty"`
	// Waits are the documents whose signatures are missing, also after somebody refused: people write about them by their links.
	Waits []PortalPaper `json:"-"`
}

// PortalState is the situation of a record for the client, who never reads a status of the agency.
type PortalState string

// The only situations that a client reads.
const (
	PortalWaiting PortalState = "waiting"
	PortalRunning PortalState = "running"
	PortalDone    PortalState = "done"
	// PortalEnded is for work that stopped before it was done.
	PortalEnded PortalState = "ended"
)

// PortalQuery says what a page of the portal asks for.
type PortalQuery struct {
	// Within is the record that the others are inside of, or empty for all.
	Within string
	// IDs chooses among these records, or among all when it is nil.
	IDs []string
	// Search looks for words, in every situation.
	Search string
	// Done asks for those that ended, and not for the open ones. Every ignores it.
	Done, Every bool
	// After continues after a record, and Limit is how many the page takes.
	After string
	Limit int
}

// PortalList is a page of what the client sees. Open and Ended count all of them, on any page.
type PortalList struct {
	Items []PortalItem `json:"items"`
	More  bool         `json:"more,omitzero"`
	Open  int          `json:"open"`
	Ended int          `json:"ended"`
}

// Cut keeps as many records as the page takes, of a query that asked for one more.
func (l *PortalList) Cut(limit int) *PortalList {
	if l.Items == nil {
		l.Items = []PortalItem{}
	}
	if l.More = len(l.Items) > limit; l.More {
		l.Items = l.Items[:limit]
	}
	for i := range l.Items {
		l.Items[i].Text = ""
	}

	return l
}

// PortalItem is a record as the client sees it. It never has a person of the team, hours, or what the agency only knows by
// itself. Only a document has amounts: those that the client agreed with.
type PortalItem struct {
	ID    string      `json:"id"`
	Title string      `json:"title"`
	State PortalState `json:"state"`
	Due   string      `json:"due,omitempty"`
	// Text is the description, a rich text. A list leaves it out.
	Text string `json:"text,omitempty"`
	// Within is what it is inside of, when the client sees that too.
	Within *Whole `json:"within,omitempty"`
	// Done and Total count the records inside it that the client sees.
	Done  int `json:"done"`
	Total int `json:"total"`
	// The rest is of a kind with Papers. Says is its situation in words, and Waits the documents whose signatures are missing:
	// the record itself, or one that changes it.
	Code  string        `json:"code,omitempty"`
	Says  *Notice       `json:"says,omitempty"`
	Waits []PortalPaper `json:"-"`
	// Dates is its period. Only Open returns what follows.
	Dates *Cell `json:"dates,omitempty"`
	// Paper is what the client downloads after everyone signed.
	Paper *PortalPaper `json:"paper,omitempty"`
	// Table has what it says now, Facts what both sides agreed on, and Past how it changed,
	// the last change first.
	Table *Panel       `json:"table,omitempty"`
	Facts []Fact       `json:"facts,omitempty"`
	Past  []PortalPast `json:"past,omitempty"`
}

// PortalPaper is a document of this module: a kind of record with a [Paper], and its ID.
type PortalPaper struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	// Ready is for the Core: everyone signed it, and the file is there.
	Ready bool `json:"ready"`
	// Label is the key of the button that downloads it.
	Label string `json:"label,omitempty"`
}

// PortalPast is one change to a document, for the client.
type PortalPast struct {
	Title Cell `json:"title"`
	// Lines say when it began, what it is worth since then, and why.
	Lines []Cell       `json:"lines"`
	Paper *PortalPaper `json:"paper,omitempty"`
}

// ClientNews is something that a module tells a client about a document that they see, and of which nobody tells them otherwise.
type ClientNews string

// What a client may hear of.
const (
	// NewsAmount says that what they pay changed.
	NewsAmount ClientNews = "amount"
	// NewsEnding says that the document ends soon.
	NewsEnding ClientNews = "ending"
)

// The texts of a kind of record with a [Portal]. portal_sees and portal_keeps have one line for each thing that the client
// sees, and that stays internal. Those that end in _many receive {records}.
var portalTexts = []string{
	"portal_ask", "portal_sees", "portal_keeps", "portal_only", "portal_shown", "portal_shown_many", "portal_hidden", "portal_hidden_many",
	"portal_show_help", "portal_hide", "portal_hide_help", "portal_held", "portal_title",
	"portal_state_waiting", "portal_state_running", "portal_state_done", "portal_state_ended", "portal_none", "portal_home", "portal_back",
}

// portalLineTexts are for one without others inside it, which the portal lists by situation.
var portalLineTexts = []string{"portal_search", "portal_open", "portal_ended"}

// portalHoldTexts are for one with others inside it. portal_count receives {seen} and {all}, and portal_progress {done} and {total}.
var portalHoldTexts = []string{"portal_count", "portal_count_none", "portal_progress", "portal_empty"}

// portalPaperTexts are for one with Papers. portal_who receives {client}, and portal_since {date}.
var portalPaperTexts = []string{
	"portal_who", "portal_nobody", "portal_since", "portal_internal", "portal_not_yet", "portal_mail", "portal_mail_help", "portal_about", "portal_group_waiting", "portal_group_running",
	"portal_group_ended", "portal_past", "portal_agreed", "portal_questions",
}
