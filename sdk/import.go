package sdk

import "context"

// Import lets people bring records of a kind from the file of another tool. The browser reads the file and
// the person says which column is each field; the Core checks every value as it checks a form, resolves
// clients, and records what came, so that the person may take it back for some days. All the records of
// a file enter in one transaction, or none does.
type Import struct {
	// Fields are what a column may be. The first one is the name of the record.
	Fields func(ctx context.Context, tx Tx) ([]ImportField, error)
	// Into is another kind of the same module that takes these records, such as the project of a task, or
	// is empty. The Core creates those that do not exist with the Import of that kind.
	Into string
	// Takers lists the records of this kind that may take others: Value is the ID, and Detail the name of
	// the client. Only a kind that is the Into of another needs it.
	Takers func(ctx context.Context, tx Tx) ([]Option, error)
	// Known reports which rows are already there, as far as the person sees. It returns their positions.
	Known func(ctx context.Context, tx Tx, rows []ImportRow) ([]int, error)
	// Save creates the records, and returns the ID of each one in the order of the rows.
	Save func(ctx context.Context, tx Tx, rows []ImportRow) (ids []string, err error)
	// Undo takes away those records, except the ones that someone changed since, which it returns. A record
	// that is gone already is not among them.
	Undo func(ctx context.Context, tx Tx, ids []string) ([]Left, error)
	// Parts is how many records may be inside another one of this kind, or 0.
	Parts int
}

// ImportRow is a record to create. Values are checked against the fields of the import.
type ImportRow struct {
	Values Values
	// Into and Client are IDs, or empty.
	Into, Client string
	// Part is 1 plus the position of the row that this one is a part of, or 0. That row comes before, and is
	// not a part.
	Part int
}

// ImportRole is what a column means besides its value.
type ImportRole string

const (
	// ImportStatus is a [FieldSelect] of the statuses. The person says which one each name of the file is.
	ImportStatus ImportRole = "status"
	// ImportRank is a [FieldSelect] of priorities, which the screen recognizes by their names.
	ImportRank ImportRole = "rank"
	// ImportEmail is a text that has to be an address of e-mail.
	ImportEmail ImportRole = "email"
	// ImportNote takes in, on lines of its own, what has no other place, such as people outside the team.
	ImportNote ImportRole = "note"
	// ImportFinished is a [FieldDate]: when the work ended. The status is then the last one.
	ImportFinished ImportRole = "finished"

	// ImportRecord is a text that names another record, for a custom field. The Core finds it.
	ImportRecord ImportRole = "record"

	// The values of these do not arrive in [ImportRow.Values]. The first three become its other fields, and
	// ImportArchived lets the person leave out what the other tool had put away.
	ImportClient   ImportRole = "client"
	ImportInto     ImportRole = "into"
	ImportPart     ImportRole = "part"
	ImportArchived ImportRole = "archived"
)

// ImportField is a field that a column of a file may have.
type ImportField struct {
	Field
	Role ImportRole `json:"role,omitempty"`
	// Words are the names that other tools give to the column, in lowercase and without accents, in order
	// of preference. The screen also knows the Label of the field.
	Words []string `json:"words"`
	// Many joins the values of several columns.
	Many bool `json:"many,omitzero"`
	// Wanted says that a record without it is incomplete. The Core sets it for a custom field.
	Wanted bool `json:"wanted,omitzero"`
	// Formats are those of the numbers of each country, by its code, and By names the field with the country of the row.
	// The text has to be one of the formats of that country, if it has some. The empty code is for a row without one.
	Formats map[string][]Format `json:"formats,omitempty"`
	By      string              `json:"by,omitempty"`
	// Example is the key of a value for the model spreadsheet, or is empty.
	Example string `json:"-"`
}

// ErrChangedSince is why a record stays when the person takes an import back.
var ErrChangedSince = &Refusal{Key: "core.import.changed_since"}

// RowError refuses one row of an import, and with it the whole file.
type RowError struct {
	// Row is its position.
	Row int
	FieldError
}
