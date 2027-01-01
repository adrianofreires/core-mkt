package paper

import (
	"bytes"
	"fmt"
	"strings"

	"codeberg.org/go-pdf/fpdf"

	"github.com/adrianofreires/core-mkt/internal/core/sheets"
)

// Millimeters, and points for the size of a font.
const (
	side       = 12.0
	small      = 7.0
	rowLine    = 3.3
	rowSpace   = 1.3
	gap        = 2.4
	widestName = 62.0
	widestText = 48.0
	leastText  = 15.0
)

// Tables draws tables of numbers on A4 paper that lies down (EM-146). One with more columns than fit goes on in another table, with the
// names of the lines again.
func Tables(title string, book sheets.Book, sheet Sheet) ([]byte, error) {
	pdf := newLandscape()
	p := begin(pdf, title, sheet, side)
	for _, one := range book.Sheets {
		pdf.AddPage()
		p.letterhead(sheet)
		p.style("B", 15, 0)
		pdf.MultiCell(p.width, 7, clean(one.Title), "", "L", false)
		pdf.Ln(1)
		p.sentences(one.Notes, 8, gray)
		for _, table := range one.Tables {
			p.table(table)
		}
	}
	out := &bytes.Buffer{}
	if err := pdf.Output(out); err != nil {
		return nil, fmt.Errorf("paper: draw the tables of %q: %w", title, err)
	}

	return out.Bytes(), nil
}

func newLandscape() *fpdf.Fpdf { return fpdf.New("L", "mm", "A4", "") }

func (p *page) sentences(all []string, size float64, shade int) {
	for _, text := range all {
		p.style("", size, shade)
		p.keep(8)
		p.MultiCell(p.width, 4.2, clean(text), "", "L", false)
	}
}

func (p *page) table(table sheets.Table) {
	p.Ln(3)
	if table.Title != "" {
		p.keep(20)
		p.style("B", 11, 0)
		p.MultiCell(p.width, 6, clean(table.Title), "", "L", false)
	}
	p.sentences(table.Notes, 8, gray)
	if len(table.Columns) > 0 {
		p.Ln(1)
		widths := p.widthsOf(table)
		for at, columns := range p.pieces(table, widths) {
			if at > 0 {
				p.Ln(5)
				// One that fits on a page is not divided between two.
				_, tall := p.GetPageSize()
				if whole := float64(len(table.Rows)+3) * (rowLine + rowSpace); whole < tall-2*p.margin {
					p.keep(whole)
				}
			}
			p.piece(table, columns, widths)
		}
	}
	if len(table.After) > 0 {
		p.Ln(3)
		p.sentences(table.After, 8, gray)
	}
}

// widthsOf gives each column what its texts take. When words alone make the table too wide, they share what there is.
func (p *page) widthsOf(table sheets.Table) []float64 {
	widths, whole, flexible := make([]float64, len(table.Columns)), 0.0, 0.0
	for at, column := range table.Columns {
		p.style("B", small, 0)
		for _, word := range strings.Fields(column.Name) {
			widths[at] = max(widths[at], p.GetStringWidth(clean(word)))
		}
		for _, row := range table.Rows {
			if row.Kind == sheets.Group && at < table.Lead {
				continue // It goes over the others.
			}
			if row.Kind != sheets.Sum {
				p.style("", small, 0)
			} else {
				p.style("B", small, 0)
			}
			widths[at] = max(widths[at], p.GetStringWidth(clean(row.Cells[at].Text)))
		}
		switch {
		case at < table.Lead:
			widths[at] = min(widths[at], widestName)
		case column.Words:
			widths[at] = min(widths[at], widestText)
		}
		widths[at] += gap
		whole += widths[at]
		if column.Words && widths[at] > leastText {
			flexible += widths[at] - leastText
		}
	}
	if over := whole - p.width; table.List && over > 0 && over <= flexible {
		for at, column := range table.Columns {
			if column.Words && widths[at] > leastText {
				widths[at] -= (widths[at] - leastText) * over / flexible
			}
		}
	}

	return widths
}

// pieces are the columns of each table on paper, after those with the names.
func (p *page) pieces(table sheets.Table, widths []float64) (all [][]int) {
	lead := 0.0
	for _, width := range widths[:table.Lead] {
		lead += width
	}
	now, taken := []int{}, lead
	for at := table.Lead; at < len(widths); at++ {
		if len(now) > 0 && (table.Columns[at].Apart || taken+widths[at] > p.width+0.01) {
			all, now, taken = append(all, now), []int{}, lead
		}
		now, taken = append(now, at), taken+widths[at]
	}

	return append(all, now)
}

func (p *page) piece(table sheets.Table, columns []int, widths []float64) {
	leads := []int{}
	for at := range table.Lead {
		leads = append(leads, at)
	}
	columns = append(leads, columns...)
	head := make([]sheets.Cell, len(table.Columns))
	for at, column := range table.Columns {
		head[at].Text = column.Name
	}
	heads := func() { p.row(table, columns, widths, sheets.Row{Kind: sheets.Sum, Cells: head}, nil) }
	p.keep(18)
	heads()
	for _, row := range table.Rows {
		p.row(table, columns, widths, row, heads)
	}
}

// row draws a line, whose words may take more than one. On a new page, again draws the names of the columns first.
func (p *page) row(table sheets.Table, columns []int, widths []float64, row sheets.Row, again func()) {
	bold := ""
	if row.Kind == sheets.Sum || row.Kind == sheets.Group {
		bold = "B"
	}
	p.style(bold, small, 0)
	p.SetCellMargin(0)
	defer p.SetCellMargin(1)
	lines, tallest := make([][]string, len(columns)), 1
	for n, at := range columns {
		width := widths[at] - gap
		if row.Kind == sheets.Group {
			width = p.width
		}
		if at == table.Lead-1 && row.Kind == sheets.Part {
			width -= 2
		}
		if text := clean(row.Cells[at].Text); text != "" {
			lines[n] = []string{text}
			if p.GetStringWidth(text) > width+0.01 {
				lines[n] = p.SplitText(text, width)
			}
		}
		tallest = max(tallest, len(lines[n]))
	}
	height := float64(tallest)*rowLine + rowSpace
	_, tall := p.GetPageSize()
	if again != nil && p.GetY()+height > tall-p.margin {
		p.AddPage()
		again()
		p.style(bold, small, 0)
		p.SetCellMargin(0)
	}
	whole := 0.0
	for _, at := range columns {
		whole += widths[at]
	}
	top, x := p.GetY(), p.margin
	if row.Kind == sheets.Sum {
		p.SetFillColor(239, 239, 239)
		p.Rect(x, top, whole, height, "F")
	}
	for n, at := range columns {
		left, align := x+gap/2, "L"
		width := widths[at] - gap
		if at >= table.Lead && !table.Columns[at].Words {
			align = "R"
		}
		if at == table.Lead-1 && row.Kind == sheets.Part {
			left, width = left+2, width-2
		}
		for i, text := range lines[n] {
			p.SetXY(left, top+rowSpace/2+float64(i)*rowLine)
			p.CellFormat(width, rowLine, text, "", 0, align, false, 0, "")
		}
		x += widths[at]
	}
	p.SetDrawColor(225, 225, 225)
	p.SetLineWidth(0.15)
	p.Line(p.margin, top+height, p.margin+whole, top+height)
	p.SetXY(p.margin, top+height)
}
