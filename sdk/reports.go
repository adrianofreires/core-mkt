package sdk

import "context"

// Reports are pages of numbers side by side, such as the result of each month of a year (EM-142). The Core draws them, and they are
// the last page of the module in the menu. Its texts are reports_title, for the name of the page, and reports_about.
type Reports struct {
	// Need is the permission of the page, which also asks for the whole agency. Sees still decides: for who does not see it, its
	// address answers 404 and no page leads to it.
	Need string
	Sees func(tx Tx) bool
	// Modes are ways of reading the same numbers, such as for who knows accounting and for who does not. The first one is the usual.
	// The page asks for one only when there are more.
	Modes []ReportMode
	// Asks change something about a month, such as closing it (EM-145). The ID of each one is the first day of that month, which
	// [Turn.ID] of a [ReportBlock] has. Form, Look, and Run say who may, as for a record.
	Asks []Ask
	// File brings these numbers to who works outside of the system, such as the accountant (EM-146). Nil for none.
	File *ReportFile
}

// ReportFile is a spreadsheet, or a PDF to print, with what the person chose. The Core asks for the format, and writes the file. Whoever
// sees the reports may have one, so Read follows the same rules as they do, and the audit trail keeps who took what.
type ReportFile struct {
	// Items are what a person may put in it, each one on a sheet of its own.
	Items []FileItem
	// Look says what there is to choose, and what to know before. It and Read take the same values, and ignore what they do not know.
	Look func(ctx context.Context, tx Tx, q SumsQuery) (*FileLook, error)
	// Read gives the sheets of the items, in the order of Items, and the name of the file without its end.
	Read func(ctx context.Context, tx Tx, q SumsQuery, items []string) (name string, sheets []FileSheet, err error)
}

// FileItem is a part of a [ReportFile]. Usual is chosen from the start.
type FileItem struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	About string `json:"about"`
	Usual bool   `json:"usual,omitempty"`
}

// FileLook is the form of a [ReportFile].
type FileLook struct {
	Currency   string       `json:"currency"`
	Currencies []string     `json:"currencies"`
	Choices    []SumsChoice `json:"choices"`
	Says       []Say        `json:"says,omitempty"`
}

// FileSheet is a page of a spreadsheet, with a short Name for its tab. Of its blocks, a file has the titles, the sentences, the tables,
// and the explanations. Links and details stay on the screen.
type FileSheet struct {
	Name   Notice
	Report *Report
}

// ReportMode has the pages of a way of reading. A page with the same name in another mode is the same one: who changes the mode
// stays on it.
type ReportMode struct {
	Name  string
	Label string
	Views []ReportView
	// File is the button that opens [Reports.File] in this mode.
	File string
}

// ReportView is one of the pages. What it reads comes from an address, so it ignores what it does not know.
type ReportView struct {
	Name  string
	Label string
	Read  func(ctx context.Context, tx Tx, q SumsQuery) (*Report, error)
}

// Report is what a [ReportView] shows, in a single currency, because amounts of two are never added.
type Report struct {
	Title      Notice   `json:"title"`
	About      *Notice  `json:"about,omitempty"`
	Currency   string   `json:"currency"`
	Currencies []string `json:"currencies"`
	// Start takes the place of the whole page while there is nothing to show.
	Start *Say `json:"start,omitempty"`
	// Choices change what the page shows. More are the ones that a small screen keeps folded.
	Choices []SumsChoice `json:"choices,omitempty"`
	More    []SumsChoice `json:"more,omitempty"`
	// Blocks are shown in their order.
	Blocks []ReportBlock `json:"blocks"`
}

// ReportBlock has one of these, in this order when it has more.
type ReportBlock struct {
	// Title is for a page with more than one subject.
	Title    *Notice      `json:"title,omitempty"`
	Says     []Say        `json:"says,omitempty"`
	Measures []Measure    `json:"measures,omitempty"`
	Table    *ReportTable `json:"table,omitempty"`
	Explain  *Explain     `json:"explain,omitempty"`
	// Lines are sentences with nothing to add up, such as what happened to a month.
	Lines []Notice `json:"lines,omitempty"`
	Steps []Check  `json:"steps,omitempty"`
	// Act is the main button of the page, and Turns are the others.
	Act   *Turn  `json:"act,omitempty"`
	Turns []Turn `json:"turns,omitempty"`
}

