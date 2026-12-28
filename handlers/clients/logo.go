package clients

import (
	"errors"
	"io"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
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
		return form.RefuseField(r, "logo", "core.clients.logo_invalid", map[string]any{"max": picture.MaxBytes >> 20})
	}
	if fields.Logo == nil || fields.Logo.Size > picture.MaxBytes {
		return invalid()
	}
	file, err := fields.Logo.Open()
	if err != nil {
		return web.Fail(err)
	}
	defer file.Close()
	image, err := io.ReadAll(file) // The size is known by now.
	if err != nil {
		return web.Fail(err)
	}

	return with(r, func(p *auth.Principal) *web.Response {
		id := r.PathValue("client")
		err := store(r).SetLogo(r, p, id, image, r.IP())
		if errors.Is(err, picture.ErrInvalid) {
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

		return form.Image(drawn)
	})
}
