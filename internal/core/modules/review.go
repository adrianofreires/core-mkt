package modules

import (
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Reviewing says how a record is reviewed, for a person who sees it, or returns sdk.ErrNotFound.
func Reviewing(ctx context.Context, tx sdk.Tx, res *Resource, id string) (sdk.Reviewing, error) {
	if res == nil || res.Review == nil {
		return sdk.Reviewing{}, sdk.ErrNotFound
	}
	found, err := res.Review.Of(ctx, tx, []string{id})
	of, ok := found[id]
	if err == nil && !ok {
		err = sdk.ErrNotFound
	}

	return of, err
}

// BesideOf returns the kinds of records that also show on the page of this one, for a person.
func (r *Registry) BesideOf(res *Resource, who Who) []*Resource {
	return slices.DeleteFunc(slices.Clone(r.resources), func(other *Resource) bool {
		return !slices.Contains(other.Beside, res.ListKey()) || !other.Allows(who.Principal)
	})
}

// Of narrows a list to the records beside another one: see sdk.Resource.Beside.
func Beside(key, id string) map[string]string {
	return map[string]string{"beside_key": key, "beside": id}
}

func (r *request) Others(ctx context.Context, key string, ids ...string) (map[string]sdk.Other, error) {
	res := r.reg.byKey(key)
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !sdk.IsID(id) })
	if res == nil || len(ids) == 0 {
		return nil, nil
	}
	briefs, err := r.reg.Briefs(ctx, r.tx, r.who, key, ids)
	if err != nil || len(briefs) == 0 {
		return nil, err
	}
	clients, err := r.reg.FileClients(ctx, r.tx, r.who, res, ids)
	if err != nil {
		return nil, err
	}
	found := map[string]sdk.Other{}
	for id, brief := range briefs {
		found[id] = sdk.Other{Brief: brief, Client: clients[id], Href: "/app/" + res.Path + "/" + id}
	}

	return found, nil
}

// offeredBeside finds the records that a kind in Beside may choose: see sdk.OthersPath.
func (r *Registry) offeredBeside(ctx context.Context, run *request, key, text string) ([]sdk.Option, error) {
	res := r.byKey(key)
	named := slices.ContainsFunc(r.resources, func(other *Resource) bool {
		return slices.Contains(other.Beside, key) && other.Allows(run.who.Principal)
	})
	if res == nil || !named || res.Search == nil || !res.Allows(run.who.Principal) {
		return nil, sdk.ErrNotFound
	}
	options := []sdk.Option{}
	if !sdk.Searchable(text) {
		return options, nil
	}
	found, err := res.Search(ctx, r.inside(run.tx, run.who, res.Module), sdk.SearchQuery{Text: text, Limit: recordsShown})
	if err != nil {
		return nil, err
	}
	for _, hit := range found.Hits {
		about := hit.About
		if hit.Within != "" {
			about = []string{hit.Within}
		}
		options = append(options, sdk.Option{Value: hit.ID, Text: hit.Title, Detail: strings.Join(about, ", ")})
	}

	return options, nil
}
