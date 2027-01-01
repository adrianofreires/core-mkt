package clients

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/brand"
	"github.com/adrianofreires/core-mkt/handlers/comments"
	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/settings"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// The page of a client has tabs, and each one has an address. Those of the Core have these names, and those of a module
// the path of its records (EM-82).
const (
	tabProfile  = ""
	tabContacts = "contacts"
	tabBrand    = brand.Tab
	tabChannels = "channels"
	tabFiles    = "files"
	tabComments = "comments"
	tabNotes    = "notes"
	tabAccesses = "accesses"
	tabHistory  = "history"
)

// tab is a part of the page of a client that the person may open.
type tab struct {
	Name string `json:"name"`
	// Label and Group are keys of texts.
	Label string `json:"label"`
	Group string `json:"group"`
	// Count is how much is there, or nil.
	Count *int `json:"count,omitempty"`
}

// sheet is what every tab has, while the page is made.
type sheet struct {
	who      modules.Who
	client   client
	contacts []contact
	resource *modules.Resource
	props    inertia.Props
}

// Show has the first tab of a client. An address with a comment, which notices have, goes to the tab of the comments.
func Show(r *web.Request) *web.Response {
	if query := r.URL.Query(); query.Has("comment") || query.Has("talk") {
		return web.Redirect(Path + "/" + r.PathValue("client") + "/" + tabComments + "?" + query.Encode())
	}

	return show(r, tabProfile, func(s *sheet) error { return errors.Join(s.profile(r), s.company(r)) })
}

// Tab has another tab of a client. It answers 404 for one that does not exist, and also for one that the person may not
// see, or whose module the agency turned off.
func Tab(r *web.Request) *web.Response {
	name := r.PathValue("tab")

	return show(r, name, func(s *sheet) (err error) {
		switch id := s.client.ID; name {
		case tabContacts:
			return s.listContacts(r)
		case tabBrand:
			s.props["brand"], err = brand.Of(r, s.who, id)
		case tabChannels:
			return s.channels(r)
		case tabFiles:
			s.props["files"], err = files.StoreOf(r).Of(r.Context(), s.who, clients.ClientTags, id)
		case tabComments:
			s.props["talk"], err = comments.Of(r, s.who, clients.ClientTags, id)
		case tabNotes:
			return s.notes(r)
		case tabAccesses:
			return s.accesses(r)
		case tabHistory:
			return s.history(r)
		default:
			s.props["children"], err = records.ListOf(r, s.who, s.resource, records.OfClient(id))
		}

		return err
	})
}

// show makes a tab: fill adds what only it has.
func show(r *web.Request, name string, fill func(*sheet) error) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	s := &sheet{who: who, props: inertia.Props{"tab": name}}
	err = s.head(r, name)
	if err == nil {
		err = fill(s)
	}
	if errors.Is(err, auth.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return records.Failure(r, err)
	}

	return page.Render(r, "Client", "core.nav.clients", s.props)
}

// head has what is above every tab, and finds the one that the address names.
func (s *sheet) head(r *web.Request, name string) error {
	p, id := s.who.Principal, r.PathValue("client")
	found, err := store(r).Find(r, p, id)
	if err != nil {
		return err
	}
	s.client = present(found)
	registry := services.From(r.Context()).Modules
	works := records.OfClients(registry, p)
	known := name == tabProfile || name == tabContacts || name == tabBrand || name == tabChannels || name == tabFiles || name == tabComments || name == tabNotes || name == tabHistory || name == tabAccesses && seesAccesses(r, p)
	for _, resource := range works {
		if resource.Path == name {
			s.resource, known = resource, true
		}
	}
	if !known {
		return auth.ErrNotFound
	}

	people, err := store(r).Contacts(r, p, id)
	if err != nil {
		return err
	}
	s.contacts = make([]contact, len(people))
	var main *contact
	for i := range people {
		s.contacts[i] = presentContact(&people[i])
		if people[i].Main {
			main = &s.contacts[i]
		}
	}
	tabs, err := s.tabs(r, works)
	if err != nil {
		return err
	}
	agency, err := settings.NewStore(db.From(r).Pool()).Agency(r, p)
	if err != nil {
		return err
	}
	custom, missing, err := customOf(r, s.who, id)
	if err != nil {
		return err
	}
	s.props["client"], s.props["main"], s.props["tabs"], s.props["canEdit"] = s.client, main, tabs, p.CanEditClients()
	s.props["agencyWays"] = map[string]string{"locale": agency.Locale, "currency": agency.Currency, "timeZone": agency.TimeZone}
	s.props["missing"], s.props["papers"] = missing, papersOf(registry, s.who, s.client)
	if name == tabProfile {
		s.props["custom"] = custom
	}

	return nil
}

