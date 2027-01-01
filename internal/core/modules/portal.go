package modules

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the records that the agency shows to its clients (EM-90). A contact never goes through the other functions
// of the registry: [Registry.AsContact] is their only way in.

// The changes that every kind of record with an [sdk.Portal] has, for one record and for many.
const (
	PortalShow = "portal_show"
	PortalHide = "portal_hide"
)

func (r *Resource) checkPortal() error {
	out := r.Portal
	switch {
	case out == nil:
		return nil
	case !slices.Contains(auth.PortalAreas, out.Area) || out.Area == auth.AreaBrand || out.Area == auth.AreaAccesses || out.Area == auth.AreaCompany || !pathRe.MatchString(out.Path) || slices.Contains(portalPaths, out.Path):
		return errors.New("Portal needs an area of the portal, and a lowercase path of its own")
	case out.Permission == "" || out.Views == nil || out.Show == nil || out.List == nil || out.Open == nil:
		return errors.New("Portal needs Permission, Views, Show, List, and Open")
	case out.Crowd != nil && r.Talk == nil, out.Exchanges() && r.Files == nil, r.Briefs == nil:
		return errors.New("Portal needs Briefs, and its Crowd needs Talk, and Files unless it has Papers")
	case out.Papers && (out.Crowd == nil || out.Holds != "" || r.Paper == nil || r.Paper.Signing == nil):
		return errors.New("a Portal with Papers needs a Crowd and a Paper with Signing, and holds nothing")
	}

	return nil
}

// portalPaths are the pages of the Core below /portal.
var portalPaths = []string{"account", "brand", "client", "files", "photo", "messages", "two-factor", "reviews", "notices", "accesses", "announcements", "to-sign", "signed", "company"}

// inPortal adds the changes that show the records to their clients, and take them back.
func (r *Resource) inPortal() {
	if r.Portal == nil {
		return
	}
	show := func(ctx context.Context, tx sdk.Tx, id string, shown bool, values sdk.Values) (string, error) {
		title, err := r.Portal.Show(ctx, tx, id, shown)
		if err != nil || !shown {
			return title, err
		}
		if r.Portal.Papers { // Whoever shows a document says whether an e-mail goes too.
			return title, r.tellAbout(ctx, tx, portal.Heard{Kind: portal.Document, Event: portal.EventShown, Quiet: values.Get("mail") != "1"}, id)
		}

		return title, r.tellClient(ctx, tx, portal.EventShown, id)
	}
	for _, one := range []struct {
		name, undo, label, done string
		shown                   bool
		icon                    sdk.Icon
	}{
		{PortalShow, PortalHide, "core.showing.show", "portal_shown", true, sdk.IconShow},
		{PortalHide, PortalShow, r.Key(r.Module, "portal_hide"), "portal_hidden", false, sdk.IconHide},
	} {
		r.Actions = append(slices.Clone(r.Actions), sdk.Action{
			Name: one.name, Permission: r.Portal.Permission, Quiet: true,
			Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
				if _, err := show(ctx, tx, id, one.shown, values); errors.Is(err, sdk.ErrUnchanged) {
					return nil // Somebody else did it first.
				} else if err != nil {
					return err
				}
				tx.Say(r.Key(r.Module, one.done), nil)
				tx.Offer(sdk.Offer{Label: "core.comments.undo", ID: id, Action: one.undo})

				return nil
			},
		})
		if r.Portal.Papers {
			continue
		}
		r.Bulk = append(slices.Clone(r.Bulk), sdk.Bulk{
			Name: one.name, Label: one.label, Title: "core.showing.many_" + one.name[len("portal_"):],
			Help: r.Key(r.Module, one.name+"_help"), Button: one.label, Icon: one.icon, Permission: r.Portal.Permission,
			Each: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
				return show(ctx, tx, id, one.shown, values)
			},
			Done: func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
				return sdk.Notice{Key: r.Key(r.Module, one.done+"_many")}, nil
			},
		})
	}
}

// tellClient leaves a notice about records that the client sees, for whoever sees them in the portal. The others are left out.
func (r *Resource) tellClient(ctx context.Context, tx sdk.Tx, event string, ids ...string) error {
	return r.tellAbout(ctx, tx, portal.Heard{Kind: portal.News, Event: event}, ids...)
}

