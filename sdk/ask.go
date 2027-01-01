package sdk

import "context"

// Ask is a change to a record that needs answers first, such as the date on which a contract ends (EM-105). The Core shows
// its fields in a drawer and, while somebody writes, what the answers would do. The same rules apply twice: Look says why an
// answer is not possible yet, and Run refuses it.
//
// Its texts are ask_<name>, for the title, ask_<name>_run, for the button, and ask_<name>_done, unless the module chooses
// another with [Tx.Say].
type Ask struct {
	// Name is lowercase, such as adjust.
	Name string
	// Permission is what a person needs besides reading.
	Permission string
	// Danger says that it ends something. The button then has the color of a deletion.
	Danger bool
	// Form returns what to say and to ask. It answers [ErrNotFound] while the record does not allow the change. An Ask
	// without fields only confirms.
	Form func(ctx context.Context, tx Tx, id string) (*AskForm, error)
	// Look returns what the answers would do, or is nil. It writes nothing. The Core checked the values against the fields of
	// Form, and the wrong ones are not there.
	Look func(ctx context.Context, tx Tx, id string, values Values) (*Outlook, error)
	// Run makes the change and returns the record to open next, or nil for the same one. It is nil for a question whose
	// answer is all that somebody wants: see [PanelAsk].
	Run func(ctx context.Context, tx Tx, id string, values Values) (*Goes, error)
}

// AskForm is what an [Ask] shows. About are the lines above the fields.
type AskForm struct {
	About  []Notice `json:"about,omitempty"`
	Fields []Field  `json:"fields"`
}

// Goes is a record of the module. Kind is empty for that of the [Ask]. Without an ID it is the form of a new one, with With in
// [Target.With], as in [Turn].
type Goes struct {
	Kind, ID, Tab string
	With          map[string]string
}

// Outlook is what some answers would do, before anybody saves them.
type Outlook struct {
	// Shifts are what changes.
	Shifts []Shift `json:"shifts,omitempty"`
	// Empty is the key of the text for an Outlook without Shifts.
	Empty string `json:"empty,omitempty"`
	Notes []Note `json:"notes,omitempty"`
	// Confirm is the key of a box to check before the change, which arrives in Run as [Confirmed].
	Confirm string `json:"confirm,omitempty"`
	// Blocked says that the answers are not enough yet, or not possible.
	Blocked bool `json:"blocked,omitzero"`
}

// Confirmed is the value of the box of [Outlook.Confirm]: 1 or empty.
const Confirmed = "confirmed"

// Shift is something that has one value now and another after a change. Without From it is only a value. Label is the key of
// its name, and Text a name that is data. With both, Label says which part of Text changes.
type Shift struct {
	Label string `json:"label,omitempty"`
	Text  string `json:"text,omitempty"`
	// About is a line below the name, in the language of the person.
	About string `json:"about,omitempty"`
	From  *Cell  `json:"from,omitempty"`
	To    *Cell  `json:"to,omitempty"`
	// Strong is for the one that sums up the others.
	Strong bool `json:"strong,omitzero"`
}

// Note is a line that somebody should read, with a [Tone] when it warns.
type Note struct {
	Notice
	Tone Tone `json:"tone,omitempty"`
}

// Turn is something that a person may start on the page of a record: an [Ask], or the page of another record. Label and About
// are keys of texts.
type Turn struct {
	Ask   string `json:"ask,omitempty"`
	Label string `json:"label"`
	About string `json:"about,omitempty"`
	// Kind is that of the other record. With an ID the turn opens it, and without one it opens the form of a new one, with
	// With in [Target.With]: the kind has to name each of its keys in [Resource.Refills]. With an Ask too, the question is one
	// of that record, and the person stays on this page: With are then the first
	// answers, and one that they should not see goes in a [FieldHidden].
	Kind string            `json:"-"`
	ID   string            `json:"-"`
	Tab  string            `json:"-"`
	With map[string]string `json:"with,omitempty"`
	// Now makes the change at once, for one that the person takes back as easily.
	Now bool `json:"now,omitzero"`
	// Href and Other are filled in by the Core.
	Href  string     `json:"href,omitempty"`
	Other *TurnOther `json:"other,omitempty"`
}

// TurnOther is what a screen has to know of the [Ask] of another record.
type TurnOther struct {
	Address string `json:"address"`
	Texts   string `json:"texts"`
	Danger  bool   `json:"danger,omitzero"`
	Looks   bool   `json:"looks,omitzero"`
}

// Banner is something about a record that waits for a decision, above its tabs.
type Banner struct {
	Note
	Turns []Turn `json:"turns,omitempty"`
}
