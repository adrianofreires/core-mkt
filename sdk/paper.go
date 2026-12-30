package sdk

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Paper lets the team write the text of a record that becomes a document, such as a contract (EM-104). The Core has the
// editor, the versions, who signs, the letterhead of the agency, and the PDF. The module says what the text is about.
//
// A text is a small HTML, which [PaperText] cleans, and its fields take their values only when somebody looks at it.
type Paper struct {
	// Tab is the one of the record that has the text. It shows only to who passes Sees.
	Tab string
	// Sees reports whether the person may read the text, which says everything about the record.
	Sees func(tx Tx) bool
	// About says between whom the text is, and the fields of the module. Without an ID, they have no values: it is for a
	// template. Its texts that become data, such as those of [Tx.Text], are in the language of the agency.
	About func(ctx context.Context, tx Tx, id string) (*PaperAbout, error)
	// Models are the texts that somebody may take in place of the one that is there, or is nil.
	Models func(ctx context.Context, tx Tx) ([]PaperModel, error)
	// Changed keeps in the history of the record that somebody saved the text ("text") or who signs ("signers").
	Changed func(ctx context.Context, tx Tx, id, what string) error
	// Signing closes the text for people to sign, or is nil.
	Signing *Signing
}

// PaperAbout is what a [Paper] is about.
type PaperAbout struct {
	Title, Code string
	// State is the key of what the record is now, such as a draft.
	State string
	// Client and Company are the IDs of the two sides. The Core has the fields about both.
	Client, Company string
	// Locked is the key of why nobody changes the text, nor who signs it, anymore, or is empty.
	Locked string
	// Version is the one that people sign or signed, or zero. The Core then shows it as it was closed, and never the Fields.
	Version int
	Fields  []PaperField
}

// PaperModel is a text to start with.
type PaperModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

// PaperField is something that a text takes from the record, such as the first day of a contract.
type PaperField struct {
	// Name is what the text keeps, such as contract.start. It never changes.
	Name string `json:"name"`
	// Label and Group are keys of texts. Text takes the place of Label for a name that is data.
	Label string `json:"label,omitempty"`
	Text  string `json:"text,omitempty"`
	Group string `json:"group"`
	// Of is the key of what goes in {name} of Label, such as the name of a document in a country.
	Of string `json:"of,omitempty"`
	// Value is empty while nobody wrote it.
	Value string `json:"value,omitempty"`
	// Block fields stand on their own line: a Table, or the places to sign.
	Block bool        `json:"block,omitzero"`
	Table *PaperTable `json:"table,omitempty"`
	Signs []PaperSign `json:"signs,omitempty"`
	// Unused is the key of why the record has no such thing, so that nobody waits for its value.
	Unused string `json:"unused,omitempty"`
	// Where is the place of the value: PaperRecord, for the form of the record, or one of the Core.
	Where string `json:"where,omitempty"`
}

// The places of the values of a text.
const (
	PaperRecord  = "record"
	PaperClient  = "client"
	PaperSigners = "signers"
	PaperCompany = "company"
)

// Lacks reports whether a text that uses this field misses something.
func (f PaperField) Lacks() bool {
	return f.Value == "" && f.Table == nil && len(f.Signs) == 0 && f.Unused == ""
}

// PaperTable is a table of a text. The columns after the first one of a table with Amounts go to the end of the line.
type PaperTable struct {
	Head    []string   `json:"head"`
	Rows    [][]string `json:"rows"`
	Foot    [][]string `json:"foot,omitempty"`
	Amounts bool       `json:"amounts,omitzero"`
}

// PaperSign is a place to sign: who, and what goes below the name.
type PaperSign struct {
	Name  string   `json:"name"`
	About []string `json:"about"`
}

// Signatory is somebody who signs a text. Side is agency, client, or witness, and For the name of the company or of the
// client that they sign for.
type Signatory struct{ Side, Name, For string }