// tellAbout is tellClient for any kind of news.
func (r *Resource) tellAbout(ctx context.Context, tx sdk.Tx, news portal.Heard, ids ...string) error {
	views, err := PortalViews(ctx, tx, r, ids...)
	if err != nil {
		return err
	}
	raw, _, who := Inside(tx)
	for _, id := range ids {
		if !views[id].Shown {
			continue
		}
		news.Client, news.Key, news.Record, news.Area = views[id].Client, r.ListKey(), id, r.Portal.Area
		if err := portal.Tell(ctx, raw, who.Principal.TenantID, news); err != nil {
			return err
		}
	}

	return nil
}

// heardAs is what the contacts hear of when a module has news about a document.
var heardAs = map[sdk.ClientNews]portal.Heard{
	sdk.NewsAmount: {Kind: portal.Amount, Event: portal.EventAmount},
	sdk.NewsEnding: {Kind: portal.Ending, Event: portal.EventEnding},
}

func (r *request) TellClient(ctx context.Context, kind, id string, news sdk.ClientNews) error {
	res, what := r.reg.byKey(r.entity(kind)), heardAs[news]
	if what.Kind == "" || res == nil || r.reg.noPortal || res.Portal == nil {
		return nil
	}

	return res.tellAbout(ctx, r, what, id)
}

func (r *request) ClientsHear(ctx context.Context, kind string, news sdk.ClientNews) (hear bool, err error) {
	res, what := r.reg.byKey(r.entity(kind)), heardAs[news]
	if what.Kind == "" || res == nil || res.Portal == nil {
		return false, nil
	}
	if hear, err = r.InPortal(ctx, res.Portal.Area); err != nil || !hear {
		return false, err
	}
	err = rls.AsSystem(ctx, r.tx, func() error {
		off, err := messages.Off(ctx, r.tx, r.tenant())
		hear = !slices.Contains(off, what.Kind.Template())

		return err
	})

	return hear, err
}

// WithoutPortal returns the same modules for a server whose portal is closed: nothing says that a record could be shown.
func (r *Registry) WithoutPortal() *Registry {
	closed := *r
	closed.noPortal = true
	closed.resources = make([]*Resource, len(r.resources))
	of := func(name string) bool { return name == PortalShow || name == PortalHide }
	for i, res := range r.resources {
		if res.Portal == nil && (res.Review == nil || res.Review.Client == nil) && res.Paying == nil {
			closed.resources[i] = res

			continue
		}
		without := *res
		without.Portal = nil
		if res.Review != nil {
			review := *res.Review
			review.Client = nil
			without.Review = &review
		}
		without.Actions = slices.DeleteFunc(slices.Clone(res.Actions), func(action sdk.Action) bool { return of(action.Name) })
		without.Bulk = slices.DeleteFunc(slices.Clone(res.Bulk), func(action sdk.Bulk) bool { return action.Outward || of(action.Name) })
		closed.resources[i] = &without
	}

	return &closed
}

// Current returns the same kind of record in this registry. The addresses are of the full one, also while the portal is closed.
func (r *Registry) Current(res *Resource) *Resource {
	if own := r.byKey(res.ListKey()); own != nil {
		return own
	}

	return res
}

// PortalViews says what the client sees of records that the person of tx sees.
func PortalViews(ctx context.Context, tx sdk.Tx, res *Resource, ids ...string) (map[string]sdk.PortalView, error) {
	if res.Portal == nil || len(ids) == 0 {
		return nil, nil
	}

	return res.Portal.Views(ctx, tx, ids...)
}

// ReadsClients reports whether the person of who may read what the clients write about a kind of record.
func (r *Registry) ReadsClients(tx *sql.Tx, who Who, res *Resource) bool {
	return res.Portal != nil && res.Portal.Reads(r.inside(tx, who, res.Module))
}

// PortalViewsIn is [PortalViews] inside a transaction of the Core.
func (r *Registry) PortalViewsIn(ctx context.Context, tx *sql.Tx, who Who, res *Resource, ids ...string) (map[string]sdk.PortalView, error) {
	return PortalViews(ctx, r.inside(tx, who, res.Module), res, ids...)
}

