package sdk

import (
	"context"
	"fmt"
	"strings"
)

// Topic is an event that a kind of record publishes, for the automations of the agency and for what listens to
// them from outside. Its name in core.outbox_events is <module>.<kind>.<name>.v<version>, such as
// projects.task.finished.v1. A topic never loses a detail, and none changes its meaning: that takes the next
// version, beside the one that exists.
type Topic struct {
	Name    string
	Version int
	// Details are the names of what each [Happening] says besides its record.
	Details []string
}

// The topics that every kind of record names in the same way.
const (
	TopicCreated  = "created"
	TopicChanged  = "changed"
	TopicFinished = "finished"
	TopicReopened = "reopened"
	// TopicCancelled says that nobody will finish it.
	TopicCancelled = "cancelled"
	TopicDeleted   = "deleted"
)

// Happening is something that happened: see [Tx.Publish]. It holds IDs, dates, and values of a list, and never a name
// or a text that somebody wrote, because it may live longer than the record.
type Happening struct {
	Kind string // Of the record: [Resource.Kind].
	ID   string
	// Topic is the name of one of [Resource.Topics]. It is of its latest version.
	Topic   string
	Details map[string]any
}

// Moved is the value of a field before and after, in the details of a [TopicChanged].
type Moved struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ActionRef names an action that an automation may take, with its version: a [Bulk] with a Version.
type ActionRef struct {
	Key     string `json:"key"` // Of the kind of record, such as projects.task.
	Name    string `json:"name"`
	Version int    `json:"version"`
}

func (a ActionRef) String() string { return fmt.Sprintf("%s.%s.v%d", a.Key, a.Name, a.Version) }

// Rule is an automation that comes ready: at an hour of each day with work, it finds the records that need
// someone and tells the people that the agency chose. The module only finds them. The Core asks it at the right
// time, leaves out who does not see the record, never tells the same person the same thing twice, tries again
// after a failure, and has the screen. It needs [Resource.Briefs].
//
// Its texts are rule_<name>, rule_<name>_about, rule_<name>_none, and rule_<name>_told, which receives {count}
// and {days}; with Days also rule_<name>_days, and _days_option with {days}; for each of Checks,
// rule_<name>_<check> and _<check>_told; and for each role, rule_to_<role> and rule_to_<role>_told, which goes in
// the middle of a sentence. A rule that does not repeat has rule_<name>_once, and _when, with {days}.
// A role with Morning has rule_<name>_<role>_twice.
type Rule struct {
	Name string
	// On starts it turned on, for something that costs money when nobody sees it. Every other rule starts off.
	On bool
	// Days counts days with work, or is nil.
	Days *RuleDays
	// Repeats lets the agency choose whether the rule tells again about the same record.
	Repeats bool
	// Once starts a rule that Repeats without repeating it.
	Once bool
	// Checks are what the rule may look for, all of them at first. The agency keeps at least one.
	Checks []string
	Roles  []RuleRole
	// Find returns the records of the whole agency that need someone. Nothing that it returns goes to a screen
	// without asking [Briefs] as the person.
	Find func(ctx context.Context, tx Tx, q RuleQuery) ([]RuleMatch, error)
}

// RuleDays is how far a [Rule] looks.
type RuleDays struct {
	Choices []int
	Start   int
	// Back looks at the past, such as at what somebody created so many days ago.
	Back bool
	// Calendar counts every day, for what a date of a contract or of a law says.
	Calendar bool
}

// RuleOwners is the name of the [RuleRole] with the owners of the agency, whom the Core finds.
const RuleOwners = "owners"

// RuleRole is whom a record has for a [Rule], such as who does a task.
type RuleRole struct {
	Name string
	// Start chooses it from the beginning.
	Start bool
	// Hint is the key of a text about it, or empty.
	Hint string
	// Morning reports that the summary of the morning already tells it to them, so that the screen warns.
	Morning bool
}

// RuleQuery is what a [Rule] looks for.
type RuleQuery struct {
	Today string
	// Day is so many days after Today, or before it with [RuleDays.Back].
	Day    string
	Checks []string
}

// RuleMatch is a record that needs someone.
type RuleMatch struct {
	ID string
	// Due is the civil date to show, or empty.
	Due string
	// Mark is what makes the rule tell again, such as another due date.
	Mark string
	// Checks are those that it matches.
	Checks []string
	// To has the memberships of each role.
	To map[string][]string
}

// TextNames lists the texts of a rule, without the start of the key.
func (r Rule) TextNames() []string {
	start := "rule_" + r.Name
	names := []string{start, start + "_about", start + "_none", start + "_told"}
	if !r.Repeats {
		names = append(names, start+"_once", start+"_when")
	}
	if r.Days != nil {
		names = append(names, start+"_days", start+"_days_option")
	}
	for _, check := range r.Checks {
		names = append(names, start+"_"+check, start+"_"+check+"_told")
	}
	for _, role := range r.Roles {
		names = append(names, "rule_to_"+role.Name, "rule_to_"+role.Name+"_told")
		if role.Morning {
			names = append(names, start+"_"+role.Name+"_twice")
		}
	}

	return names
}

// EventName is how core.outbox_events names a topic of a kind of record, such as projects.task.
func (t Topic) EventName(key string) string {
	return strings.Join([]string{key, t.Name, fmt.Sprintf("v%d", t.Version)}, ".")
}
