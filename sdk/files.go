package sdk

import "context"

// Files lets the team keep files and links with the records of a kind (EM-86). The Core receives them, checks them for
// viruses, and shows them only to who sees the record. It asks the module, as the person, and compares every answer
// with [Briefs], so it needs those too.
type Files struct {
	// Tab is the tab of [Record] that has the files, or empty for one without tabs. The Core writes its count.
	Tab string
	// Sees reports whether the person may know of these files at all, for a kind whose files say more than its records do,
	// such as contracts with their prices. Without it, whoever sees the record sees its files.
	Sees func(tx Tx) bool
	// Keeps returns those of these records whose files the person may add, rename, and delete. The others they only read.
	Keeps func(ctx context.Context, tx Tx, ids []string) ([]string, error)
	// Inside returns the records of another kind of the module whose files also appear with those of this one, such as
	// the tasks of a project, or is nil.
	Inside func(ctx context.Context, tx Tx, id string) (kind string, ids []string, err error)
	// OfClient returns the records of a client whose files appear on its page, or is nil. The Core has checked that the
	// person sees that client.
	OfClient func(ctx context.Context, tx Tx, client string) ([]string, error)
	// Clients returns the client of each of these records that has one, so that the settings say who uses the most space.
	// It goes with OfClient.
	Clients func(ctx context.Context, tx Tx, ids []string) (map[string]string, error)
}