// Inward returns the records inside those of res that the portal also has, or nil.
func (r *Registry) Inward(res *Resource) *Resource {
	if res.Portal == nil || res.Portal.Holds == "" {
		return nil
	}

	return r.Sibling(res, res.Portal.Holds)
}

// Outward returns the kind of record of the portal that has those of res inside, or nil.
func (r *Registry) Outward(res *Resource) *Resource {
	return r.which(func(other *Resource) bool {
		return other.Module == res.Module && other.Portal != nil && other.Portal.Holds == res.Kind
	})
}

// ofContact reports whether a contact reaches a kind of record: the agency opened the area, somebody opened it to the
// contact, and the module is on.
func (r *Registry) ofContact(ctx context.Context, tx *sql.Tx, who Who, res *Resource) (is bool, err error) {
	if res == nil || res.Portal == nil {
		return false, nil
	}

	return r.reaches(ctx, tx, who, res.Portal.Area, res.Module)
}

// reaches is ofContact for an area and a module.
func (r *Registry) reaches(ctx context.Context, tx *sql.Tx, who Who, area, module string) (is bool, err error) {
	if !who.Principal.SeesArea(area) {
		return false, nil
	}
	err = rls.AsSystem(ctx, tx, func() error {
		on, err := r.enabled(ctx, tx, who.Principal.TenantID)
		is = slices.Contains(on, module)

		return err
	})

	return is, err
}

// InPortal returns the kinds of records that a contact reaches, in the order of the menu.
func (r *Registry) InPortal(ctx context.Context, tx *sql.Tx, who Who) (all []*Resource, err error) {
	for _, res := range r.resources {
		is, err := r.ofContact(ctx, tx, who, res)
		if err != nil {
			return nil, err
		}
		if is {
			all = append(all, res)
		}
	}

	return all, nil
}

// PortalAreas returns the areas of the portal that the agency of the person can open, without those of modules that are off.
func (r *Registry) PortalAreas(p *auth.Principal) []string {
	return slices.DeleteFunc(slices.Clone(auth.PortalAreas), func(area string) bool {
		if !r.OpensArea(area) {
			return true
		}
		off := false
		for _, res := range r.resources {
			if res.Portal != nil && res.Portal.Area == area || res.Review != nil && res.Review.Client != nil && res.Review.Client.Area == area {
				if slices.Contains(p.Modules, res.Module) || slices.Contains(r.fixed(), res.Module) {
					return false
				}
				off = true
			}
		}

		return off
	})
}

// OpensArea reports whether this server has an area of the portal, whatever the agency chose.
func (r *Registry) OpensArea(area string) bool {
	res := r.which(func(res *Resource) bool { return res.Area == area })

	return res == nil || res.On == nil || res.On()
}

// PortalAt returns the kind of record that has an address below /portal, or nil.
func (r *Registry) PortalAt(path string) *Resource {
	return r.which(func(res *Resource) bool { return res.Portal != nil && res.Portal.Path == path })
}

// AsContact runs fn in a transaction of a contact, who has an account in the portal or came by a link, with the policies that show them only what the agency showed to their
// client. Whatever they may not reach is sdk.ErrNotFound.
func (r *Registry) AsContact(ctx context.Context, db *sql.DB, who Who, readOnly bool, fn func(ctx context.Context, tx *sql.Tx) error) error {
	p := who.Principal
	if p.ActorType != sdk.ActorClientUser && p.ActorType != sdk.ActorGuestToken || p.PartyID == "" {
		return sdk.ErrNotFound
	}

	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), db, &sql.TxOptions{ReadOnly: readOnly}, fn)
}

// outsider is the transaction that a module gets for a contact. What reads as the system, or changes something, is closed.
type outsider struct{ *request }

var errOutside = errors.New("modules: a contact never reads as the agency, and never changes a record")

