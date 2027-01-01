// Package paper draws a document of a module as a PDF (EM-58). The paper is always white, whatever the
// theme of the screen, and the program needs no browser to make it.
package paper

import (
	"bytes"
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"time"

	"codeberg.org/go-pdf/fpdf"
	"golang.org/x/net/html"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Inter, with the letters of the languages that are written from left to right with an alphabet
// (fonts/OFL.txt).
var (
	//go:embed fonts/Inter-Regular.ttf
	regular []byte
	//go:embed fonts/Inter-SemiBold.ttf
	bold []byte
	//go:embed fonts/Inter-Italic.ttf
	italic []byte
	//go:embed fonts/Inter-SemiBoldItalic.ttf
	boldItalic []byte
)

// Sheet is what the Core adds around a document.
type Sheet struct {
	Agency string
	Date   string
	// Page is "Page {page} of {pages}", with these names in place of the numbers.
	Page string
	Lang string
	Made time.Time
}

// Millimeters, and points for the size of a font.
const (
	margin   = 20.0
	text     = 9.5
	line     = 5.0
	gray     = 110
	pixel    = 0.75 // A pixel of the screen in points.
	columns  = 2
	checkbox = 2.8
)

// Draw returns the PDF.
func Draw(doc *sdk.Document, sheet Sheet) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	p := begin(pdf, doc.Title, sheet, margin)
	pdf.AddPage()
	p.letterhead(sheet)
	p.style("B", 17, 0)
	pdf.MultiCell(p.width, 7.5, clean(doc.Title), "", "L", false)
	if doc.Code != "" {
		p.style("", text, gray)
		pdf.CellFormat(0, line, doc.Code, "", 1, "L", false, 0, "")
	}
	for _, part := range doc.Parts {
		p.part(part)
	}

	out := &bytes.Buffer{}
	if err := pdf.Output(out); err != nil {
		return nil, fmt.Errorf("paper: draw %q: %w", doc.Code, err)
	}

	return out.Bytes(), nil
}

// begin prepares what every document of the system has: its fonts, what it says about itself, and the numbers of its pages.
func begin(pdf *fpdf.Fpdf, title string, sheet Sheet, around float64) *page {
	pdf.AddUTF8FontFromBytes("inter", "", regular)
	pdf.AddUTF8FontFromBytes("inter", "B", bold)
	pdf.AddUTF8FontFromBytes("inter", "I", italic)
	pdf.AddUTF8FontFromBytes("inter", "BI", boldItalic)
	pdf.SetMargins(around, around, around)
	pdf.SetAutoPageBreak(true, around)
	pdf.SetTitle(title, true)
	pdf.SetAuthor(sheet.Agency, true)
	pdf.SetCreator("Core MKT", true)
	pdf.SetLang(sheet.Lang)
	pdf.SetCreationDate(sheet.Made)
	pdf.SetModificationDate(sheet.Made)
	pdf.SetCatalogSort(true)
	pdf.AliasNbPages("{pages}")
	width, _ := pdf.GetPageSize()
	p := &page{Fpdf: pdf, margin: around, width: width - 2*around}
	pdf.SetFooterFunc(func() {
		pdf.SetLeftMargin(around)
		pdf.SetXY(around, -min(14, around))
		p.style("", 8, gray)
		pdf.CellFormat(0, line, strings.ReplaceAll(sheet.Page, "{page}", strconv.Itoa(pdf.PageNo())), "", 0, "L", false, 0, "")
	})

	return p
}

// letterhead says of whom the document is, and when it was made.
func (p *page) letterhead(sheet Sheet) {
	p.style("B", text, 0)
	p.CellFormat(p.width/2, line, clean(sheet.Agency), "", 0, "L", false, 0, "")
	p.style("", 8, gray)
	p.CellFormat(p.width/2, line, sheet.Date, "", 1, "R", false, 0, "")
	p.Ln(6)
}

type page struct {
	*fpdf.Fpdf
	margin, width float64
}

func (p *page) style(style string, size float64, shade int) {
	p.SetFont("inter", style, size)
	p.SetTextColor(shade, shade, shade)
}

// keep starts another page unless this much still fits in this one.
func (p *page) keep(height float64) {
	_, tall := p.GetPageSize()
	if p.GetY()+height > tall-p.margin {
		p.AddPage()
	}
}

func (p *page) part(part sdk.DocumentPart) {
	p.Ln(6)
	if part.Title != "" {
		p.keep(20)
		p.style("B", 12, 0)
		p.CellFormat(0, 6, clean(part.Title), "", 1, "L", false, 0, "")
		p.rule()
		p.Ln(2)
	}
	p.facts(part.Facts)
	if part.Rich != "" {
		p.rich(part.Rich)
	}
	p.checklists(part.Checklists, 0)
	for _, entry := range part.Entries {
		p.entry(entry)
	}
	for _, one := range part.Lines {
		p.sum(one)
	}
	if part.Note != "" {
		p.style("", 8, gray)
		p.MultiCell(p.width, 4.2, clean(part.Note), "", "L", false)
	}
}

