// Package sheets writes tables of numbers as a spreadsheet (EM-146). The texts are already in the language of the person, and every
// number has what a page shows and what a program adds up.
package sheets

// Book is a file with a few sheets.
type Book struct {
	Sheets []Sheet
}

// Sheet is a page of it. Name is that of its tab, and Notes are sentences under the title.
type Sheet struct {
	Name, Title string
	Notes       []string
	Tables      []Table
}

// Table has a name for each line in its first columns, as many as Lead. After are sentences below it.
type Table struct {
	Title   string
	Notes   []string
	Lead    int
	Columns []Column
	Rows    []Row
	// List says that each line is a record, so that the person may filter them.
	List  bool
	After []string
}

// Column has words or numbers. Apart starts another table on paper.
type Column struct {
	Name         string
	Words, Apart bool
}

// What a [Row] is.
const (
	Plain = ""
	Part  = "part"  // It details the one above it.
	Group = "group" // The title of the lines below it.
	Sum   = "sum"
	Aside = "aside"
)

// Row is a line, with a cell for each column.
type Row struct {
	Kind  string
	Cells []Cell
}

// Cell has a text as people read it. With Number, such as -1500.50, or Day, such as 2026-03-14 or 2026-03, a spreadsheet has the value.
type Cell struct {
	Text   string
	Number string
	Day    string
	// Places are the decimals that Number shows. Percent says that it is one, where 0.5 is 50%.
	Places  int
	Percent bool
}