func (outsider) WholeAgency(context.Context, func() error) error             { return errOutside }
func (outsider) Exec(context.Context, string, ...any) (int64, error)         { return 0, errOutside }
func (outsider) Team(context.Context) ([]sdk.Person, error)                  { return nil, errOutside }
func (outsider) Clients(context.Context) ([]sdk.Client, error)               { return nil, errOutside }
func (outsider) FindClients(context.Context, string) ([]string, error)       { return nil, errOutside }
func (outsider) Tags(context.Context) ([]sdk.Tag, error)                     { return nil, errOutside }
func (outsider) Spent(context.Context, string) (map[string]int64, error)     { return nil, errOutside }
func (outsider) FindByTag(context.Context, string, string) ([]string, error) { return nil, errOutside }
func (outsider) WithTag(context.Context, string, ...string) ([]string, error) {
	return nil, errOutside
}

func (outsider) People(context.Context, ...string) (map[string]sdk.Person, error) {
	return nil, errOutside
}

func (outsider) ClientsByID(context.Context, ...string) (map[string]sdk.Client, error) {
	return nil, errOutside
}

func (outsider) Others(context.Context, string, ...string) (map[string]sdk.Other, error) {
	return nil, errOutside
}

func (outsider) TagsOf(context.Context, string, ...string) (map[string][]sdk.Tag, error) {
	return nil, errOutside
}

func (outsider) FieldsOf(context.Context, string, ...string) (map[string]string, error) {
	return nil, errOutside
}

// ListOut returns the records of a kind that a contact sees. tx is of [Registry.AsContact].
func (r *Registry) ListOut(ctx context.Context, tx *sql.Tx, who Who, res *Resource, q sdk.PortalQuery) (*sdk.PortalList, error) {
	if is, err := r.ofContact(ctx, tx, who, res); err != nil || !is {
		return nil, errors.Join(err, sdk.ErrNotFound)
	}

	return res.Portal.List(ctx, outsider{r.inside(tx, who, res.Module)}, q)
}

// OpenOut returns one record that a contact sees, or sdk.ErrNotFound. Everything about a record in the portal starts here.
func (r *Registry) OpenOut(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string) (*sdk.PortalItem, error) {
	is, err := r.ofContact(ctx, tx, who, res)
	if err != nil {
		return nil, err
	}
	if !is || !sdk.IsID(id) {
		return nil, sdk.ErrNotFound
	}

	return res.Portal.Open(ctx, outsider{r.inside(tx, who, res.Module)}, id)
}

// CustomOut returns the custom fields of a record that the clients see, with a value. The caller has opened the record as
// the contact.
func (r *Registry) CustomOut(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string) ([]sdk.CustomValue, error) {
	run := r.inside(tx, who, res.Module)
	c, err := run.customs(ctx, res)
	if err != nil {
		return nil, err
	}
	found, err := custom.Read(ctx, tx, who.Principal.TenantID, res.ListKey(), id)
	if err != nil {
		return nil, err
	}
	values := []sdk.CustomValue{}
	for _, field := range custom.Out(c.all) {
		if value := found[id][field.ID]; len(value) > 0 {
			values = append(values, sdk.CustomValue{Name: field.Name, Cell: c.cell(field, value), Wide: !field.Kind.Listed()})
		}
	}

	return values, nil
}

// FormOut returns the custom fields that a client fills in, with what the record has, or as a new one without an ID. The
// caller has checked that the contact reaches the record. The secret ones are never among them.
func (r *Registry) FormOut(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string) ([]sdk.Field, error) {
	c, err := r.inside(tx, who, res.Module).customs(ctx, res)
	if err != nil {
		return nil, err
	}
	now := map[string]map[string][]string{}
	if id != "" {
		if now, err = custom.Read(ctx, tx, who.Principal.TenantID, res.ListKey(), id); err != nil {
			return nil, err
		}
	}
	fields := []sdk.Field{}
	for _, field := range custom.Out(c.all) {
		value := now[id][field.ID]
		if len(value) == 0 && id == "" {
			value = c.usable(field, field.Default)
		}
		input, err := c.input(ctx, field, value)
		if err != nil {
			return nil, err
		}
		fields = append(fields, input)
	}

	return fields, nil
}

