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
}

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

// PortalItem is a record as the client sees it. It never has a person, an amount, or hours.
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
}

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
