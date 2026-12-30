package modules

import (
	"context"
	"database/sql"
	"errors"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file is between a module that sells and one that delivers (EM-106). Each one runs its own functions, with its own
// role, in the transaction of the person.

func (r *Resource) checkWorks() error {
	if w := r.Works; w != nil && (w.Templates == nil || w.Place == nil || w.OfClient == nil || w.States == nil || w.Exist == nil || r.Write == "") {
		return errors.New("Works needs Templates, Place, OfClient, States, Exist, and Write")
	}
	if r.Tells != nil && (r.Tells.Of == "" || r.Tells.Read == nil) {
		return errors.New("Tells needs Of and Read")
	}

	return nil
}

func (r *request) Works(key string) *sdk.Works {
	res := r.reg.byKey(key)
	if res == nil || res.Works == nil || !r.reg.inUse(r.who.Principal, res.Module) {
		return nil
	}
	of, in, reads := *res.Works, r.as(res), res.Allows(r.who.Principal)
	works := &sdk.Works{
		Templates: func(ctx context.Context, _ sdk.Tx) ([]sdk.Option, error) { return of.Templates(ctx, in) },
		OfClient: func(ctx context.Context, _ sdk.Tx, client string) ([]sdk.Option, error) {
			if !reads || !sdk.IsID(client) {
				return nil, nil
			}

			return of.OfClient(ctx, in, client)
		},
		States: func(ctx context.Context, _ sdk.Tx, ids []string) (map[string]sdk.WorkState, error) {
			if !reads || len(ids) == 0 {
				return nil, nil
			}
			states, err := of.States(ctx, in, ids)
			for id, one := range states {
				one.Href = "/app/" + res.Path + "/" + id
				states[id] = one
			}

			return states, err
		},
		Exist: func(ctx context.Context, _ sdk.Tx, ids []string) (left []string, err error) {
			if len(ids) == 0 {
				return nil, nil
			}
			err = rls.AsSystem(ctx, r.tx, func() error {
				left, err = of.Exist(ctx, in, ids)

				return err
			})

			return left, err
		},
	}
	if reads && r.Can(res.Write) {
		works.Place = func(ctx context.Context, _ sdk.Tx, order sdk.Order) (string, error) {
			id, err := of.Place(ctx, in, order)
			if err != nil {
				return "", err
			}
			if err := auth.AuditChange(ctx, r.tx, r.who.Principal, res.ListKey()+".created", res.Kind, id, r.who.IP, map[string]any{"from": r.module}); err != nil {
				return "", err
			}

			return id, live.Tell(ctx, r.tx, r.tenant(), res.Module)
		}
	}

	return works
}

// ServiceTemplates are the templates that a service of the catalog may bring, of every module in use.
func (r *Registry) ServiceTemplates(ctx context.Context, db *sql.DB, who Who) ([]sdk.Option, error) {
	all := []sdk.Option{}
	err := r.Within(ctx, db, who, func(ctx context.Context, tx sdk.Tx) error {
		for _, res := range r.resources {
			works := tx.Works(res.ListKey())
			if works == nil {
				continue
			}
			some, err := works.Templates(ctx, tx)
			if err != nil {
				return err
			}
			all = append(all, some...)
		}

		return nil
	})

	return all, err
}

// Aside has the panels of a kind of record about the page of another one.
type Aside struct {
	Of     *Resource
	Panels []sdk.Panel
}

// ToldOn returns what other modules say on the page of a record that the person sees. tx is that of the page.
func (r *Registry) ToldOn(ctx context.Context, tx sdk.Tx, res *Resource, id string) (all []Aside, err error) {
	run := tx.(*request)
	for _, other := range r.resources {
		if other.Tells == nil || other.Tells.Of != res.ListKey() || !r.inUse(run.who.Principal, other.Module) {
			continue
		}
		panels, err := other.Tells.Read(ctx, run.as(other), id)
		if err != nil {
			return nil, err
		}
		if len(panels) > 0 {
			all = append(all, Aside{other, panels})
		}
	}

	return all, nil
}
