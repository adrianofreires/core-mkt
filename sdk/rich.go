package sdk

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// MaxRich is the greatest size of a rich text, in bytes of HTML.
const MaxRich = 100000

// RichFonts and RichSizes are the closed lists of the editor. The color is free (EM-58).
var (
	RichFonts = []string{"arial", "georgia", "times", "verdana", "mono", "courier"}
	RichSizes = []string{"10", "12", "14", "16", "18", "20", "24", "28", "32", "40", "48"}
)

var (
	richTags = map[atom.Atom]string{
		atom.P: "p", atom.H2: "h2", atom.H3: "h3", atom.Ul: "ul", atom.Ol: "ol", atom.Li: "li", atom.Blockquote: "blockquote",
		atom.Strong: "strong", atom.B: "strong", atom.Em: "em", atom.I: "em", atom.U: "u", atom.S: "s", atom.Strike: "s", atom.Del: "s",
		atom.A: "a", atom.Span: "span",
		// What someone pastes from elsewhere keeps its structure.
		atom.H1: "h2", atom.H4: "h3", atom.H5: "h3", atom.H6: "h3", atom.Div: "p",
	}
	// richDropped lose their content too, because it is not text.
	richDropped = []atom.Atom{atom.Script, atom.Style, atom.Template, atom.Title, atom.Textarea, atom.Iframe, atom.Noscript,
		atom.Object, atom.Svg, atom.Math, atom.Select}
	richBlocks = []string{"p", "h2", "h3", "li", "blockquote"}
	inkRe      = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

// Rich returns a rich text with only the formats that Core MKT knows. A rich text is a small HTML:
// paragraphs, two sizes of titles, lists, quotes, links, and spans whose attributes data-font, data-size,
// and data-ink have the font, the size in pixels, and the color. It has no style, class, or script, so
// that the database does not depend on an editor. An empty text has nothing to read.
//
// The Core cleans what it receives in a FieldRich and what it shows. A module cleans the rich text that
// one of its actions receives.
func Rich(text string) string { return cleanRich(text, nil) }

func cleanRich(text string, names map[string]string) string {
	out := &strings.Builder{}
	for _, node := range parseRich(text) {
		writeRich(out, node, names, 0)
	}
	if strings.TrimSpace(PlainText(out.String())) == "" {
		return ""
	}

	return out.String()
}

// PlainText returns the words of a rich text, with each block on a line of its own.
func PlainText(text string) string {
	out := &strings.Builder{}
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		switch {
		case node.Type == html.TextNode:
			out.WriteString(node.Data)
		case node.DataAtom == atom.Br:
			out.WriteByte('\n')
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if slices.Contains(richBlocks, node.Data) && !strings.HasSuffix(out.String(), "\n") {
			out.WriteByte('\n')
		}
	}
	for _, node := range parseRich(text) {
		walk(node)
	}

	return strings.TrimSpace(out.String())
}

// RichNodes parses a rich text for whoever draws it somewhere else than in a browser.
func RichNodes(text string) []*html.Node { return parseRich(Rich(text)) }

func parseRich(text string) []*html.Node {
	if text == "" {
		return nil
	}
	nodes, err := html.ParseFragment(strings.NewReader(text), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil { // A strings.Reader never fails.
		return nil
	}

	return nodes
}

// maxDepth stops what no editor writes.
const maxDepth = 40

func writeRich(out *strings.Builder, node *html.Node, names map[string]string, depth int) {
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
	if node.DataAtom == atom.Br {
		out.WriteString("<br>")
		return
	}
	if id := mentionOf(node); names[id] != "" {
		writeMention(out, id, names[id])
		return
	}

	tag := richTags[node.DataAtom]
	attributes := richAttributes(tag, node)
	if attributes == "" && (tag == "span" || tag == "a") || node.DataAtom == atom.Div && holdsBlocks(node) {
		tag = ""
	}
	if tag != "" {
		out.WriteString("<" + tag + attributes + ">")
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		writeRich(out, child, names, depth+1)
	}
	if tag != "" {
		out.WriteString("</" + tag + ">")
	}
}

// holdsBlocks reports that a <div> is a box, and not a paragraph.
func holdsBlocks(node *html.Node) bool {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if tag := richTags[child.DataAtom]; tag == "ul" || tag == "ol" || slices.Contains(richBlocks, tag) || child.DataAtom == atom.Table {
			return true
		}
	}

	return false
}

func richAttributes(tag string, node *html.Node) string {
	out := ""
	for _, attribute := range node.Attr {
		name, value := attribute.Key, strings.TrimSpace(attribute.Val)
		switch {
		case tag == "a" && name == "href":
			if address, ok := WebAddress(value); ok {
				return ` href="` + html.EscapeString(address) + `" target="_blank" rel="noopener noreferrer nofollow"`
			}
		case tag != "span":
		case name == "data-font" && slices.Contains(RichFonts, value),
			name == "data-size" && slices.Contains(RichSizes, value),
			name == "data-ink" && inkRe.MatchString(strings.ToLower(value)):
			if !strings.Contains(out, name) {
				out += " " + name + `="` + strings.ToLower(value) + `"`
			}
		}
	}

	return out
}

// WebAddress reports whether a link goes to a page or to an e-mail, and nowhere else, and returns it.
func WebAddress(text string) (string, bool) {
	address, err := url.Parse(strings.TrimSpace(text))
	if err != nil {
		return "", false
	}
	switch strings.ToLower(address.Scheme) {
	case "http", "https":
		return address.String(), address.Hostname() != ""
	case "mailto":
		return address.String(), address.Opaque != ""
	}

	return "", false
}
