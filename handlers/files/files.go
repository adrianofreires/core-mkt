// Package files receives what the team does with the files of records (EM-86). The pages of the records show them, and the
// browser sends and opens each one in the storage: none of them passes through here.
package files

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is where the pages send files.
const Path = "/app/files"

// StoreOf returns the store of this server.
func StoreOf(r *web.Request) *files.Store {
	all := services.From(r.Context())

	return &files.Store{DB: db.From(r).Pool(), Reg: all.Modules, Disk: all.Disk}
}

// Count is how many files a record has, for whoever sees it.
func Count(r *web.Request, who modules.Who, key, id string) (count int, err error) {
	registry := services.From(r.Context()).Modules
	err = registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) error {
		count, err = CountIn(ctx, r, tx, key, id)

		return err
	})

	return count, err
}

// CountIn is [Count] inside a transaction of the person.
func CountIn(ctx context.Context, r *web.Request, tx sdk.Tx, key, id string) (int, error) {
	raw, who := modules.Core(tx)

	return StoreOf(r).Count(ctx, raw, who, key, id)
}

func with(r *web.Request, refuse func(*files.Refused) *web.Response, fn func(modules.Who) (*web.Response, error)) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	response, err := fn(modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()})
	if refused, ok := errors.AsType[*files.Refused](err); ok {
		return refuse(refused)
	}
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return response
}

func on(r *web.Request, refuse func(*files.Refused) *web.Response, fn func(who modules.Who, id string) (*web.Response, error)) *web.Response {
	return with(r, refuse, func(who modules.Who) (*web.Response, error) {
		id := r.PathValue("file")
		if !sdk.IsID(id) {
			return nil, sdk.ErrNotFound
		}

		return fn(who, id)
	})
}

// said answers a request of the script of the page, which shows the message beside the file.
func said(r *web.Request) func(*files.Refused) *web.Response {
	return func(refused *files.Refused) *web.Response {
		message, err := form.Text(r, refused.Key, refused.Values)
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(map[string]string{"message": message}).WithStatus(http.StatusUnprocessableEntity)
	}
}

func field(r *web.Request, name string) func(*files.Refused) *web.Response {
	return func(refused *files.Refused) *web.Response {
		return form.RefuseField(r, name, refused.Key, refused.Values)
	}
}

func text(value *string) string { // The framework turns an empty text into null.
	if value == nil {
		return ""
	}

	return *value
}

// Start answers where the browser sends a file.
func Start(r *web.Request) *web.Response {
	return with(r, said(r), func(who modules.Who) (*web.Response, error) {
		var fields struct {
			Key  string  `json:"key"`
			ID   string  `json:"id"`
			Name *string `json:"name"`
			Size int64   `json:"size"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if !sdk.IsID(fields.ID) {
			return nil, sdk.ErrNotFound
		}
		sending, err := StoreOf(r).Start(r.Context(), who, fields.Key, fields.ID, text(fields.Name), fields.Size)

		return web.JSON(sending), err
	})
}

// Sent says that the storage has the whole file.
func Sent(r *web.Request) *web.Response {
	return on(r, said(r), func(who modules.Who, id string) (*web.Response, error) {
		return web.NoContent(), StoreOf(r).Sent(r.Context(), who, id)
	})
}

// Copy puts a file in the tray of the person, to start another record with it (EM-88).
func Copy(r *web.Request) *web.Response {
	return on(r, said(r), func(who modules.Who, id string) (*web.Response, error) {
		file, err := StoreOf(r).Copy(r.Context(), who, id)

		return web.JSON(file), err
	})
}

// Link keeps the address of a file that is somewhere else.
func Link(r *web.Request) *web.Response {
	return with(r, field(r, "url"), func(who modules.Who) (*web.Response, error) {
		var fields struct {
			Key  string  `json:"key"`
			ID   string  `json:"id"`
			URL  *string `json:"url"`
			Name *string `json:"name"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if !sdk.IsID(fields.ID) {
			return nil, sdk.ErrNotFound
		}

		return back(r, "core.files.link_saved", nil, StoreOf(r).Link(r.Context(), who, fields.Key, fields.ID, text(fields.URL), text(fields.Name)))
	})
}

func back(r *web.Request, key string, values map[string]any, err error) (*web.Response, error) {
	if err != nil {
		return nil, err
	}
	message, err := form.Text(r, key, values)

	return web.Back().With("status", message), err
}

// Update gives another name to a file.
func Update(r *web.Request) *web.Response {
	return on(r, field(r, "name"), func(who modules.Who, id string) (*web.Response, error) {
		var fields struct {
			Name *string `json:"name"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}

		return web.Back(), StoreOf(r).Rename(r.Context(), who, id, text(fields.Name))
	})
}

// Destroy deletes a file, and offers to bring it back.
func Destroy(r *web.Request) *web.Response {
	return on(r, field(r, "form"), func(who modules.Who, id string) (*web.Response, error) {
		name, err := StoreOf(r).Delete(r.Context(), who, id)
		if err != nil || name == "" {
			return web.Back(), err
		}
		undo, err := form.Text(r, "core.comments.undo", nil)
		if err != nil {
			return nil, err
		}
		response, err := back(r, "core.files.deleted", map[string]any{"name": name}, nil)
		if err != nil {
			return nil, err
		}

		return response.With("offer", map[string]any{"label": undo, "address": Path + "/" + id + "/restore"}), nil
	})
}

// Reveal shows a file to the client of its record, or takes it back, and offers to undo it (EM-90).
func Reveal(r *web.Request) *web.Response {
	return on(r, field(r, "form"), func(who modules.Who, id string) (*web.Response, error) {
		var fields struct {
			Shown bool `json:"shown"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if _, err := StoreOf(r).Reveal(r.Context(), who, id, fields.Shown); err != nil {
			return nil, err
		}
		key := "core.showing.file_hidden"
		if fields.Shown {
			key = "core.showing.file_shown"
		}

		return back(r, key, nil, nil)
	})
}

// Restore brings back a deleted file.
func Restore(r *web.Request) *web.Response {
	return on(r, field(r, "form"), func(who modules.Who, id string) (*web.Response, error) {
		return back(r, "core.files.restored", nil, StoreOf(r).Restore(r.Context(), who, id))
	})
}

// Open goes to the file in the storage, with an address that works for a short time.
func Open(r *web.Request) *web.Response {
	return on(r, said(r), func(who modules.Who, id string) (*web.Response, error) {
		address, err := StoreOf(r).Open(r.Context(), who, id, r.URL.Query().Has("save"))
		if err != nil {
			return nil, err
		}

		return web.Redirect(address).WithHeader("Cache-Control", "no-store"), nil
	})
}
