// Package brand has the brand of a client (EM-87): a tab on its page, where whoever edits the client changes it, and the
// same thing, only to read, for whoever works on a task or on a project of that client.
package brand

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/brand"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	corefiles "github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// Path has the brand of the client of a record, such as /app/brand/projects.task/<task>.
const Path = records.BrandPath

// Tab is the name of the tab, and the end of its address.
const Tab = "brand"

// maxContent is the size of the largest section: one with the pictures of forty fonts.
const maxContent = 4 << 20

// View is what the page shows.
type View struct {
	*brand.Brand
	// Client is its name, for whoever reads it from a task.
	Client string `json:"client"`
	// Path is the address of this brand, for its files and its changes.
	Path  string            `json:"path"`
	Files *corefiles.Folder `json:"files"`
	// Custom are the values of the custom fields that the person sees. Fields have the form of them, for whoever may
	// change them.
	Custom []sdk.CustomValue `json:"custom"`
	Fields []sdk.Field       `json:"fields,omitempty"`
	Edits  bool              `json:"edits"`
}

func whoOf(r *web.Request) (modules.Who, error) {
	principal, err := auth.MustPrincipalFromContext(r.Context())

	return modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}, err
}

func pathOf(client string) string { return clients.Path + "/" + client + "/" + Tab }

// Of returns the brand for the page of a client, or sdk.ErrNotFound for one that the person does not see.
func Of(r *web.Request, who modules.Who, client string) (*View, error) {
	view := &View{Path: pathOf(client), Edits: who.Principal.CanEditClients()}

	return view, view.fill(r, who, client, true)
}

func (v *View) fill(r *web.Request, who modules.Who, client string, sees bool) error {
	all := services.From(r.Context())
	err := all.Modules.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) (err error) {
		store, res := brand.In(tx), all.Modules.Core(brand.Kind)
		if sees {
			if err := store.Sees(ctx, client); err != nil {
				return err
			}
		}
		if v.Brand, err = store.Read(ctx, client); err != nil {
			return err
		}
		names, err := tx.ClientsByID(ctx, client)
		if err != nil {
			return err
		}
		v.Client = names[client].Name
		values, _, err := modules.CustomValues(ctx, tx, res, client)
		if err != nil {
			return err
		}
		v.Custom = []sdk.CustomValue{}
		for _, one := range values {
			if one.Cell.Label != "core.fields.no_value" {
				v.Custom = append(v.Custom, one)
			}
		}
		if v.Edits {
			v.Fields, err = modules.CustomForm(ctx, tx, res, sdk.Target{Operation: sdk.Edit, ID: client})
		}

		return err
	})
	if err != nil {
		return err
	}
	store := files.StoreOf(r)
	if v.Edits {
		v.Files, err = store.Of(r.Context(), who, clients.BrandKey, client)
	} else {
		v.Files, err = store.Shared(r.Context(), who, clients.BrandKey, client)
	}

	return err
}

