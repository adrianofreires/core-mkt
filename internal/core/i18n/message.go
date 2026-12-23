package i18n

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	textmessage "golang.org/x/text/message"
)

// Message is a parsed text in the subset of ICU MessageFormat that the ERP accepts: {name},
// {count, plural, ...}, and {kind, select, ...}. Go has no ICU in its standard library, so the
// subset is what this package and the browser are tested to write identically. Anything else is an
// error, including quoting: a text cannot contain literal braces.
type Message []node

type node struct {
	text     string // literal, when argument is empty
	argument string
	kind     nodeKind
	branches []branch
}

type nodeKind int

const (
	kindText nodeKind = iota
	kindArgument
	kindPlural
	kindSelect
	kindNumber // the # inside a plural
)

type branch struct {
	selector string
	message  Message
}

var pluralCategories = []string{"zero", "one", "two", "few", "many", "other"}

var errUnbalanced = errors.New("unbalanced braces")

// Parse reads a text, and rejects what is outside the subset.
func Parse(text string) (Message, error) {
	p := &parser{text: text}
	message, err := p.message("")
	if err == nil && p.at < len(p.text) {
		err = errUnbalanced
	}
	if err != nil {
		return nil, fmt.Errorf("i18n: %w at position %d of %q", err, p.at, text)
	}

	return message, nil
}

type parser struct {
	text string
	at   int
}

// message reads until the end of the text or an unmatched closing brace. number is the argument
// that # stands for, or "" outside a plural.
func (p *parser) message(number string) (Message, error) {
	var nodes Message
	start := p.at
	flush := func() {
		if p.at > start {
			nodes = append(nodes, node{text: p.text[start:p.at]})
		}
	}

	for p.at < len(p.text) {
		switch c := p.text[p.at]; {
		case c == '\'' && p.at+1 < len(p.text) && strings.IndexByte("'{}#|<", p.text[p.at+1]) >= 0:
			return nil, errors.New("quoting is not supported")
		case c == '}':
			flush()

			return nodes, nil
		case c == '#' && number != "":
			flush()
			p.at++
			start = p.at
			nodes = append(nodes, node{argument: number, kind: kindNumber})
		case c == '{':
			flush()
			argument, err := p.argument(number)
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, argument)
			start = p.at
		default:
			p.at++
		}
	}
	flush()

	return nodes, nil
}

// argument reads from an opening brace to the matching closing one.
func (p *parser) argument(number string) (node, error) {
	p.at++
	name := p.word()
	if name == "" {
		return node{}, errors.New("an argument needs a name")
	}
	if p.take('}') {
		return node{argument: name, kind: kindArgument}, nil
	}
	if !p.take(',') {
		return node{}, errUnbalanced
	}

	result := node{argument: name}
	switch format := p.word(); format {
	case "plural":
		result.kind, number = kindPlural, name
	case "select":
		result.kind = kindSelect
	default:
		return node{}, fmt.Errorf("the format %q is not supported", format)
	}
	if !p.take(',') {
		return node{}, errors.New("a comma is missing")
	}

	seen := map[string]bool{}
	for !p.take('}') {
		selector := p.word()
		if err := checkSelector(result.kind, selector); err != nil {
			return node{}, err
		}
		if seen[selector] {
			return node{}, fmt.Errorf("the case %q is repeated", selector)
		}
		seen[selector] = true
		if !p.take('{') {
			return node{}, fmt.Errorf("the case %q has no text", selector)
		}
		message, err := p.message(number)
		if err != nil {
			return node{}, err
		}
		if !p.take('}') {
			return node{}, errUnbalanced
		}
		result.branches = append(result.branches, branch{selector, message})
	}
	if !seen["other"] {
		return node{}, errors.New("the case \"other\" is missing")
	}

	return result, nil
}

func checkSelector(kind nodeKind, selector string) error {
	valid := selector != "" && !strings.HasPrefix(selector, "=")
	if kind == kindPlural {
		exact, isExact := strings.CutPrefix(selector, "=")
		_, err := strconv.ParseUint(exact, 10, 32)
		valid = isExact && err == nil || slices.Contains(pluralCategories, selector)
	}
	if !valid {
		return fmt.Errorf("the case %q is not valid", selector)
	}

	return nil
}

// word reads a name, a format, or a selector, and the spaces around it.
func (p *parser) word() string {
	p.spaces()
	start := p.at
	for p.at < len(p.text) {
		c := p.text[p.at]
		if c != '_' && c != '=' && (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			break
		}
		p.at++
	}
	word := p.text[start:p.at]
	p.spaces()

	return word
}

func (p *parser) spaces() {
	for p.at < len(p.text) && (p.text[p.at] == ' ' || p.text[p.at] == '\n') {
		p.at++
	}
}

func (p *parser) take(c byte) bool {
	if p.at < len(p.text) && p.text[p.at] == c {
		p.at++
		if c == '}' || c == '{' {
			return true
		}
		p.spaces()

		return true
	}

	return false
}

// Arguments returns the names that the message needs, sorted, each with its kind. Two languages
// must agree on them.
func (m Message) Arguments() []string {
	var names []string
	for _, n := range m {
		switch n.kind {
		case kindArgument:
			names = append(names, n.argument)
		case kindPlural:
			names = append(names, n.argument+" (plural)")
		case kindSelect:
			names = append(names, n.argument+" (select)")
		}
		for _, b := range n.branches {
			names = append(names, b.message.Arguments()...)
		}
	}
	slices.Sort(names)

	return slices.Compact(names)
}

// Format writes the message in a language. Values are strings or integers.
func (m Message) Format(locale string, values map[string]any) (string, error) {
	tag, err := language.Parse(locale)
	if err != nil {
		return "", fmt.Errorf("i18n: %w", err)
	}
	var b strings.Builder
	if err := m.format(&b, tag, values); err != nil {
		return "", err
	}

	return b.String(), nil
}

func (m Message) format(b *strings.Builder, tag language.Tag, values map[string]any) error {
	for _, n := range m {
		if n.kind == kindText {
			b.WriteString(n.text)
			continue
		}
		value, given := values[n.argument]
		if !given {
			return fmt.Errorf("i18n: the value of %q is missing", n.argument)
		}

		switch n.kind {
		case kindArgument:
			fmt.Fprint(b, value)
		case kindSelect:
			if err := n.pick(fmt.Sprint(value)).format(b, tag, values); err != nil {
				return err
			}
		default:
			count, ok := integer(value)
			if !ok {
				return fmt.Errorf("i18n: the value of %q must be an integer that is not negative", n.argument)
			}
			if n.kind == kindNumber {
				textmessage.NewPrinter(tag).Fprintf(b, "%d", count)
				continue
			}
			if err := n.pick("="+strconv.Itoa(count), category(tag, count)).format(b, tag, values); err != nil {
				return err
			}
		}
	}

	return nil
}

// pick returns the text of the first selector that exists, or of "other".
func (n node) pick(selectors ...string) Message {
	for _, selector := range append(selectors, "other") {
		for _, b := range n.branches {
			if b.selector == selector {
				return b.message
			}
		}
	}

	return nil
}

func integer(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, v >= 0
	case int64:
		return int(v), v >= 0
	}

	return 0, false
}

func category(tag language.Tag, count int) string {
	switch plural.Cardinal.MatchPlural(tag, count, 0, 0, 0, 0) {
	case plural.Zero:
		return "zero"
	case plural.One:
		return "one"
	case plural.Two:
		return "two"
	case plural.Few:
		return "few"
	case plural.Many:
		return "many"
	}

	return "other"
}
