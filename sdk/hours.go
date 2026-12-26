package sdk

import (
	"context"
	"fmt"
)

// Timed lets the team spend hours on a kind of record, such as a task. The Core keeps the timers, the hours,
// and what an hour is worth, and draws all of it: the module only says where its records are, and never
// learns who worked on them or for how much.
//
// A record charges at its own rate, or at that of its Group, or at that of who worked. A part always follows
// its whole.
type Timed struct {
	// Group is the kind of record of the module that these belong to, such as project, or empty. Its page
	// shows their hours in the tab GroupTab.
	Group, GroupTab string
	// Find describes those of the records that the person sees.
	Find func(ctx context.Context, tx Tx, ids []string) (map[string]TimedRecord, error)
	// Search returns the records on which the person may spend hours and that have the text, or all of them when
	// it is empty. Those that the person works on come first.
	Search func(ctx context.Context, tx Tx, text string, limit int) ([]string, error)
	// Within describes a group that the person sees, or answers ErrNotFound. It goes with Group.
	Within func(ctx context.Context, tx Tx, group string) (*TimedGroup, error)
	// Open returns the work that is not finished in the whole agency. The Core calls it as the system, and asks
	// Find what each person may know of it.
	Open func(ctx context.Context, tx Tx) ([]OpenWork, error)
	// Log writes in the history of a record that the person changed the hours of someone else. The action is
	// hours_added, hours_changed, or hours_removed, and details have the ID of the "person", the "day", and the
	// time as "from" and "to".
	Log func(ctx context.Context, tx Tx, id, action string, details map[string]string) error
}

// TimedRecord is a record as the hours need it.
type TimedRecord struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Place names its client and its group, as far as the person may know them.
	Place string `json:"place,omitempty"`
	// Whole is the record that this one is a part of, or empty. Parts are those inside this one.
	Whole      string   `json:"whole,omitempty"`
	WholeTitle string   `json:"wholeTitle,omitempty"`
	Parts      []string `json:"-"`
	// GroupID and ClientID are there even if the person does not see them. Without a client nobody pays, and
	// the hours are never charged.
	GroupID  string `json:"-"`
	ClientID string `json:"-"`
	// GroupTitle and ClientTitle are empty in that case.
	GroupTitle  string `json:"-"`
	ClientTitle string `json:"-"`
	// Planned is the estimate in minutes: of a whole, that of its parts.
	Planned int64 `json:"-"`
	// Can reports that the person may spend hours on it.
	Can bool `json:"-"`
}

// TimeMark is the time of a record in a list, in minutes. Can reports that the person may spend hours on it.
type TimeMark struct {
	Spent   int64 `json:"spent"`
	Planned int64 `json:"planned"`
	Can     bool  `json:"can"`
}

// Clock writes minutes as people do, such as 1h30.
func Clock(minutes int64) string { return fmt.Sprintf("%dh%02d", minutes/60, minutes%60) }

// TimedGroup is a record that holds others, such as a project. Records are those that the person sees, and
// Planned the estimate in minutes of the group itself.
type TimedGroup struct {
	Planned  int64
	ClientID string
	Records  []string
}

// OpenWork is a record that is not finished and that has no parts.
type OpenWork struct {
	ID string
	// Planned is the estimate in minutes, or 0. Start and Due are civil dates, or empty.
	Planned    int64
	People     []string
	Start, Due string
}

// The actions of [Timed.Log].
const (
	HoursAdded   = "hours_added"
	HoursChanged = "hours_changed"
	HoursRemoved = "hours_removed"
)
