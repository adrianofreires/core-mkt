package sdk

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	maxWords    = 8
	minToSearch = 2

	// An excerpt has some words before the one that the search found.
	excerptLength = 140
	excerptBefore = 40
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

// InWords is [InName] for a column that has a text already in its plain form. A long text needs one, or each search
// takes the marks out of every text again:
//
//	words TEXT NOT NULL GENERATED ALWAYS AS (core.search_rich(description)) STORED
func InWords(column string) string {
	return `NOT EXISTS (SELECT 1 FROM UNNEST(?::text[]) w (word) WHERE STRPOS(` + column + `, core.search_text(w.word)) = 0)`
}

// Where [Resource.SearchTexts] found the words: a key of [Hit.In].
const (
	InDescription = "core.search.in_description"
	InChecklist   = "core.search.in_checklist"
	InComment     = "core.search.in_comment"
)

// Plain writes a text without accents and in lower case, as core.search_text does.
func Plain(text string) string {
	bare, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn))), text)
	if err != nil {
		bare = text
	}

	return strings.ToLower(bare)
}

// Excerpt returns the part of a text without marks where the first of the words is, on one line.
func Excerpt(text string, words []string) string {
	letters := []rune(norm.NFC.String(strings.Join(strings.Fields(text), " ")))
	if len(letters) <= excerptLength {
		return string(letters)
	}
	// A letter may turn into none or into several, so each one remembers where it is in the plain text.
	starts, flat := make([]int, len(letters)), strings.Builder{}
	for i, letter := range letters {
		starts[i] = flat.Len()
		if letter < utf8.RuneSelf {
			flat.WriteRune(unicode.ToLower(letter))
		} else {
			flat.WriteString(Plain(string(letter)))
		}
	}
	first := -1
	for _, word := range words {
		if at := strings.Index(flat.String(), Plain(word)); at >= 0 && (first < 0 || at < first) {
			first = at
		}
	}
	from := 0
	for from < len(letters)-1 && starts[from+1] <= first {
		from++
	}
	// It starts at a word, unless there is none near.
	at := from
	from = max(0, min(from-excerptBefore, len(letters)-excerptLength))
	for next := from; from > 0 && next < at; next++ {
		if letters[next] == ' ' {
			from = next + 1

			break
		}
	}
	to := min(from+excerptLength, len(letters))
	excerpt := strings.TrimSpace(string(letters[from:to]))
	if from > 0 {
		excerpt = "…" + excerpt
	}
	if to < len(letters) {
		excerpt += "…"
	}

	return excerpt
}

// SearchResult has the best records first, and those that are over after all the others.
type SearchResult struct {
	Hits []Hit `json:"hits"`
	// Total counts what the list finds for the same text, in every status, when Hits leaves some out. The page
	// then offers to open the list.
	Total int `json:"total"`
	// Tab is the one of the list that has all of them, or empty.
	Tab string `json:"tab,omitempty"`
	// More reports that [Resource.SearchTexts] left some out. No list has them.
	More bool `json:"more,omitzero"`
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
	// Href is where it opens, when that is not the page of the record.
	Href string `json:"href,omitempty"`
	// In is where a search inside texts found it, such as [InDescription], and Excerpt is that part of the text.
	In      string `json:"in,omitempty"`
	Excerpt string `json:"excerpt,omitempty"`
}
