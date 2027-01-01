package modules

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/sdk"
)

func (r *Resource) checkTimed() error {
	switch t := r.Timed; {
	case t == nil:
		return nil
	case r.Briefs == nil || t.Find == nil || t.Search == nil || t.Open == nil || t.Log == nil:
		return errors.New("Timed needs Find, Search, Open, and Log, and the resource Briefs")
	case (t.Group != "") != (t.Within != nil), (t.Group != "") != (t.GroupTab != ""):
		return errors.New("the Group of Timed goes with GroupTab and Within")
	}

	return nil
}

// GroupKey names the kind of record that holds these, such as projects.project, or is empty.
func (r *Resource) GroupKey() string {
	if r.Timed == nil || r.Timed.Group == "" {
		return ""
	}

	return r.Module + "." + r.Timed.Group
}

// Place is where a record is, for the value of its hours.
func (r *Resource) Place(record sdk.TimedRecord) timesheet.Place {
	place := timesheet.Place{Key: r.ListKey(), ID: record.ID, Whole: record.Whole, Charged: record.ClientID != ""}
	if record.GroupID != "" {
		place.GroupKey, place.Group = r.GroupKey(), record.GroupID
	}

	return place
}

// Timed lists the kinds of records on which the person may spend hours.
func (r *Registry) Timed(p *auth.Principal) (found []*Resource) {
	for _, res := range r.Resources() {
		if res.Timed != nil && res.Allows(p) {
			found = append(found, res)
		}
	}

	return found
}

// TimedIn returns the kind of record that a group holds, or nil.
func (r *Registry) TimedIn(group string) *Resource {
	for _, res := range r.Resources() {
		if res.GroupKey() == group && group != "" {
			return res
		}
	}

	return nil
}

// Inside gives a module the transaction, which already has the policies of who.
func (r *Registry) Inside(tx *sql.Tx, who Who, res *Resource) sdk.Tx {
	return r.inside(tx, who, res.Module)
}

func (r *request) CopyRate(ctx context.Context, kind, from, to string) error {
	return timesheet.CopyValue(ctx, r.tx, r.tenant(), r.who.Principal.UserID, r.entity(kind), from, to)
}

func (r *request) Spent(ctx context.Context, kind string) (sums map[string]int64, err error) {
	err = rls.AsSystem(ctx, r.tx, func() error {
		sums, err = timesheet.Sums(ctx, r.tx, r.tenant(), r.entity(kind))

		return err
	})

	return sums, err
}

// seesHours is the permission for the hours of the whole team, as in internal/core/hours.
const seesHours = "core.hours.team"

func (r *request) HoursByClient(ctx context.Context, from, until string) (map[string]int64, error) {
	p := r.who.Principal
	kinds := r.reg.Timed(p)
	if r.chore || len(kinds) == 0 || !p.HasPermission(seesHours) || sdk.DataScope(p.DataScope) != sdk.DataScopeAll {
		return nil, nil
	}
	all := map[string]int64{}
	for _, res := range kinds {
		var spent map[string]int64
		if err := rls.AsSystem(ctx, r.tx, func() (err error) {
			spent, err = timesheet.Between(ctx, r.tx, p.TenantID, res.ListKey(), from, until)

			return err
		}); err != nil {
			return nil, err
		}
		if len(spent) == 0 {
			continue
		}
		found, err := res.Timed.Find(ctx, r.as(res), slices.Sorted(maps.Keys(spent)))
		if err != nil {
			return nil, err
		}
		for id, minutes := range spent {
			if client := found[id].ClientID; client != "" {
				all[client] += minutes
			}
		}
	}

	return all, nil
}

func (r *request) StopTimer(ctx context.Context, kind, id string) error {
	res, p := r.reg.byKey(r.entity(kind)), r.who.Principal
	if r.chore || res == nil || res.Timed == nil {
		return nil
	}

	return rls.AsSystem(ctx, r.tx, func() error {
		timer, err := timesheet.TimerOf(ctx, r.tx, p.TenantID, p.MembershipID, true)
		if err != nil || timer == nil || timer.Key != res.ListKey() || timer.Record != id || timer.Minutes >= timesheet.Long {
			return err
		}
		found, err := res.Timed.Find(ctx, r, []string{id})
		if err != nil {
			return err
		}
		_, err = timesheet.Finish(ctx, r.tx, p.TenantID, p.UserID, p.MembershipID, timer, timer.Minutes, res.Place(found[id]))
		if _, full := errors.AsType[*timesheet.FullDayError](err); full {
			return nil // It goes on, and the person says how much of it was work.
		}
		if err != nil {
			return err
		}

		return live.Tell(ctx, r.tx, p.TenantID, live.ToMember(p.MembershipID))
	})
}