// tabs are those that the person may open, in groups. A module that is off, or that they may not read, has none.
func (s *sheet) tabs(r *web.Request, works []*modules.Resource) ([]tab, error) {
	const register, work, talk = "core.client.group_register", "core.client.group_work", "core.client.group_talk"
	id, contacts := s.client.ID, len(s.contacts)
	places, err := countChannels(r, s.who, id)
	if err != nil {
		return nil, err
	}
	all := []tab{
		{Name: tabProfile, Label: "core.client.tab_profile", Group: register},
		{Name: tabContacts, Label: "core.clients.contacts", Group: register, Count: &contacts},
		{Name: tabBrand, Label: "core.client_brand.tab", Group: register},
		{Name: tabChannels, Label: "core.channel.tab", Group: register, Count: &places},
	}
	for _, resource := range works {
		count, err := records.CountOf(r, s.who, resource, records.OfClient(id))
		if err != nil {
			return nil, err
		}
		all = append(all, tab{Name: resource.Path, Label: records.TitleOf(resource), Group: work, Count: &count})
	}
	stored, err := files.Count(r, s.who, clients.ClientTags, id)
	if err != nil {
		return nil, err
	}
	all = append(all, tab{Name: tabFiles, Label: "core.files.title", Group: work, Count: &stored})
	said, err := comments.Count(r, s.who, clients.ClientTags, id)
	if err != nil {
		return nil, err
	}
	notes, err := store(r).Notes(r, s.who.Principal, id)
	if err != nil {
		return nil, err
	}
	kept := len(notes)

	all = append(all,
		tab{Name: tabComments, Label: "core.client.tab_comments", Group: talk, Count: &said},
		tab{Name: tabNotes, Label: "core.client.tab_notes", Group: talk, Count: &kept})
	if seesAccesses(r, s.who.Principal) {
		var stored int
		if err := read(r, s.who, func(ctx context.Context, _ sdk.Tx, store *accesses.Store) (err error) {
			stored, err = store.Count(ctx, id)

			return err
		}); err != nil {
			return nil, err
		}
		all = append(all, tab{Name: tabAccesses, Label: "core.access.tab", Group: talk, Count: &stored})
	}

	return append(all, tab{Name: tabHistory, Label: "core.history.title", Group: talk}), nil
}

func (s *sheet) profile(r *web.Request) (err error) {
	p, id := s.who.Principal, s.client.ID
	if s.props["tags"], err = tagChoices(r); err != nil {
		return err
	}
	workers, err := store(r).Workers(r, p, id)
	if err != nil {
		return err
	}
	s.props["workers"] = append([]string{}, workers...)
	if !p.CanAssignClients() {
		return nil
	}
	team, err := store(r).Colleagues(r, p, id)
	if err != nil {
		return err
	}
	colleagues := make([]colleague, len(team))
	for i, c := range team {
		colleagues[i] = colleague{c.MembershipID, c.Name, c.Email, string(c.DataScope), c.Assigned}
	}
	s.props["team"] = colleagues

	return nil
}

func (s *sheet) listContacts(r *web.Request) (err error) {
	s.props["contacts"] = s.contacts
	if s.props["portal"], err = s.portalOf(r); err != nil {
		return err
	}
	s.props["tags"], err = tagChoices(r)

	return err
}

func (s *sheet) notes(r *web.Request) (err error) {
	id := s.client.ID
	if s.props["about"], err = notices.Of(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, s.who, clients.ClientTags, id); err != nil {
		return err
	}
	kept, err := store(r).Notes(r, s.who.Principal, id)
	shown := []map[string]any{}
	for _, note := range kept {
		shown = append(shown, map[string]any{"id": note.ID, "body": note.Body, "at": note.At})
	}
	s.props["notes"] = shown

	return err
}

func (s *sheet) history(r *web.Request) error {
	changes, older, err := store(r).History(r, s.who.Principal, s.client.ID)
	if err != nil {
		return err
	}
	shown := presentHistory(changes, older)
	if err := addCustom(r, s.who, s.client.ID, s.contacts, &shown); err != nil {
		return err
	}
	err = addAccesses(r, s.who, s.client.ID, &shown)
	s.props["history"] = shown

	return err
}

// StoreNote keeps a note that only the person reads.
func StoreNote(r *web.Request) *web.Response {
	var fields struct {
		Body string `json:"body"`
	}
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}

	return changeNotes(r, "core.client.note_saved", func(p *auth.Principal, id string) error {
		return store(r).AddNote(r, p, id, fields.Body)
	})
}

// DestroyNote deletes a note of the person.
func DestroyNote(r *web.Request) *web.Response {
	return changeNotes(r, "core.client.note_deleted", func(p *auth.Principal, id string) error {
		return store(r).DeleteNote(r, p, id, r.PathValue("note"))
	})
}

func changeNotes(r *web.Request, done string, fn func(p *auth.Principal, id string) error) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		id := r.PathValue("client")
		err := fn(p, id)
		if refused, ok := errors.AsType[*sdk.FieldError](err); ok {
			return form.RefuseField(r, refused.Field, refused.Key, refused.Values)
		}
		if err != nil {
			return failure(err)
		}

		return form.Done(r, Path+"/"+id+"/"+tabNotes, done, nil)
	})
}
