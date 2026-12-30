package modules

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// MaxBulk is how many records one change takes.
	MaxBulk = 500
	// ExportMany names the export among the changes to many records.
	ExportMany = "export"
)

// BulkResult is what a change to many records did, or would do.
type BulkResult struct {
	// Fields are those that the person fills in. With Invalid values there is nothing else.
	Fields  []sdk.Field
	Invalid []Invalid
	Count   int
	Left    []sdk.Left
	// Notice is a warning before the change, and says what happened after it.
	Notice sdk.Notice
	// Seen is what would change, before it does.
	Seen *sdk.Outlook
}

var errOnlyChecking = errors.New("modules: the change was only a check")

// Bulk runs a change on many records as the person. Each record is on its own: one that refuses stays as
// it is, and the others change. With check it does all of it and then takes everything back, so that the
// person knows exactly which records would stay out. Without values, a check only returns the fields. confirmed is
// how many records the person agreed to, for a change that nobody can undo.
func (r *Registry) Bulk(ctx context.Context, db *sql.DB, who Who, res *Resource, name string, ids []string, values sdk.Values, check bool, confirmed int) (result BulkResult, err error) {
	res = r.Current(res)
	at := slices.IndexFunc(res.Bulk, func(action sdk.Bulk) bool { return action.Name == name })
	if at < 0 || !res.Allows(who.Principal) {
		return result, sdk.ErrNotFound
	}
	action := res.Bulk[at]
	if !res.Offers(who.Principal, action) {
		return result, sdk.ErrNotFound
	}
	// Two people who change the same records in the same order wait for each other, without a deadlock.
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) == 0 || len(ids) > MaxBulk || slices.ContainsFunc(ids, func(id string) bool { return !sdk.IsID(id) }) {
		return result, sdk.ErrNotFound
	}

	ctx = sdk.WithTenantContext(ctx, who.Principal.ToTenantContext())
	err = rls.WithTenantTx(ctx, db, nil, func(ctx context.Context, tx *sql.Tx) error {
		run := &request{tx: tx, reg: r, module: res.Module, who: who, told: &[]Event{}, Outcome: &Outcome{}}
		if action.Fields != nil {
			if result.Fields, err = action.Fields(ctx, run, ids); err != nil {
				return err
			}
		}
		if check && values == nil && len(result.Fields) > 0 {
			return errOnlyChecking
		}
		checked, invalid := CheckForm(result.Fields, values)
		if len(invalid) > 0 {
			result.Invalid = invalid

			return errOnlyChecking
		}
		if action.First != nil {
			first, err := action.First(ctx, run, ids)
			if err != nil {
				return err
			}
			last := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(first, id) })
			ids = append(intersection(ids, first), last...)
		}
		changed, left, err := run.each(ctx, res, action, ids, checked, check)
		if err != nil {
			return err
		}
		result.Count, result.Left = len(changed), left
		if check {
			// Nothing changed, so the warning is about the records as they are.
			if action.Warn != nil && len(changed) > 0 {
				if result.Notice, err = action.Warn(ctx, run, changed, checked); err != nil {
					return err
				}
			}

			if action.Look != nil && len(changed) > 0 {
				if result.Seen, err = action.Look(ctx, run, changed, checked); err != nil {
					return err
				}
			}

			return errOnlyChecking
		}
		if action.Danger && len(changed) != confirmed {
			result.Invalid = []Invalid{{Field: "confirm", Key: "core.bulk.recount"}}

			return errOnlyChecking
		}
		if action.Done != nil {
			if result.Notice, err = action.Done(ctx, run, checked); err != nil {
				return err
			}
		}

		return run.leave(ctx)
	})
	if errors.Is(err, errOnlyChecking) {
		err = nil
	}

	return result, err
}

func intersection(ids, chosen []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !slices.Contains(chosen, id) })
}

