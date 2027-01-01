package records

import (
	"context"
	"maps"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file puts the records of modules on the page of a client, or of someone of the team: see sdk.Resource.OfClient
// and sdk.Resource.OfPerson.

// OfClient and OfPerson narrow a list to the records of a client, or of a membership.
func OfClient(id string) map[string]string { return map[string]string{"client": id} }
func OfPerson(id string) map[string]string { return map[string]string{"person": id} }

// OfPeople returns the kinds of records with a tab on the page of a person of the team, for whoever looks.
func OfPeople(registry *modules.Registry, p *auth.Principal) []*modules.Resource {
	return slices.DeleteFunc(slices.Clone(registry.Resources()), func(resource *modules.Resource) bool {
		return !resource.OfPerson || !resource.Allows(p)
	})
}

// OfClients returns the kinds of records with a tab on the page of a client, for a person.
func OfClients(registry *modules.Registry, p *auth.Principal) []*modules.Resource {
	return slices.DeleteFunc(slices.Clone(registry.Resources()), func(resource *modules.Resource) bool {
		return !resource.OfClient || !resource.Allows(p)
	})
}

// TitleOf is the key of the name of a kind of record, in the plural.
func TitleOf(resource *modules.Resource) string { return pages{resource}.key("title") }

// CountOf is how many records of a client, or of a person, the tab shows when it opens. The caller checks that whoever
// looks sees that one.
func CountOf(r *web.Request, who modules.Who, resource *modules.Resource, with map[string]string) (count int, err error) {
	err = services.From(r.Context()).Modules.Read(r.Context(), db.From(r).Pool(), who, resource, func(ctx context.Context, tx sdk.Tx) error {
		list, err := resource.List(ctx, tx, sdk.ListQuery{Filters: map[string][]string{}, With: with})
		if err != nil {
			return err
		}
		count = list.Total - list.Parts

		return nil
	})

	return count, err
}

// ListOf has the list of the records of a client, or of a person, as the browser draws the ones inside a record. The
// caller checks that whoever looks sees that one.
func ListOf(r *web.Request, who modules.Who, resource *modules.Resource, with map[string]string) (props inertia.Props, err error) {
	p := pages{resource}
	err = services.From(r.Context()).Modules.Read(r.Context(), db.From(r).Pool(), who, resource, func(ctx context.Context, tx sdk.Tx) error {
		listed, err := p.listing(ctx, tx, r, with, true, "")
		if err != nil {
			return err
		}
		props = p.about(r, who)
		maps.Copy(props, listed)

		return nil
	})

	return props, err
}

// fromClient starts a new record with the client of the page where the person was, if they see it.
func (p pages) fromClient(ctx context.Context, tx sdk.Tx, r *web.Request, target *sdk.Target) error {
	id := r.URL.Query().Get("client")
	if !p.OfClient || target.Operation != sdk.Create || id == "" {
		return nil
	}
	known, err := tx.Clients(ctx)
	if err != nil || !slices.ContainsFunc(known, func(client sdk.Client) bool { return client.ID == id }) {
		return err
	}
	if target.With == nil {
		target.With = map[string]string{}
	}
	target.With["client"] = id

	return nil
}
