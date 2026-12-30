package modules

import (
	"context"
	"database/sql"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// These functions work inside a transaction that the Core already has, for what it does while nobody asks,
// such as a notice. The transaction already has the policies of who (rls.AsPerson).

// Find returns the kind of record that a key such as projects.task names, or nil.
func (r *Registry) Find(key string) *Resource { return r.byKey(key) }

// Briefs names the records that the person sees, by ID. Those of a module that the agency turned off, or that
// the person does not read, are not there.
func (r *Registry) Briefs(ctx context.Context, tx *sql.Tx, who Who, key string, ids []string) (map[string]sdk.Brief, error) {
	res := r.byKey(key)
	if res == nil || res.Briefs == nil || !res.Allows(who.Principal) || len(ids) == 0 {
		return nil, nil
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))

	return res.Briefs(ctx, r.inside(tx, who, res.Module), ids)
}

// Crowd says who takes part in a record that the person sees, for its comments.
func (r *Registry) Crowd(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string) (sdk.Crowd, error) {
	return res.Talk.Crowd(ctx, r.inside(tx, who, res.Module), id)
}

// KeepsFiles returns those of these records whose files the person may change.
func (r *Registry) KeepsFiles(ctx context.Context, tx *sql.Tx, who Who, res *Resource, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	return res.Files.Keeps(ctx, r.inside(tx, who, res.Module), ids)
}

// SeesFiles reports whether the person may know of the files of a kind of record: see [sdk.Files.Sees].
func (r *Registry) SeesFiles(tx *sql.Tx, who Who, res *Resource) bool {
	return res.Files.Sees == nil || res.Files.Sees(r.inside(tx, who, res.Module))
}

// FilesInside returns the records whose files appear with those of a record, by the key of their kind. Whoever asks
// checks with [Registry.Briefs] which of them the person sees.
func (r *Registry) FilesInside(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string) (map[string][]string, error) {
	found := map[string][]string{}
	if res.Files.Inside != nil {
		kind, ids, err := res.Files.Inside(ctx, r.inside(tx, who, res.Module), id)
		if err != nil {
			return nil, err
		}
		if inner := r.Sibling(res, kind); inner != nil && inner.Files != nil && r.SeesFiles(tx, who, inner) {
			found[inner.ListKey()] = ids
		}
	}
	if res.Module != CoreID || res.Kind != "client" {
		return found, nil
	}
	for _, other := range r.resources {
		if other.Files == nil || other.Files.OfClient == nil || !other.Allows(who.Principal) || !r.SeesFiles(tx, who, other) {
			continue
		}
		ids, err := other.Files.OfClient(ctx, r.inside(tx, who, other.Module), id)
		if err != nil {
			return nil, err
		}
		found[other.ListKey()] = ids
	}

	return found, nil
}

// FileClients returns the client of each of these records that has one.
func (r *Registry) FileClients(ctx context.Context, tx *sql.Tx, who Who, res *Resource, ids []string) (map[string]string, error) {
	if res.Files == nil || res.Files.Clients == nil {
		return nil, nil
	}

	return res.Files.Clients(ctx, r.inside(tx, who, res.Module), ids)
}

// DayWork is what waits for a person in one kind of record.
type DayWork struct {
	Key string
	sdk.DayWork
}

// Day returns what waits for the person.
func (r *Registry) Day(ctx context.Context, tx *sql.Tx, who Who, q sdk.DayQuery) (works []DayWork, err error) {
	for _, res := range r.resources {
		if res.Day == nil || !res.Allows(who.Principal) {
			continue
		}
		work, err := res.Day(ctx, r.inside(tx, who, res.Module), q)
		if err != nil {
			return nil, err
		}
		works = append(works, DayWork{res.ListKey(), work})
	}

	return works, nil
}

// Chore is one of a module.
type Chore struct {
	Module string
	sdk.Chore
}

// Chores returns what is due in the modules that the agency uses. tx is of the system.
func (r *Registry) Chores(ctx context.Context, tx *sql.Tx, who Who, today string) (chores []Chore, err error) {
	enabled, err := r.enabled(ctx, tx, who.Principal.TenantID)
	if err != nil {
		return nil, err
	}
	for _, m := range r.modules {
		runner, ok := m.Module.(sdk.ChoreRunner)
		if !ok || !slices.Contains(enabled, m.manifest.ID) {
			continue
		}
		found, err := runner.Chores(ctx, r.inside(tx, who, m.manifest.ID), today)
		if err != nil {
			return nil, err
		}
		for _, chore := range found {
			chores = append(chores, Chore{m.manifest.ID, chore})
		}
	}

	return chores, nil
}

// RunChore does one chore in the name of who, and leaves its events. tx is of the system.
func (r *Registry) RunChore(ctx context.Context, tx *sql.Tx, who Who, today string, chore Chore) error {
	m, ok := r.find(chore.Module)
	if !ok {
		return sdk.ErrNotFound
	}
	run := r.inside(tx, who, chore.Module)
	run.chore = true
	if err := m.Module.(sdk.ChoreRunner).RunChore(ctx, run, today, chore.ID); err != nil {
		return err
	}

	return run.leave(ctx)
}

func (r *Registry) inside(tx *sql.Tx, who Who, module string) *request {
	return &request{tx: tx, reg: r, module: module, who: who, told: &[]Event{}, Outcome: &Outcome{}}
}
