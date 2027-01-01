package sheets

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	declaration = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	mainSpace   = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relSpace    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packSpace   = "http://schemas.openxmlformats.org/package/2006"

	// What a spreadsheet takes.
	longestName = 31
	longestText = 32767
	narrowest   = 9
	widest      = 52
)

// style is how a cell looks. Each one that the file uses gets a number.
type style struct {
	format string
	bold   bool
	gray   bool // Behind the text.
	wrap   bool
	end    bool // Against the side where numbers are.
	title  bool
	indent int
}

type writer struct {
	styles map[style]int
	order  []style
}

// XLSX writes the book. A text is always a text, so nothing that somebody typed runs as a formula.
func XLSX(book Book) ([]byte, error) {
	w := &writer{styles: map[style]int{}}
	w.style(style{}) // The first one is that of every other cell.
	files := map[string]string{}
	names, used := []string{}, map[string]bool{}
	for _, one := range book.Sheets {
		names = append(names, tabName(one.Name, used))
	}
	types, rels, tabs, defined := strings.Builder{}, strings.Builder{}, strings.Builder{}, strings.Builder{}
	for at, one := range book.Sheets {
		number := strconv.Itoa(at + 1)
		content, heads, filter := w.sheet(one, at == 0)
		files["xl/worksheets/sheet"+number+".xml"] = content
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%s.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, number)
		fmt.Fprintf(&rels, `<Relationship Id="rId%s" Type="%s/worksheet" Target="worksheets/sheet%s.xml"/>`, number, relSpace, number)
		fmt.Fprintf(&tabs, `<sheet name="%s" sheetId="%s" r:id="rId%s"/>`, escape(names[at]), number, number)
		quoted := escape("'" + strings.ReplaceAll(names[at], "'", "''") + "'")
		if filter != "" {
			fmt.Fprintf(&defined, `<definedName name="_xlnm._FilterDatabase" localSheetId="%d" hidden="1">%s!%s</definedName>`, at, quoted, filter)
		}
		if heads > 0 { // On every printed page.
			fmt.Fprintf(&defined, `<definedName name="_xlnm.Print_Titles" localSheetId="%d">%s!$%d:$%d</definedName>`, at, quoted, heads, heads)
		}
	}
	files["[Content_Types].xml"] = `<Types xmlns="` + packSpace + `/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` + types.String() + `</Types>`
	files["_rels/.rels"] = `<Relationships xmlns="` + packSpace + `/relationships"><Relationship Id="rId1" Type="` + relSpace + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`
	files["xl/_rels/workbook.xml.rels"] = `<Relationships xmlns="` + packSpace + `/relationships">` + rels.String() + `<Relationship Id="rId` + strconv.Itoa(len(book.Sheets)+1) + `" Type="` + relSpace + `/styles" Target="styles.xml"/></Relationships>`
	printed := ""
	if defined.Len() > 0 {
		printed = "<definedNames>" + defined.String() + "</definedNames>"
	}
	files["xl/workbook.xml"] = `<workbook xmlns="` + mainSpace + `" xmlns:r="` + relSpace + `"><sheets>` + tabs.String() + `</sheets>` + printed + `</workbook>`
	files["xl/styles.xml"] = w.sheetOfStyles()

	out := &bytes.Buffer{}
	archive := zip.NewWriter(out)
	order := []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml"}
	for at := range book.Sheets {
		order = append(order, "xl/worksheets/sheet"+strconv.Itoa(at+1)+".xml")
	}
	for _, name := range order {
		entry, err := archive.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write([]byte(declaration + files[name])); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}

	return out.Bytes(), nil
}

// tabName is a name that a spreadsheet takes, and that no other tab has.
func tabName(name string, used map[string]bool) string {
	name = strings.Trim(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) || r < ' ' {
			return ' '
		}

		return r
	}, name), " '")
	short := func(text string, most int) string {
		if all := []rune(text); len(all) > most {
			return strings.TrimSpace(string(all[:most]))
		}

		return text
	}
	plain := short(name, longestName)
	if plain == "" {
		plain = "1"
	}
	found := plain
	for n := 2; used[strings.ToLower(found)]; n++ {
		mark := " " + strconv.Itoa(n)
		found = short(plain, longestName-len(mark)) + mark
	}
	used[strings.ToLower(found)] = true

	return found
}

func escape(text string) string {
	if utf8.RuneCountInString(text) > longestText {
		text = string([]rune(text)[:longestText])
	}
	out := &strings.Builder{}
	_ = xml.EscapeText(out, []byte(text)) // A strings.Builder takes everything.

	return out.String()
}

func (w *writer) style(s style) int {
	at, known := w.styles[s]
	if !known {
		at = len(w.order)
		w.styles[s], w.order = at, append(w.order, s)
	}

	return at
}

// page writes the lines of a sheet.
type page struct {
	*writer
	strings.Builder
	line   int
	widths []int
}

func (p *page) row(cells func()) {
	p.line++
	fmt.Fprintf(p, `<row r="%d">`, p.line)
	cells()
	p.WriteString("</row>")
}

func (p *page) words(column int, text string, s style) {
	if text == "" && !s.gray {
		return
	}
	at := reference(column, p.line)
	if text == "" {
		fmt.Fprintf(p, `<c r="%s" s="%d"/>`, at, p.style(s))

		return
	}
	fmt.Fprintf(p, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, at, p.style(s), escape(text))
}

func (p *page) sentence(text string, s style) {
	p.row(func() { p.words(0, text, s) })
}

// fits makes a column wide enough for a text, within reason.
func (p *page) fits(column int, text string) {
	for len(p.widths) <= column {
		p.widths = append(p.widths, narrowest)
	}
	p.widths[column] = min(widest, max(p.widths[column], utf8.RuneCountInString(text)+2))
}

func (p *page) cell(column int, c Cell, s style) {
	p.fits(column, c.Text)
	value := c.Number
	switch {
	case c.Percent:
		s.format = "0.0%"
	case c.Number != "":
		s.format = "#,##0"
		if c.Places > 0 {
			s.format += "." + strings.Repeat("0", c.Places)
		}
	case c.Day != "":
		var known bool
		if value, known = serial(c.Day); known {
			if s.format = "dd/mm/yyyy"; len(c.Day) == len("2026-03") {
				s.format = "mm/yyyy"
			}
		}
	}
	if value == "" {
		p.words(column, c.Text, s)

		return
	}
	fmt.Fprintf(p, `<c r="%s" s="%d"><v>%s</v></c>`, reference(column, p.line), p.style(s), escape(value))
}

// serial is a day as spreadsheets count them.
func serial(day string) (string, bool) {
	if len(day) == len("2026-03") {
		day += "-01"
	}
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return "", false
	}

	return strconv.Itoa(int(date.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours() / 24)), true
}

func reference(column, line int) string { return letters(column) + strconv.Itoa(line) }

func letters(column int) (name string) {
	for column++; column > 0; column = (column - 1) / 26 {
		name = string(rune('A'+(column-1)%26)) + name
	}

	return name
}

// sheet returns the content of a sheet, the line of its names of columns, and what a filter covers. The names stay in sight only when
// there is a single table.
func (w *writer) sheet(sheet Sheet, first bool) (content string, heads int, filter string) {
	p := &page{writer: w}
	p.sentence(sheet.Title, style{title: true})
	for _, note := range sheet.Notes {
		p.sentence(note, style{})
	}
	lead := 0
	for _, table := range sheet.Tables {
		p.line++ // An empty one.
		if table.Title != "" {
			p.sentence(table.Title, style{bold: true})
		}
		for _, note := range table.Notes {
			p.sentence(note, style{})
		}
		if len(table.Columns) > 0 {
			p.row(func() {
				for at, column := range table.Columns {
					p.words(at, column.Name, style{bold: true, gray: true, wrap: true, end: !column.Words})
					p.fits(at, longestWord(column.Name))
				}
			})
			if heads == 0 {
				heads, lead = p.line, table.Lead
			} else {
				heads = -1
			}
			start := p.line
			for _, row := range table.Rows {
				p.row(func() {
					for at, cell := range row.Cells {
						s := style{bold: row.Kind == Sum || row.Kind == Group, gray: row.Kind == Sum}
						if at == table.Lead-1 && row.Kind == Part {
							s.indent = 1
						}
						p.cell(at, cell, s)
					}
				})
			}
			if table.List && heads > 0 && len(table.Rows) > 0 {
				filter = fmt.Sprintf("$A$%d:$%s$%d", start, letters(len(table.Columns)-1), p.line)
			}
		}
		if len(table.After) > 0 {
			p.line++
		}
		for _, text := range table.After {
			p.sentence(text, style{})
		}
	}

	out := &strings.Builder{}
	out.WriteString(`<worksheet xmlns="` + mainSpace + `"><sheetPr><pageSetUpPr fitToPage="1"/></sheetPr><sheetViews><sheetView showGridLines="0" workbookViewId="0"`)
	if first {
		out.WriteString(` tabSelected="1"`)
	}
	out.WriteString(">")
	if heads > 0 {
		fmt.Fprintf(out, `<pane xSplit="%d" ySplit="%d" topLeftCell="%s" activePane="bottomRight" state="frozen"/>`, lead, heads, reference(lead, heads+1))
	}
	out.WriteString(`</sheetView></sheetViews><sheetFormatPr defaultRowHeight="15"/>`)
	if len(p.widths) > 0 {
		out.WriteString("<cols>")
		for at, width := range p.widths {
			fmt.Fprintf(out, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, at+1, at+1, width)
		}
		out.WriteString("</cols>")
	}
	out.WriteString("<sheetData>" + p.String() + "</sheetData>")
	if filter != "" {
		out.WriteString(`<autoFilter ref="` + strings.ReplaceAll(filter, "$", "") + `"/>`)
	}
	out.WriteString(`<pageMargins left="0.4" right="0.4" top="0.5" bottom="0.5" header="0.3" footer="0.3"/><pageSetup paperSize="9" orientation="landscape" fitToHeight="0"/></worksheet>`)

	return out.String(), max(heads, 0), filter
}

func longestWord(text string) (longest string) {
	for _, word := range strings.Fields(text) {
		if len(word) > len(longest) {
			longest = word
		}
	}

	return longest
}

func (w *writer) sheetOfStyles() string {
	formats, known := &strings.Builder{}, map[string]int{"": 0}
	all := &strings.Builder{}
	for _, one := range w.order {
		id, found := known[one.format]
		if !found {
			id = 163 + len(known) // Those before 164 are of the program.
			known[one.format] = id
			fmt.Fprintf(formats, `<numFmt numFmtId="%d" formatCode="%s"/>`, id, escape(one.format))
		}
		font, fill, side := 0, 0, ""
		switch {
		case one.title:
			font = 2
		case one.bold:
			font = 1
		}
		if one.gray {
			fill = 2
		}
		if one.end {
			side += ` horizontal="right"`
		}
		if one.indent > 0 {
			side += ` horizontal="left" indent="` + strconv.Itoa(one.indent) + `"`
		}
		if one.wrap {
			side += ` vertical="top" wrapText="1"`
		}
		fmt.Fprintf(all, `<xf numFmtId="%d" fontId="%d" fillId="%d" borderId="0" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyAlignment="1"><alignment%s/></xf>`, id, font, fill, side)
	}
	numbers := ""
	if len(known) > 1 {
		numbers = fmt.Sprintf(`<numFmts count="%d">%s</numFmts>`, len(known)-1, formats)
	}
	font := func(more string, size int) string {
		return fmt.Sprintf(`<font>%s<sz val="%d"/><name val="Calibri"/><family val="2"/></font>`, more, size)
	}

	return `<styleSheet xmlns="` + mainSpace + `">` + numbers + `<fonts count="3">` + font("", 11) + font("<b/>", 11) + font("<b/>", 14) + `</fonts>` +
		`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFEFEFEF"/><bgColor indexed="64"/></patternFill></fill></fills>` +
		`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		fmt.Sprintf(`<cellXfs count="%d">%s</cellXfs>`, len(w.order), all) + `<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`
}
