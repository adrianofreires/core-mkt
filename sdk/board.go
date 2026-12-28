package sdk

import "context"

// View is another way to look at a list: see [Resource.Board].
type View string

const (
	// ViewBoard has a column for each status, in their order.
	ViewBoard View = "board"
	// ViewCalendar shows each record on the day that it is due.
	ViewCalendar View = "calendar"
	// ViewTimeline shows each record from its start to its due date.
	ViewTimeline View = "timeline"
)

// Views lists every view besides the list itself.
var Views = []View{ViewBoard, ViewCalendar, ViewTimeline}

// Board is what a view of a list shows. The module chooses the cards and their order, and the Core draws
// them. Moving a card changes the fields "status", "start", and "due" of [Resource.Form] with
// [Resource.Save], and never the order of a column.
type Board struct {
	// Today is that of [Tx.Today].
	Today string `json:"today"`
	Cards []Card `json:"cards"`
	// Counts are the records of each status that pass every other filter, for ViewBoard.
	Counts map[string]int `json:"counts,omitempty"`
	// Undated counts the records without the dates that a view of dates needs, and More those that did not
	// fit.
	Undated int `json:"undated"`
	More    int `json:"more"`
	// Groups are the parts of ViewTimeline, in order. A card names its own in [Row.Group].
	Groups []BoardGroup `json:"groups,omitempty"`
}

// Card is a record on a [Board]. It has no cells.
type Card struct {
	Row
	// Start and Due are civil dates, or empty.
	Start  string   `json:"start,omitempty"`
	Due    string   `json:"due,omitempty"`
	People []string `json:"people,omitempty"`
	// Priority is the key of a text, and Mark calls attention to a high one.
	Priority string `json:"priority,omitempty"`
	Mark     *Mark  `json:"mark,omitempty"`
	// Done counts the items of its checklists that are done, of Items.
	Done  int `json:"done,omitzero"`
	Items int `json:"items,omitzero"`
	// After is the ID of the step before it in a workflow, for ViewTimeline to join them.
	After string `json:"after,omitempty"`
}

// BoardGroup is what some records belong to, such as a project. Label takes the place of a missing Title.
type BoardGroup struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	Label string `json:"label,omitempty"`
	For   *Cell  `json:"for,omitempty"`
	Start string `json:"start,omitempty"`
	Due   string `json:"due,omitempty"`
	// Color is that of a stage: see [Stages].
	Color string `json:"color,omitempty"`
}

// Changed reports that someone else changed a field after the person saw it: see [Target.Seen]. Key is the
// text that says who, and what the field has now. Nothing was saved.
type Changed Notice

func (c *Changed) Error() string { return "sdk: changed meanwhile: " + c.Key }

// StatusEditor lets the agency choose the statuses of a kind of record, in a section that the module gets in
// the settings.
type StatusEditor struct {
	Permission string
	// Kinds are what a status may mean, whatever its name: the values of [Status.Kind].
	Kinds []Option
	// Max is how many statuses an agency may have.
	Max int
	// Used counts the records in each status, also those that the person does not see.
	Used func(ctx context.Context, tx Tx) (map[string]int, error)
	Save func(ctx context.Context, tx Tx, change StatusChange) error
}

// StatusChange is what a person saved in a [StatusEditor].
type StatusChange struct {
	// Seen are the values of the statuses that the person started from.
	Seen []string
	// Statuses are the new ones, in order, with a Value, a Text, and a Kind. One that did not exist has a
	// Value that is not in Seen.
	Statuses []Status
	// Moves says which status takes the records of one that is no more.
	Moves map[string]string
}
