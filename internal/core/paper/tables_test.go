package paper

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/sheets"
)

// wide has a name, so many columns of numbers, and a note.
func wide(numbers, rows int) sheets.Table {
	table := sheets.Table{Lead: 1, Columns: []sheets.Column{{Name: "Account", Words: true}}}
	for n := range numbers {
		table.Columns = append(table.Columns, sheets.Column{Name: "01/2026 (open)", Apart: n == 12})
	}
	table.Columns = append(table.Columns, sheets.Column{Name: "Note", Words: true})
	for n := range rows {
		row := sheets.Row{Kind: []string{sheets.Plain, sheets.Part, sheets.Sum, sheets.Aside}[n%4], Cells: []sheets.Cell{{Text: strings.Repeat("A long name of an account ", 1+n%5)}}}
		for range numbers {
			row.Cells = append(row.Cells, sheets.Cell{Text: "-123.456,78"})
		}
		table.Rows = append(table.Rows, sheets.Row{Kind: row.Kind, Cells: append(row.Cells, sheets.Cell{Text: "What to know"})})
	}

	return table
}

func TestTheSameTablesMakeTheSamePDF(t *testing.T) {
	book := sheets.Book{Sheets: []sheets.Sheet{{Title: "Result", Notes: []string{"By the month"}, Tables: []sheets.Table{wide(22, 60)}}}}
	around := Sheet{Agency: "Agency", Date: "01/03/2026", Page: "Page {page} of {pages}", Lang: "en", Made: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	first, err := Tables("Result", book, around)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Tables("Result", book, around)
	if err != nil || !bytes.Equal(first, second) {
		t.Errorf("the second PDF is another one: %v", err)
	}
}

// A table with too many columns goes on in another one, and no column is lost or wider than the paper.
func TestAWideTableGoesOn(t *testing.T) {
	pdf := begin(newLandscape(), "", Sheet{}, side)
	for _, one := range []struct{ numbers, pieces int }{{3, 1}, {13, 2}, {22, 2}, {40, 4}} {
		table := wide(one.numbers, 8)
		widths := pdf.widthsOf(table)
		pieces := pdf.pieces(table, widths)
		if len(pieces) != one.pieces {
			t.Errorf("%d numbers make %d tables, and not %d", one.numbers, len(pieces), one.pieces)
		}
		next := 1
		for _, columns := range pieces {
			taken := widths[0]
			for _, at := range columns {
				if at != next {
					t.Errorf("the column %d comes after %d", at, next-1)
				}
				next, taken = at+1, taken+widths[at]
			}
			if taken > pdf.width+0.1 {
				t.Errorf("a table takes %.1f mm of %.1f", taken, pdf.width)
			}
		}
		if next != len(table.Columns) {
			t.Errorf("only %d columns of %d are there", next, len(table.Columns))
		}
	}
}
