package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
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
	// StatusesOf returns those of the agency in place of Statuses, or is nil. StatusEditor lets people
	// change them.
	StatusesOf   func(ctx context.Context, tx Tx) ([]Status, error)
	StatusEditor *StatusEditor
	// ListEditor lets people change the names that one of the fields offers, or is nil.
	ListEditor *ListEditor
	// Library has the templates of the module, or is nil.
	Library *Library
	// Refills names the fields of the form of a new record that change the others, such as [TemplateField]. When
	// a person changes one, the Core asks for the form again, with their values in [Target.With], and keeps what
	// the person wrote in the other fields.
	Refills []string
	// OfClient puts these records on the page of a client, in a tab of their own, for whoever reads them. List,
	// Matching, and Board then receive the ID of the client in [ListQuery.With], as "client", and Form in
	// [Target.With], for a new record. The Core has checked that the person sees that client.
	OfClient bool
	// OfPerson does the same on the page of someone of the team, with the ID of their membership in
	// ListQuery.With["person"]: the records that this person works on. Whoever looks still finds only what they may read.
	OfPerson bool
	// Exports are the parts that a person may choose to export, or none. The value of each one is the
	// name of its [Table].
	Exports []Option
	// Actions are the other changes to a record. A [Panel] says which of them it uses.
	Actions []Action
	// Asks are the changes that need answers first. [Record.Turns], [Record.Banners], and [Panel.Turns] say when a person may
	// start each one.
	Asks []Ask
	// Inside is the kind of the record on whose page these ones are, such as the changes to a contract, or empty. They then have
	// no list, no place on the menu, no copy, and no custom fields: a [Turn] of that record opens them, and [Record.Parent]
	// leads back to it. The form of a new one finds the ID of that record in [Target.With], by its kind, which Refills names.
	Inside string
	// Under is the kind of the module on whose place of the menu these records are, or empty. Both lists then share a page, with
	// a tab for each one that the person reads, whose name is that of the module.
	Under string
	// Gathers is for what only adds up records of another kind, such as the money of each client: nobody registers one, so there
	// is no form, no copy, no deletion, and no custom field, and only [Asks] change something. The ID is that of what it adds up
	// for, such as the client. It reports whether there is anything, and until then no page leads to the list. The kind is Under
	// another one.
	Gathers func(ctx context.Context, tx Tx) (bool, error)
	// Lists are other lists of these records, each one with a page of its own beside the first, such as what is still to pay.
	Lists []SideList
	// Look returns what the form of a record would do, while somebody writes it, or is nil. It goes with a [FieldDeal] that
	// Changes a deal, and writes nothing.
	Look func(ctx context.Context, tx Tx, target Target, values Values) (*Outlook, error)
	// Inline suits a small record, such as a task: a drawer over the list creates it, and its page changes
	// one field at a time. Save then receives only the fields that changed. The first field is the name.
	Inline bool
	// Own lets whoever only reads change the records that the module marks as theirs ([Row.Own] and
	// [Record.Own]). Save and SetStatus then run without the permission Write, and must check it.
	Own bool
	// Delete takes a record away for good, or is nil.
	Delete *Deletion
	// Bulk are the changes to many records at once, in the order of the screen.
	Bulk []Bulk

	// List returns a page of records.
	List func(ctx context.Context, tx Tx, q ListQuery) (*List, error)
	// Board returns the same records for the view that q names, or is nil. List then needs no rows. The
	// filter of the statuses has the name "status", and its value "open" lets those through that are not
	// Final.
	Board func(ctx context.Context, tx Tx, q ListQuery) (*Board, error)
	// Matching returns the IDs of every record that List finds for q, on any page, up to limit. It goes with
	// Bulk and with ExportMany, for "select all".
	Matching func(ctx context.Context, tx Tx, q ListQuery, limit int) (ids []string, err error)
	// Search finds these records from any page, or is nil. The list opens with the same text, so its own search
	// also has to find them.
	Search Search
	// SearchTexts finds these records by what is written in them, such as a description, or is nil. It is apart from
	// Search, which shows at once what has the words in its name. Limit is for each place where it looks, and the
	// Core looks in the comments.
	SearchTexts Search
	// ExportMany returns those of the records that may leave, or is nil. Paper asks for a document in place
	// of the tables.
	ExportMany func(ctx context.Context, tx Tx, ids []string, paper bool) (*Exported, error)
	// ExportHelp is the key of what a person should know before that export, or is empty.
	ExportHelp string
	// Show returns a record, open at one of its tabs. An unknown tab opens the first one.
	Show func(ctx context.Context, tx Tx, id, tab string) (*Record, error)
	// Form returns the fields to create, change, or copy a record, with their values.
	Form func(ctx context.Context, tx Tx, target Target) ([]Field, error)
	// Save receives values that the Core checked against the fields of Form, and returns the record's ID.
	// While editing, a field that is not in values stays as it is.
	Save func(ctx context.Context, tx Tx, target Target, values Values) (id string, err error)
	// Copy copies a record at once and returns the name of the copy. Without it, a copy starts in the form.
	Copy func(ctx context.Context, tx Tx, id string) (title string, err error)
	// SetStatus changes only the situation, to one of Statuses, and returns the name of the record. The
	// person saw it in the status seen, or insists when that is empty: see [Changed].
	SetStatus func(ctx context.Context, tx Tx, id, status, seen string) (title string, err error)
	// Wholes finds the records that may take one inside them, for the action [PartInto], or is nil.
	Wholes Wholes
	// Briefs names records outside of their pages, and reports which ones someone sees. A kind of record
	// needs it for notices and reminders.
	Briefs Briefs
	// Notices are the kinds that these records tell. Each one needs the text notice_<kind>, which receives how
	// many records it is about in {count}, or how many days are left in {days}. [NoticeAssigned] also needs
	// notice_new, which names them on their own, such as "2 new tasks", for its e-mail.
	Notices []NoticeKind
	// Talk lets the team comment on these records, or is nil. It needs Briefs.
	Talk *Talk
	// Files lets the team keep files with these records, or is nil. It needs Briefs.
	Files *Files
	// ServicesUsed counts the records that have each service of the catalog, in the whole agency, for a kind that takes
	// services from it, or is nil. The text services_used says the number, with {count}.
	ServicesUsed func(ctx context.Context, tx Tx) (map[string]int64, error)
	// CurrenciesUsed counts the records with an amount in each currency, in the whole agency, or is nil. The text
	// currencies_used says the number, with {count}.
	CurrenciesUsed func(ctx context.Context, tx Tx) (map[string]int64, error)
	// Works lets other modules start these records for what the agency sold, or is nil.
	Works *Works
	// Tells puts something of these records on the pages of other modules.
	Tells []Telling
	// Overview is a page with the sums of these records, or is nil.
	Overview *Overview
	// Reports are pages with the numbers of these records side by side, or nil. They need a second kind of record Under this one.
	Reports *Reports
	// Portal shows these records to the clients that they are for, or is nil. It needs Briefs.
	Portal *Portal
	// Review lets the team approve these records in versions, or is nil. It needs Briefs, Talk, and Files.
	Review *Review
	// Paper lets the team write the text of these records, such as that of a contract, or is nil. It needs Briefs.
	Paper *Paper
	// Beside names other kinds of records, such as projects.task, on whose page these ones also show, for whoever reads
	// both. List then receives the key and the ID of that record in [ListQuery.With], as "beside_key" and "beside", and Form
	// in [Target.With], for a new one. The Core has checked that the person sees that record. A person may also create one
	// there with a file of that record, when these ones have a Review. It needs the text beside_file.
	Beside []string
	// Timed lets the team spend hours on these records, or is nil. It needs Briefs.
	Timed *Timed
	// Day returns what waits for the person of tx, for the summary of the morning, or is nil.
	Day func(ctx context.Context, tx Tx, q DayQuery) (DayWork, error)
	// Topics are the events that these records publish with [Tx.Publish], and Rules the automations that come ready
	// for them. The actions of an automation are those of Bulk with a Version.
	Topics []Topic
	Rules  []Rule
	// Import brings records of this kind from a file, or is nil. It needs the permission Write.
	Import *Import
	// Statement compares these records with what a bank says, or is nil. It needs the permission Write.
	Statement *BankStatement
	// Ready has records that the system prepared for a person to confirm, or is nil.
	Ready *Ready
	// Bills says what these records charge, for the module that makes the invoices, or is nil.
	Bills *Bills
	// Export returns the chosen parts of a record, and a name for the file.
	Export func(ctx context.Context, tx Tx, id string, parts []string) (name string, tables []Table, err error)
	// Document returns the same parts to read on paper, or is nil. The Core makes the PDF.
	Document func(ctx context.Context, tx Tx, id string, parts []string) (name string, doc *Document, err error)
	// ForClient returns what a client may read of a record, such as an invoice, or is nil. The Core makes the PDF, which the
	// person downloads and sends on their own. Nothing of the team goes in it, and the Core adds no custom field.
	ForClient func(ctx context.Context, tx Tx, id string) (name string, doc *Document, err error)
	// Paying lets a client read a record on a page of the agency, by a link, or is nil.
	Paying *Paying
}

