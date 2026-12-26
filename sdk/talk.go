package sdk

import (
	"context"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Talk lets the team comment on the records of a kind. The Core keeps the comments, shows them only to who
// sees the record, and tells who has to know of them. Texts of the kind: talk_this names the record in the
// middle of a phrase, and talk_all says who [Crowd.All] is.
type Talk struct {
	// Tab is the tab of [Record] that has the comments, or empty for one without tabs. The Core writes its
	// count.
	Tab string
	// Crowd says who takes part in a record that the person of tx sees.
	Crowd func(ctx context.Context, tx Tx, id string) (Crowd, error)
}

// Crowd are memberships of who takes part in a record. The Core leaves out who does not see it.
type Crowd struct {
	// All are those that a comment to everyone calls.
	All []string
	// Near hear of every comment, unless they chose not to.
	Near []string
}

// EveryoneID takes the place of a membership in a mention of [Crowd.All].
const EveryoneID = "all"

const mentionAttribute = "data-mention"

// RichTalk is [Rich] for a comment, which may also call people. A mention is a span whose attribute
// data-mention has a membership or [EveryoneID]: names gives the name of each one now, and one without a name
// becomes plain text. Whoever shows the comment asks again, so it follows a change of name.
func RichTalk(text string, names map[string]string) string { return cleanRich(text, names) }

// RichMentions returns who a comment calls, each one once.
func RichMentions(text string) (ids []string) {
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if id := mentionOf(node); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for _, node := range parseRich(text) {
		walk(node)
	}

	return ids
}

// mentionOf returns who a span calls, or "".
func mentionOf(node *html.Node) string {
	if node.Type != html.ElementNode || node.Data != "span" {
		return ""
	}
	for _, attribute := range node.Attr {
		if id := strings.ToLower(attribute.Val); attribute.Key == mentionAttribute && (id == EveryoneID || IsID(id)) {
			return id
		}
	}

	return ""
}

func writeMention(out *strings.Builder, id, name string) {
	out.WriteString(`<span ` + mentionAttribute + `="` + id + `">@` + html.EscapeString(name) + `</span>`)
}
