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
}

// The situations of a record with a [Review].
const (
	ReviewDraft    = "draft"
	ReviewWaiting  = "review"
	ReviewChanges  = "changes"
	ReviewApproved = "approved"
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
}
