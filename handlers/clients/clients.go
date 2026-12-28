// Package clients has the pages of the agency's clients and of their contacts.
package clients

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/comments"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is the list of clients. Each client has a page below it.
const Path = clients.Path

// Longest values that the forms accept.
const (
	maxName     = 160
	maxDocument = 40
	maxEmail    = 254
	maxPhone    = 40
)

type client struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	LegalName string `json:"legalName"`
	Country   string `json:"country"`
	Document  string `json:"document"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	Archived  bool   `json:"archived"`
	// Logo is the address of the image, or empty.
	Logo string   `json:"logo"`
	Tags []string `json:"tags"`
}

type contact struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	JobTitle string   `json:"jobTitle"`
	Email    string   `json:"email"`
	Phone    string   `json:"phone"`
	Tags     []string `json:"tags"`
}

// past is a change to the client, or to one of its contacts.
type past struct {
	ID     string       `json:"id"`
	At     time.Time    `json:"at"`
	Person string       `json:"person"`
	Deed   clients.Deed `json:"deed"`
	Names  []string     `json:"names,omitempty"`
	Fields []pastField  `json:"fields,omitempty"`
	Custom []pastCustom `json:"custom,omitempty"`
}

type pastField struct {
	Field string   `json:"field"`
	From  []string `json:"from"`
	To    []string `json:"to"`
}

// history has the newest changes. Older says that there are others, which it leaves out.
type history struct {
	Changes []past `json:"changes"`
	Older   bool   `json:"older"`
}

type colleague struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	DataScope string `json:"dataScope"`
	Assigned  bool   `json:"assigned"`
}

// Show has a client, its contacts, who works with it, and its history.
func Show(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		id := r.PathValue("client")
		found, err := store(r).Find(r, p, id)
		if err != nil {
			return failure(err)
		}
		people, err := store(r).Contacts(r, p, id)
		if err != nil {
			return failure(err)
		}
		contacts := make([]contact, len(people))
		for i := range people {
			contacts[i] = presentContact(&people[i])
		}
		tags, err := tagChoices(r)
		if err != nil {
			return web.Fail(err)
		}
		props := inertia.Props{"client": present(found), "contacts": contacts, "tags": tags, "canEdit": p.CanEditClients()}
		who := modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context())}
		if props["about"], err = notices.Of(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, who, clients.ClientTags, id); err != nil {
			return web.Fail(err)
		}
		if props["talk"], err = comments.Of(r, who, clients.ClientTags, id); err != nil {
			return web.Fail(err)
		}
		changes, older, err := store(r).History(r, p, id)
		if err != nil {
			return failure(err)
		}
		shown := presentHistory(changes, older)
		if err := addCustom(r, id, contacts, &shown, props); err != nil {
			return records.Failure(r, err)
		}
		props["history"] = shown
		if p.CanAssignClients() {
			team, err := store(r).Colleagues(r, p, id)
			if err != nil {
				return web.Fail(err)
			}
			colleagues := make([]colleague, len(team))
			for i, c := range team {
				colleagues[i] = colleague{c.MembershipID, c.Name, c.Email, string(c.DataScope), c.Assigned}
			}
			props["team"] = colleagues
		}

		return page.Render(r, "Client", "core.nav.clients", props)
	})
}

// Create has the form for a new client.
func Create(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		country, err := store(r).AgencyCountry(r, p)
		if err != nil {
			return web.Fail(err)
		}

		return edit(r, nil, country)
	})
}

// Edit has the form of a client.
func Edit(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		found, err := store(r).Find(r, p, r.PathValue("client"))
		if err != nil {
			return failure(err)
		}
		shown := present(found)

		return edit(r, &shown, found.Country)
	})
}

func edit(r *web.Request, c *client, country string) *web.Response {
	tags, err := tagChoices(r)
	if err != nil {
		return web.Fail(err)
	}

	target := sdk.Target{Operation: sdk.Create}
	if c != nil {
		target = sdk.Target{Operation: sdk.Edit, ID: c.ID}
	}
	custom, err := customForm(r, directory.Client, target)
	if err != nil {
		return records.Failure(r, err)
	}

	return page.Render(r, "ClientForm", "core.nav.clients", inertia.Props{
		"client": c, "country": country, "countries": clients.Countries, "tags": tags, "custom": custom,
	})
}

// Store creates a client.
func Store(r *web.Request) *web.Response {
	params, err := input(r)
	if err != nil {
		return web.Fail(err)
	}

	var id string
	return save(r, directory.Client, sdk.Target{Operation: sdk.Create}, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) (_ string, err error) {
		id, err = clients.Create(ctx, tx, p, params, r.IP())

		return id, err
	}, func() *web.Response { return form.Done(r, Path+"/"+id, "core.clients.created", nil) })
}

// Update changes a client.
func Update(r *web.Request) *web.Response {
	params, err := input(r)
	if err != nil {
		return web.Fail(err)
	}

	id := r.PathValue("client")
	return save(r, directory.Client, sdk.Target{Operation: sdk.Edit, ID: id}, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) (string, error) {
		return id, clients.Update(ctx, tx, p, id, params, r.IP())
	}, func() *web.Response { return form.Done(r, Path+"/"+id, "core.clients.saved", nil) })
}

// Archive takes a client out of the list of active ones, unless a module has open work for it.
func Archive(r *web.Request) *web.Response {
	return move(r, directory.Archive, "core.clients.archived_done")
}

// Restore brings an archived client back.
func Restore(r *web.Request) *web.Response {
	return move(r, directory.Restore, "core.clients.restored")
}

// move archives or restores one client with the rules of the change to many.
func move(r *web.Request, action, done string) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		id := r.PathValue("client")
		registry := services.From(r.Context()).Modules
		who := modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}
		result, err := registry.Bulk(r.Context(), db.From(r).Pool(), who, registry.Core(directory.Client), action, []string{id}, nil, false, 0)
		if errors.Is(err, sdk.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if err != nil {
			return web.Fail(err)
		}
		if len(result.Left) > 0 && result.Left[0].Why != sdk.ErrUnchanged {
			if result.Left[0].Title == "" {
				return web.Abort(http.StatusNotFound)
			}

			return form.Refuse(r, result.Left[0].Why.Key, result.Left[0].Why.Values)
		}

		return form.Done(r, Path+"/"+id, done, nil)
	})
}

// Assign chooses who works with a client.
func Assign(r *web.Request) *web.Response {
	var fields struct {
		Team []string `json:"team"`
	}
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, "core.clients.team_saved", func(p *auth.Principal, id string) error {
		return store(r).Assign(r, p, id, fields.Team, r.IP())
	})
}

func input(r *web.Request) (clients.Params, error) {
	var fields struct {
		Kind      string   `json:"kind"`
		Name      string   `json:"name"`
		LegalName string   `json:"legalName"`
		Country   string   `json:"country"`
		Document  string   `json:"document"`
		Email     string   `json:"email"`
		Phone     string   `json:"phone"`
		Tags      []string `json:"tags"`
	}
	err := r.ValidateInto(&fields,
		rule.Field(&fields.Kind, rule.Required, rule.In(string(clients.Organization), string(clients.Person))),
		rule.Field(&fields.Name, rule.Required, rule.Max(maxName)),
		rule.Field(&fields.LegalName, rule.Max(maxName)),
		rule.Field(&fields.Country, rule.In(clients.Countries...)),
		rule.Field(&fields.Document, rule.Max(maxDocument)),
		rule.Field(&fields.Email, rule.Email, rule.Max(maxEmail)),
		rule.Field(&fields.Phone, rule.Max(maxPhone)),
		rule.Field(&fields.Tags, rule.Max(sdk.MaxTags), rule.Each(rule.Required, rule.Max(sdk.MaxTagName))),
	)

	return clients.Params{
		Kind: clients.Kind(fields.Kind), Name: fields.Name, LegalName: fields.LegalName, Country: fields.Country,
		Document: fields.Document, Email: fields.Email, Phone: fields.Phone, Tags: fields.Tags,
	}, err
}

// change runs fn on the client of the route and goes back to its page with the message done.
func change(r *web.Request, done string, fn func(p *auth.Principal, id string) error) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		id := r.PathValue("client")
		if err := fn(p, id); err != nil {
			return failure(err)
		}

		return form.Done(r, Path+"/"+id, done, nil)
	})
}

func with(r *web.Request, fn func(*auth.Principal) *web.Response) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return fn(principal)
}

// failure answers 404 for what the person may not see, as if it did not exist (ADR-01).
func failure(err error) *web.Response {
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}

	return web.Fail(err)
}

func present(c *clients.Client) client {
	return client{c.ID, string(c.Kind), c.Name, c.LegalName, c.Country, c.Document, c.Email, c.Phone, c.Archived, c.Logo, c.Tags}
}

func presentContact(c *clients.Contact) contact {
	return contact{c.ID, c.Name, c.JobTitle, c.Email, c.Phone, c.Tags}
}

func presentHistory(changes []clients.Past, older bool) history {
	shown := history{make([]past, len(changes)), older}
	for i, change := range changes {
		fields := make([]pastField, len(change.Fields))
		for j, field := range change.Fields {
			fields[j] = pastField(field)
		}
		shown.Changes[i] = past{ID: change.ID, At: change.At, Person: change.Person, Deed: change.Deed, Names: change.Names, Fields: fields}
	}

	return shown
}

func store(r *web.Request) *clients.Store { return clients.NewStore(db.From(r).Pool()) }

// tagChoices are the tags of the agency, for the forms.
func tagChoices(r *web.Request) ([]sdk.Option, error) {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return nil, err
	}
	tags, err := store(r).Tags(r, principal)
	options := []sdk.Option{}
	for _, tag := range tags {
		options = append(options, sdk.Option{Value: tag.Name, Text: tag.Name, Color: tag.Color})
	}

	return options, err
}
