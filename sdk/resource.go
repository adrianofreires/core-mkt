package sdk

import (
	"context"
	"database/sql"
	"errors"
)

// Resource is a kind of record of a module, such as a project, and its screens in the Agency Shell. The
// module says what the screens have, and the Core draws them, checks the permissions, and opens a
// transaction that already carries the agency, the person, and their data scope. A module has no React
// code and never holds a connection to the database.
//
// The texts of a resource start with "<module>.<kind>." and must exist: see [Resource.TextKeys].
type Resource struct {
	// Kind names one record in the singular, such as "project". Tags, codes, and the audit trail use it.
	Kind string
	// Path is the address below /app. It is the module's id, or starts with it and a hyphen.
	Path string
	Icon Icon
	// Read opens the screens and Write changes records. Whoever lacks one gets 404.
	Read, Write string
	// Statuses are the situations of a record, or none. SetStatus changes it.
	Statuses []Status
	// Exports are the parts that a person may choose to export, or none. The value of each one is the
	// name of its [Table].
	Exports []Option
	// Actions are the other changes to a record. A [Panel] says which of them it uses.
	Actions []Action

	// List returns a page of records.
	List func(ctx context.Context, tx Tx, q ListQuery) (*List, error)
	// Show returns a record, open at one of its tabs. An unknown tab opens the first one.
	Show func(ctx context.Context, tx Tx, id, tab string) (*Record, error)
	// Form returns the fields to create, change, or copy a record, with their values.
	Form func(ctx context.Context, tx Tx, target Target) ([]Field, error)
	// Save receives values that the Core checked against the fields of Form, and returns the record's ID.
	Save func(ctx context.Context, tx Tx, target Target, values Values) (id string, err error)
	// SetStatus changes only the situation, to one of Statuses, and returns the name of the record.
	SetStatus func(ctx context.Context, tx Tx, id, status string) (title string, err error)
	// Export returns the chosen parts of a record, and a name for the file.
	Export func(ctx context.Context, tx Tx, id string, parts []string) (name string, tables []Table, err error)
}

// ResourceProvider is implemented by a module that has screens for the agency.
type ResourceProvider interface {
	Resources() []Resource
}

// Icon is one of the icons that the Core draws (Lucide).
type Icon string

const (
	IconFolder    Icon = "folder"
	IconPlanned   Icon = "circle-dashed"
	IconActive    Icon = "circle-play"
	IconPaused    Icon = "circle-pause"
	IconDone      Icon = "circle-check"
	IconCancelled Icon = "circle-x"
)

// Icons lists every icon, for the Core to refuse one that it cannot draw.
var Icons = []Icon{IconFolder, IconPlanned, IconActive, IconPaused, IconDone, IconCancelled}

// Tone gives a status its color. Most have none (docs/design-system.md, attention budget).
type Tone string

const (
	ToneNeutral  Tone = ""
	TonePositive Tone = "positive"
	ToneWarning  Tone = "warning"
	ToneDanger   Tone = "danger"
)

// Status is a situation of a record. Label is the key of its name.
type Status struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Icon  Icon   `json:"icon"`
	Tone  Tone   `json:"tone"`
}

// Option is a choice of a field or a filter: Label is the key of a text, and Text is data, such as the
// name of a client.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	Text  string `json:"text,omitempty"`
	// Detail is a text below the choice, and Hint the key of another beside it. Only a field of people
	// shows them.
	Detail string `json:"detail,omitempty"`
	Hint   string `json:"hint,omitempty"`
}

// Tag is a label that the whole agency shares. Color is a token of the design system.
type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// Person is someone of the agency's team. ID is that of the membership, the only one that a module
// stores for a person.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// RoleName is the name of the person's role in the agency, in the language of the request.
	RoleName string `json:"role_name,omitempty"`
	Active   bool   `json:"-"`
}

// Client is a client account, as far as whoever works on one of its records may know it.
type Client struct {
	ID   string
	Name string
	// Logo is the address of its image, or empty.
	Logo string
	// Href opens the client. It is empty for whoever may not.
	Href string
}

