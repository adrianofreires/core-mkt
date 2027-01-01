package sheets

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

func open(t *testing.T, book Book) map[string]string {
	t.Helper()
	file, err := XLSX(book)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	for _, entry := range archive.File {
		content, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(content)
		if err != nil {
			t.Fatal(err)
		}
		all[entry.Name] = string(text)
		for decoder := xml.NewDecoder(bytes.NewReader(text)); ; {
			if _, err := decoder.Token(); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%s is not XML: %v", entry.Name, err)
			}
		}
	}

	return all
}

func TestXLSX(t *testing.T) {
	all := open(t, Book{Sheets: []Sheet{{
		Name: "Result: 2026/all", Title: "Ana & Bia <2026>", Tables: []Table{{
			Lead: 1, List: true, Columns: []Column{{Name: "Name", Words: true}, {Name: "Amount"}, {Name: "Share"}, {Name: "Day", Words: true}, {Name: "Month", Words: true}},
			Rows: []Row{{Cells: []Cell{{Text: "=1+1"}, {Text: "-1.500,50", Number: "-1500.50", Places: 2}, {Text: "12,5%", Number: "0.125", Percent: true}, {Text: "01/03/2026", Day: "2026-03-01"}, {Text: "03/2026", Day: "2026-03"}}}, {Kind: Sum, Cells: []Cell{{Text: "Total\x00"}, {}, {}, {}, {}}}},
		}},
	}, {Name: "result 2026 all", Title: "Other"}, {Name: "", Title: "No name"}}})
	sheet := all["xl/worksheets/sheet1.xml"]
	for _, part := range []string{
		`t="inlineStr"><is><t xml:space="preserve">=1+1</t>`, `<v>-1500.50</v>`, `<v>0.125</v>`, `<v>46082</v>`, `Ana &amp; Bia &lt;2026&gt;`, `<autoFilter ref="A3:E5"/>`, `xSplit="1" ySplit="3" topLeftCell="B4"`,
	} {
		if !strings.Contains(sheet, part) {
			t.Errorf("the sheet has no %s: %s", part, sheet)
		}
	}
	for _, part := range []string{`name="Result  2026 all"`, `name="result 2026 all"`, `name="1"`, `&#39;Result  2026 all&#39;!$A$3:$E$5`, `!$3:$3`} {
		if !strings.Contains(all["xl/workbook.xml"], part) {
			t.Errorf("the book has no %s: %s", part, all["xl/workbook.xml"])
		}
	}
	for _, format := range []string{`#,##0.00`, `0.0%`, `dd/mm/yyyy`, `mm/yyyy`} {
		if !strings.Contains(all["xl/styles.xml"], `formatCode="`+format+`"`) {
			t.Errorf("no style has the format %s", format)
		}
	}
}

func TestTabNames(t *testing.T) {
	used := map[string]bool{}
	for _, one := range []struct{ name, want string }{
		{"Lançamentos", "Lançamentos"}, {"lançamentos", "lançamentos 2"}, {strings.Repeat("á", 40), strings.Repeat("á", 31)}, {strings.Repeat("Á", 40), strings.Repeat("Á", 29) + " 2"}, {"[]", "1"}, {"'Ana'", "Ana"},
	} {
		if got := tabName(one.name, used); got != one.want {
			t.Errorf("%q is %q, and not %q", one.name, got, one.want)
		}
	}
}

func TestLetters(t *testing.T) {
	for column, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 51: "AZ", 52: "BA", 701: "ZZ", 702: "AAA"} {
		if got := letters(column); got != want {
			t.Errorf("the column %d is %q, and not %q", column, got, want)
		}
	}
}
