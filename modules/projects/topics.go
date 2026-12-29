package projects

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// topics are the events that projects and tasks publish. Those of a change come from the history, which every
// change already goes through, so that nobody has to remember them.
func topics() []sdk.Topic {
	return []sdk.Topic{
		{Name: sdk.TopicCreated, Version: 1},
		// fields has the names of all that changed, and moved the values of those that are not a text.
		{Name: sdk.TopicChanged, Version: 1, Details: []string{"fields", "moved"}},
		{Name: sdk.TopicFinished, Version: 1},
		{Name: sdk.TopicReopened, Version: 1},
		{Name: sdk.TopicCancelled, Version: 1},
		{Name: sdk.TopicDeleted, Version: 1},
	}
}

// movable are the fields whose values an event has: dates, numbers, IDs, and statuses. What somebody wrote stays in
// the record.
var movable = []string{"task_status", "status", "priority", "start", "due", "hours", "people", "followers", "team", "lead", "client", "relation"}

// publish tells the automations what changed in one record, or in many of them.
func (c changes) publish(ctx context.Context, tx sdk.Tx, of owner, ids ...string) error {
	if len(c) == 0 {
		return nil
	}
	kindOf := kind
	if of.column == ofTask("").column {
		kindOf = taskKind
	}
	if len(ids) == 0 {
		ids = []string{of.id}
	}
	fields, moved, topic := []string{}, map[string]sdk.Moved{}, ""
	for _, one := range c {
		fields = append(fields, one.field)
		if slices.Contains(movable, one.field) && one.from != one.to {
			moved[one.field] = sdk.Moved{From: one.from, To: one.to}
		}
		if one.field == "task_status" || one.field == "status" {
			switch {
			case one.to == done:
				topic = sdk.TopicFinished
			case one.to == cancelled:
				topic = sdk.TopicCancelled
			case one.from == done || one.from == cancelled:
				topic = sdk.TopicReopened
			}
		}
	}
	all := []sdk.Happening{}
	for _, id := range ids {
		all = append(all, sdk.Happening{Kind: kindOf, ID: id, Topic: sdk.TopicChanged, Details: map[string]any{"fields": fields, "moved": moved}})
		if topic != "" {
			all = append(all, sdk.Happening{Kind: kindOf, ID: id, Topic: topic})
		}
	}

	return tx.Publish(ctx, all...)
}

// publishAll tells the same of many records.
func publishAll(ctx context.Context, tx sdk.Tx, kindOf, topic string, ids ...string) error {
	all := make([]sdk.Happening, len(ids))
	for i, id := range ids {
		all[i] = sdk.Happening{Kind: kindOf, ID: id, Topic: topic}
	}

	return tx.Publish(ctx, all...)
}
