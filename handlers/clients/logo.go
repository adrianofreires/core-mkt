package clients

import (
	"bytes"
	"errors"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
)

// LogosPath serves the images.
const LogosPath = clients.LogosPath

// StoreLogo gives a client the image that the person chose.
func StoreLogo(r *web.Request) *web.Response {
	var fields struct {
		Logo *web.Upload `json:"logo"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	invalid := func() *web.Response {
		return form.RefuseField(r, "logo", "core.clients.logo_invalid", map[string]any{"max": clients.MaxLogoBytes >> 20})
	}
	if fields.Logo == nil || fields.Logo.Size > clients.MaxLogoBytes {
		return invalid()
	}
	file, err := fields.Logo.Open()
	if err != nil {
		return web.Fail(err)
	}
	defer file.Close()

	return with(r, func(p *auth.Principal) *web.Response {
		id := r.PathValue("client")
		err := store(r).SetLogo(r, p, id, file, r.IP())
		if errors.Is(err, clients.ErrLogoInvalid) {
			return invalid()
		}
		if err != nil {
			return failure(err)
		}

		return form.Done(r, Path+"/"+id, "core.clients.logo_saved", nil)
	})
}

// DestroyLogo takes the image of a client away.
func DestroyLogo(r *web.Request) *web.Response {
	return change(r, "core.clients.logo_removed", func(p *auth.Principal, id string) error {
		return store(r).RemoveLogo(r, p, id, r.IP())
	})
}

// Logo serves the image of a client.
func Logo(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		drawn, err := store(r).Logo(r, p, r.PathValue("client"), r.PathValue("checksum"))
		if err != nil {
			return failure(err)
		}

		// Another image has another address.
		return web.Attachment("logo.png", bytes.NewReader(drawn)).WithHeader("Content-Disposition", "inline").
			WithHeader("Content-Type", "image/png").WithHeader("Cache-Control", "private, max-age=31536000, immutable")
	})
}
