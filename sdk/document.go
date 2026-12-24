package sdk

// Document is a record to read on paper. Its texts are data: use [Tx.Text] for those of the module.
type Document struct {
	Title string
	Code  string
	Parts []DocumentPart
}

// DocumentPart is a part of a document, with what it has of each kind, in this order.
type DocumentPart struct {
	Title string
	Facts []DocumentFact
	// Rich is a rich text: see [Rich].
	Rich       string
	Checklists []Checklist
	Entries    []DocumentEntry
}

// DocumentFact is a value and its name.
type DocumentFact struct{ Name, Value string }

// DocumentEntry is a line of a document, such as a task.
type DocumentEntry struct {
	Title      string
	Detail     string
	Checklists []Checklist
}