// SideList is another list of the records of a [Resource], with the same permissions, changes, and page of each record. Its
// address is the name after the path of the records, and [ListQuery.List] has it in List and in Matching. The button that creates
// a record there sends it to Form in [Target.With], as "list". Its texts are <name>_title, <name>_description, and
// <name>_create.
type SideList struct {
	// Name is lowercase, such as payables.
	Name string
}

// Deletion takes a record away, with everything that belongs to it. Nobody brings it back.
type Deletion struct {
	Permission string
	// Typed makes the person write the code of the record first.
	Typed bool
	// Run returns the name and the code of the record that it deleted.
	Run func(ctx context.Context, tx Tx, id string) (title, code string, err error)
	// Skip creates the next one of a repetition before Run takes this one away, or is nil. Without it, the
	// repetition ends with the record.
	Skip func(ctx context.Context, tx Tx, id string) error
}

// Exported is what leaves of many records. Left has the records that stay.
type Exported struct {
	Tables   []Table
	Document *Document
	Left     []Left
}

// ResourceProvider is implemented by a module that has screens for the agency.
type ResourceProvider interface {
	Resources() []Resource
}

// Icon is one of the icons that the Core draws: those of Lucide, and the marks of [ChannelIcon].
type Icon string

const (
	IconFolder    Icon = "folder"
	IconPlanned   Icon = "circle-dashed"
	IconActive    Icon = "circle-play"
	IconPaused    Icon = "circle-pause"
	IconDone      Icon = "circle-check"
	IconCancelled Icon = "circle-x"
	IconTasks     Icon = "list-checks"
	IconTodo      Icon = "circle"
	IconReview    Icon = "circle-dot"
	IconWaiting   Icon = "clock"
	IconHigh      Icon = "chevron-up"
	IconUrgent    Icon = "chevrons-up"
	IconChecklist Icon = "square-check"
	IconLink      Icon = "link"
	IconPeople    Icon = "users"
	IconPerson    Icon = "user"
	IconDate      Icon = "calendar"
	IconTag       Icon = "tag"
	IconDelete    Icon = "trash"
	IconArchive   Icon = "archive"
	IconRestore   Icon = "undo"
	IconLow       Icon = "chevron-down"
	IconNormal    Icon = "minus"
	IconExport    Icon = "download"
	IconPart      Icon = "list-tree"
	IconRepeat    Icon = "repeat"
	IconMoney     Icon = "banknote"
	IconShare     Icon = "share"
	IconTemplate  Icon = "template"
	IconFlow      Icon = "workflow"
	IconImage     Icon = "image"
	IconShow      Icon = "eye"
	IconHide      Icon = "eye-off"
	IconContract  Icon = "contract"
)

// Icons lists every icon, for the Core to refuse one that it cannot draw.
var Icons = []Icon{IconFolder, IconPlanned, IconActive, IconPaused, IconDone, IconCancelled, IconTasks, IconTodo, IconReview, IconWaiting,
	IconHigh, IconUrgent, IconChecklist, IconLink, IconPeople, IconPerson, IconDate, IconTag, IconDelete, IconArchive, IconRestore,
	IconLow, IconNormal, IconExport, IconPart, IconRepeat, IconMoney, IconShare, IconTemplate, IconFlow, IconImage, IconShow, IconHide, IconContract,
	IconInstagram, IconFacebook, IconTikTok, IconYouTube, IconLinkedIn, IconWhatsApp, IconPinterest, IconThreads, IconTelegram, IconSpotify, IconX,
	IconGoogleAds, IconGoogle, IconMeta, IconBlog, IconSite, IconMail, IconPrint}

// Tone gives a status its color. Most have none (docs/design-system.md, attention budget).
type Tone string

const (
	ToneNeutral  Tone = ""
	TonePositive Tone = "positive"
	ToneWarning  Tone = "warning"
	ToneDanger   Tone = "danger"
	// TonePortal is only for what the client sees now.
	TonePortal Tone = "portal"
)

// Status is a situation of a record. Label is the key of its name, and Text a name that the agency gave
// it.
type Status struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	Text  string `json:"text,omitempty"`
	Icon  Icon   `json:"icon"`
	Tone  Tone   `json:"tone"`
	// Final ends the work. The Core asks first when the checklists of the record have open items.
	Final bool `json:"final,omitzero"`
	// Kind is what the status means: see [StatusEditor].
	Kind string `json:"kind,omitempty"`
	// Aside closes a record that was not finished, such as one that somebody cancelled. Nobody chooses it among the
	// others, and nothing counts the record as done. It is the last one, after the Final that ends the work.
	Aside bool `json:"aside,omitzero"`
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
	// Group is the key of the title above the choices that share it, in a FieldSelect or a filter.
	Group string `json:"group,omitempty"`
	// Members are the only choices that a field with [Field.Within] offers while this one is chosen.
	// Without any, it offers all.
	Members []string `json:"members,omitempty"`
	// Icon, with its Tone, Image, and Color show the choice in a filter and in a FieldChoices, and Icon in a FieldAmounts too. As says that
	// it is a "person", a "client", or a "tag". Use the functions below. A "country" and a "currency" have
	// a code, which the browser names.
	Icon  Icon     `json:"icon,omitempty"`
	Tone  Tone     `json:"tone,omitempty"`
	As    CellKind `json:"as,omitempty"`
	Image string   `json:"image,omitempty"`
	Color string   `json:"color,omitempty"`
}

// PersonOption, ClientOption, TagOption, and StatusOption are choices whose value is the ID, or the
// status.
func PersonOption(p Person) Option { return Option{Value: p.ID, Text: p.Name, As: "person"} }
func ClientOption(c Client) Option {
	return Option{Value: c.ID, Text: c.Name, As: "client", Image: c.Logo}
}
func TagOption(t Tag) Option { return Option{Value: t.ID, Text: t.Name, As: "tag", Color: t.Color} }
func StatusOption(s Status) Option {
	return Option{Value: s.Value, Label: s.Label, Text: s.Text, Icon: s.Icon, Tone: s.Tone}
}

// Tag is a label that the whole agency shares. Color is a code such as #0F6B5C.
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
	// UserID is who a column such as created_by names, which refers to core.users.
	UserID string `json:"-"`
	Active bool   `json:"-"`
}

// Client is a client account, as far as whoever works on one of its records may know it.
type Client struct {
	ID   string
	Name string
	// Logo is the address of its image, or empty.
	Logo string
	// Href opens the client. It is empty for whoever may not.
	Href string
	// Currency is the one that this client pays in, or empty for the main one of the agency. Only for whoever sees the client.
	Currency string
	// Lead is somebody who is not a client yet: see [Tx.AddLead].
	Lead bool
	// Archived is a client for whom the agency does not work any more.
	Archived bool
}

// CellKind says how the Core draws a [Cell].
type CellKind string