// CellKind says how the Core draws a [Cell].
type CellKind string

// Cell is a value in a list or beside a record. Use the functions below to make one.
type Cell struct {
	Kind   CellKind       `json:"kind"`
	Text   string         `json:"text,omitempty"`
	Label  string         `json:"label,omitempty"`
	Values map[string]any `json:"values,omitempty"`
	Image  string         `json:"image,omitempty"`
	Href   string         `json:"href,omitempty"`
	Number int64          `json:"number,omitzero"`
	Days   *int           `json:"days,omitzero"`
	Tags   []Tag          `json:"tags,omitempty"`
}

// NoValue shows a text in place of a value that is missing.
func NoValue(label string) Cell { return Cell{Kind: "none", Label: label} }

// PersonCell shows someone of the team.
func PersonCell(p Person) Cell { return Cell{Kind: "person", Text: p.Name} }

// ClientCell shows a client, with its logo.
func ClientCell(c Client) Cell {
	return Cell{Kind: "client", Text: c.Name, Image: c.Logo, Href: c.Href}
}

// StatusCell shows one of the statuses of the resource.
func StatusCell(status string) Cell { return Cell{Kind: "status", Text: status} }

// DateCell shows a civil date, such as 2026-03-01.
func DateCell(date string) Cell { return Cell{Kind: "date", Text: date} }

// DueCell shows a date that something is due on, and how many days are left until it. A negative number
// calls attention, so pass nil for what is not running.
func DueCell(date string, days *int) Cell { return Cell{Kind: "date", Text: date, Days: days} }

// HoursCell shows minutes as hours.
func HoursCell(minutes int64) Cell { return Cell{Kind: "hours", Number: minutes} }

// TagsCell shows tags.
func TagsCell(tags []Tag) Cell { return Cell{Kind: "tags", Tags: tags} }

// PageSize is how many records a page of a list has.
const PageSize = 50

// ListQuery is what a person asks of a list.
type ListQuery struct {
	Search string
	// Filters has what the address says for each filter. The module checks it, because people write
	// addresses too.
	Filters map[string]string
	// After is the last record of the page before.
	After string
}

// List is a page of records, of at most [PageSize].
type List struct {
	Filters []Filter `json:"filters"`
	Columns []Column `json:"columns"`
	Rows    []Row    `json:"rows"`
	// More reports that there is another page.
	More bool `json:"more"`
	// Empty is the key of the text for a page without records.
	Empty string `json:"empty"`
}

// Filter narrows a list: with options it is a choice, and without them a box to check, whose value is 1.
type Filter struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Options []Option `json:"options,omitempty"`
	Value   string   `json:"value"`
}

// Column is a column after the name of the record.
type Column struct {
	Label string `json:"label"`
	// Wide columns hide on small screens.
	Wide bool `json:"wide,omitzero"`
}

// Row is a record in a list. It has a cell for each column.
type Row struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Code   string `json:"code,omitempty"`
	Status string `json:"status,omitempty"`
	Tags   []Tag  `json:"tags,omitempty"`
	Cells  []Cell `json:"cells"`
}

// Record is the page of one record.
type Record struct {
	Title  string `json:"title"`
	Code   string `json:"code,omitempty"`
	Status string `json:"status,omitempty"`
	// Tabs are the parts of the record that exist, and Tab is the one that is open.
	Tabs []Tab  `json:"tabs"`
	Tab  string `json:"tab"`
	// Facts stay beside the panels of the open tab.
	Facts  []Fact  `json:"facts,omitempty"`
	Panels []Panel `json:"panels"`
}

// Tab is a part of a record.
type Tab struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Count *int   `json:"count,omitzero"`
}

// Fact is a value of a record and the key of its name.
type Fact struct {
	Label string `json:"label"`
	Cell  Cell   `json:"cell"`
}

// PanelKind says what a [Panel] shows.
type PanelKind string

