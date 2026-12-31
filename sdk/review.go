package sdk

import "context"

// Review lets the team approve what a record has, in versions: files, videos of another site, and a text (EM-88). The
// Core keeps the versions, which never change after somebody sent them, the comments on a point of an image, and the
// decisions, which nobody changes or deletes. The module says who reviews, and keeps the situation of the record beside
// it, for its lists. It needs [Resource.Briefs], [Resource.Talk], and [Resource.Files], whose Keeps lets nobody change a
// file: only a new version has other files.
//
// Texts of the kind: review_waits, which names the ones that wait for the person and receives {count}.
type Review struct {
	// Of says how each of these records is reviewed, for those that the person of tx sees.
	Of func(ctx context.Context, tx Tx, ids []string) (map[string]Reviewing, error)
	// Moved keeps the situation of a record after a version or a decision. The Core has checked that the person may do
	// it, also when they only read the record.
	Moved func(ctx context.Context, tx Tx, id string, now ReviewState) error
	// Reasons are those that a person may choose when they ask for a change. The decision keeps their names.
	Reasons func(ctx context.Context, tx Tx) ([]Option, error)
	// Waiting returns the records that wait for a decision of the person, in the order to review them.
	Waiting func(ctx context.Context, tx Tx) ([]string, error)
	// Client also lets the client answer about a version that the team approved, or it is nil (EM-91).
	Client *ClientReview
}

// ClientReview sends the versions of a record to its client, who approves or asks for a change in the Client Portal, or by a
// link and a code. The Core keeps what was sent, who was asked, the answers, which nobody changes or deletes, and the
// conversation, apart from that of the team.
type ClientReview struct {
	// Area is the part of the portal that has these records. The agency opens it to its clients.
	Area string
	// Path is the address of its pages below /portal.
	Path string
	// Permission is what a person needs to send a version, to take it back, and to write to the client.
	Permission string
	// Read returns what the client reads of these records, beside the versions that they received. It runs as the contact:
	// core.rls_actor() is 'client_user' or 'guest_token', and core.rls_party_id() is the client. The policies of the module
	// show a record only while [ReviewState.ShownTo] is that client, so it may not use [Tx.WholeAgency].
	Read func(ctx context.Context, tx Tx, ids []string) (map[string]ClientBrief, error)
}

// ClientBrief is what the client reads of a record. It never has a person, an amount, or hours.
type ClientBrief struct {
	Title string `json:"title"`
	// About is where it goes, such as the channel, and may be empty.
	About string `json:"about,omitempty"`
	// Icon goes before About, and may be empty.
	Icon Icon `json:"icon,omitempty"`
}

// Reviewing is how a record is reviewed.
type Reviewing struct {
	// Reviewers are the memberships of who decides. One is enough, unless NeedsAll.
	Reviewers []string
	NeedsAll  bool
	// Sends reports that the person may send versions.
	Sends bool
	// OwnWork lets who sent a version approve it.
	OwnWork bool
	// Author hears of the decisions, besides who sent the version.
	Author string
	// Closed takes neither versions nor decisions, such as a record in the archive.
	Closed bool
	// Client is the ID of who the record is for, which a [ClientReview] needs.
	Client string
}

// The situations of a record with a [Review].
const (
	ReviewDraft    = "draft"
	ReviewWaiting  = "review"
	ReviewChanges  = "changes"
	ReviewApproved = "approved"
	// Those of a record that the team approved and sent to its client.
	ReviewWithClient     = "client"
	ReviewClientChanges  = "client_changes"
	ReviewClientApproved = "client_approved"
)

// ReviewState is the situation of a record after its last version and its last decision.
type ReviewState struct {
	State string
	// Version is the number of the last one that somebody sent, or 0.
	Version int
	// Approved are the memberships that approved this version.
	Approved []string
	// Decided reports that there is a decision about any version. The record can then no longer go away.
	Decided bool
	// ShownTo is the client that received a version, or empty. The policies of the module let that client read the record,
	// which goes to no other client from then on.
	ShownTo string
	// Asked counts who has to approve for the client, and Answered those who did.
	Asked, Answered int
}