// sum writes a name, and its value at the other side.
func (p *page) sum(one sdk.DocumentLine) {
	style, left := "", p.width*0.7
	if one.Strong {
		style = "B"
	}
	p.style(style, text, 0)
	p.keep(float64(len(p.SplitText(clean(one.Name)+" ", left)))*line + 4)
	top := p.GetY()
	p.SetXY(margin+left, top)
	p.CellFormat(p.width-left, line, clean(one.Value), "", 0, "R", false, 0, "")
	p.SetXY(margin, top)
	p.MultiCell(left, line, clean(one.Name), "", "L", false)
	p.Ln(1)
	p.rule()
	p.Ln(1.5)
}

func (p *page) rule() {
	p.SetDrawColor(225, 225, 225)
	p.SetLineWidth(0.2)
	p.Line(margin, p.GetY(), margin+p.width, p.GetY())
}

func (p *page) facts(facts []sdk.DocumentFact) {
	width := p.width/columns - 4
	for at := 0; at < len(facts); at += columns {
		row := facts[at:min(at+columns, len(facts))]
		tallest := 0.0
		for _, fact := range row {
			p.style("", text, 0)
			tallest = max(tallest, float64(len(p.SplitText(clean(fact.Value)+" ", width)))*line)
		}
		p.keep(tallest + 6)
		top := p.GetY()
		for i, fact := range row {
			x := margin + float64(i)*(p.width/columns)
			p.SetXY(x, top)
			p.style("", 8, gray)
			p.CellFormat(width, 4, clean(fact.Name), "", 0, "L", false, 0, "")
			p.SetXY(x, top+4)
			p.style("", text, 0)
			p.MultiCell(width, line, clean(fact.Value), "", "L", false)
		}
		p.SetXY(margin, top+tallest+6)
	}
}

func (p *page) entry(entry sdk.DocumentEntry) {
	p.keep(14)
	p.style("B", text, 0)
	p.MultiCell(p.width, line, clean(entry.Title), "", "L", false)
	if entry.Detail != "" {
		p.style("", 8, gray)
		p.MultiCell(p.width, 4.2, clean(entry.Detail), "", "L", false)
	}
	p.checklists(entry.Checklists, 3)
	p.Ln(1.5)
	p.rule()
	p.Ln(1.5)
}

func (p *page) checklists(lists []sdk.Checklist, indent float64) {
	for _, list := range lists {
		done := 0
		for _, item := range list.Items {
			if item.By != "" {
				done++
			}
		}
		p.keep(12)
		p.Ln(1)
		p.SetX(margin + indent)
		p.style("B", 8.5, 0)
		p.MultiCell(p.width-indent, line, fmt.Sprintf("%s (%d/%d)", clean(list.Name), done, len(list.Items)), "", "L", false)
		for _, item := range list.Items {
			p.item(item, indent)
		}
	}
}

func (p *page) item(item sdk.ChecklistItem, indent float64) {
	p.keep(line)
	x, y := margin+indent+0.5, p.GetY()+(line-checkbox)/2
	p.SetDrawColor(90, 90, 90)
	p.SetLineWidth(0.25)
	p.Rect(x, y, checkbox, checkbox, "D")
	if item.By != "" {
		p.SetLineWidth(0.4)
		p.Line(x+0.6, y+1.4, x+1.2, y+2.1)
		p.Line(x+1.2, y+2.1, x+2.3, y+0.7)
	}
	left := indent + checkbox + 2.5
	p.SetX(margin + left)
	p.style("", text, 0)
	p.MultiCell(p.width-left, line, clean(item.Text), "", "L", false)
	about := []string{}
	if item.By != "" {
		about = append(about, item.By)
	}
	if item.About != "" {
		about = append(about, item.About)
	}
	if len(about) > 0 {
		p.SetX(margin + left)
		p.style("", 8, gray)
		p.MultiCell(p.width-left, 4.2, clean(strings.Join(about, "\n")), "", "L", false)
	}
}

// clean leaves out what the font format of a PDF cannot say, such as emoji, and what the names of the
// page numbers would replace.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r > 0xffff, r == '\ufe0f', r == '\u200d', r == '\r':
			return -1
		case r == '\t':
			return ' '
		}

		return r
	}, strings.ReplaceAll(text, "{pages}", "{ pages}"))
}

