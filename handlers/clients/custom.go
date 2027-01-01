package clients

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/brand"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has the custom fields of clients and contacts, which do not use the screens of the other records.

// pastCustom is a change to a custom field. A long text has no cells.
type pastCustom struct {
	Name string    `json:"name"`
	From *sdk.Cell `json:"from,omitempty"`
	To   *sdk.Cell `json:"to,omitempty"`
}

func whoOf(r *web.Request) (modules.Who, error) {
	principal, err := auth.MustPrincipalFromContext(r.Context())

	return modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}, err
}

func customForm(r *web.Request, kind string, target sdk.Target) (fields []sdk.Field, err error) {
	who, err := whoOf(r)
	if err != nil {
		return nil, err
	}
	registry := services.From(r.Context()).Modules
	err = registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) (err error) {
		fields, err = modules.CustomForm(ctx, tx, registry.Core(kind), target)

		return err
	})

	return fields, err
}

// save runs fn, which saves a client or a contact and returns its ID, in the same transaction as the custom fields. The
// route checks that the person may change them. unmet returns what else is wrong with the form, or is nil.
func save(r *web.Request, kind string, target sdk.Target, unmet func(context.Context, *sql.Tx, *auth.Principal) ([]modules.Invalid, error), fn func(context.Context, *sql.Tx, *auth.Principal) (string, error), done func() *web.Response) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if target.ID != "" && !sdk.IsID(target.ID) {
		return failure(auth.ErrNotFound)
	}
	sent, err := records.CustomOf(r)
	if err != nil {
		return web.Fail(err)
	}
	registry := services.From(r.Context()).Modules
	resource := registry.Core(kind)
	// The functions of clients write the audit trail.
	err = registry.Change(r.Context(), db.From(r).Pool(), who, resource, "", "", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
		raw, who := modules.Core(tx)
		var also []modules.Invalid
		if unmet != nil {
			var err error
			if also, err = unmet(ctx, raw, who.Principal); err != nil {
				return "", err
			}
		}

		return records.SaveWithCustom(ctx, tx, resource, target, sent, also, func() (string, error) {
			return fn(ctx, raw, who.Principal)
		})
	})
	if errors.Is(err, auth.ErrNotFound) {
		return failure(err)
	}
	if errors.Is(err, picture.ErrInvalid) {
		return photoInvalid(r)
	}
	if err != nil {
		return records.Failure(r, err)
	}

	return done()
}

// customOf has the custom fields of a client, and the names of what it lacks.
func customOf(r *web.Request, who modules.Who, id string) (values []sdk.CustomValue, missing []string, err error) {
	registry := services.From(r.Context()).Modules
	err = registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) (err error) {
		values, missing, err = modules.CustomValues(ctx, tx, registry.Core(directory.Client), id)

		return err
	})

	return append([]sdk.CustomValue{}, values...), append([]string{}, missing...), err
}

// addCustom puts the changes to the custom fields of a client and of its contacts in the history.
func addCustom(r *web.Request, who modules.Who, id string, contacts []contact, shown *history) error {
	registry := services.From(r.Context()).Modules

	return registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) error {
		ofClient, err := modules.CustomHistory(ctx, tx, registry.Core(directory.Client), id)
		if err != nil {
			return err
		}
		ids := []string{}
		for _, one := range contacts {
			ids = append(ids, one.ID)
		}
		ofContacts, err := modules.CustomHistory(ctx, tx, registry.Core(directory.Contact), ids...)
		if err != nil {
			return err
		}
		// Its ID is that of the client.
		ofBrand, err := modules.CustomHistory(ctx, tx, registry.Core(brand.Kind), id)
		if err != nil {
			return err
		}
		ofChannels, err := channelHistory(ctx, tx, registry, id)
		if err != nil {
			return err
		}
		mix(shown, slices.Concat(ofClient, ofBrand, ofChannels, ofContacts), id, contacts)

		return nil
	})
}

// mix joins the changes that somebody made at once, and puts them in their place.
func mix(shown *history, changes []modules.PastCustom, client string, contacts []contact) {
	type moment struct{ record, at, person string }
	at := map[moment]int{}
	added := []past{}
	for _, change := range changes {
		key := moment{change.Record, change.At, change.Person}
		i, known := at[key]
		if !known {
			when, err := time.Parse(time.RFC3339, change.At)
			if err != nil {
				continue // The registry has just written it.
			}
			one := past{ID: change.ID, At: when, Person: change.Person, Deed: clients.Changed}
			if change.Record != client {
				one.Deed = clients.ContactChanged
				for _, person := range contacts {
					if person.ID == change.Record {
						one.Names = []string{person.Name}
					}
				}
			}
			i, at[key] = len(added), len(added)
			added = append(added, one)
		}
		added[i].Custom = append(added[i].Custom, pastCustom{change.Name, change.From, change.To})
	}
	shown.Changes = append(shown.Changes, added...)
	shown.trim()
}
