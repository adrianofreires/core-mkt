package sdk

import (
	"context"
	"slices"
)

// Bulk is a change to many records at once. The Core runs Each for one record after the other, each one
// with the same policies and the same checks as a change to it alone: a record that refuses stays as it
// is, and the others change. The person sees which ones stay, and why, before and after.
type Bulk struct {
	Name string
	// Version lets an automation take this action, or is 0. A change to the names or the meaning of its Fields
	// takes the next version.
	Version int
	// Label, Title, Help, and Button are keys of texts: of the button in the list, and of its dialog. Button
	// receives {records}, such as "5 tasks", and [DefaultButton] takes its place when it is empty.
	Label, Title, Help, Button string
	Icon                       Icon
	// Permission is what a person needs besides reading. It may be empty.
	Permission string
	// Danger is for what nobody can undo: the person writes how many records it takes.
	Danger bool
	// Outward sends something to the client, so the action is not there while the server keeps its pages for them closed.
	Outward bool
	// Only offers the action while some of the chosen records have this [Row.State], or it is empty.
	Only string
	// Fields are what the person fills in for these records, or nil.
	Fields func(ctx context.Context, tx Tx, ids []string) ([]Field, error)
	// Each changes one record and returns its name, even when it refuses. A [Refusal] or a [FieldError] is
	// the reason, and [ErrUnchanged] says that there was nothing to change. A record that the person does
	// not see has no name: ErrNotFound.
	Each func(ctx context.Context, tx Tx, id string, values Values) (title string, err error)
	// First returns those of the records that change before the others, or is nil: a part goes before its
	// whole, which would take it along.
	First func(ctx context.Context, tx Tx, ids []string) ([]string, error)
	// Warn returns what the person should know before they change these records, or an empty Notice. It may
	// be nil.
	Warn func(ctx context.Context, tx Tx, ids []string, values Values) (Notice, error)
	// Look shows what these records would have after the change, before the person decides, or is nil. ids has only those that
	// change, still as they are. The dialog shows the Shifts and the Notes.
	Look func(ctx context.Context, tx Tx, ids []string, values Values) (*Outlook, error)
	// Done says what happened, and also receives {records} and {count}. It may be nil.
	Done func(ctx context.Context, tx Tx, values Values) (Notice, error)
}

// DefaultButton is the text of a [Bulk] without a Button.
const DefaultButton = "core.bulk.change"

// Notice is the key of a text and its values.
type Notice struct {
	Key    string         `json:"key"`
	Values map[string]any `json:"values,omitempty"`
}

// Refusal is why a record stays out of a [Bulk]. Its text is about the record, such as "It has no due
// date".
type Refusal Notice

func (r *Refusal) Error() string { return "sdk: refused: " + r.Key }

// ErrUnchanged is the refusal of a record that is already as the person wants it.
var ErrUnchanged = &Refusal{Key: "core.bulk.unchanged"}

// Left is a record that stays out, and why.
type Left struct {
	ID    string
	Title string
	Why   *Refusal
}

// ClientWork is what a module has open for the clients of the agency, such as projects. A client with
// open work cannot be archived, and the list of clients shows how much each one has.
type ClientWork struct {
	// Permission shows the numbers.
	Permission string
	// Keys of texts: the name of the filter and of the column, the two choices of the filter, and why a
	// client cannot be archived.
	Label, Column, With, Without, Refusal string
	// Count returns how much each client has. Clients without any may be missing.
	Count func(ctx context.Context, tx Tx) (map[string]int, error)
}

// ClientWorker is implemented by a module that works for clients.
type ClientWorker interface {
	ClientWork() ClientWork
}

// TagFields are the fields of a [Bulk] that adds tags to records of a kind, or takes them away. It takes
// away only those that some of the records have, so ids may have only records that the person sees.
func TagFields(ctx context.Context, tx Tx, kind string, ids []string) ([]Field, error) {
	all, err := tx.Tags(ctx)
	if err != nil {
		return nil, err
	}
	used, err := tx.TagsOf(ctx, kind, ids...)
	if err != nil {
		return nil, err
	}
	has := map[string]bool{}
	for _, tags := range used {
		for _, tag := range tags {
			has[tag.ID] = true
		}
	}
	choices, some := []Option{}, []Option{}
	for _, tag := range all {
		option := TagOption(tag)
		option.Value = tag.Name
		choices = append(choices, option)
		if has[tag.ID] {
			some = append(some, option)
		}
	}

	return []Field{
		{Name: "mode", Kind: FieldSelect, Label: "core.bulk.mode", Required: true, Value: []string{"add"}, Options: []Option{
			{Value: "add", Label: "core.bulk.tags_add"}, {Value: "remove", Label: "core.bulk.tags_remove"},
		}},
		{Name: "added", Kind: FieldChoices, Label: "core.bulk.tags", Required: true, Options: choices, When: "mode", Is: []string{"add"}},
		{Name: "removed", Kind: FieldChoices, Label: "core.bulk.tags", Required: true, Options: some, When: "mode", Is: []string{"remove"}},
	}, nil
}

// MaxTags is how many tags a record has, and MaxTagName the longest name of one, in characters.
const (
	MaxTags    = 10
	MaxTagName = 30
)

// ChangedTags returns the names of the tags of a record after the values of [TagFields], for the caller to
// save.
func ChangedTags(ctx context.Context, tx Tx, kind, id string, values Values) ([]string, error) {
	found, err := tx.TagsOf(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	names, changed := []string{}, false
	for _, tag := range found[id] {
		if slices.Contains(values["removed"], tag.Name) {
			changed = true
		} else {
			names = append(names, tag.Name)
		}
	}
	for _, name := range values["added"] {
		if !slices.Contains(names, name) {
			names, changed = append(names, name), true
		}
	}
	switch {
	case !changed:
		return nil, ErrUnchanged
	case len(names) > MaxTags && len(values["added"]) > 0:
		return nil, &Refusal{Key: "core.bulk.too_many_tags", Values: map[string]any{"max": MaxTags}}
	}

	return names, nil
}
