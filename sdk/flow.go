package sdk

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// The parts of a record may follow a workflow: each one is a step, and waits until the one before it is done. The
// module keeps the order, and the Core shows whose turn it is.

// Limits of a [Flow].
const (
	MaxFlowSteps = 50
	MaxFlowDays  = 365
	maxStepName  = 160
	// MaxStepWhy is the longest reason to send a step back.
	MaxStepWhy = 500
)

// Flow is the value of a [FieldFlow].
type Flow struct {
	// From is the ID of the [FlowOption] that it follows, or empty for a workflow of its own.
	From string `json:"from,omitempty"`
	// Dated gives each step its own dates. With From, it is that of the option.
	Dated bool `json:"dated"`
	// Steps are empty while they are exactly those of From.
	Steps []FlowStep `json:"steps"`
}

// FlowStep is a step of a workflow.
type FlowStep struct {
	Title string `json:"title"`
	// Person is one of the options of the field, or empty for nobody yet.
	Person  string `json:"person"`
	Minutes int64  `json:"minutes"`
	// Days are working days: Saturdays and Sundays do not count.
	Days int `json:"days"`
	// Who, Start, and Due are what the step would have in a new record. The Core never sends them back.
	Who   string `json:"who,omitempty"`
	Start string `json:"start,omitempty"`
	Due   string `json:"due,omitempty"`
}

// FlowOption is a workflow that a record may follow.
type FlowOption struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Dated bool       `json:"dated"`
	Steps []FlowStep `json:"steps"`
	// Ends is the last due date when it is after that of the record, which then changes too.
	Ends string `json:"ends,omitempty"`
}

// ErrFlow refuses a workflow that the screen of the Core could not have sent, and ErrFlowSteps one without two
// steps with a name.
var (
	ErrFlow      = &FieldError{Field: "flow", Key: "core.flow.wrong"}
	ErrFlowSteps = &FieldError{Field: "flow", Key: "core.flow.few"}
)

// Flow returns the value of a FieldFlow. The Core checks the people and From.
func (v Values) Flow(name string) (f Flow, err error) {
	value := v.Get(name)
	if value == "" {
		return f, nil
	}
	if json.Unmarshal([]byte(value), &f) != nil || len(f.Steps) > MaxFlowSteps {
		return Flow{}, ErrFlow
	}
	if f.From == "" && len(f.Steps) < 2 {
		return Flow{}, ErrFlowSteps
	}
	for i := range f.Steps {
		s := &f.Steps[i]
		s.Title, s.Who, s.Start, s.Due = strings.TrimSpace(s.Title), "", "", ""
		if s.Title == "" {
			return Flow{}, ErrFlowSteps
		}
		if utf8.RuneCountInString(s.Title) > maxStepName || s.Minutes < 0 || s.Minutes > 100000*60 || s.Days < 0 || s.Days > MaxFlowDays {
			return Flow{}, ErrFlow
		}
		s.Days = max(1, s.Days)
	}

	return f, nil
}

// EncodeFlow makes the value of a FieldFlow.
func EncodeFlow(f Flow) string {
	value, _ := json.Marshal(f) // Texts and numbers always become JSON.

	return string(value)
}

// Waits is why a step cannot start: the open one before it, and who does it. Whoever does the step learns both,
// even without seeing the other.
type Waits struct {
	Title  string   `json:"title"`
	People []string `json:"people"`
}

// Return is who sent a step back, and what has to change.
type Return struct {
	Person string `json:"person"`
	Why    string `json:"why"`
}

// Step is what a step says of its place in the workflow.
type Step struct {
	Waits *Waits `json:"waits,omitempty"`
	// Freed reports that someone let it start although Waits is still open.
	Freed bool    `json:"freed,omitzero"`
	Back  *Return `json:"back,omitempty"`
	// Dated reports that whoever sends it back also says until when.
	Dated bool `json:"dated,omitzero"`
	// Before are the steps that it may go back to, by ID, for whoever may do that now.
	Before []Option `json:"before,omitempty"`
	// Frees lets the person use the action [StepFree].
	Frees bool `json:"frees,omitzero"`
}

// PartsFlow is the workflow of the parts of a record.
type PartsFlow struct {
	Name  string `json:"name"`
	Dated bool   `json:"dated"`
	// Moves waits for whoever may move the next steps, or is nil.
	Moves *Moves `json:"moves,omitempty"`
}

// Moves are the new dates of the steps after one that ends later. Nothing changes until the person says so, with
// the action [DatesMove], or [DatesKeep] to leave them.
type Moves struct {
	// Step ended, or ends, on Day.
	Step string     `json:"step"`
	Day  string     `json:"day"`
	Done bool       `json:"done"`
	List []DateMove `json:"list"`
	// Due is that of the whole record, and Ends the new one, when it has to change too.
	Due  string `json:"due,omitempty"`
	Ends string `json:"ends,omitempty"`
	// Seen is what the browser sends back in the value "seen" of both actions, so that nobody decides about dates
	// that changed after they saw them. It only has to be another text for other dates.
	Seen string `json:"seen"`
}

// DateMove is a step that would have another due date.
type DateMove struct {
	Title string `json:"title"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// The names of the actions about workflows.
const (
	// FlowUse makes the parts of a record from the workflow of the value "flow".
	FlowUse = "flow_use"
	// DatesMove accepts the [Moves] of a record, and DatesKeep refuses them.
	DatesMove = "dates_move"
	DatesKeep = "dates_keep"
	// StepFree lets a step start before its turn. StepBack sends the work back to the step of the value "to",
	// with the value "why", and "due" when the steps have dates.
	StepFree = "step_free"
	StepBack = "step_back"
)