// Cell is a value in a list or beside a record. Use the functions below to make one.
type Cell struct {
	Kind    CellKind       `json:"kind"`
	Text    string         `json:"text,omitempty"`
	Label   string         `json:"label,omitempty"`
	Values  map[string]any `json:"values,omitempty"`
	Image   string         `json:"image,omitempty"`
	Href    string         `json:"href,omitempty"`
	Number  int64          `json:"number,omitzero"`
	Days    *int           `json:"days,omitzero"`
	Total   int64          `json:"total,omitzero"`
	Tags    []Tag          `json:"tags,omitempty"`
	People  []string       `json:"people,omitempty"`
	Amounts []Amount       `json:"amounts,omitempty"`
	Worth   []Worth        `json:"worth,omitempty"`
	// Icon goes before a [TextCell] or a [LabelCell], and may be empty.
	Icon Icon `json:"icon,omitempty"`
	// Mark goes below the value, such as the priority below a date.
	Mark *Mark `json:"mark,omitempty"`
}

// NoValue shows a text in place of a value that is missing.
func NoValue(label string) Cell { return Cell{Kind: "none", Label: label} }

// TextCell shows a text that is data, and LabelCell the text of a key.
func TextCell(text string) Cell   { return Cell{Kind: "text", Text: text} }
func LabelCell(label string) Cell { return Cell{Kind: "text", Label: label} }

// RecordCell shows the name of another record, which opens it.
func RecordCell(title, href string) Cell { return Cell{Kind: "link", Text: title, Href: href} }

// PersonCell shows someone of the team.
func PersonCell(p Person) Cell { return Cell{Kind: "person", Text: p.Name} }

// ClientCell shows a client, with its logo.
func ClientCell(c Client) Cell {
	cell := Cell{Kind: "client", Text: c.Name, Image: c.Logo, Href: c.Href}
	if c.Lead {
		cell.Mark = &Mark{Label: "core.leads.lead"}
	}

	return cell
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

// ClockCell shows time that passed, to the minute, such as 1h30.
func ClockCell(minutes int64) Cell { return Cell{Kind: "clock", Number: minutes} }

// SpentCell shows the estimate of a record of a [Timed] group in minutes, and the Core adds how much of it was
// spent.
func SpentCell(planned int64) Cell { return Cell{Kind: "spent", Total: planned} }

// MoneyCell shows an amount in minor units of a currency.
func MoneyCell(minor int64, currency string) Cell {
	return Cell{Kind: "money", Number: minor, Text: currency}
}

// Worth is one part of what somebody pays. Label is the key of a text with {amount} or, for a commission, {percent},
// which is in hundredths here. The browser writes both.
type Worth struct {
	Label    string `json:"label"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Percent  int64  `json:"percent,omitzero"`
}

// WorthCell shows what a deal is worth, each part on its own line.
func WorthCell(parts []Worth) Cell { return Cell{Kind: "worth", Worth: parts} }

// PeriodCell shows two civil dates. The last one may be empty.
func PeriodCell(from, to string) Cell { return Cell{Kind: "period", Text: from + ".." + to} }

// NumberCell shows a count.
func NumberCell(n int64) Cell { return Cell{Kind: "number", Number: n} }

// TagsCell shows tags.
func TagsCell(tags []Tag) Cell { return Cell{Kind: "tags", Tags: tags} }

// PeopleCell shows some people of the team.
func PeopleCell(names []string) Cell { return Cell{Kind: "people", People: names} }

// ProgressCell shows how many of something are done.
func ProgressCell(done, total int64) Cell { return Cell{Kind: "progress", Number: done, Total: total} }

// Amount is how many of something there are, such as 4 pieces for a channel. Label is the key of its name, and
// Text a name that is data.
type Amount struct {
	Label string `json:"label,omitempty"`
	Text  string `json:"text,omitempty"`
	// Icon goes before the name, and may be empty.
	Icon  Icon `json:"icon,omitempty"`
	Count int  `json:"count"`
}

// AmountsCell shows amounts, and their total below when there are several.
func AmountsCell(list []Amount) Cell { return Cell{Kind: "amounts", Amounts: list} }

// MomentCell shows a civil date with its time: see [FieldMoment].
func MomentCell(at string) Cell { return Cell{Kind: "moment", Text: at} }

// PageSize is how many records a page of a list has.
const PageSize = 50

// ListQuery is what a person asks of a list.
type ListQuery struct {
	// List is the name of a [SideList], or empty for the first list.
	List string
	// Tab is one of the lists that a List names in Tabs, or anything else for the first one.
	Tab    string
	Search string
	// Filters has what the address says of each filter: read it with Chosen.
	Filters map[string][]string
	// After is the last record of the page before.
	After string
	// With narrows the list to the records of another one, of a client, or of a person: see
	// [Children], [Resource.OfClient], and [Resource.OfPerson].
	With map[string]string
	// View is the one that the person opened, or empty for the list. From and To are the civil dates that a
	// calendar shows.
	View     View
	From, To string
	// Narrow is about the custom fields, or nil. Pass the query to [Where.Narrow].
	Narrow *Narrow
}

// Chosen returns the values of a filter. While the address says nothing of the filter, they are the usual
// ones. The module checks them, because people write addresses too.
func (q ListQuery) Chosen(name string, usual ...string) []string {
	if chosen, ok := q.Filters[name]; ok {
		return chosen
	}

	return usual
}

// List is a page of records, of at most [PageSize].
type List struct {
	// Tabs are several lists of the same records, such as mine and all, or none. Tab is the open one.
	Tabs []Tab  `json:"tabs,omitempty"`
	Tab  string `json:"tab,omitempty"`
	// Description is the key of the line below the title, when it is not the one of the resource.
	Description string   `json:"description,omitempty"`
	Filters     []Filter `json:"filters"`
	Columns     []Column `json:"columns"`
	Rows        []Row    `json:"rows"`
	// Groups split the rows, which come in the same order, or there are none.
	Groups []Group `json:"groups,omitempty"`
	// More reports that there is another page, and Total counts the records of all of them.
	More  bool `json:"more"`
	Total int  `json:"total"`
	// Sums go above the records, and Notes below the sums. They are about the whole list, whatever the filters are.
	Sums  []ListSum `json:"sums,omitempty"`
	Notes []Note    `json:"notes,omitempty"`
	// Parts counts the records of Total that are parts of another one. Nested says that a part is only in
	// [Row.Parts], and not in Rows, while its whole passes the filters too.
	Parts  int  `json:"parts,omitzero"`
	Nested bool `json:"nested,omitzero"`
	// Empty is the key of the text for a page without records.
	Empty string `json:"empty"`
	// Hint is the key of a line below the list, with HintValues.
	Hint       string         `json:"hint,omitempty"`
	HintValues map[string]any `json:"hint_values,omitempty"`
}

// ListSum is what some of the records of a [List] add up to, with one amount for each currency: see [AddUp]. Label is the key of
// its name.
type ListSum struct {
	Label   string  `json:"label"`
	Amounts []Money `json:"amounts"`
	About   Notice  `json:"about"`
	Tone    Tone    `json:"tone,omitempty"`
}

// Group is a part of a list. Name is that of the rows in it, and Count has those of every page.
type Group struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// Filter narrows a list. A record passes with any of the values of a filter, and has to pass every filter.
type Filter struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// Text takes the place of Label in a filter of a custom field. Kind says how the Core draws one without Options
	// that is not of dates: "number", "time", or "text".
	Text    string   `json:"text,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	Options []Option `json:"options"`
	// Currencies are those of a filter of amounts, whose range ends with one, such as 100..500 EUR.
	Currencies []string `json:"currencies,omitempty"`
	// Dates makes it a filter of a civil date, without Options: see [DayChoice].
	Dates bool `json:"dates,omitzero"`
	// Late offers what is overdue in a filter of dates, and None is the key of "without a date".
	Late  bool     `json:"late,omitzero"`
	None  string   `json:"none,omitempty"`
	Value []string `json:"value"`
	// Usual is the value while the person chooses nothing: that of [ListQuery.Chosen].
	Usual []string `json:"usual,omitempty"`
}

// Column is a column after the name of the record.
type Column struct {
	Label string `json:"label"`
	// Text takes the place of Label in the column of a custom field.
	Text string `json:"text,omitempty"`
	// Wide columns hide on small screens, and Extra ones on all but the largest.
	Wide  bool `json:"wide,omitzero"`
	Extra bool `json:"extra,omitzero"`
}

// Row is a record in a list. It has a cell for each column.
type Row struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// For is the client of the record, as a [ClientCell], or a [NoValue] for one without a client. Its logo
	// goes before the name, and its own name above. Within goes below, such as the project of a task.
	For    *Cell  `json:"for,omitempty"`
	Within string `json:"within,omitempty"`
	// WithinIcon goes before Within, and may be empty.
	WithinIcon Icon `json:"within_icon,omitempty"`
	// Picture is the client or the person that the record itself is, as a [ClientCell] or a [PersonCell]. Only its
	// picture shows.
	Picture *Cell  `json:"picture,omitempty"`
	Code    string `json:"code,omitempty"`
	Status  string `json:"status,omitempty"`
	Tags    []Tag  `json:"tags,omitempty"`
	Marks   []Mark `json:"marks,omitempty"`
	Cells   []Cell `json:"cells"`
	Group   string `json:"group,omitempty"`
	// Own reports that the person may change this record without the permission: see [Resource.Own].
	Own bool `json:"own,omitzero"`
	// Repeats reports that another one comes after it.
	Repeats bool `json:"repeats,omitzero"`
	// Pending counts the open items of its checklists.
	Pending int `json:"pending,omitzero"`
	// Comments counts what the team wrote about it. The Core fills it in.
	Comments int `json:"comments,omitzero"`
	// Time is how much of its estimate it took, for a [Timed] kind. The Core fills it in.
	Time *TimeMark `json:"time,omitempty"`
	// PartOf takes the place of Within in a part. Parts are the records inside this one, in their order. In
	// a Nested list, those that pass the filters have cells, and the others only count.
	PartOf *Whole `json:"part_of,omitempty"`
	Parts  []Card `json:"parts,omitempty"`
	// Waits is what comes before it in a workflow, and is not done.
	Waits *Waits `json:"waits,omitempty"`
	// Stage is the name and the color of the one that it is in: see [Stages].
	Stage *Tag `json:"stage,omitempty"`
	// Portal is "shown" while the client sees it, or "held" when somebody showed it and what it is inside of is
	// internal. The Core fills it in.
	Portal string `json:"portal,omitempty"`
	// Cover is the address of a small image of it, for a kind with a [Review]. The Core fills it in.
	Cover string `json:"cover,omitempty"`
	// State is what [Bulk.Only] compares, and Muted shows a record that is out of use.
	State string `json:"state,omitempty"`
	Muted bool   `json:"muted,omitzero"`
	// Stays is that of [Record].
	Stays bool `json:"stays,omitzero"`
	// Turn is an [Ask] that the person may start without opening the record, or nil.
	Turn *Turn `json:"turn,omitempty"`
	// Href opens another page in place of that of the record.
	Href string `json:"href,omitempty"`
}

