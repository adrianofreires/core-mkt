package paper

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"codeberg.org/go-pdf/fpdf"
	"golang.org/x/net/html"

	"github.com/adrianofreires/core-mkt/sdk"
)

// This file draws the text of an [sdk.Paper], such as a contract (EM-104). It breaks the lines by itself, because the
// library neither justifies a line with more than one style nor keeps a heading with what follows it.

// Letter is a text with everything that goes on the paper.
type Letter struct {
	Sheet
	Title, Code string
	// State is in the footer, such as "Draft".
	State string
	// Body is what [sdk.PaperText] returns.
	Body   string
	Fields map[string]Filled
	// Logo is a PNG for the top of the page. Without one, the Symbol stands there with the name of the agency.
	Logo, Symbol []byte
	// Place is start, center, or none.
	Place     string
	EveryPage bool
	Justified bool
	Footer    string
	// Numbers and Clause are those of [Number].
	Numbers, Clause string
}

// Filled is a field with its name in the language of the text, which stands there while it has no value.
type Filled struct {
	sdk.PaperField
	Name string
}

// Millimeters, and points for the size of a font.
const (
	letterText   = 10.5
	letterTitle  = 14
	letterSmall  = 8.5
	letterLine   = 1.5
	letterBottom = 24.0
	between      = 2.6 // Between two paragraphs.
	point        = 0.3528
)

// Number returns how each block of a text starts, in the same order, and nothing for one without a number. style is words,
// plain, or none, and clause is how a heading says its number in words, with {number} in its place.
func Number(blocks []*html.Node, style, clause string) []string {
	starts := make([]string, len(blocks))
	if style == "none" {
		return starts
	}
	heading, item := 0, 0
	for i, block := range blocks {
		switch sdk.PaperAttribute(block, "data-clause") {
		case "1":
			heading, item = heading+1, 0
			starts[i] = strconv.Itoa(heading) + "."
			if style == "words" {
				starts[i] = strings.ReplaceAll(clause, "{number}", strconv.Itoa(heading)) + "."
			}
		case "2":
			item++
			starts[i] = strconv.Itoa(item)
			if heading > 0 {
				starts[i] = strconv.Itoa(heading) + "." + starts[i]
			}
		}
	}

	return starts
}

// DrawText returns the PDF.
func DrawText(l Letter) ([]byte, error) {
	pages := 0
	var out []byte
	for range 2 { // The second time, the footer knows how many pages there are.
		p := l.draw(pages)
		pages = p.PageCount()
		into := &bytes.Buffer{}
		if err := p.Output(into); err != nil {
			return nil, fmt.Errorf("paper: draw the text of %q: %w", l.Code, err)
		}
		out = into.Bytes()
	}

	return out, nil
}

type letter struct {
	page
	Letter
	tall float64
}