// SaveOut keeps what a client filled in, with the values that [CheckForm] checked against those of [Registry.FormOut].
func (r *Registry) SaveOut(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string, values sdk.Values) error {
	c, err := r.inside(tx, who, res.Module).customs(ctx, res)
	if err != nil {
		return err
	}
	found, err := custom.Read(ctx, tx, who.Principal.TenantID, res.ListKey(), id)
	if err != nil {
		return err
	}
	changes := []custom.Change{}
	for _, field := range custom.Out(c.all) {
		had, next := found[id][field.ID], kept(field, values[field.Input()])
		if values.Has(field.Input()) && !slices.Equal(had, next) {
			changes = append(changes, custom.Change{Record: id, Field: field.ID, From: had, To: next})
		}
	}

	return custom.Write(ctx, tx, who.Principal.TenantID, res.ListKey(), "", changes)
}

// FieldsOut returns the names of the custom fields of a kind of record that the clients see.
func (r *Registry) FieldsOut(ctx context.Context, tx *sql.Tx, who Who, res *Resource) ([]string, error) {
	all, err := custom.Fields(ctx, tx, who.Principal.TenantID, res.ListKey())
	names := []string{}
	for _, field := range custom.Out(all) {
		names = append(names, field.Name)
	}

	return names, err
}

// TellTeam tells who works on a record what its client did there. tx is of the system.
func (r *Registry) TellTeam(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string, notice sdk.NoticeKind) error {
	to, err := res.Portal.Crowd(ctx, r.inside(tx, who, res.Module), id)
	if err != nil {
		return fmt.Errorf("modules: who hears the client: %w", err)
	}

	return Leave(ctx, tx, who.Principal.TenantID, res.Module, Told{Actor: who.Principal.MembershipID, Events: []Event{
		{Module: res.Module, Event: sdk.Event{Notice: notice, Kind: res.Kind, ID: id, To: to}},
	}})
}

// OutField is a custom field that a client sees, with what it has, which may be nothing. Name is that of its input.
type OutField struct {
	Name, Title string
	Value       []string
	Cell        sdk.Cell
}

// FieldsWith returns every custom field of a record that the clients see, also those without a value. The caller has checked
// that who sees the record.
func (r *Registry) FieldsWith(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string) ([]OutField, error) {
	c, found, err := r.outOf(ctx, tx, who, res, id)
	all := []OutField{}
	if err != nil {
		return nil, err
	}
	for _, field := range custom.Out(c.all) {
		all = append(all, OutField{field.Input(), field.Name, found[field.ID], c.cell(field, found[field.ID])})
	}

	return all, nil
}

func (r *Registry) outOf(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string) (*customs, map[string][]string, error) {
	c, err := r.inside(tx, who, res.Module).customs(ctx, res)
	if err != nil {
		return nil, nil, err
	}
	found, err := custom.Read(ctx, tx, who.Principal.TenantID, res.ListKey(), id)

	return c, found[id], err
}

// WantedOut reads what a client wants in some of the custom fields that they see. It returns what is not there yet, as they
// wrote it and as people read it, and what is wrong with it.
func (r *Registry) WantedOut(ctx context.Context, tx *sql.Tx, who Who, res *Resource, id string, sent sdk.Values) (sdk.Values, map[string]sdk.Cell, []Invalid, error) {
	wants, cells, inputs := sdk.Values{}, map[string]sdk.Cell{}, []sdk.Field{}
	c, found, err := r.outOf(ctx, tx, who, res, id)
	if err != nil {
		return nil, nil, nil, err
	}
	some := slices.DeleteFunc(custom.Out(c.all), func(field custom.Field) bool { return !sent.Has(field.Input()) })
	for _, field := range some {
		input, err := c.input(ctx, field, found[field.ID])
		if err != nil {
			return nil, nil, nil, err
		}
		inputs = append(inputs, input)
	}
	values, wrong := CheckForm(inputs, sent)
	for _, field := range some {
		if next := kept(field, values[field.Input()]); !slices.Equal(next, found[field.ID]) {
			wants[field.Input()], cells[field.Input()] = values[field.Input()], c.cell(field, next)
		}
	}

	return wants, cells, wrong, nil
}
