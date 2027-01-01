package clients

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/portal"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/channels"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has where a client publishes, such as its Instagram (EM-143). The routes check that whoever changes something edits
// clients.

func readChannels(r *web.Request, who modules.Who, fn func(context.Context, sdk.Tx, *channels.Store) error) error {
	all := services.From(r.Context())

	return all.Modules.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) error {
		return fn(ctx, tx, channels.In(tx, all.Modules))
	})
}

func countChannels(r *web.Request, who modules.Who, client string) (count int, err error) {
	err = readChannels(r, who, func(ctx context.Context, _ sdk.Tx, store *channels.Store) error {
		count, err = store.Count(ctx, client)

		return err
	})

	return count, err
}

func (s *sheet) channels(r *web.Request) error {
	p := s.who.Principal

	return readChannels(r, s.who, func(ctx context.Context, tx sdk.Tx, store *channels.Store) error {
		all, fills, err := store.List(ctx, s.client.ID)
		if err != nil {
			return err
		}
		s.props["channels"] = all
		if !services.From(r.Context()).Portal.Exists() {
			return nil
		}
		open, err := tx.InPortal(ctx, auth.AreaCompany)
		s.props["channelsOut"] = map[string]any{
			"open": open, "fills": fills, "previews": open && p.CanPreviewPortal() && !s.client.Archived, "settings": p.CanManageAgency(),
		}

		return err
	})
}

// channelHistory has the changes to the custom fields of the channels, as changes to the client.
func channelHistory(ctx context.Context, tx sdk.Tx, registry *modules.Registry, client string) ([]modules.PastCustom, error) {
	all, _, err := channels.In(tx, registry).List(ctx, client)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, one := range all {
		ids = append(ids, one.ID)
	}
	changes, err := modules.CustomHistory(ctx, tx, registry.Core(channels.Kind), ids...)
	for i := range changes {
		changes[i].Record = client
	}

	return changes, err
}

// CreateChannel has the channels of a client, with the form for a new one.
func CreateChannel(r *web.Request) *web.Response { return editChannel(r, "") }

// EditChannel has the channels of a client, with the form of one of them.
func EditChannel(r *web.Request) *web.Response { return editChannel(r, r.PathValue("channel")) }

func editChannel(r *web.Request, id string) *web.Response {
	return show(r, tabChannels, func(s *sheet) error {
		if err := s.channels(r); err != nil {
			return err
		}
		target := sdk.Target{Operation: sdk.Create}
		var shown *channels.Channel
		if id != "" {
			target = sdk.Target{Operation: sdk.Edit, ID: id}
			all, _ := s.props["channels"].([]channels.Channel)
			for i := range all {
				if all[i].ID == id {
					shown = &all[i]
				}
			}
			if shown == nil {
				return auth.ErrNotFound
			}
		}

		return readChannels(r, s.who, func(ctx context.Context, tx sdk.Tx, _ *channels.Store) error {
			custom, err := modules.CustomForm(ctx, tx, services.From(r.Context()).Modules.Core(channels.Kind), target)
			s.props["editing"] = map[string]any{"channel": shown, "networks": channels.Networks(), "custom": custom}

			return err
		})
	})
}

// changeChannels runs fn in a transaction that may change the channels.
func changeChannels(r *web.Request, done string, fn func(context.Context, sdk.Tx, *channels.Store, *modules.Resource, string) error) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	all, client := services.From(r.Context()), r.PathValue("client")
	res := all.Modules.Core(channels.Kind)
	if err := all.Modules.Change(r.Context(), db.From(r).Pool(), who, res, "", "", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return "", fn(ctx, tx, channels.In(tx, all.Modules), res, client)
	}); err != nil {
		return records.Failure(r, err)
	}

	return form.Done(r, Path+"/"+client+"/"+tabChannels, done, nil)
}

// StoreChannel keeps a new channel.
func StoreChannel(r *web.Request) *web.Response {
	return saveChannel(r, sdk.Target{Operation: sdk.Create})
}

// UpdateChannel changes a channel.
func UpdateChannel(r *web.Request) *web.Response {
	return saveChannel(r, sdk.Target{Operation: sdk.Edit, ID: r.PathValue("channel")})
}

func saveChannel(r *web.Request, target sdk.Target) *web.Response {
	params, err := portal.ChannelOf(r)
	if err != nil {
		return web.Fail(err)
	}
	sent, err := records.CustomOf(r)
	if err != nil {
		return web.Fail(err)
	}

	return changeChannels(r, "core.channel.saved", func(ctx context.Context, tx sdk.Tx, store *channels.Store, res *modules.Resource, client string) error {
		if target.Operation == sdk.Edit && !sdk.IsID(target.ID) {
			return sdk.ErrNotFound
		}
		id, invalid, err := store.Save(ctx, client, target.ID, params)
		if err != nil {
			return err
		}
		// What is wrong takes everything back, so the order does not matter to anybody.
		_, err = records.SaveWithCustom(ctx, tx, res, target, sent, invalid, func() (string, error) { return id, nil })

		return err
	})
}

// DestroyChannel deletes a channel.
func DestroyChannel(r *web.Request) *web.Response {
	return changeChannels(r, "core.channel.deleted", func(ctx context.Context, _ sdk.Tx, store *channels.Store, _ *modules.Resource, client string) error {
		return store.Delete(ctx, client, r.PathValue("channel"))
	})
}

// ShowChannel puts a channel in the portal, or takes it back.
func ShowChannel(r *web.Request) *web.Response {
	return turnChannels(r, "core.channel.shown", "core.channel.hidden", func(ctx context.Context, store *channels.Store, client string, on bool) error {
		return store.Show(ctx, client, r.PathValue("channel"), on)
	})
}

// LetFillChannels lets the contacts of a client write its channels in the portal, or not any more.
func LetFillChannels(r *web.Request) *web.Response {
	return turnChannels(r, "core.channel.filling_on", "core.channel.filling_off", func(ctx context.Context, store *channels.Store, client string, on bool) error {
		return store.Let(ctx, client, on)
	})
}

func turnChannels(r *web.Request, turnedOn, turnedOff string, fn func(ctx context.Context, store *channels.Store, client string, on bool) error) *web.Response {
	var fields struct {
		On bool `json:"on"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	done := turnedOff
	if fields.On {
		done = turnedOn
	}

	return changeChannels(r, done, func(ctx context.Context, _ sdk.Tx, store *channels.Store, _ *modules.Resource, client string) error {
		return fn(ctx, store, client, fields.On)
	})
}