// Mark is a detail below the name of a row. With Text, Label only explains it.
type Mark struct {
	Icon  Icon   `json:"icon,omitempty"`
	Label string `json:"label,omitempty"`
	Text  string `json:"text,omitempty"`
	Tone  Tone   `json:"tone,omitempty"`
	// Count and At fill in {count} and {at} of the text of Label. At is a civil date with its time.
	Count int    `json:"count,omitzero"`
	At    string `json:"at,omitempty"`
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
	// Own, Pending, PartOf, and Parts are those of [Row].
	Own     bool   `json:"own,omitzero"`
	Pending int    `json:"pending,omitzero"`
	PartOf  *Whole `json:"part_of,omitempty"`
	Parts   []Card `json:"parts,omitempty"`
	// Goes is the action that the person may use to move the record: [PartOut], [PartInto], or empty.
	Goes string `json:"goes,omitempty"`
	// Withheld are the values of [Resource.Exports] that this record does not offer. Export and
	// Document leave them out too, whatever they receive.
	Withheld []string `json:"-"`
	// ForClient is the key of the button that downloads [Resource.ForClient], or empty while there is nothing to send.
	ForClient string `json:"for_client,omitempty"`
	// Hint is the key of a line above the panels.
	Hint string `json:"hint,omitempty"`
	// Note is the key of a line below the facts.
	Note string `json:"note,omitempty"`
	// Parent is the record that this one belongs to, if the person sees it.
	Parent *Parent `json:"parent,omitempty"`
	// Children are records of another kind that belong to this one.
	Children *Children `json:"-"`
	// Stages divides the records inside this one, in the open tab, or is nil.
	Stages *Stages `json:"-"`
	// Repeating is about its repetition, or nil when it cannot have one.
	Repeating *Repeating `json:"repeating,omitempty"`
	// Keeping lets the person save it as a template, or is nil. It needs the action [TemplateKeep].
	Keeping *Keeping `json:"keeping,omitempty"`
	// Following is about who receives its notices, or nil.
	Following *Following `json:"following,omitempty"`
	// Step is about its place in a workflow, or nil.
	Step *Step `json:"step,omitempty"`
	// Locked says that nobody changes the record anymore, and Stays that nobody deletes it.
	Locked bool `json:"locked,omitzero"`
	Stays  bool `json:"stays,omitzero"`
	// Turns are the larger changes that a person may start, in a menu whose text is "turns".
	Turns []Turn `json:"turns,omitempty"`
	// Banners wait for a decision.
	Banners []Banner `json:"banners,omitempty"`
	// Custom has the custom fields, and Missing the names of the required ones that it lacks. The Core fills them in.
	Custom  []CustomValue `json:"custom,omitempty"`
	Missing []string      `json:"missing,omitempty"`
}

// Following says why a person receives the notices of a record: they work on it (Takes) or follow it. Can
// reports that they may start to follow it, with the actions [Follow] and [Unfollow].
type Following struct {
	Followers []string `json:"followers"`
	Takes     bool     `json:"takes"`
	Follows   bool     `json:"follows"`
	Can       bool     `json:"can"`
}

// The names of the actions of a kind of record that people follow.
const (
	Follow   = "follow"
	Unfollow = "unfollow"
)

// Parent leads back from a record to the one that it belongs to.
type Parent struct {
	Kind  string `json:"-"`
	ID    string `json:"-"`
	Tab   string `json:"-"`
	Title string `json:"title"`
	// Href is filled in by the Core.
	Href string `json:"href"`
}

// Children lists the records of another kind of the module that belong to a record, in one of its tabs,
// and lets the person create one there.
type Children struct {
	Kind string
	Tab  string
	// With reaches the List and the Form of that kind.
	With map[string]string
	// Quick names an action of the parent that creates one from the value "name", or is empty.
	Quick string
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
	// PanelText shows Text, a rich text: see [Rich].
	PanelText PanelKind = "text"
	// PanelPeople shows People. Add puts one of Candidates there, and Remove takes someone out. Both
	// actions receive the value "person".
	PanelPeople PanelKind = "people"
	// PanelNotes shows Entries with a title and a rich text. Add saves one, with the values "id" (empty for a
	// new one), "title", and "text", and Remove deletes the one of the value "id".
	PanelNotes PanelKind = "notes"
	// PanelEvents shows Entries that say what someone did.
	PanelEvents PanelKind = "events"
	// PanelNumbers shows Numbers, and how much of Total is Done.
	PanelNumbers PanelKind = "numbers"
	// PanelChecklists shows Checklists. Add changes them: it receives a [ChecklistChange].
	PanelChecklists PanelKind = "checklists"
	// PanelLinks shows Entries whose Text is an address. Add receives the values "url" and "title", and
	// Remove the value "id".
	PanelLinks PanelKind = "links"
	// PanelParts shows Parts, for the records inside this one. Add is [PartAdd] for whoever divides it.
	PanelParts PanelKind = "parts"
	// PanelTable shows Table, which nobody changes there, such as the charges of a contract.
	PanelTable PanelKind = "table"
	// PanelAsk shows the fields of the [Ask] named in Add, and what it answers, in the page itself.
	PanelAsk PanelKind = "ask"
	// PanelOutlook shows Outlook, such as what an addendum changes.
	PanelOutlook PanelKind = "outlook"
	// PanelCopy has Text, which is plain, for the person to copy and send on their own. It starts closed.
	PanelCopy PanelKind = "copy"
)

