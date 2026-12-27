package sdk

import "context"

// A record may have others of the same kind inside it, such as the subtasks of a task. There is one level:
// a part has no parts. The module shows them in a [PanelParts], and the Core draws them, also nested in a
// list and on a timeline.

// Whole is the record that a part belongs to. ID is empty for whoever does not see it, who learns only its
// name.
type Whole struct {
	ID    string `json:"id,omitempty"`
	Title string `json:"title"`
}

// Part is a record on the page of the one that it belongs to. Its own Save changes the fields "people",
// "due", and "hours", when it has them.
type Part struct {
	Card
	// Members are the IDs behind People.
	Members []string `json:"members"`
	Minutes int64    `json:"minutes"`
	// Step is about its place in the workflow of [Parts.Flow], or nil.
	Step *Step `json:"step,omitempty"`
}

// Parts is what a [PanelParts] shows.
type Parts struct {
	List []Part `json:"list"`
	// Minutes is the sum of all of them.
	Minutes int64 `json:"minutes"`
	// Late counts the open ones that end after Due, the due date of the whole.
	Late int    `json:"late"`
	Due  string `json:"due,omitempty"`
	Max  int    `json:"max"`
	// People are those who may do a part, and PeopleHint is the key of why nobody else is there. Leave
	// People nil for whoever does not choose them.
	People     []Option `json:"people,omitempty"`
	PeopleHint string   `json:"people_hint,omitempty"`
	// Flow is the workflow that they follow, or nil. Flows are those that the person may use while there are no
	// parts.
	Flow  *PartsFlow   `json:"flow,omitempty"`
	Flows []FlowOption `json:"flows,omitempty"`
}

// The names of the actions of a record that has parts. [Panel.Add] turns the first three on.
const (
	// PartAdd creates a part for each value of "titles", with the rich text "text" when there is one title, and PartMove puts "part" before "before", or at the
	// end.
	PartAdd  = "part_add"
	PartMove = "part_move"
	// PartFrom makes a part of the item of a checklist, the value "item".
	PartFrom = "part_from"
	// PartOut makes a part a record of its own, and PartInto makes a record a part of "whole": see
	// [Resource.Wholes].
	PartOut  = "part_out"
	PartInto = "part_into"
	// FinishAll puts the record and its open parts in the final status.
	FinishAll = "finish_all"
)

// WholeOption is a record that may take another one inside it.
type WholeOption struct {
	Whole
	// Detail is what tells it from others with the same name, and DetailLabel the key of a text for it.
	Detail      string `json:"detail,omitempty"`
	DetailLabel string `json:"detail_label,omitempty"`
	// Moves reports that the record would also change what it belongs to, such as its project.
	Moves bool `json:"moves,omitzero"`
	// Why is the reason to refuse, or nil.
	Why *Refusal `json:"-"`
}

// Wholes finds where a record could go inside, by name.
type Wholes func(ctx context.Context, tx Tx, id, search string) ([]WholeOption, error)

// Offer is a button beside the text of [Tx.Say]: a change that often follows the one that worked, and that
// nobody makes without asking. It runs an action of a record of the same kind.
type Offer struct {
	// Label is the key of its text, with LabelValues.
	Label       string
	LabelValues map[string]any
	ID          string
	// Action is empty for a button that only opens the record.
	Action string
	Values Values
	// Moves shows new dates before the person accepts them, for the action [DatesMove].
	Moves *Moves
}
