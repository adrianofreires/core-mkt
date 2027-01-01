package sdk

// Document is a record to read on paper. Its texts are data: use [Tx.Text] for those of the module.
type Document struct {
	Title string
	Code  string
	Parts []DocumentPart
}

// DocumentPart is a part of a document, with what it has of each kind, in this order.
type DocumentPart struct {
	// ID is that of the record that the part is about, or empty. The Core adds its custom fields to Facts.
	ID    string
	Title string
	Facts []DocumentFact
	// Rich is a rich text: see [Rich].
	Rich       string
	Checklists []Checklist
	Entries    []DocumentEntry
	// Lines are amounts, or other short values, one below the other, and Note is a small text at the end.
	Lines []DocumentLine
	Note  string
}

// DocumentLine is a name with its value on the other side of the page. Strong is for a sum.
type DocumentLine struct {
	Name, Value string
	Strong      bool
}

// DocumentFact is a value and its name.
type DocumentFact struct{ Name, Value string }

// DocumentEntry is a line of a document, such as a task.
type DocumentEntry struct {
	// ID is of the record that the entry is about, whose custom fields the Core adds to Detail, and Kind its kind when
	// it is not that of the export.
	ID, Kind   string
	Title      string
	Detail     string
	Checklists []Checklist
}