// Grid is what a [PanelTable] shows. Amounts go to the end of their columns, and Foot sums up below the lines.
type Grid struct {
	Columns []Column   `json:"columns"`
	Rows    []GridLine `json:"rows"`
	Foot    []Fact     `json:"foot,omitempty"`
	// Open shows the details of every line from the start.
	Open bool `json:"open,omitzero"`
}

// GridLine is a line of a [Grid], with a cell for each column. Details stay closed below it until somebody opens them.
type GridLine struct {
	Cells   []Cell `json:"cells"`
	Details []Fact `json:"details,omitempty"`
	// Shifts are details too: what changed, before and after.
	Shifts []Shift `json:"shifts,omitempty"`
	// Turns go below the first cell.
	Turns []Turn `json:"turns,omitempty"`
}

// Panel is a block of a record. Label, Hint, and Empty are keys of texts.
type Panel struct {
	Kind       PanelKind   `json:"kind"`
	Label      string      `json:"label"`
	Hint       string      `json:"hint,omitempty"`
	Empty      string      `json:"empty,omitempty"`
	Text       string      `json:"text,omitempty"`
	People     []Member    `json:"people,omitempty"`
	Candidates []Person    `json:"candidates,omitempty"`
	Entries    []Entry     `json:"entries,omitempty"`
	Numbers    []Number    `json:"numbers,omitempty"`
	Done       int64       `json:"done,omitzero"`
	Total      int64       `json:"total,omitzero"`
	Checklists []Checklist `json:"checklists,omitempty"`
	Parts      *Parts      `json:"parts,omitempty"`
	Table      *Grid       `json:"table,omitempty"`
	// Turns go below the panel. Ask is the form of a [PanelAsk], which the Core fills in.
	Turns []Turn   `json:"turns,omitempty"`
	Ask   *AskForm `json:"ask,omitempty"`
	// Outlook is that of a [PanelOutlook].
	Outlook *Outlook `json:"outlook,omitempty"`
	// Splits lets the person make a part of an item of Checklists, with the action [PartFrom].
	Splits bool `json:"splits,omitzero"`
	// Templates are the checklists that the person may add with the action [ChecklistFrom], and Keeps lets them
	// save one with [ChecklistKeep].
	Templates []Template `json:"templates,omitempty"`
	Keeps     bool       `json:"keeps,omitzero"`
	// Add and Remove name actions of the resource. Leave them empty for whoever may not run them.
	Add    string `json:"add,omitempty"`
	Remove string `json:"remove,omitempty"`
}

// Number is a figure of a panel.
type Number struct {
	Label string `json:"label"`
	Value int64  `json:"value"`
	Tone  Tone   `json:"tone,omitempty"`
}

// Member is a person of a panel. Whoever has a role there, which is the key of a text, stays.
type Member struct {
	Person
	Role string `json:"role,omitempty"`
}

// Entry is a note or an event. The title of an event names the part of the record where it happened.
type Entry struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	// Person did the event, and Label is the key that says what, with Values.
	Person string         `json:"person,omitempty"`
	Label  string         `json:"label,omitempty"`
	Values map[string]any `json:"values,omitempty"`
	// From and To are what the event changed.
	From *Cell `json:"from,omitempty"`
	To   *Cell `json:"to,omitempty"`
	// At is an instant of RFC 3339.
	At string `json:"at"`
	// Mine reports that the person did it.
	Mine bool `json:"mine,omitzero"`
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
	// With is that of the [Children] or of the client where the person creates the record, and the values of
	// [Resource.Refills].
	With map[string]string
	// Seen has what the person saw in the fields that they change, or is nil. Save locks the record,
	// compares it with them, and returns [Changed] instead of undoing the change of someone else.
	Seen Values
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
	// FieldCheck is a box to check, whose value is 1 or empty.
	FieldCheck FieldKind = "check"
	// FieldRich accepts a rich text: see [Rich].
	FieldRich FieldKind = "rich"
	// FieldChecklists accepts checklists: see [Values.Checklists].
	FieldChecklists FieldKind = "checklists"
	// FieldRows accepts any number of small records with the fields of Columns, up to Max: see
	// [Values.Rows]. FieldHidden is a column that nobody sees.
	FieldRows   FieldKind = "rows"
	FieldHidden FieldKind = "hidden"
	// FieldChoices accepts any of Options, all of them on the screen.
	FieldChoices FieldKind = "choices"
	// FieldNumber accepts a whole number from Min to Max.
	FieldNumber FieldKind = "number"
	// FieldAmounts accepts some of Options, each one once, with a whole number from 1 to Max. Its values are
	// rows with both: see [Amounts]. Columns has the names of the two, and the Hint of the first one is on the
	// list that adds another.
	FieldAmounts FieldKind = "amounts"
	// FieldMoment accepts a civil date with its time, such as 2026-03-01T09:00.
	FieldMoment FieldKind = "moment"
	// FieldTime accepts a time of the day, such as 09:00.
	FieldTime FieldKind = "time"
	// FieldPlan accepts a [Plan]. Options are who may do a task, and Templates those that a task may start with.
	FieldPlan FieldKind = "plan"
	// FieldFlow accepts a [Flow]. Options are who may do a step. With Flows, it follows one of them, or none, and
	// may change what each step has. Without Flows, it is a workflow of its own.
	FieldFlow FieldKind = "flow"
	// FieldDeal accepts a [Deal]: services, with what each one costs and when it is due. It needs [Field.Deal].
	FieldDeal FieldKind = "deal"
	// FieldPaper accepts the text of a [Paper], for a template. The Core fills in [Field.Paper].
	FieldPaper FieldKind = "paper"
	// FieldShown has no input: the person reads Shown, with a text below it, and may run Button. Nothing that
	// someone sends for it arrives.
	FieldShown FieldKind = "shown"
	// FieldEmail, FieldPhone, and FieldLink are texts that open a message, a call, or a page.
	FieldEmail FieldKind = "email"
	FieldPhone FieldKind = "phone"
	FieldLink  FieldKind = "link"
	// FieldDecimal accepts a number such as 1500.5, with up to Decimals places. Unit is
	// "%", or the currency that the record already has, or empty.
	FieldDecimal FieldKind = "decimal"
	// FieldMoney accepts an amount with its currency, such as "1500.50 EUR": see [MoneyText] and [ReadMoney]. Currencies are
	// those that it offers, with the main one first, and the person chooses one only when there are two or more. Use it
	// for any amount, unless the record already has a currency.
	FieldMoney FieldKind = "money"
	// FieldPeriod accepts two civil dates, such as 2026-03-01..2026-03-31, or one side of them: see [Period].
	FieldPeriod FieldKind = "period"
	// FieldFormat accepts a number of its Format, or the one that it already has.
	FieldFormat FieldKind = "format"
	// FieldColor accepts a code such as #0F6B5C.
	FieldColor FieldKind = "color"
	// FieldIndex is a button that searches the Spans of price indices, and sends the last month that it used, or nothing: see
	// [Tx.IndexRun]. In a form it fills in the fields percent and source, and in a change to many records each one uses
	// its own months.
	FieldIndex FieldKind = "index"
	// FieldRecord accepts the ID of a record that the person finds at the address Source. Options has the chosen one.
	FieldRecord FieldKind = "record"
	// FieldPayWays accepts the [PayWays] of a record, out of what Pays offers. Within names the field of the place where its money goes.
	FieldPayWays FieldKind = "pay_ways"
	// FieldCustom is the place of the custom fields: see [CustomFields]. It never reaches the screen.
	FieldCustom FieldKind = "custom"
)