func (l Letter) draw(pages int) *letter {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("inter", "", regular)
	pdf.AddUTF8FontFromBytes("inter", "B", bold)
	pdf.AddUTF8FontFromBytes("inter", "I", italic)
	pdf.AddUTF8FontFromBytes("inter", "BI", boldItalic)
	pdf.SetMargins(margin, margin, margin)
	pdf.SetCellMargin(0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle(l.Title, true)
	pdf.SetAuthor(l.Agency, true)
	pdf.SetCreator("Core MKT", true)
	pdf.SetLang(l.Lang)
	pdf.SetCreationDate(l.Made)
	pdf.SetModificationDate(l.Made)
	pdf.SetCatalogSort(true)
	width, tall := pdf.GetPageSize()
	p := &letter{page: page{Fpdf: pdf, margin: margin, width: width - 2*margin}, Letter: l, tall: tall}
	pdf.SetHeaderFuncMode(p.header, false)
	pdf.SetFooterFunc(func() { p.footer(pages) })
	pdf.AddPage()

	blocks := []*html.Node{}
	for _, node := range sdk.PaperNodes(l.Body) {
		if node.Type == html.ElementNode {
			blocks = append(blocks, node)
		}
	}
	starts := Number(blocks, l.Numbers, l.Clause)
	for i, node := range blocks {
		p.block(node, starts[i], 0, i == 0)
	}

	return p
}

func (p *letter) header() {
	p.SetXY(margin, margin)
	if p.Place == "none" || p.PageNo() > 1 && !p.EveryPage {
		return
	}
	const logoWide, logoTall, symbol = 60.0, 18.0, 10.0
	bottom, options := margin, fpdf.ImageOptions{ImageType: "PNG"}
	place := func(width float64) float64 {
		if p.Place == "center" {
			return margin + (p.width-width)/2
		}

		return margin
	}
	switch {
	case len(p.Logo) > 0:
		info := p.RegisterImageOptionsReader("logo", options, bytes.NewReader(p.Logo))
		if info == nil {
			return
		}
		scale := min(logoWide/info.Width(), logoTall/info.Height())
		width, height := info.Width()*scale, info.Height()*scale
		p.ImageOptions("logo", place(width), margin-4, width, height, false, options, 0, "")
		bottom += height - 4
	default:
		p.style("B", 12, 0)
		name, left := clean(p.Agency), 0.0
		if len(p.Symbol) > 0 && p.RegisterImageOptionsReader("symbol", options, bytes.NewReader(p.Symbol)) != nil {
			left = symbol + 3
		}
		x := place(left + p.GetStringWidth(name))
		if left > 0 {
			p.ImageOptions("symbol", x, margin-4, symbol, symbol, false, options, 0, "")
		}
		p.Text(x+left, margin-4+symbol/2+1.5, name)
		bottom += symbol - 4
	}
	p.SetDrawColor(225, 225, 225)
	p.SetLineWidth(0.2)
	p.Line(margin, bottom+4, margin+p.width, bottom+4)
	p.SetXY(margin, bottom+11)
}

func (p *letter) footer(pages int) {
	p.style("", 8, gray)
	parts := []string{}
	for _, one := range []string{p.Code, p.State, p.Footer} {
		if one != "" {
			parts = append(parts, clean(one))
		}
	}
	number := strings.NewReplacer("{page}", strconv.Itoa(p.PageNo()), "{pages}", strconv.Itoa(pages)).Replace(p.Page)
	wide := p.GetStringWidth(number)
	said := p.SplitText(strings.Join(parts, " · ")+" ", p.width-wide-6)
	for i, one := range said[:min(len(said), 2)] {
		p.Text(margin, p.tall-13+float64(i)*3.6, one)
	}
	p.Text(margin+p.width-wide, p.tall-13, number)
}

// fits reports whether this much still goes on the page.
func (p *letter) fits(height float64) bool { return p.GetY()+height <= p.tall-letterBottom }

func (p *letter) keep(height float64) {
	if !p.fits(height) {
		p.AddPage()
	}
}

func (p *letter) block(node *html.Node, start string, indent float64, first bool) {
	name := sdk.PaperAttribute(node, "data-field")
	switch {
	case node.Data == "hr":
		p.AddPage()

		return
	case name != "":
		p.gap(first)
		p.field(name)

		return
	case node.Data == "ul" || node.Data == "ol":
		if indent == 0 {
			p.gap(first)
		}
		at := 0
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Data != "li" {
				continue
			}
			at++
			mark := "•"
			if node.Data == "ol" {
				mark = strconv.Itoa(at) + "."
			}
			p.item(child, mark, indent+indentation)
		}

		return
	}
	f := font{size: letterText}
	more := 0.0
	switch {
	case node.Data == "h2":
		f.bold, f.size, more = true, letterTitle, 2*letterText*point*letterLine
	case sdk.PaperAttribute(node, "data-clause") == "1":
		f.bold, more = true, 2*letterText*point*letterLine
	}
	p.gap(first)
	if more > 0 && !first {
		p.Ln(1.6)
	}
	words := p.words(node, f)
	if start != "" {
		words = append([]word{{pieces: []piece{{text: start, font: f}}, spaced: true}}, words...)
	}
	p.paragraph(words, indent, f.size, more, p.Justified && more == 0)
}

func (p *letter) gap(first bool) {
	if !first {
		p.Ln(between)
	}
}

