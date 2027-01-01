package channels

import (
	"context"
	"database/sql"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/corrections"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the channels in the portal, beside the data of the company. A contact sees those that the agency shows and, where
// the agency lets them, writes them without waiting for anybody. The team hears of it.

// noticeKind is what the team hears. package notices has its texts.
const noticeKind sdk.NoticeKind = "channels_changed"

// Outside is the channels of a client for one of its contacts, inside a transaction of [modules.Registry.AsContact].
type Outside struct {
	book
	reg *modules.Registry
	res *modules.Resource
}

// Out returns sdk.ErrNotFound for whoever does not see the data of the company. A link to approve something never does.
func Out(tx *sql.Tx, reg *modules.Registry, who modules.Who) (*Outside, error) {
	p := who.Principal
	if p.ActorType != sdk.ActorClientUser || !p.SeesArea(auth.AreaCompany) {
		return nil, sdk.ErrNotFound
	}

	return &Outside{book{tx, who, p.PartyID, true}, reg, reg.Core(Kind)}, nil
}

// Page is what the portal shows.
type Page struct {
	Channels []Channel `json:"channels"`
	// Fills says that the contact may write them, and then the rest is there.
	Fills    bool      `json:"fills"`
	Networks []Network `json:"networks"`
	// Custom are the fields that the agency lets the client fill in, by the ID of each channel, and of a new one without any.
	Custom map[string][]sdk.Field `json:"custom"`
}

// Page returns nil when there is nothing for the contact to see or do.
func (o *Outside) Page(ctx context.Context) (*Page, error) {
	page := &Page{Networks: []Network{}, Custom: map[string][]sdk.Field{}}
	var err error
	if page.Fills, err = o.fills(ctx); err != nil {
		return nil, err
	}
	if page.Channels, err = o.list(ctx); err != nil {
		return nil, err
	}
	if !page.Fills && len(page.Channels) == 0 {
		return nil, nil
	}
	for i := range page.Channels {
		if page.Channels[i].Custom, err = o.reg.CustomOut(ctx, o.tx, o.who, o.res, page.Channels[i].ID); err != nil {
			return nil, err
		}
	}
	if !page.Fills {
		return page, nil
	}
	page.Networks = Networks()
	for _, one := range append([]Channel{{}}, page.Channels...) {
		if page.Custom[one.ID], err = o.reg.FormOut(ctx, o.tx, o.who, o.res, one.ID); err != nil {
			return nil, err
		}
	}

	return page, nil
}

// writes returns sdk.ErrNotFound unless the agency lets the contact write.
func (o *Outside) writes(ctx context.Context, id string) error {
	if o.who.Principal.IsPreview || id != "" && !sdk.IsID(id) {
		return sdk.ErrNotFound
	}
	on, err := o.fills(ctx)
	if err == nil && !on {
		err = sdk.ErrNotFound
	}

	return err
}

// Save creates a channel, without an ID, or changes one that the client sees. It returns what is wrong with the form instead, if
// anything.
func (o *Outside) Save(ctx context.Context, id string, params Params, sent sdk.Values) ([]modules.Invalid, error) {
	if err := o.writes(ctx, id); err != nil {
		return nil, err
	}
	// The agency does not take a field from the portal while this saves.
	if err := custom.Lock(ctx, o.tx, o.tenant(), o.res.ListKey()); err != nil {
		return nil, err
	}
	// Before it reads the custom fields of a channel: this is what finds out whether the client sees it.
	if _, err := o.hold(ctx, id); err != nil {
		return nil, err
	}
	inputs, err := o.reg.FormOut(ctx, o.tx, o.who, o.res, id)
	if err != nil {
		return nil, err
	}
	values, wrong := modules.CheckForm(inputs, sent)
	if len(wrong) > 0 {
		return append(wrong, params.clean().check()...), nil
	}
	id, wrong, err = o.save(ctx, id, params)
	if err != nil || len(wrong) > 0 {
		return wrong, err
	}
	if err := o.reg.SaveOut(ctx, o.tx, o.who, o.res, id, values); err != nil {
		return nil, err
	}

	return nil, o.tell(ctx)
}

// Delete erases a channel that a contact wrote. Only the agency deletes its own.
func (o *Outside) Delete(ctx context.Context, id string) error {
	if id == "" {
		return sdk.ErrNotFound
	}
	if err := o.writes(ctx, id); err != nil {
		return err
	}
	before, err := o.hold(ctx, id)
	if err != nil {
		return err
	}
	if !before.FromClient {
		return sdk.ErrNotFound
	}
	if err := o.remove(ctx, before); err != nil {
		return err
	}

	return o.tell(ctx)
}

// tell leaves a notice for who takes care of the client.
func (o *Outside) tell(ctx context.Context) error {
	return o.system(ctx, func() error {
		to, err := corrections.Circle(ctx, o.tx, o.tenant(), o.client)
		if err != nil {
			return err
		}

		return modules.Leave(ctx, o.tx, o.tenant(), modules.CoreID, modules.Told{Actor: o.who.Principal.MembershipID, Events: []modules.Event{
			{Module: modules.CoreID, Event: sdk.Event{Notice: noticeKind, Kind: "client", ID: o.client, To: to}},
		}})
	})
}
