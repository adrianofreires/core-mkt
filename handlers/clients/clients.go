// Package clients has the pages of the agency's clients and of their contacts.
package clients

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/settings"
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
	maxZone     = 80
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
	Website   string `json:"website"`
	// Address is in Country. Locale, Currency, and TimeZone are empty when they are those of the agency.
	Address  clients.Address `json:"address"`
	Locale   string          `json:"locale"`
	Currency string          `json:"currency"`
	TimeZone string          `json:"timeZone"`
	Archived bool            `json:"archived"`
	// Logo is the address of the image, or empty.
	Logo string `json:"logo"`
	// Groups are IDs, and GroupNames their names.
	Groups     []string  `json:"groups"`
	GroupNames []string  `json:"groupNames"`
	Tags       []string  `json:"tags"`
	Since      time.Time `json:"since"`
}

type contact struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	JobTitle string   `json:"jobTitle"`
	Email    string   `json:"email"`
	Phone    string   `json:"phone"`
	Locale   string   `json:"locale"`
	Tags     []string `json:"tags"`
	// Main is who speaks for the client, and Photo the address of the image, or empty.
	Main  bool   `json:"main"`
	Photo string `json:"photo"`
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

// Create has the form for a new client, which starts as the agency chose.
func Create(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response { return edit(r, p, nil) })
}

// Edit has the form of a client.
func Edit(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		found, err := store(r).Find(r, p, r.PathValue("client"))
		if err != nil {
			return failure(err)
		}
		shown := present(found)

		return edit(r, p, &shown)
	})
}

func edit(r *web.Request, p *auth.Principal, c *client) *web.Response {
	tags, err := tagChoices(r)
	if err != nil {
		return web.Fail(err)
	}
	agency, err := settings.NewStore(db.From(r).Pool()).Agency(r, p)
	if err != nil {
		return web.Fail(err)
	}
	rules, groups, err := store(r).FormChoices(r, p)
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

	packs, err := PacksOf(r)
	if err != nil {
		return web.Fail(err)
	}
	// One that the agency no longer uses stays only for the client that has it.
	offered := append([]string{agency.Currency}, agency.Currencies...)
	if c != nil {
		offered = currencies.With(offered, c.Currency)
	}

	return page.Render(r, "ClientForm", "core.nav.clients", inertia.Props{
		"client": c, "countries": clients.Countries, "tags": tags, "custom": custom, "groups": groups,
		"start":    map[string]string{"kind": cmp.Or(rules.Kind, string(clients.Organization)), "country": cmp.Or(rules.Country, services.From(r.Context()).Modules.Home(p, agency.Country))},
		"required": rules.Required, "agencyWays": agency, "currencies": offered, "locales": i18n.Core().Locales(),
		"mayManage": p.CanManageAgency(), "packs": packs,
	})
}

// Store creates a client.
func Store(r *web.Request) *web.Response {
	params, err := input(r)
	if err != nil {
		return web.Fail(err)
	}

	var id string
	return save(r, directory.Client, sdk.Target{Operation: sdk.Create}, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) ([]modules.Invalid, error) {
		return unmet(ctx, tx, r, p, "", &params)
	}, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) (_ string, err error) {
		id, err = clients.Create(ctx, tx, p, params, r.IP())

		return id, err
	}, func() *web.Response { return form.Done(r, Path+"/"+id+"/"+tabContacts, "core.clients.created", nil) })
}

// Update changes a client.
func Update(r *web.Request) *web.Response {
	params, err := input(r)
	if err != nil {
		return web.Fail(err)
	}

	id := r.PathValue("client")
	return save(r, directory.Client, sdk.Target{Operation: sdk.Edit, ID: id}, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) ([]modules.Invalid, error) {
		return unmet(ctx, tx, r, p, id, &params)
	}, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) (string, error) {
		return id, clients.Update(ctx, tx, p, id, params, r.IP())
	}, func() *web.Response { return form.Done(r, Path+"/"+id, "core.clients.saved", nil) })
}