// Save changes a section. The route checks that the person edits clients.
func Save(r *web.Request) *web.Response {
	r.Body = http.MaxBytesReader(nil, r.Body, maxContent)
	var fields struct {
		Content  any `json:"content"`
		Revision int `json:"revision"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	content, err := json.Marshal(fields.Content)
	if err != nil {
		return web.Fail(err)
	}
	section := brand.Section(r.PathValue("section"))
	sent, err := records.CustomOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var made int
	if err := change(r, func(ctx context.Context, tx sdk.Tx, res *modules.Resource, client string) error {
		store := brand.In(tx)
		save := func() (string, error) {
			made, err = store.Save(ctx, client, section, fields.Revision, content)

			return client, err
		}
		if section != brand.Others {
			_, err := save()

			return err
		}
		if err := store.Sees(ctx, client); err != nil {
			return err
		}
		_, err := records.SaveWithCustom(ctx, tx, res, sdk.Target{Operation: sdk.Edit, ID: client}, sent, nil, save)

		return err
	}); err != nil {
		return records.Failure(r, err)
	}

	return saved(r, section, made)
}

func change(r *web.Request, fn func(ctx context.Context, tx sdk.Tx, res *modules.Resource, client string) error) error {
	who, err := whoOf(r)
	if err != nil {
		return err
	}
	client := r.PathValue("client")
	if !sdk.IsID(client) {
		return sdk.ErrNotFound
	}
	registry := services.From(r.Context()).Modules
	res := registry.Core(brand.Kind)

	return registry.Change(r.Context(), db.From(r).Pool(), who, res, "", "", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return "", fn(ctx, tx, res, client)
	})
}

// saved goes back to the tab and offers to take the change back. The custom fields change with the last section, and
// nothing keeps how they were, so that one has no offer.
func saved(r *web.Request, section brand.Section, revision int) *web.Response {
	path := pathOf(r.PathValue("client"))
	response := form.Done(r, path, "core.client_brand."+string(section)+"_saved", nil)
	if section == brand.Others {
		return response
	}
	undo, err := form.Text(r, "core.comments.undo", nil)
	if err != nil {
		return web.Fail(err)
	}

	return response.With("offer", map[string]any{"label": undo, "address": fmt.Sprintf("%s/%s/undo?of=%d", path, section, revision)})
}

// Undo takes back the last change to a section, if nobody else changed it since.
func Undo(r *web.Request) *web.Response {
	revision, err := strconv.Atoi(r.URL.Query().Get("of"))
	if err != nil || revision < 1 {
		return web.Abort(http.StatusNotFound)
	}
	section := brand.Section(r.PathValue("section"))
	if err := change(r, func(ctx context.Context, tx sdk.Tx, _ *modules.Resource, client string) error {
		if section == brand.Others {
			return sdk.ErrNotFound
		}

		return brand.In(tx).Undo(ctx, client, section, revision)
	}); err != nil {
		return records.Failure(r, err)
	}

	return form.Done(r, pathOf(r.PathValue("client")), "core.client_brand.undone", nil)
}

// Shared answers with the brand of the client of a record, for whoever sees that record, even if they do not see the
// client.
func Shared(r *web.Request) *web.Response {
	who, client, err := through(r)
	if err != nil {
		return records.Failure(r, err)
	}
	view := &View{Path: Path + "/" + url.PathEscape(r.PathValue("key")) + "/" + r.PathValue("record")}
	if err := view.fill(r, who, client, false); err != nil {
		return records.Failure(r, err)
	}
	view.Last = nil // Who changed it is of the page of the client.

	return web.JSON(view).WithHeader("Cache-Control", "no-store")
}

// through asks the module, as the person, for the record of the address, and returns its client.
func through(r *web.Request) (who modules.Who, client string, err error) {
	if who, err = whoOf(r); err != nil {
		return who, "", err
	}
	key, record := r.PathValue("key"), r.PathValue("record")
	if !sdk.IsID(record) {
		return who, "", sdk.ErrNotFound
	}
	err = services.From(r.Context()).Modules.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) (err error) {
		client, err = records.ClientFor(ctx, tx, key, record)

		return err
	})
	if err == nil && client == "" {
		err = sdk.ErrNotFound
	}

	return who, client, err
}

// of returns the client of the address, which is of its page or of a record.
func of(r *web.Request) (who modules.Who, client string, err error) {
	if client = r.PathValue("client"); client == "" {
		return through(r)
	}
	if who, err = whoOf(r); err != nil {
		return who, "", err
	}

	return who, client, services.From(r.Context()).Modules.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) error {
		return brand.In(tx).Sees(ctx, client)
	})
}

// File goes to a file of the brand in the storage.
func File(r *web.Request) *web.Response {
	who, client, err := of(r)
	id := r.PathValue("file")
	if err == nil && !sdk.IsID(id) {
		err = sdk.ErrNotFound
	}
	if err != nil {
		return records.Failure(r, err)
	}
	address, err := files.StoreOf(r).OpenShared(r.Context(), who, clients.BrandKey, client, id, r.URL.Query().Has("save"))
	if err != nil {
		return records.Failure(r, err)
	}

	return web.Redirect(address).WithHeader("Cache-Control", "no-store")
}

// Picture shows an SVG. The policy stops every script in it, even if somebody opens its address alone.
func Picture(r *web.Request) *web.Response {
	who, client, err := of(r)
	id := r.PathValue("file")
	if err == nil && !sdk.IsID(id) {
		err = sdk.ErrNotFound
	}
	if err != nil {
		return records.Failure(r, err)
	}
	picture, err := files.StoreOf(r).Picture(r.Context(), who, clients.BrandKey, client, id)
	if err != nil {
		return records.Failure(r, err)
	}

	return web.Attachment("logo.svg", strings.NewReader(string(picture))).WithHeader("Content-Disposition", "inline").
		WithHeader("Content-Type", "image/svg+xml").WithHeader("Cache-Control", "private, max-age=86400").
		WithHeader("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
}
