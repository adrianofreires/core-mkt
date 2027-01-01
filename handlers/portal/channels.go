package portal

import (
	"context"
	"database/sql"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/channels"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
)

// This file has the channels that a contact writes, on the page of the data of the company (EM-143).

// ChannelsPath is where they go.
const ChannelsPath = CompanyPath + "/channels"

// ChannelOf reads the form of a channel, which the team has too.
func ChannelOf(r *web.Request) (channels.Params, error) {
	var fields struct {
		Name     *string `json:"name"` // The framework turns an empty text into null.
		URL      *string `json:"url"`
		About    *string `json:"about"`
		InPortal bool    `json:"inPortal"`
		Revision int     `json:"revision"`
	}
	err := r.BindInto(&fields)
	params := channels.Params{InPortal: fields.InPortal, Revision: fields.Revision}
	for _, one := range []struct{ to, sent *string }{{&params.Name, fields.Name}, {&params.URL, fields.URL}, {&params.About, fields.About}} {
		if one.sent != nil {
			*one.to = *one.sent
		}
	}

	return params, err
}

// SaveChannel keeps a channel that the contact wrote, or changes one that the client sees.
func SaveChannel(r *web.Request) *web.Response {
	params, err := ChannelOf(r)
	if err != nil {
		return web.Fail(err)
	}
	sent, err := records.CustomOf(r)
	if err != nil {
		return web.Fail(err)
	}

	return onChannels(r, "core.channel.sent", func(ctx context.Context, out *channels.Outside) ([]modules.Invalid, error) {
		return out.Save(ctx, r.PathValue("channel"), params, sent)
	})
}

// DestroyChannel deletes one that a contact wrote.
func DestroyChannel(r *web.Request) *web.Response {
	return onChannels(r, "core.channel.deleted", func(ctx context.Context, out *channels.Outside) ([]modules.Invalid, error) {
		return nil, out.Delete(ctx, r.PathValue("channel"))
	})
}

func onChannels(r *web.Request, done string, fn func(ctx context.Context, out *channels.Outside) ([]modules.Invalid, error)) *web.Response {
	return inCompany(r, done, func(ctx context.Context, tx *sql.Tx, who modules.Who) ([]modules.Invalid, error) {
		out, err := channels.Out(tx, registry(r), who)
		if err != nil {
			return nil, err
		}

		return fn(ctx, out)
	})
}