// each runs the change on one record after the other, and takes back what a record that refuses did.
func (r *request) each(ctx context.Context, res *Resource, action sdk.Bulk, ids []string, values sdk.Values, undo bool) (changed []string, left []sdk.Left, err error) {
	changed = []string{}
	for _, id := range ids {
		if _, err := r.tx.ExecContext(ctx, `SAVEPOINT bulk`); err != nil {
			return nil, nil, err
		}
		before := len(*r.told)
		title, refused := action.Each(ctx, r, id, values)
		if refused == nil {
			changed = append(changed, id)
			if !undo && !res.Audits {
				details := map[string]any{"bulk": true}
				if action.Danger {
					details["title"] = title // Nobody can look it up any more.
				}
				if err := auth.AuditChange(ctx, r.tx, r.who.Principal, res.Module+"."+res.Kind+"."+action.Name, res.Kind, id, r.who.IP, details); err != nil {
					return nil, nil, err
				}
			}
		} else {
			why, err := reason(refused)
			if err != nil {
				return nil, nil, fmt.Errorf("modules: %s of many: %w", action.Name, err)
			}
			left = append(left, sdk.Left{ID: id, Title: title, Why: why})
		}
		if refused != nil || undo {
			*r.told = (*r.told)[:before]
			if _, err := r.tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT bulk`); err != nil {
				return nil, nil, err
			}
		}
		if _, err := r.tx.ExecContext(ctx, `RELEASE SAVEPOINT bulk`); err != nil {
			return nil, nil, err
		}
	}

	return changed, left, nil
}

// reason tells a record that refuses a change from a failure of the change.
func reason(err error) (*sdk.Refusal, error) {
	if refusal, ok := errors.AsType[*sdk.Refusal](err); ok {
		return refusal, nil
	}
	if field, ok := errors.AsType[*sdk.FieldError](err); ok {
		return &sdk.Refusal{Key: field.Key}, nil
	}
	switch {
	case errors.Is(err, sdk.ErrNotFound):
		return &sdk.Refusal{Key: "core.bulk.gone"}, nil
	case errors.Is(err, sdk.ErrOutOfScope):
		return &sdk.Refusal{Key: "core.bulk.out_of_reach"}, nil
	}

	return nil, err
}

// Core gives a kind of record of the Core the transaction and the person of a request, which a module
// never gets.
func Core(tx sdk.Tx) (*sql.Tx, Who) {
	r := tx.(*request) // Only the registry makes one.

	return r.tx, r.who
}

// Inside is [Core] with the registry, for what the Core keeps about the records of any module.
func Inside(tx sdk.Tx) (*sql.Tx, *Registry, Who) {
	r := tx.(*request)

	return r.tx, r.reg, r.who
}

// Work is what a module has open for clients. Count has only those who have something.
type Work struct {
	sdk.ClientWork
	Module string
	Count  map[string]int
}

// Works returns the open work of every module that the agency uses, as far as the person sees it. With
// whole it has the work of the whole agency: use it to refuse a change, and never show its numbers.
func Works(ctx context.Context, tx sdk.Tx, whole bool) ([]Work, error) {
	r := tx.(*request)
	if works, ok := r.works[whole]; ok {
		return works, nil
	}
	enabled, err := r.reg.enabled(ctx, r.tx, r.tenant())
	if err != nil {
		return nil, err
	}
	works := []Work{}
	count := func() error {
		for _, m := range r.reg.modules {
			worker, ok := m.Module.(sdk.ClientWorker)
			if !ok || !slices.Contains(enabled, m.manifest.ID) {
				continue
			}
			work := worker.ClientWork()
			count, err := work.Count(ctx, &request{tx: r.tx, reg: r.reg, module: m.manifest.ID, who: r.who, told: r.told, Outcome: &Outcome{}})
			if err != nil {
				return err
			}
			works = append(works, Work{work, m.manifest.ID, count})
		}

		return nil
	}
	if whole {
		err = rls.WithWholeScope(ctx, r.tx, count)
	} else {
		err = count()
	}
	if err != nil {
		return nil, err
	}
	if r.works == nil {
		r.works = map[bool][]Work{}
	}
	r.works[whole] = works

	return works, nil
}