const (
	// PanelText shows Text, as it was typed.
	PanelText PanelKind = "text"
	// PanelPeople shows People. Add puts one of Candidates there, and Remove takes someone out. Both
	// actions receive the value "person".
	PanelPeople PanelKind = "people"
	// PanelNotes shows Entries with a title and a text. Add saves one, with the values "id" (empty for a
	// new one), "title", and "text", and Remove deletes the one of the value "id".
	PanelNotes PanelKind = "notes"
	// PanelEvents shows Entries that say what someone did.
	PanelEvents PanelKind = "events"
)

// Panel is a block of a record. Label, Hint, and Empty are keys of texts.
type Panel struct {
	Kind       PanelKind `json:"kind"`
	Label      string    `json:"label"`
	Hint       string    `json:"hint,omitempty"`
	Empty      string    `json:"empty,omitempty"`
	Text       string    `json:"text,omitempty"`
	People     []Member  `json:"people,omitempty"`
	Candidates []Person  `json:"candidates,omitempty"`
	Entries    []Entry   `json:"entries,omitempty"`
	// Add and Remove name actions of the resource. Leave them empty for whoever may not run them.
	Add    string `json:"add,omitempty"`
	Remove string `json:"remove,omitempty"`
}

// Member is a person of a panel. Whoever has a role there, which is the key of a text, stays.
type Member struct {
	Person
	Role string `json:"role,omitempty"`
}

// Entry is a note or an event.
type Entry struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	// Person did the event, and Label is the key that says what, with Values.
	Person string         `json:"person,omitempty"`
	Label  string         `json:"label,omitempty"`
	Values map[string]any `json:"values,omitempty"`
	// At is an instant of RFC 3339.
	At string `json:"at"`
}

// Operation is what a form does.
type Operation string

const (
	Create Operation = "create"
	Edit   Operation = "edit"
	// Copy creates a record that starts with the values of another.
	Copy Operation = "copy"
)

// Target is the record of a form. ID is empty for [Create], and that of the original for [Copy].
type Target struct {
	Operation Operation
	ID        string
}

// FieldKind says how the Core draws a [Field] and which values it accepts.
type FieldKind string

const (
	FieldText     FieldKind = "text"
	FieldTextArea FieldKind = "textarea"
	// FieldSelect accepts one of Options.
	FieldSelect FieldKind = "select"
	// FieldDate accepts a civil date, such as 2026-03-01.
	FieldDate FieldKind = "date"
	// FieldHours shows hours, and its value is a whole number of minutes.
	FieldHours FieldKind = "hours"
	// FieldTags accepts names of tags, new ones too. Options are those that exist.
	FieldTags FieldKind = "tags"
	// FieldPeople accepts any of Options.
	FieldPeople FieldKind = "people"
)

// Field is a field of a form. Label and Hint are keys of texts.
type Field struct {
	Name     string    `json:"name"`
	Kind     FieldKind `json:"kind"`
	Label    string    `json:"label"`
	Hint     string    `json:"hint,omitempty"`
	Required bool      `json:"required,omitzero"`
	// Max is the greatest number of characters of a text.
	Max     int      `json:"max,omitzero"`
	Options []Option `json:"options,omitempty"`
	Value   []string `json:"value"`
	// Leader names a FieldSelect whose person always belongs to this FieldPeople.
	Leader string `json:"leader,omitempty"`
	// Half puts two fields side by side.
	Half bool `json:"half,omitzero"`
}

// Values are what a person sent, by the name of the field.
type Values map[string][]string

// Get returns the first value of a field, or an empty text.
func (v Values) Get(name string) string {
	if len(v[name]) == 0 {
		return ""
	}

	return v[name][0]
}

// Action is a change to a record. The Core records in the audit trail that it ran.
type Action struct {
	// Name starts the key of its text, "<name>_done".
	Name string
	// Permission is what a person needs besides reading. It may be empty.
	Permission string
	Run        func(ctx context.Context, tx Tx, id string, values Values) error
}

// Table is a part of an export. Column names are stable, for programs.
type Table struct {
	Name    string
	Columns []string
	Rows    [][]string
}