// item is one of a list, with its mark before the first line.
func (p *letter) item(node *html.Node, mark string, indent float64) {
	marked := false
	inline := &html.Node{Type: html.ElementNode, Data: "p"}
	say := func(from *html.Node) {
		p.Ln(1.2)
		line := letterText * point * letterLine
		p.keep(line)
		if !marked {
			p.style("", letterText, 0)
			p.Text(margin+indent-indentation+1.5, p.GetY()+line*0.7, mark)
			marked = true
		}
		p.paragraph(p.words(from, font{size: letterText}), indent, letterText, 0, p.Justified)
	}
	flush := func() {
		if inline.FirstChild != nil {
			say(inline)
			inline = &html.Node{Type: html.ElementNode, Data: "p"}
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		switch child.Data {
		case "p", "h2":
			flush()
			say(child)
		case "ul", "ol":
			flush()
			p.block(child, "", indent, true)
		default:
			one := *child
			one.Parent, one.PrevSibling, one.NextSibling = nil, nil, nil
			one.FirstChild, one.LastChild = child.FirstChild, child.LastChild
			inline.AppendChild(&one)
		}
	}
	flush()
}

type font struct {
	bold, italic, under, missing bool
	size                         float64
}

func (f font) name() (style string) {
	if f.bold {
		style = "B"
	}
	if f.italic {
		style += "I"
	}

	return style
}

type piece struct {
	text string
	font
	width float64
}

// word is what stays in one line. It may have more than one style, as in "<strong>1</strong>st".
type word struct {
	pieces []piece
	// spaced says that a space comes after it, and ends that the line does.
	spaced, ends bool
}

func (w word) width() (sum float64) {
	for _, one := range w.pieces {
		sum += one.width
	}

	return sum
}

// words takes the text of a node apart, with the values of its fields.
func (p *letter) words(node *html.Node, f font) (all []word) {
	open := false // The last word goes on.
	add := func(text string, f font) {
		for i, line := range strings.Split(clean(text), "\n") {
			if i > 0 {
				if len(all) == 0 {
					all = append(all, word{})
				}
				all[len(all)-1].ends, open = true, false
			}
			for line != "" {
				at := strings.IndexByte(line, ' ')
				if at == 0 {
					if len(all) > 0 {
						all[len(all)-1].spaced = true
					}
					line, open = line[1:], false

					continue
				}
				if at < 0 {
					at = len(line)
				}
				if !open {
					all = append(all, word{})
				}
				last := &all[len(all)-1]
				last.pieces, open = append(last.pieces, piece{text: line[:at], font: f}), true
				line = line[at:]
			}
		}
	}
	var walk func(*html.Node, font)
	walk = func(node *html.Node, f font) {
		if node.Type == html.TextNode {
			add(strings.NewReplacer("\n", " ", "\r", " ").Replace(node.Data), f)

			return
		}
		if name := sdk.PaperAttribute(node, "data-field"); name != "" {
			text := p.Fields[name].Value
			if text == "" {
				f.missing, text = true, "["+p.called(name)+"]"
			}
			add(strings.TrimSpace(text), f)

			return
		}
		switch node.Data {
		case "strong":
			f.bold = true
		case "em":
			f.italic = true
		case "u":
			f.under = true
		case "br":
			add("\n", f)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child, f)
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		walk(child, f)
	}

	return all
}

func (p *letter) called(name string) string {
	if one, ok := p.Fields[name]; ok && one.Name != "" {
		return one.Name
	}

	return "?"
}

func (p *letter) use(f font) {
	p.style(f.name(), f.size, 0)
}

// lines puts words in lines that are not wider than width.
func (p *letter) lines(words []word, width float64) (lines [][]word) {
	line, used := []word{}, 0.0
	end := func() { lines, line, used = append(lines, line), []word{}, 0 }
	for _, one := range words {
		for i := range one.pieces {
			p.use(one.pieces[i].font)
			one.pieces[i].width = p.GetStringWidth(one.pieces[i].text)
		}
		for _, part := range p.short(one, width) {
			space := 0.0
			if len(line) > 0 && line[len(line)-1].spaced {
				space = p.space(line[len(line)-1])
			}
			if len(line) > 0 && used+space+part.width() > width {
				end()
				space = 0
			}
			line, used = append(line, part), used+space+part.width()
			if part.ends {
				end()
			}
		}
	}
	if len(line) > 0 || len(lines) == 0 {
		lines = append(lines, line)
	}

	return lines
}

func (p *letter) space(after word) float64 {
	if len(after.pieces) == 0 {
		return 0
	}
	p.use(after.pieces[len(after.pieces)-1].font)

	return p.GetStringWidth(" ")
}

// short breaks a word that does not fit in a whole line, such as a long address of a site.
func (p *letter) short(one word, width float64) []word {
	if one.width() <= width {
		return []word{one}
	}
	parts, now, used := []word{}, word{}, 0.0
	for _, from := range one.pieces {
		p.use(from.font)
		text := []rune{}
		cut := func() {
			if len(text) > 0 {
				now.pieces = append(now.pieces, piece{string(text), from.font, p.GetStringWidth(string(text))})
				text = text[:0]
			}
		}
		for _, letter := range from.text {
			wide := p.GetStringWidth(string(letter))
			if used+wide > width && used > 0 {
				cut()
				parts, now, used = append(parts, now), word{}, 0
			}
			text, used = append(text, letter), used+wide
		}
		cut()
	}
	now.spaced, now.ends = one.spaced, one.ends

	return append(parts, now)
}

// paragraph writes the lines. more is how much of what follows has to stay on the same page.
func (p *letter) paragraph(words []word, indent, size, more float64, justified bool) {
	width, tall := p.width-indent, size*point*letterLine
	lines := p.lines(words, width)
	p.keep(float64(min(len(lines), 2))*tall + more)
	for i, line := range lines {
		// The last line never goes alone to another page.
		if i > 0 && i == len(lines)-2 && !p.fits(2*tall) || !p.fits(tall) {
			p.AddPage()
		}
		gap := 0.0
		if last := i == len(lines)-1 || len(line) > 0 && line[len(line)-1].ends; justified && !last {
			gap = p.stretch(line, width)
		}
		p.line(line, margin+indent, p.GetY()+tall*0.7, gap)
		p.SetXY(margin, p.GetY()+tall)
	}
}

// stretch is how much each space of a line grows until its end is that of the others.
func (p *letter) stretch(line []word, width float64) float64 {
	used, spaces := 0.0, 0
	for i, one := range line {
		used += one.width()
		if one.spaced && i < len(line)-1 {
			used, spaces = used+p.space(one), spaces+1
		}
	}
	if spaces == 0 || used < width*0.6 {
		return 0
	}

	return max(width-used, 0) / float64(spaces)
}

func (p *letter) line(line []word, x, base, stretch float64) {
	for i, one := range line {
		for _, part := range one.pieces {
			if part.missing {
				p.SetFillColor(235, 235, 235)
				p.Rect(x-0.4, base-part.size*point*0.85, part.width+0.8, part.size*point*1.15, "F")
			}
			p.use(part.font)
			p.Text(x, base, part.text)
			if part.under {
				p.under(x, x+part.width, base)
			}
			x += part.width
		}
		if one.spaced && i < len(line)-1 {
			space := p.space(one) + stretch
			if next := line[i+1]; one.pieces[len(one.pieces)-1].under && len(next.pieces) > 0 && next.pieces[0].under {
				p.under(x, x+space, base)
			}
			x += space
		}
	}
}

func (p *letter) under(from, to, base float64) {
	p.SetDrawColor(0, 0, 0)
	p.SetLineWidth(0.2)
	p.Line(from, base+0.6, to, base+0.6)
}

// field draws one that stands on its own.
func (p *letter) field(name string) {
	field := p.Fields[name]
	switch {
	case field.Table != nil:
		p.table(field.Table)
	case len(field.Signs) > 0:
		p.signs(field.Signs)
	default:
		node := &html.Node{Type: html.ElementNode, Data: "p"}
		node.AppendChild(&html.Node{Type: html.ElementNode, Data: "span", Attr: []html.Attribute{{Key: "data-field", Val: name}}})
		p.paragraph(p.words(node, font{size: letterText}), 0, letterText, 0, false)
	}
}

const cellPad = 2.2

func (p *letter) table(t *sdk.PaperTable) {
	size, tall := 9.5, 9.5*point*1.4
	columns := len(t.Head)
	// Each column has the width of what it says, and the first one the rest.
	natural := make([]float64, columns)
	measure := func(row []string, style string) {
		p.style(style, size, 0)
		for i, text := range row {
			for line := range strings.SplitSeq(clean(text), "\n") {
				if i < columns {
					natural[i] = max(natural[i], p.GetStringWidth(line)+2*cellPad+0.4)
				}
			}
		}
	}
	measure(t.Head, "B")
	for _, row := range t.Rows {
		measure(row, "")
	}
	for _, row := range t.Foot {
		measure(row, "B")
	}
	widths, rest := make([]float64, columns), p.width
	most := p.width * 0.68
	if t.Amounts || columns > 2 {
		most = p.width * 0.6 / float64(max(columns-1, 1)) * 1.4
	}
	for i := columns - 1; i > 0; i-- {
		widths[i] = min(natural[i], most)
		rest -= widths[i]
	}
	widths[0] = max(rest, p.width*0.25)
	total := 0.0
	for _, width := range widths {
		total += width
	}
	for i := range widths {
		widths[i] *= p.width / total
	}

	draw := func(row []string, style string, shade bool) {
		p.style(style, size, 0)
		cells, lines := make([][]string, columns), 1
		for i := range cells {
			if i < len(row) {
				cells[i] = p.SplitText(clean(row[i])+" ", widths[i]-2*cellPad)
			}
			lines = max(lines, len(cells[i]))
		}
		// A row taller than what is left goes on in the next page, a part at a time.
		for at := 0; at < lines; {
			room := int((p.tall - letterBottom - p.GetY() - 2*cellPad) / tall)
			if room < min(lines-at, 3) {
				p.AddPage()
				p.style(style, size, 0)

				continue
			}
			part := min(room, lines-at)
			x, y, height := margin, p.GetY(), float64(part)*tall+2*cellPad
			p.SetDrawColor(210, 210, 210)
			p.SetFillColor(245, 245, 245)
			p.SetLineWidth(0.2)
			for i, cell := range cells {
				how := "D"
				if shade {
					how = "FD"
				}
				p.Rect(x, y, widths[i], height, how)
				for j := at; j < min(at+part, len(cell)); j++ {
					text := strings.TrimRight(cell[j], " ")
					left := x + cellPad
					if t.Amounts && i > 0 {
						left = x + widths[i] - cellPad - p.GetStringWidth(text)
					}
					p.Text(left, y+cellPad+float64(j-at)*tall+tall*0.72, text)
				}
				x += widths[i]
			}
			p.SetXY(margin, y+height)
			at += part
		}
	}
	draw(t.Head, "B", true)
	for _, row := range t.Rows {
		draw(row, "", false)
	}
	for _, row := range t.Foot {
		draw(row, "B", false)
	}
}

// signs draws the places to sign, two in each line of the page.
func (p *letter) signs(all []sdk.PaperSign) {
	const space, apart = 17.0, 10.0
	width, tall := (p.width-apart)/2, letterSmall*point*1.45
	for at := 0; at < len(all); at += 2 {
		row := all[at:min(at+2, len(all))]
		texts, lines := make([][]string, len(row)), 0
		for i, one := range row {
			p.style("", letterSmall, 0)
			for _, about := range one.About {
				texts[i] = append(texts[i], p.SplitText(clean(about)+" ", width)...)
			}
			lines = max(lines, len(texts[i]))
		}
		p.keep(space + float64(lines+1)*tall + 2)
		top := p.GetY() + space
		for i, one := range row {
			x := margin + float64(i)*(width+apart)
			p.SetDrawColor(0, 0, 0)
			p.SetLineWidth(0.25)
			p.Line(x, top, x+width, top)
			p.style("B", letterSmall+0.5, 0)
			names := p.SplitText(clean(one.Name)+" ", width)
			p.Text(x, top+tall, strings.TrimRight(names[0], " "))
			p.style("", letterSmall, 0)
			for j, text := range texts[i] {
				p.Text(x, top+tall*float64(j+2), strings.TrimRight(text, " "))
			}
		}
		p.SetXY(margin, top+tall*float64(lines+1)+2)
	}
}
