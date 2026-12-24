// Package clients has the pages of the agency's clients and of their contacts.
package clients

import (
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
)

// Path is the list of clients. Each client has a page below it.
const Path = clients.Path

// Longest values that the forms accept.
const (
	maxName     = 160
	maxDocument = 40
	maxEmail    = 254
	maxPhone    = 40
	maxSearch   = 100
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
	Logo string `json:"logo"`
}

type contact struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	JobTitle string `json:"jobTitle"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
}

type colleague struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	DataScope string `json:"dataScope"`
	Assigned  bool   `json:"assigned"`
}

// Index lists the clients that the person sees.
func Index(r *web.Request) *web.Response {
	var query struct {
		Search   string `json:"search"`
		Archived bool   `json:"archived"`
		After    string `json:"after"`
	}
	if err := r.QueryInto(&query, rule.Field(&query.Search, rule.Max(maxSearch))); err != nil {
		return web.Fail(err)
	}

	return with(r, func(p *auth.Principal) *web.Response {
		found, more, err := store(r).List(r, p, clients.Query{Search: query.Search, Archived: query.Archived, After: query.After})
		if err != nil {
			return failure(err)
		}
		list := make([]client, len(found))
		for i := range found {
			list[i] = present(&found[i])
		}

		return page.Render(r, "Clients", "core.nav.clients", inertia.Props{
			"clients": list, "more": more, "search": query.Search, "archived": query.Archived,
			"laterPage": query.After != "", "canEdit": p.CanEditClients(), "seesAll": p.DataScope == auth.DataScopeAll,
		})
	})
}

// Show has a client, its contacts, and who works with it.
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
		props := inertia.Props{"client": present(found), "contacts": contacts, "canEdit": p.CanEditClients()}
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
	return page.Render(r, "ClientForm", "core.nav.clients", inertia.Props{
		"client": c, "country": country, "countries": clients.Countries,
	})
}

// Store creates a client.
func Store(r *web.Request) *web.Response {
	params, err := input(r)
	if err != nil {
		return web.Fail(err)
	}

	return with(r, func(p *auth.Principal) *web.Response {
		id, err := store(r).Create(r, p, params, r.IP())
		if err != nil {
			return failure(err)
		}

		return form.Done(r, Path+"/"+id, "core.clients.created", nil)
	})
}

// Update changes a client.
func Update(r *web.Request) *web.Response {
	params, err := input(r)
	if err != nil {
		return web.Fail(err)
	}

	return change(r, "core.clients.saved", func(p *auth.Principal, id string) error {
		return store(r).Update(r, p, id, params, r.IP())
	})
}

// Archive takes a client out of the list of active ones.
func Archive(r *web.Request) *web.Response {
	return change(r, "core.clients.archived_done", func(p *auth.Principal, id string) error {
		return store(r).SetArchived(r, p, id, true, r.IP())
	})
}

// Restore brings an archived client back.
func Restore(r *web.Request) *web.Response {
	return change(r, "core.clients.restored", func(p *auth.Principal, id string) error {
		return store(r).SetArchived(r, p, id, false, r.IP())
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
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		LegalName string `json:"legalName"`
		Country   string `json:"country"`
		Document  string `json:"document"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
	}
	err := r.ValidateInto(&fields,
		rule.Field(&fields.Kind, rule.Required, rule.In(string(clients.Organization), string(clients.Person))),
		rule.Field(&fields.Name, rule.Required, rule.Max(maxName)),
		rule.Field(&fields.LegalName, rule.Max(maxName)),
		rule.Field(&fields.Country, rule.In(clients.Countries...)),
		rule.Field(&fields.Document, rule.Max(maxDocument)),
		rule.Field(&fields.Email, rule.Email, rule.Max(maxEmail)),
		rule.Field(&fields.Phone, rule.Max(maxPhone)),
	)

	return clients.Params{
		Kind: clients.Kind(fields.Kind), Name: fields.Name, LegalName: fields.LegalName, Country: fields.Country,
		Document: fields.Document, Email: fields.Email, Phone: fields.Phone,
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
	return client{c.ID, string(c.Kind), c.Name, c.LegalName, c.Country, c.Document, c.Email, c.Phone, c.Archived, c.Logo}
}

func presentContact(c *clients.Contact) contact {
	return contact{c.ID, c.Name, c.JobTitle, c.Email, c.Phone}
}

func store(r *web.Request) *clients.Store { return clients.NewStore(db.From(r).Pool()) }
