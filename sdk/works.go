package sdk

import "context"

// Works lets another module start records of this kind as the work that an agency sold, and follow them (EM-106): a contract
// has the services, and a project delivers them. Neither module reads a table of the other one. See [Tx.Works].
type Works struct {
	// Templates are those that a service of the catalog may bring, by name. It is nil for a kind that no service brings, such as
	// a single task.
	Templates func(ctx context.Context, tx Tx) ([]Option, error)
	// Place creates a record with the work of some services, and returns its ID. It is nil for who may not.
	Place func(ctx context.Context, tx Tx, order Order) (string, error)
	// OfClient are the records of a client that the person sees, the last ones first.
	OfClient func(ctx context.Context, tx Tx, client string) ([]Option, error)
	// States says how some records are, only of those that the person sees.
	States func(ctx context.Context, tx Tx, ids []string) (map[string]WorkState, error)
	// Exist returns which records nobody deleted, also those that the person does not see: say that there is one, and
	// nothing more. The Core runs it in the whole agency.
	Exist func(ctx context.Context, tx Tx, ids []string) ([]string, error)
}

// Order asks for a record with the work of some services. It never has an amount, because whoever does the work may not know
// what it costs. Dates are civil dates, and Due may be empty.
type Order struct {
	Name, ClientID, LeadID, Start, Due string
	Parts                              []OrderPart
}

// OrderPart is a service of an [Order]. ID is the one that it has where somebody sold it, and Template the ID of the one with
// its tasks. Without a template, or with one that is gone, it becomes one task with its name.
type OrderPart struct{ ID, Name, Template string }

// WorkState is how a record of a [Works] is. Open are its open tasks, by the ID of the service, and OpenAll all of them. A record
// that is itself a task counts as one. Due is a civil date, or empty.
type WorkState struct {
	Title, Href string
	Status      Cell
	Lead        Person
	People      []string
	Due         string
	Done, Total int64
	Open        map[string]int
	OpenAll     int
}

// Telling puts something of these records on the page of another one, whose key is Of, such as projects.project. Whoever sees
// that page reads it, also without the permission to read these records, so it never has an amount.
type Telling struct {
	Of string
	// Read returns the panels for a record that the person sees, or none.
	Read func(ctx context.Context, tx Tx, id string) ([]Panel, error)
}
