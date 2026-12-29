package modules

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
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

// The rest of this file has the versions that a client answers about (EM-91). As with an [sdk.Portal], the contact reads
// everything in a transaction of their own.

func (r *Resource) checkClientReview() error {
	client := r.Review.Client
	if !slices.Contains(auth.PortalAreas, client.Area) || client.Area == auth.AreaBrand || !pathRe.MatchString(client.Path) || slices.Contains(portalPaths, client.Path) {
		return errors.New("Review.Client needs an area of the portal, and a lowercase path of its own")
	}
	if client.Permission == "" || client.Read == nil || r.Portal != nil {
		return errors.New("Review.Client needs Permission and Read, and is not for a kind with a Portal")
	}

	return nil
}

// Answered returns the kind of record that the clients approve at an address below /portal, or nil.
func (r *Registry) Answered(path string) *Resource {
	return r.which(func(res *Resource) bool {
		return res.Review != nil && res.Review.Client != nil && res.Review.Client.Path == path
	})
}

// AllAnswered returns the kinds of records that a contact answers about, in the order of the menu.
func (r *Registry) AllAnswered(ctx context.Context, tx *sql.Tx, who Who) (all []*Resource, err error) {
	for _, res := range r.resources {
		if res.Review == nil || res.Review.Client == nil {
			continue
		}
		is, err := r.reaches(ctx, tx, who, res.Review.Client.Area, res.Module)
		if err != nil {
			return nil, err
		}
		if is {
			all = append(all, res)
		}
	}

	return all, nil
}

// ReadOut returns what the client reads of these records, only of those that they received. tx is of [Registry.AsContact],
// and everything about such a record in the portal starts here.
func (r *Registry) ReadOut(ctx context.Context, tx *sql.Tx, who Who, res *Resource, ids ...string) (map[string]sdk.ClientBrief, error) {
	if res == nil || res.Review == nil || res.Review.Client == nil {
		return nil, sdk.ErrNotFound
	}
	is, err := r.reaches(ctx, tx, who, res.Review.Client.Area, res.Module)
	if err != nil {
		return nil, err
	}
	if !is {
		return nil, sdk.ErrNotFound
	}
	if len(ids) == 0 {
		return nil, nil
	}

	return res.Review.Client.Read(ctx, outsider{r.inside(tx, who, res.Module)}, ids)
}

// AfterClient runs fn as the agency, in the transaction of a contact who has answered: the module hears of it from the Core,
// and never from the contact. member is who sent the record to the client. They may have left since, and the work goes on. tx
// is of the system.
func (r *Registry) AfterClient(ctx context.Context, tx *sql.Tx, who Who, member string, res *Resource, fn func(tx sdk.Tx) error) error {
	p := &auth.Principal{TenantID: who.Principal.TenantID, MembershipID: member, ActorType: sdk.ActorAgencyMember, DataScope: auth.DataScope(sdk.DataScopeAll)}
	if err := tx.QueryRowContext(ctx, `SELECT user_id::text FROM core.memberships WHERE tenant_id = $1 AND id = $2`, p.TenantID, member).Scan(&p.UserID); err != nil {
		return err
	}
	run := r.inside(tx, Who{Principal: p, Locale: who.Locale, IP: who.IP}, res.Module)
	run.chore = true

	return rls.AsPerson(ctx, tx, p.ToTenantContext(), func() error { return fn(run) })
}