// Check is something to look at before the person goes on, which stops nobody. Done has nothing left to see. Turns and Go lead to
// where somebody settles it.
type Check struct {
	Text  Notice  `json:"text"`
	About *Notice `json:"about,omitempty"`
	Done  bool    `json:"done,omitempty"`
	Turns []Turn  `json:"turns,omitempty"`
	Go    *Go     `json:"go,omitempty"`
}

// Explain is a question and its answer, which stays closed until somebody opens it.
type Explain struct {
	Label Notice   `json:"label"`
	Lines []Notice `json:"lines"`
}

// Measure is a number that stands out. It is an amount or, with Permille, a percentage in tenths, and nothing when there is no way
// to calculate it.
type Measure struct {
	Label    string   `json:"label"`
	Amount   *int64   `json:"amount,omitempty"`
	Permille *int64   `json:"permille,omitempty"`
	About    Notice   `json:"about"`
	Explain  *Explain `json:"explain,omitempty"`
}

// ReportTable has an amount for each line and column. Whole leaves out the cents, for many columns on a page.
type ReportTable struct {
	Label   Notice         `json:"label"`
	About   *Notice        `json:"about,omitempty"`
	Whole   bool           `json:"whole,omitempty"`
	Columns []ReportColumn `json:"columns"`
	Rows    []ReportRow    `json:"rows"`
	// First names the lines in a file. List says that each one is a record, so that a spreadsheet filters them.
	First *Notice `json:"-"`
	List  bool    `json:"-"`
}

// ReportColumn has a name, and what the person should know about it. With Month, which is its first day, the browser names it.
type ReportColumn struct {
	Month string  `json:"month,omitempty"`
	Label *Notice `json:"label,omitempty"`
	Text  string  `json:"text,omitempty"`
	About *Notice `json:"about,omitempty"`
	// Words says that the cells have texts, which start where the column does.
	Words bool `json:"words,omitempty"`
	// Apart starts another table on paper, which has less room than a spreadsheet.
	Apart bool `json:"-"`
}

// What a [ReportRow] is.
const (
	RowPlain = ""
	RowGroup = "group" // The title of the lines below it. It has no cells.
	RowPart  = "part"  // It details the plain one before it.
	RowSum   = "sum"   // It is the sum of what is above it.
	RowAside = "aside" // It is not in any sum.
)

// ReportRow is a line of a [ReportTable], with a cell for each column.
type ReportRow struct {
	Kind  string  `json:"kind,omitempty"`
	Label *Notice `json:"label,omitempty"`
	Text  string  `json:"text,omitempty"`
	// Number goes before the name, such as 2.1.
	Number string  `json:"number,omitempty"`
	About  *Notice `json:"about,omitempty"`
	// Folds keeps the parts of a plain line closed until somebody opens them.
	Folds bool         `json:"folds,omitempty"`
	Cells []ReportCell `json:"cells"`
	// Go opens the records of the line, or is nil. Its label says it in words.
	Go *Go `json:"go,omitempty"`
	// Tag says what matters about the line, next to its name.
	Tag *Say `json:"tag,omitempty"`
	// Detail opens beside the page.
	Detail *RowDetail `json:"detail,omitempty"`
}

// RowDetail is where the numbers of a line come from.
type RowDetail struct {
	Statements []Statement `json:"statements"`
	Notes      []Notice    `json:"notes"`
	Go         *Go         `json:"go,omitempty"`
}

// ReportCell has an amount, a percentage in tenths, or both. Ratio is a number in hundredths, and Texts are for a column of Words.
// Without any, it says that there is no such number.
type ReportCell struct {
	Amount   *int64   `json:"amount,omitempty"`
	Permille *int64   `json:"permille,omitempty"`
	Ratio    *int64   `json:"ratio,omitempty"`
	Texts    []Notice `json:"texts,omitempty"`
	Tone     Tone     `json:"tone,omitempty"`
	Empty    bool     `json:"empty,omitempty"` // Nothing belongs here, such as what came in on the line of an expense.
	// Text is what somebody wrote, and Day a date such as 2026-03-14 or a month such as 2026-03. Only a file has them.
	Text string `json:"text,omitempty"`
	Day  string `json:"day,omitempty"`
}