// Field is a field of a form. Label and Hint are keys of texts.
type Field struct {
	Name     string    `json:"name"`
	Kind     FieldKind `json:"kind"`
	Label    string    `json:"label"`
	Hint     string    `json:"hint,omitempty"`
	Required bool      `json:"required,omitzero"`
	// Text and About take the place of Label and Hint in a custom field, whose name is data.
	Text  string `json:"text,omitempty"`
	About string `json:"about,omitempty"`
	// Width is how many of the 12 columns of the form a custom field takes, or 0.
	Width    int    `json:"width,omitzero"`
	Decimals int    `json:"decimals,omitzero"`
	Unit     string `json:"unit,omitempty"`
	Source   string `json:"source,omitempty"`
	// Currencies are those of a FieldMoney.
	Currencies []string `json:"currencies,omitempty"`
	// Format is that of a FieldFormat.
	Format *Format `json:"format,omitempty"`
	// Max is the greatest number of characters of a text.
	Max int `json:"max,omitzero"`
	Min int `json:"min,omitzero"`
	// Options are the choices. A FieldText only suggests them.
	Options []Option `json:"options,omitempty"`
	Value   []string `json:"value"`
	// Pays are the offers of a FieldPayWays: see [Tx.PayOffers].
	Pays []PayOffer `json:"pays,omitempty"`
	// Spans are what a FieldIndex searches.
	Spans []IndexSpan `json:"spans,omitempty"`
	// Leader names a FieldSelect whose person always belongs to this FieldPeople.
	Leader string `json:"leader,omitempty"`
	// Within names another field that limits the choices of this one: to the Members of the choice of a
	// FieldSelect, or to who is chosen in a FieldPeople.
	Within string `json:"within,omitempty"`
	// Except names a FieldPeople whose people cannot be in this one too.
	Except string `json:"except,omitempty"`
	// Section is the key of the part of the form that has the field. A form with sections shows them as
	// tabs.
	Section string `json:"section,omitempty"`
	// Group is the key of the title of the fields that share it, next to each other.
	Group string `json:"group,omitempty"`
	// Half puts two fields side by side.
	Half bool `json:"half,omitzero"`
	// When names another field, and Is the values of it with which this field exists. That of a FieldFlow is the ID of the
	// workflow. Without Is, any value will do.
	When string   `json:"when,omitempty"`
	Is   []string `json:"is,omitempty"`
	// Over and Under take the place of Is when the other field is a FieldDecimal: this one exists only while that number is
	// greater, or less, than this.
	Over    string  `json:"over,omitempty"`
	Under   string  `json:"under,omitempty"`
	Columns []Field `json:"columns,omitempty"`
	// Templates are the tasks that a FieldPlan offers.
	Templates []PlanTask `json:"templates,omitempty"`
	// Stages show below the field, with their dates.
	Stages []Stage `json:"stages,omitempty"`
	// Flows are those that a FieldFlow offers, and Steps show below the field.
	Flows []FlowOption `json:"flows,omitempty"`
	// Deal is what a FieldDeal needs.
	Deal  *DealForm  `json:"deal,omitempty"`
	Paper *PaperForm `json:"paper,omitempty"`
	Steps []FlowStep `json:"steps,omitempty"`
	// Follows names one of [Resource.Refills] that decides this one too: a change to it starts this field again.
	Follows string `json:"follows,omitempty"`
	// Shown is the value of a FieldShown, and Below a line about it, with Tone. Button is an action of the record.
	Shown  *Cell   `json:"shown,omitempty"`
	Below  *Notice `json:"below,omitempty"`
	Tone   Tone    `json:"tone,omitempty"`
	Button *Button `json:"button,omitempty"`
}