var (
	// ErrNotFound answers 404: the record does not exist, or the person may not know that it does.
	ErrNotFound = errors.New("sdk: not found")
	// ErrOutOfScope reports that Row-Level Security refused a write. It usually means that the change
	// would take the record out of the person's own reach.
	ErrOutOfScope = errors.New("sdk: the change is out of the person's data scope")
)

// FieldError refuses a value of a form. Key is the text that says why.
type FieldError struct {
	Field string
	Key   string
}

func (e *FieldError) Error() string { return "sdk: " + e.Field + ": " + e.Key }

// Scanner is one row of a query.
type Scanner interface{ Scan(dest ...any) error }

// Tx is the transaction of one request. Every query runs with the Row-Level Security of the person who
// asked. Name tables with their schema, such as mod_projects.projects, and read only those of your own
// module: the methods below answer about the Core.
type Tx interface {
	Exec(ctx context.Context, query string, args ...any) (affected int64, err error)
	Query(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	// QueryRow returns ErrNotFound when there is no row.
	QueryRow(ctx context.Context, query string, args ...any) Scanner

	// Person is who asked, and Can reports whether they have a permission.
	Person() TenantContext
	Can(permission string) bool
	// Today is the civil date in the time zone of the agency.
	Today(ctx context.Context) (string, error)
	// Text translates a text into the language of the person. The screens translate keys by themselves,
	// so it is only for texts that become data, such as "Copy of {name}".
	Text(key string, values map[string]any) (string, error)

	// NextCode takes the next readable code of a kind of record, such as PRJ-2026-0042. Others wait for
	// this transaction to end, so call it late.
	NextCode(ctx context.Context, kind, prefix string) (string, error)

	// Team lists who can work now, by name. People finds also those who left.
	Team(ctx context.Context) ([]Person, error)
	People(ctx context.Context, ids ...string) (map[string]Person, error)

	// Clients lists the active clients that the person sees, by name. ClientsByID finds any client: call
	// it only for the IDs of records that the person sees. FindClients returns the IDs of those whose
	// name has a text, for a search in such records.
	Clients(ctx context.Context) ([]Client, error)
	ClientsByID(ctx context.Context, ids ...string) (map[string]Client, error)
	FindClients(ctx context.Context, text string) ([]string, error)

	// Tags lists the tags of the agency, by name. TagsOf returns those of each record.
	Tags(ctx context.Context) ([]Tag, error)
	TagsOf(ctx context.Context, kind string, ids ...string) (map[string][]Tag, error)
	// SetTags gives a record exactly these tags, and creates those that do not exist.
	SetTags(ctx context.Context, kind, id string, names []string) error
	// WithTag returns the IDs of the records that have a tag, and FindByTag of those with a tag whose
	// name has a text.
	WithTag(ctx context.Context, kind, tagID string) ([]string, error)
	FindByTag(ctx context.Context, kind, text string) ([]string, error)
}

// Collect reads every row of a query with scan.
func Collect[T any](rows *sql.Rows, err error, scan func(Scanner, *T) error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := []T{}
	for rows.Next() {
		var one T
		if err := scan(rows, &one); err != nil {
			return nil, err
		}
		all = append(all, one)
	}

	return all, rows.Err()
}

// Key returns the key of one of the texts of the resource in a module.
func (r *Resource) Key(moduleID, name string) string { return moduleID + "." + r.Kind + "." + name }

// TextKeys lists the texts that the Core needs from the module for this resource.
func (r *Resource) TextKeys(moduleID string) []string {
	var keys []string
	for _, name := range []string{"title", "description", "create", "create_action", "edit", "copy", "save", "created", "saved", "back", "back_to_one"} {
		keys = append(keys, r.Key(moduleID, name))
	}
	for _, action := range r.Actions {
		keys = append(keys, r.Key(moduleID, action.Name+"_done"))
	}
	for _, status := range r.Statuses {
		keys = append(keys, status.Label)
	}
	for _, part := range r.Exports {
		keys = append(keys, part.Label)
	}

	return keys
}