// unmet returns the fields that the agency requires and nobody filled, and the numbers that do not check. It writes the
// others as the country of the client does. id is empty for a new one.
func unmet(ctx context.Context, tx *sql.Tx, r *web.Request, p *auth.Principal, id string, params *clients.Params) ([]modules.Invalid, error) {
	missing, err := clients.Unmet(ctx, tx, p, id, *params)
	if err != nil {
		return nil, err
	}
	var before *clients.Params
	if id != "" {
		found, err := clients.Get(ctx, tx, p, id)
		if err != nil {
			return nil, err
		}
		before = &found.Params
	}
	invalid := services.From(r.Context()).Modules.CheckNumbers(p, params, before)
	for _, field := range missing {
		invalid = append(invalid, modules.Invalid{Field: field, Key: "core.form.required"})
	}

	return invalid, nil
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
		Website   string   `json:"website"`
		Locale    string   `json:"locale"`
		Currency  string   `json:"currency"`
		TimeZone  string   `json:"timeZone"`
		Groups    []string `json:"groups"`
		Tags      []string `json:"tags"`
		clients.Address
	}
	at := &fields.Address
	err := r.ValidateInto(&fields,
		rule.Field(&fields.Kind, rule.Required, rule.In(string(clients.Organization), string(clients.Person))),
		rule.Field(&fields.Name, rule.Required, rule.Max(maxName)),
		rule.Field(&fields.LegalName, rule.Max(maxName)),
		rule.Field(&fields.Country, rule.In(clients.Countries...)),
		rule.Field(&fields.Document, rule.Max(maxDocument)),
		rule.Field(&fields.Email, rule.Email, rule.Max(maxEmail)),
		rule.Field(&fields.Phone, rule.Max(maxPhone)),
		rule.Field(&fields.Website, rule.Max(clients.MaxWebsite)),
		rule.Field(&fields.TimeZone, rule.Max(maxZone)),
		rule.Field(&at.Street, rule.Max(clients.MaxAddress)),
		rule.Field(&at.Number, rule.Max(clients.MaxAddress)),
		rule.Field(&at.Extra, rule.Max(clients.MaxAddress)),
		rule.Field(&at.District, rule.Max(clients.MaxAddress)),
		rule.Field(&at.City, rule.Max(clients.MaxAddress)),
		rule.Field(&at.Region, rule.Max(clients.MaxAddress)),
		rule.Field(&at.PostalCode, rule.Max(clients.MaxAddress)),
		rule.Field(&fields.Tags, rule.Max(sdk.MaxTags), rule.Each(rule.Required, rule.Max(sdk.MaxTagName))),
	)

	return clients.Params{
		Kind: clients.Kind(fields.Kind), Name: fields.Name, LegalName: fields.LegalName, Country: fields.Country,
		Document: fields.Document, Email: fields.Email, Phone: fields.Phone, Website: fields.Website, Address: fields.Address,
		Locale: fields.Locale, Currency: fields.Currency, TimeZone: fields.TimeZone, Groups: fields.Groups, Tags: fields.Tags,
	}, err
}

// change runs fn on the client of the route and goes back to its page with the message done.
func change(r *web.Request, done string, fn func(p *auth.Principal, id string) error) *web.Response {
	return changeTab(r, "", done, fn)
}

func changeTab(r *web.Request, tab, done string, fn func(p *auth.Principal, id string) error) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		id := r.PathValue("client")
		if err := fn(p, id); err != nil {
			return failure(err)
		}

		return form.Done(r, Path+"/"+id+tab, done, nil)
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
	return client{
		ID: c.ID, Kind: string(c.Kind), Name: c.Name, LegalName: c.LegalName, Country: c.Country, Document: c.Document, Email: c.Email, Phone: c.Phone,
		Website: c.Website, Address: c.Address, Locale: c.Locale, Currency: c.Currency, TimeZone: c.TimeZone, Archived: c.Archived, Logo: c.Logo,
		Groups: c.Groups, GroupNames: c.GroupNames, Tags: c.Tags, Since: c.Since,
	}
}

func presentContact(c *clients.Contact) contact {
	return contact{c.ID, c.Name, c.JobTitle, c.Email, c.Phone, c.Locale, c.Tags, c.Main, c.Face}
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