// PaperForm is what a [FieldPaper] needs. The Core fills it in.
type PaperForm struct {
	Fields []PaperField `json:"fields"`
	Look   any          `json:"look"`
	Agency string       `json:"agency"`
	Clause string       `json:"clause"`
	Locale string       `json:"locale"`
}

// MaxPaper is the greatest size of a text, in bytes of HTML.
const MaxPaper = 200000

var (
	paperField = regexp.MustCompile(`^[a-z_]{1,40}\.[a-z0-9_-]{1,60}$`)
	paperTags  = map[atom.Atom]string{
		atom.P: "p", atom.H2: "h2", atom.Ul: "ul", atom.Ol: "ol", atom.Li: "li",
		atom.Strong: "strong", atom.B: "strong", atom.Em: "em", atom.I: "em", atom.U: "u",
		atom.H1: "h2", atom.H3: "p", atom.H4: "p", atom.H5: "p", atom.H6: "p", atom.Div: "p", atom.Blockquote: "",
	}
)

// PaperText returns the text of a [Paper] with only what Core MKT knows: paragraphs, titles (h2), lists, bold, italic,
// underline, and line breaks. A paragraph with data-clause="1" is the heading of a clause, and with "2" an item of it: the
// numbers are never in the text. A <span data-field> takes the value of a field, a <div data-field> stands on its own line,
// and <hr> starts another page. An empty text has nothing to read.
func PaperText(text string) string {
	out := &strings.Builder{}
	for _, node := range parseRich(text) {
		writePaper(out, node, 0)
	}
	clean := out.String()
	if strings.TrimSpace(PlainText(clean)) == "" && len(PaperFields(clean)) == 0 {
		return ""
	}

	return clean
}

// PaperNodes parses a text for whoever draws it.
func PaperNodes(text string) []*html.Node { return parseRich(PaperText(text)) }

// PaperAttribute reads one of a node, or returns an empty text.
func PaperAttribute(node *html.Node, name string) string {
	for _, attribute := range node.Attr {
		if attribute.Key == name {
			return attribute.Val
		}
	}

	return ""
}

// PaperFields lists the fields that a text uses, each one once.
func PaperFields(text string) (names []string) {
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if name := PaperAttribute(node, "data-field"); paperField.MatchString(name) && !slices.Contains(names, name) {
			names = append(names, name)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for _, node := range parseRich(text) {
		walk(node)
	}

	return names
}

func writePaper(out *strings.Builder, node *html.Node, depth int) {
	switch node.Type {
	case html.TextNode:
		out.WriteString(html.EscapeString(node.Data))
		return
	case html.ElementNode:
	default:
		return
	}
	if node.Namespace != "" || slices.Contains(richDropped, node.DataAtom) || depth > maxDepth {
		return
	}
	if name := PaperAttribute(node, "data-field"); paperField.MatchString(name) && (node.DataAtom == atom.Span || node.DataAtom == atom.Div) {
		out.WriteString("<" + node.Data + ` data-field="` + name + `"></` + node.Data + ">")
		return
	}
	switch node.DataAtom {
	case atom.Br:
		out.WriteString("<br>")
		return
	case atom.Hr:
		out.WriteString("<hr>")
		return
	}
	tag, attributes := paperTags[node.DataAtom], ""
	if node.DataAtom == atom.Div && holdsBlocks(node) {
		tag = ""
	}
	if level := PaperAttribute(node, "data-clause"); node.DataAtom == atom.P && (level == "1" || level == "2") {
		attributes = ` data-clause="` + level + `"`
	}
	if tag != "" {
		out.WriteString("<" + tag + attributes + ">")
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		writePaper(out, child, depth+1)
	}
	if tag != "" {
		out.WriteString("</" + tag + ">")
	}
}

// Prospect is somebody who is not a client yet, but may become one, such as whoever receives a contract.
type Prospect struct {
	Name  string
	Email string
	// Document is optional. The Country Pack checks it, and it says whether they are a person or a company.
	Document string
}
