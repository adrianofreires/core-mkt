package modules

import (
	"context"
	"errors"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/sdk"
)

// maxReady is how many answers one request has.
const maxReady = 1000

func (r *Resource) checkReady() error {
	if one := r.Ready; one != nil && (one.Sees == nil || one.Waiting == nil || one.Look == nil || one.Save == nil || r.Write == "" || r.Inside != "") {
		return errors.New("Ready needs all of its functions, Write, and a list that leads to it")
	}
	if one := r.Bills; one != nil && (one.Sees == nil || one.Due == nil || one.Running == nil || one.Ending == nil) {
		return errors.New("Bills needs all of its functions")
	}

	return nil
}

// Prepares reports whether a person may confirm what is ready, as far as their permissions tell. The module has the last word.
func (r *Resource) Prepares(p *auth.Principal) bool {
	return r.Ready != nil && r.Allows(p) && p.HasPermission(r.Write)
}

// Automated is the kind of record that the system may make on its own, when p may choose it for the whole agency, or nil. The module
// has the last word.
func (r *Registry) Automated(p *auth.Principal) *Resource {
	if p.IsPreview || sdk.DataScope(p.DataScope) != sdk.DataScopeAll {
		return nil
	}
	for _, one := range r.resources {
		if one.Prepares(p) && one.Ready.Turn != nil {
			return one
		}
	}

	return nil
}

// ReadyAnswers checks what a person decided with the fields that the module has now. An answer that the page cannot send is
// sdk.ErrNotFound.
func ReadyAnswers(page *sdk.ReadyPage, sent []sdk.ReadyAnswer) error {
	if len(sent) == 0 || len(sent) > maxReady {
		return sdk.ErrNotFound
	}
	seen := map[string]bool{}
	for n := range sent {
		one := &sent[n]
		if seen[one.ID] || !slices.Contains([]string{sdk.ReadyMake, sdk.ReadyLeave, sdk.ReadyBring}, one.Does) {
			return sdk.ErrNotFound
		}
		seen[one.ID] = true
		list := page.Items
		if one.Does == sdk.ReadyBring {
			list = page.Out
		}
		at := slices.IndexFunc(list, func(item sdk.ReadyItem) bool { return item.ID == one.ID })
		if at < 0 || list[at].Seen != one.Seen || one.Does == sdk.ReadyMake && list[at].Blocked != nil {
			return &sdk.RowError{Row: n, FieldError: sdk.FieldError{Field: "form", Key: "core.ready.changed"}}
		}
		if one.Does != sdk.ReadyMake {
			one.Values = nil

			continue
		}
		values, invalid := CheckForm(list[at].Fields, one.Values)
		if len(invalid) > 0 {
			return &sdk.RowError{Row: n, FieldError: sdk.FieldError{Field: invalid[0].Field, Key: invalid[0].Key, Values: invalid[0].Values}}
		}
		one.Values = values
	}

	return nil
}

// Bills runs the functions of the module that sold, with its own role, in the transaction of the person.
func (r *request) Bills(key string) *sdk.Bills {
	res := r.reg.byKey(key)
	if res == nil || res.Bills == nil {
		return nil
	}
	of, in := *res.Bills, r.as(res)
	// A chore is the work of the agency, which goes on without the person who set it up. Its principal has no permissions.
	if !r.chore && (!r.reg.inUse(r.who.Principal, res.Module) || !res.Allows(r.who.Principal) || !of.Sees(in)) {
		return nil
	}

	return &sdk.Bills{
		Sees: func(sdk.Tx) bool { return true },
		Due: func(ctx context.Context, _ sdk.Tx, from, until string) ([]sdk.Bill, error) {
			if r.chore {
				if on, err := r.reg.enabled(ctx, r.tx, r.tenant()); err != nil || !slices.Contains(on, res.Module) {
					return nil, err
				}
			}

			return of.Due(ctx, in, from, until)
		},
		Running: func(ctx context.Context, _ sdk.Tx) (map[string]string, error) { return of.Running(ctx, in) },
		Ending: func(ctx context.Context, _ sdk.Tx, until string) ([]sdk.Ending, error) {
			return of.Ending(ctx, in, until)
		},
	}
}