// Button runs an action of the record. Label is the key of its text.
type Button struct {
	Label  string `json:"label"`
	Action string `json:"action"`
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

// Has reports that the person sent a field, even if it is empty now.
func (v Values) Has(name string) bool {
	_, ok := v[name]

	return ok
}

// Rows returns the values of a FieldRows: a list of cells for each row, in the order of the columns.
func (v Values) Rows(name string) [][]string {
	rows := [][]string{}
	for _, value := range v[name] {
		var row []string
		if json.Unmarshal([]byte(value), &row) == nil {
			rows = append(rows, row)
		}
	}

	return rows
}

// Amounts returns the values of a FieldAmounts, as pairs of an option and how many of it there are.
func (v Values) Amounts(name string) (options []string, counts []int) {
	for _, row := range v.Rows(name) {
		if len(row) != 2 {
			continue
		}
		if count, err := strconv.Atoi(row[1]); err == nil {
			options, counts = append(options, row[0]), append(counts, count)
		}
	}

	return options, counts
}

// EncodeRow makes a value of a FieldRows, or of a FieldAmounts.
func EncodeRow(cells ...string) string {
	row, _ := json.Marshal(cells) // Texts always become JSON.

	return string(row)
}

// Action is a change to a record. The Core records in the audit trail that it ran.
type Action struct {
	// Name starts the key of its text, "<name>_done".
	Name string
	// Permission is what a person needs besides reading. It may be empty.
	Permission string
	// Quiet says nothing when it works, for changes that the person already sees.
	Quiet bool
	Run   func(ctx context.Context, tx Tx, id string, values Values) error
}

// Table is a part of an export. Column names are stable, for programs.
type Table struct {
	Name    string
	Columns []string
	Rows    [][]string
	// IDs has the record of each row, of the kind Kind, or of the kind of the resource when that is empty. The Core
	// adds the custom fields to a table that has them.
	IDs  []string
	Kind string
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
	// Values fill the text of Key.
	Values map[string]any
}

func (e *FieldError) Error() string { return "sdk: " + e.Field + ": " + e.Key }

// Scanner is one row of a query.
type Scanner interface{ Scan(dest ...any) error }

// Tx is the transaction of one request. Every query runs with the Row-Level Security of the person who
// asked, and as the role of the module, which writes only in the tables of its own schema. Name them with it,
// such as mod_projects.projects. Of the Core the role reads the agency, people, roles, and clients, and never
// writes: the methods below answer and change what else a module needs there.
type Tx interface {
	Exec(ctx context.Context, query string, args ...any) (affected int64, err error)
	Query(ctx context.Context, query string, args ...any) (Rows, error)
	// QueryRow returns ErrNotFound when there is no row.
	QueryRow(ctx context.Context, query string, args ...any) Scanner

	// Person is who asked, and Can reports whether they have a permission.
	Person() TenantContext
	Can(permission string) bool
	// Today is the civil date in the time zone of the agency.
	Today(ctx context.Context) (string, error)
	// InPortal reports whether the agency opened an area of the Client Portal to its clients.
	InPortal(ctx context.Context, area string) (bool, error)
	// Calendar says on which days the agency works. A module that counts days asks for it, and never decides on its
	// own what a weekend or a holiday is.
	Calendar(ctx context.Context) (WorkCalendar, error)
	// Text translates a text into the language of the person. The screens translate keys by themselves,
	// so it is only for texts that become data, such as "Copy of {name}".
	Text(key string, values map[string]any) (string, error)
	// Date writes a civil date as the person reads it, and Moments instants of RFC 3339, in the time zone of
	// the agency. They too are only for texts that become data.
	Date(day string) (string, error)
	Moments(ctx context.Context, at ...string) ([]string, error)
	// Say replaces the text that tells the person that a change worked, and Offer puts a button beside it.
	Say(key string, values map[string]any)
	Offer(offer Offer)

	// Tell gives people a notice of what happened. It leaves together with the change, or not at all, and a
	// worker delivers it a moment later. Many of the same kind, from one change, become one notice.
	Tell(event Event)
	// TellClient gives a notice to the contacts who see a record in the portal, and does nothing for one that no client sees.
	// ClientsHear reports whether clients hear of that kind of news at all, so that nobody looks for it in vain.
	TellClient(ctx context.Context, kind, id string, news ClientNews) error
	ClientsHear(ctx context.Context, kind string, news ClientNews) (bool, error)
	// SendPage sends the client of a record the link of its page by e-mail: see [Paying]. The address is that of the last time,
	// or that of the main contact. A [Refusal] says why nothing goes, in words for the person.
	SendPage(ctx context.Context, kind, id string) error
	// PageSent reports whether somebody already sent that page, or copied its link, so that the system never sends it again alone.
	PageSent(ctx context.Context, kind, id string) (bool, error)
	// RemindPage sends the page again, as a reminder, to the address that received it last. Nothing goes when it returns a reason, which
	// PageReminds says without sending anything.
	RemindPage(ctx context.Context, kind, id string) (PaySilence, error)
	PageReminds(ctx context.Context, kind, id string) (PaySilence, error)
	// PayOffers are the ways in which a [Gateway] may charge a record whose money goes to a place, without any when nobody connected one.
	// PayChanged says that what a record asks for changed, so that a charge that is not right anymore ends at once, and not only when
	// the worker looks at it again.
	PayOffers(ctx context.Context, kind, place string) ([]PayOffer, error)
	PayChanged(ctx context.Context, kind, id string) error
	// Publish says what happened, for automations. It leaves together with the change, or not at all.
	Publish(ctx context.Context, all ...Happening) error
	// DueChanged moves the reminders that follow the date of a record. Without a date they stay where they
	// are.
	DueChanged(ctx context.Context, kind, id, due string) error

	// WholeAgency runs fn with every record of the agency, also those that the person does not see, for a
	// change that is not about one record, such as taking a status away. The policies of the module decide
	// what it reaches: core.rls_actor() is then 'system'. Never show what fn reads.
	WholeAgency(ctx context.Context, fn func() error) error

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
	// Leads are who is not a client yet, as far as the person sees them, by name. AddLead creates one, for a record about
	// them, and answers with a [FieldError] about "name", "email", or "document". DropLead forgets those that no record is
	// about anymore: the module calls it after it checked, and it never touches a client.
	Leads(ctx context.Context) ([]Client, error)
	AddLead(ctx context.Context, who Prospect) (id string, err error)
	DropLead(ctx context.Context, ids ...string) error
	// TakeLead makes a client of who was not one yet, because they signed, and reports whether it did. The module has checked
	// that the person may do it.
	TakeLead(ctx context.Context, id string) (bool, error)

	// Others names records of another module, or of another kind, that the person sees: key is that of the kind, such as
	// projects.task. Those that they do not see, or of a module that is off, are not there. Keep such an ID without a foreign
	// key, and ask again each time.
	Others(ctx context.Context, key string, ids ...string) (map[string]Other, error)

	// Names returns the names that the agency keeps in the [ListEditor] of another kind, such as the channels of
	// projects.task. There are none of a module that is off.
	Names(ctx context.Context, key string) ([]ListItem, error)

	// Works starts and follows the records of another kind that deliver what the agency sold, such as those of
	// projects.project. It is nil for a module that is off. Place is nil for who may not create one, and whoever reads none
	// gets nothing from OfClient and States.
	Works(key string) *Works

	// Bills says what the records of another kind charge, such as those of contracts.contract. It is nil for a module that is
	// off, and for who may not know the amounts.
	Bills(key string) *Bills

	// HoursByClient are the minutes that the team spent for each client between two days. It is nil for who does not see the hours
	// of the whole team.
	HoursByClient(ctx context.Context, from, until string) (map[string]int64, error)

	// Services are those of the catalog of the agency, by name, with their prices: offer them only to who may see the
	// prices of the record. KeepServices adds what someone wrote in a record, for who has [PermissionServices], and
	// returns the ID of each one. One whose name is there already stays as it is.
	Services(ctx context.Context) ([]Service, error)
	KeepServices(ctx context.Context, services []Service) ([]string, error)
	// Terms are what a new deal starts with: the currency of the agency, and what is usual in its country.
	Terms(ctx context.Context) (Terms, error)
	// Amount writes an amount in minor units as the person reads it. It is only for texts that become data, such as a
	// document: a screen has [MoneyCell], and a table for another program [AmountText].
	Amount(minor int64, currency string) string
	// Percent writes hundredths of a percent as the person reads them, such as 0,5%.
	Percent(hundredths int64) string
	// InWords writes an amount as people say it, in the language of the text, or returns an empty text when no Country Pack
	// of the agency knows how.
	InWords(minor int64, currency string) string
	// Written returns the text of a record that has a [Paper], and Write gives it one, for a copy or a template. The person
	// sees the record: the module has checked it.
	Written(ctx context.Context, kind, id string) (string, error)
	Write(ctx context.Context, kind, id, text string) error
	// Signers are who signs the text of a record that has a [Paper].
	Signers(ctx context.Context, kind, id string) ([]Signatory, error)
	// SignPlaces are where somebody may have signed, those of the Country Packs of the agency too, and SignPlace is the key
	// of the name of one, also of a pack that is off now.
	SignPlaces() []Option
	SignPlace(place string) string
	// MayRelease reports whether the person may delete a signed record that ended on a day: only an owner of the agency, after
	// the time that it keeps them. ReleaseSigned then lets go of what the Core keeps about its signatures.
	MayRelease(ctx context.Context, ended string) (bool, error)
	ReleaseSigned(ctx context.Context, kind, id, ended string) error
	// CountFiles counts the files of a type, such as application/pdf, that the team keeps with some records. The person sees
	// the records: the module has checked it.
	CountFiles(ctx context.Context, kind, mime string, ids ...string) (map[string]int, error)
	// EarlyAdjustment returns the key of what a Country Pack says about an amount that rises again on a day, when it began or
	// last rose on since, or an empty text. It only warns.
	EarlyAdjustment(since, on string) string
	// Indices are the price indices that the Country Packs of the agency know how to find.
	Indices(ctx context.Context) ([]IndexAbout, error)
	// IndexRun is what an index accumulated in a span, with the months that the Core keeps since somebody searched them. It
	// asks nothing outside.
	IndexRun(ctx context.Context, span IndexSpan) (IndexRun, error)
	// Companies are those with which the agency signs contracts, the default one first, and the archived ones too.
	Companies(ctx context.Context) ([]Company, error)

	// Tags lists the tags of the agency, by name. TagsOf returns those of each record.
	Tags(ctx context.Context) ([]Tag, error)
	TagsOf(ctx context.Context, kind string, ids ...string) (map[string][]Tag, error)
	// SetTags gives a record exactly these tags, and creates those that do not exist.
	SetTags(ctx context.Context, kind, id string, names []string) error
	// AddTags gives new records their tags, by the ID of each record, and creates those that do not exist.
	AddTags(ctx context.Context, kind string, tags map[string][]string) error
	// Kept returns which of these records have comments or hours, for a change that would lose them without
	// anyone asking for it, such as [Import.Undo].
	Kept(ctx context.Context, kind string, ids ...string) ([]string, error)
	// Forget takes away what the Core keeps about records that no longer exist: their tags, notices, reminders,
	// comments, and hours. It also publishes [TopicDeleted] for a kind of record that has it.
	Forget(ctx context.Context, kind string, ids ...string) error
	// CopyFields gives new records the values that the custom fields have in others: copies has the ID of the
	// original by that of the new one. [Resource.Save] does it on its own for a [Copy].
	CopyFields(ctx context.Context, kind string, copies map[string]string) error
	// FieldsOf returns the values of the custom fields of each record as one text, for a template, and SetFields
	// gives them to new records. It leaves out those without any, and what only some people may see.
	FieldsOf(ctx context.Context, kind string, ids ...string) (map[string]string, error)
	SetFields(ctx context.Context, kind string, values map[string]string) error
	// CopyRate charges the hours of a record as those of another one, for a copy or for a part that becomes a
	// record of its own.
	CopyRate(ctx context.Context, kind, from, to string) error
	// Spent returns the minutes that the team worked on each record of a kind. Those without any are not there.
	Spent(ctx context.Context, kind string) (map[string]int64, error)
	// StopTimer saves the time of the person if their timer runs on this record, because it is finished. One
	// that they seem to have forgotten goes on, and asks them.
	StopTimer(ctx context.Context, kind, id string) error
	// WithTag returns the IDs of the records that have any of these tags, and FindByTag of those with a tag
	// whose name has a text.
	WithTag(ctx context.Context, kind string, tagIDs ...string) ([]string, error)
	FindByTag(ctx context.Context, kind, text string) ([]string, error)
}

// Other is a record of another module.
type Other struct {
	Brief
	// Client is the ID of its client, or empty.
	Client string
	Href   string
}

// OthersPath is the [Field.Source] of a FieldRecord that finds records of another kind, such as projects.task. The kind of
// the form has to name it in [Resource.Beside].
func OthersPath(key string) string { return "/app/fields/" + key + "/records" }

// Rows are the answer to a query, as those of database/sql. Close them, or read them until the end, before the
// next statement: [Collect] does it.
type Rows interface {
	Scanner
	Next() bool
	Err() error
	Close() error
}

// Collect reads every row of a query with scan.
func Collect[T any](rows Rows, err error, scan func(Scanner, *T) error) ([]T, error) {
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

// partTexts are those of a kind of record that has parts.
var partTexts = []string{
	"count_parts", "delete_many", "delete_parts", "finish_only", "part_create", "part_from", "part_into", "part_into_action",
	"part_into_moves", "part_into_none", "part_into_search", "part_new", "part_new_help", "part_of", "part_out", "parts_help",
	"parts_late", "parts_none", "parts_of", "parts_open", "parts_read_only", "parts_share", "parts_sum",
}

// repeatTexts are those of a kind of record that repeats.
var repeatTexts = []string{
	"repeat_action", "repeat_changed", "repeat_dates", "repeat_help", "repeat_last", "repeat_name", "repeat_next", "repeat_next_done", "repeat_note",
	"repeat_skip", "repeat_takes", "repeat_takes_title", "repeat_turn", "repeat_turns", "repeat_when", "repeat_when_calendar", "repeat_when_done",
}

// TextKeys lists the texts that the Core needs from the module for this resource.
func (r *Resource) TextKeys(moduleID string) []string {
	var keys []string
	names := []string{"title", "description", "search_help", "count"}
	if r.Inside != "" {
		names = names[:1]
	}
	if r.Save != nil { // The Core has other pages for its own records.
		names = append(names, "create", "create_action", "copy", "created", "back")
	}
	if r.Save != nil && !r.Inline {
		names = append(names, "edit", "save", "saved", "back_to_one")
	}
	if r.Gathers != nil {
		names = append(names, "back")
	}
	if r.Inside != "" {
		names = slices.DeleteFunc(names, func(name string) bool { return name == "copy" || name == "back" })
	}
	if len(r.Asks) > 0 {
		names = append(names, "turns")
	}
	for _, ask := range r.Asks {
		names = append(names, "ask_"+ask.Name)
		if ask.Run != nil {
			names = append(names, "ask_"+ask.Name+"_run", "ask_"+ask.Name+"_done")
		}
	}
	if r.Reports != nil {
		for _, ask := range r.Reports.Asks {
			names = append(names, "ask_"+ask.Name, "ask_"+ask.Name+"_run", "ask_"+ask.Name+"_done")
		}
	}
	for _, list := range r.Lists {
		names = append(names, list.Name+"_title", list.Name+"_description", list.Name+"_create")
	}
	if len(r.Statuses) > 0 {
		names = append(names, "status")
	}
	if r.StatusEditor != nil {
		names = append(names, "statuses", "statuses_about", "statuses_help", "statuses_used")
	}
	if r.ListEditor != nil {
		for _, suffix := range []string{"", "_about", "_help", "_new", "_taken", "_used", "_stop"} {
			names = append(names, r.ListEditor.Name+suffix)
		}
	}
	if r.Library != nil {
		names = append(names, "templates", "templates_about", "templates_help")
		for _, shelf := range r.Library.Shelves {
			names = append(names, "shelf_"+shelf.Name, "shelf_"+shelf.Name+"_new", "shelf_"+shelf.Name+"_none")
			if shelf.Kind != "" {
				names = append(names, "shelf_"+shelf.Name+"_use")
			}
		}
	}
	if r.Board != nil {
		names = append(names, "one", "none", "open_one", "read_only", "undated")
	}
	if r.Wholes != nil {
		names = append(names, partTexts...)
	}
	if slices.ContainsFunc(r.Actions, func(action Action) bool { return action.Name == RepeatSet }) {
		names = append(names, repeatTexts...)
	}
	if slices.ContainsFunc(r.Actions, func(action Action) bool { return action.Name == Cancel }) {
		names = append(names, cancelTexts...)
	}
	if slices.ContainsFunc(r.Actions, func(action Action) bool { return action.Name == Follow }) {
		names = append(names, "notices", "notices_followed", "notices_none", "notices_taken")
	}
	for _, notice := range r.Notices {
		names = append(names, "notice_"+string(notice))
		if notice == NoticeAssigned {
			names = append(names, "notice_new")
		}
	}
	if len(r.Notices) > 0 {
		names = append(names, "notice_mute")
	}
	if r.Talk != nil {
		names = append(names, "talk_this", "talk_all")
	}
	if r.Files != nil {
		names = append(names, "one", "title")
	}
	if r.ServicesUsed != nil {
		names = append(names, "services_used")
	}
	if r.CurrenciesUsed != nil {
		names = append(names, "currencies_used")
	}
	if r.Portal != nil {
		names = append(names, portalTexts...)
		if r.Portal.Papers {
			names = append(names, portalPaperTexts...)
		} else if r.Portal.Holds != "" {
			names = append(names, portalHoldTexts...)
		} else {
			names = append(names, portalLineTexts...)
		}
	}
	if r.Review != nil {
		names = append(names, "review_waits")
	}
	if len(r.Beside) > 0 {
		names = append(names, "beside_file")
	}
	if r.Day != nil {
		names = append(names, "day_late", "day_today", "day_tomorrow")
	}
	for _, rule := range r.Rules {
		names = append(names, rule.TextNames()...)
	}
	if r.Briefs != nil && r.Save != nil {
		names = append(names, "before")
	}
	if r.Import != nil && r.Save != nil {
		names = append(names, "import_people")
	}
	if r.Import != nil && r.Import.Into != "" {
		names = append(names, "import_into_client", "import_into_existing", "import_into_file", "import_into_help", "import_into_name", "import_into_new", "import_into_none")
	}
	if r.Statement != nil {
		names = append(names, "statement", "statement_about", "statement_many_in", "statement_many_out", "statement_which_in", "statement_which_out")
	}
	if r.Ready != nil {
		names = append(names, "ready", "ready_about", "ready_waiting", "ready_none", "ready_make", "ready_done")
		if r.Ready.Turn != nil {
			names = append(names, "ready_auto", "ready_auto_about")
		}
	}
	if r.Copy != nil {
		names = append(names, "copied")
	}
	if r.Delete != nil {
		names = append(names, "delete", "delete_question", "delete_help", "deleted")
	}
	for _, name := range names {
		keys = append(keys, r.Key(moduleID, name))
	}
	for _, rule := range r.Rules {
		for _, role := range rule.Roles {
			if role.Hint != "" {
				keys = append(keys, role.Hint)
			}
		}
	}
	for _, action := range r.Actions {
		if !action.Quiet {
			keys = append(keys, r.Key(moduleID, action.Name+"_done"))
		}
	}
	if len(r.Bulk) > 0 || r.ExportMany != nil {
		for _, name := range []string{"selected", "page_selected", "select_all", "select_left"} {
			keys = append(keys, r.Key(moduleID, name))
		}
	}
	if r.ExportHelp != "" {
		keys = append(keys, r.ExportHelp)
	}
	for _, action := range r.Bulk {
		keys = append(keys, action.Label, action.Title)
		for _, key := range []string{action.Help, action.Button} {
			if key != "" {
				keys = append(keys, key)
			}
		}
	}
	for _, status := range r.Statuses {
		keys = append(keys, status.Label)
	}
	if r.StatusEditor != nil {
		for _, kind := range r.StatusEditor.Kinds {
			keys = append(keys, kind.Label)
		}
	}
	for _, part := range r.Exports {
		keys = append(keys, part.Label)
	}

	return keys
}
