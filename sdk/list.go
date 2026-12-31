package sdk

import "context"

// ListEditor lets the agency choose the names that a field of a kind of record offers, such as the channels of
// tasks, in a section that the module gets in the settings.
type ListEditor struct {
	// Name is that of the section in the address and in the texts, such as channels.
	Name       string
	Icon       Icon
	Permission string
	// Max is how many names an agency may have.
	Max int
	// Optional lets the list be empty, which is how an agency does not use it.
	Optional bool
	// Items has them in order, each one with how many records use it, also those that the person does not see.
	Items func(ctx context.Context, tx Tx) ([]ListItem, error)
	Save  func(ctx context.Context, tx Tx, change ListChange) error
	// Groups split the names into parts with a meaning of their own, such as fixed and variable expenses, in the order of the
	// screen, or there are none. Each one has a Value, a Label, and in Hint the key of what it is for. A name that exists never
	// changes of group, because the records that have it would mean something else.
	Groups []Option
	// Switches are rules that go with the names, on the same page, or nil. Each one has the texts <name> and <name>_about.
	Switches func(ctx context.Context, tx Tx) ([]Switch, error)
}

// Switch is a rule that the agency turns on and off. Name is the end of the key of its text, in the kind of record.
type Switch struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
}

// ListItem is a name of a [ListEditor].
type ListItem struct {
	Value string `json:"value"`
	Name  string `json:"name"`
	// Off keeps it in the records that have it, and no longer offers it.
	Off bool `json:"off"`
	// Used is how many records have it, or -1 when the module does not know: the page then says nothing about it.
	Used int `json:"used"`
	// Group is the Value of one of [ListEditor.Groups], or empty without them.
	Group string `json:"group,omitempty"`
	// Icon goes before the name, and may be empty. Nobody chooses it: [ListEditor.Items] says it.
	Icon Icon `json:"icon,omitempty"`
}

// Same reports that a person sees the same in both, whatever the records that use them.
func (i ListItem) Same(other ListItem) bool {
	return i.Value == other.Value && i.Name == other.Name && i.Off == other.Off
}

// ListChange is what a person saved in a [ListEditor].
type ListChange struct {
	// Seen are those that the person started from.
	Seen []ListItem
	// Items are the new ones, in order. One that did not exist has a Value that is not in Seen.
	Items []ListItem
	// Switches are those of the page, as the person left them.
	Switches []Switch
}
