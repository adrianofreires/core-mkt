package sdk

import (
	"context"
	"strings"
	"unicode/utf8"
)

const (
	maxWords    = 8
	minToSearch = 2
)

// Search finds records by their name and their code, for the search that every page has. It runs in a read-only
// transaction of its own, for a short time, and only for whoever reads the kind of record: the policies hide the
// records that are not the person's, so never look for them with [Tx.WholeAgency].
//
// The answer says as little as a line needs. A search that finds something by what the person may not read, such
// as the name of a client whom they do not see, would tell them that it exists.
type Search func(ctx context.Context, tx Tx, q SearchQuery) (*SearchResult, error)

// SearchQuery is what the person wrote.
type SearchQuery struct {
	Text string
	// Limit is how many records the page shows. The others are in the list.
	Limit int
}

// Words are the parts of the text. A record has to have them all, in any order: see [InName].
func (q SearchQuery) Words() []string { return Words(q.Text) }

// Words splits what someone wrote in a search. What comes after many words changes nothing.
func Words(text string) []string {
	words := strings.Fields(text)

	return words[:min(len(words), maxWords)]
}

// Searchable reports whether a text is long enough to look for.
func Searchable(text string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(text)) >= minToSearch
}

// InName is a condition of [Where.And]: every one of [Words], its only value, is somewhere in name, which is an
// expression of SQL. It ignores accents and capital letters.
func InName(name string) string {
	return `NOT EXISTS (SELECT 1 FROM UNNEST(?::text[]) w (word) WHERE STRPOS(core.search_text(` + name + `), core.search_text(w.word)) = 0)`
}

// SearchResult has the best records first, and those that are over after all the others.
type SearchResult struct {
	Hits []Hit `json:"hits"`
	// Total counts what the list finds for the same text, in every status, when Hits leaves some out. The page
	// then offers to open the list.
	Total int `json:"total"`
	// Tab is the one of the list that has all of them, or empty.
	Tab string `json:"tab,omitempty"`
}

// Hit is a record that a search found.
type Hit struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Code  string `json:"code,omitempty"`
	// Within is the name of the record that this one is a part of, and takes the place of About.
	Within string `json:"within,omitempty"`
	// About tells records with the same name apart, such as the client and the project of a task.
	About []string `json:"about,omitempty"`
	// Logo is the image of a client.
	Logo string `json:"logo,omitempty"`
	// Status goes at the end of the line, or is nil when it says nothing.
	Status *Status `json:"status,omitempty"`
	// Muted shows a record that is over or out of use.
	Muted bool `json:"muted,omitzero"`
}