// look is how the text of a part of a rich text looks.
type look struct {
	bold, italic, under, strike bool
	size                        float64
	red, green, blue            int
	link                        string
	// largest is the size of the largest letters of the block, which give the height of its lines.
	largest float64
}

// rich draws a rich text, with its sizes and colors but always in the font of the paper.
func (p *page) rich(text string) {
	for _, node := range sdk.RichNodes(text) {
		p.block(node, look{size: 14 * pixel}, 0, "")
	}
	p.SetLeftMargin(margin)
	p.SetX(margin)
}

const indentation = 6.0

func (p *page) block(node *html.Node, l look, indent float64, bullet string) {
	switch node.Data {
	case "ul", "ol":
		at := 0
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != html.ElementNode {
				continue
			}
			at++
			mark := "•"
			if node.Data == "ol" {
				mark = strconv.Itoa(at) + "."
			}
			p.block(child, l, indent+indentation, mark)
		}

		return
	case "blockquote":
		top, before := p.GetY(), p.PageNo()
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			p.block(child, l, indent+4, "")
		}
		if p.PageNo() == before {
			p.SetDrawColor(190, 190, 190)
			p.SetLineWidth(0.5)
			p.Line(margin+indent+1, top, margin+indent+1, p.GetY()-1.5)
		}

		return
	case "li":
		first := true
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			mark := ""
			if first {
				mark, first = bullet, false
			}
			p.block(child, l, indent, mark)
		}

		return
	case "h2":
		l.bold, l.size = true, 18*pixel
		p.keep(18)
		p.Ln(1.5)
	case "h3":
		l.bold, l.size = true, 15*pixel
		p.keep(16)
		p.Ln(1)
	}

	l.largest = largest(node, l.size)
	tall := height(l.largest)
	p.keep(tall)
	p.SetLeftMargin(margin + indent)
	if bullet != "" {
		p.style("", l.size, 0)
		p.SetX(margin + indent - indentation + 1)
		p.CellFormat(indentation-1, tall, bullet, "", 0, "L", false, 0, "")
	}
	p.SetX(margin + indent)
	p.inline(node, l)
	p.Ln(tall + 1.5)
	p.SetLeftMargin(margin)
	p.SetX(margin)
}

func points(pixels string) float64 {
	size, _ := strconv.ParseFloat(pixels, 64) // The size comes from the list of sdk.Rich.

	return size * pixel
}

func largest(node *html.Node, size float64) float64 {
	for _, attribute := range node.Attr {
		if attribute.Key == "data-size" {
			size = max(size, points(attribute.Val))
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		size = max(size, largest(child, size))
	}

	return size
}

func height(size float64) float64 { return size * 0.3528 * 1.45 }

func (p *page) inline(node *html.Node, l look) {
	switch node.Data {
	case "strong":
		l.bold = true
	case "em":
		l.italic = true
	case "u":
		l.under = true
	case "s":
		l.strike = true
	case "br":
		if node.Type == html.ElementNode {
			p.Ln(height(l.largest))
			return
		}
	}
	for _, attribute := range node.Attr {
		switch attribute.Key {
		case "href":
			l.link, l.under = attribute.Val, true
		case "data-size":
			l.size = points(attribute.Val)
		case "data-ink":
			l.red, l.green, l.blue = ink(attribute.Val)
		}
	}
	if node.Type == html.TextNode {
		p.write(clean(node.Data), l)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		p.inline(child, l)
	}
}

func (p *page) write(text string, l look) {
	style := ""
	for _, one := range []struct {
		on   bool
		name string
	}{{l.bold, "B"}, {l.italic, "I"}, {l.under, "U"}, {l.strike, "S"}} {
		if one.on {
			style += one.name
		}
	}
	p.SetFont("inter", style, l.size)
	p.SetTextColor(l.red, l.green, l.blue)
	// Every size of letter stands on the same line.
	lower := (l.largest - l.size) * 0.3 * 0.3528
	p.SetXY(p.GetX(), p.GetY()+lower)
	if l.link != "" {
		p.WriteLinkString(height(l.largest), text, l.link)
	} else {
		p.Write(height(l.largest), text)
	}
	p.SetXY(p.GetX(), p.GetY()-lower)
}

// ink returns a color such as #1d4ed8, darker when white paper would hide it.
func ink(hex string) (red, green, blue int) {
	value, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil {
		return 0, 0, 0
	}
	red, green, blue = int(value>>16), int(value>>8&0xff), int(value&0xff)
	for (299*red+587*green+114*blue)/1000 > 140 {
		red, green, blue = red*9/10, green*9/10, blue*9/10
	}

	return red, green, blue
}

// SemiBold is the font of the headings, for whoever draws a letter.
func SemiBold() []byte { return bold }
