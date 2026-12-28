package settings

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// register is a kind of record that has custom fields.
type register struct {
	Key string `json:"key"`
	// Label is the key of its name, in the plural.
	Label string `json:"label"`
	Count int    `json:"count"`
	// Parts says that some of these records are inside others, which need no field.
	Parts bool `json:"parts"`
	// Target says that a field of another record may point to these.
	Target bool `json:"target"`
	// Unlisted says that there is no list for a field to be a column of.
	Unlisted bool `json:"unlisted"`
	// Secrets says that a field may be encrypted.
	Secrets bool `json:"secrets"`
	// Example is the key of a text with fields that such a record could have, when its module wrote one.
	Example string `json:"example,omitzero"`
}

func whoIn(r *web.Request, p *auth.Principal) modules.Who {
	return modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}
}

// Fields lists the custom fields of a kind of record.
func Fields(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	registry := services.From(r.Context()).Modules
	resources := registry.Registers(principal)
	if len(resources) == 0 {
		return web.Abort(http.StatusNotFound)
	}
	chosen, registers := resources[0], make([]register, len(resources))
	for i, res := range resources {
		registers[i] = register{Key: res.ListKey(), Label: res.Key(res.Module, "title"), Parts: res.Wholes != nil, Target: res.Targets(), Unlisted: res.Unlisted, Secrets: res.ListKey() == custom.SecretKey}
		if example := res.Key(res.Module, "fields_example"); services.Texts(r.Context()).Has(example) {
			registers[i].Example = example
		}
		if r.URL.Query().Get("of") == res.ListKey() {
			chosen = res
		}
	}
	props := inertia.Props{
		"locals": append([]modules.LocalKind{}, registry.LocalKinds(principal)...),
		"of":     chosen.ListKey(),
		"limits": map[string]int{"name": custom.MaxName, "help": custom.MaxHelp, "columns": custom.MaxColumns, "options": custom.MaxOptions, "fields": custom.MaxFields},
	}
	if err := registry.Within(r.Context(), db.From(r).Pool(), whoIn(r, principal), func(ctx context.Context, tx sdk.Tx) error {
		for i, res := range resources {
			fields, err := modules.FieldUses(ctx, tx, res)
			if err != nil {
				return err
			}
			for _, field := range fields {
				if !field.Off {
					registers[i].Count++
				}
			}
			if res == chosen {
				props["fields"] = fields
			}
		}
		raw, _ := modules.Core(tx)
		currency, err := custom.AgencyCurrency(ctx, raw, principal.TenantID)
		if err != nil {
			return err
		}
		props["currency"] = currency
		props["samples"], err = modules.Samples(ctx, tx, chosen, currency)

		return err
	}); err != nil {
		return web.Fail(err)
	}
	props["registers"] = registers

	return page.Settings(r, "SettingsFields", "core.settings.fields", props)
}

// StoreField creates a custom field.
func StoreField(r *web.Request) *web.Response { return saveField(r, "", "core.fields.created") }

// UpdateField changes a custom field.
func UpdateField(r *web.Request) *web.Response {
	return saveField(r, r.PathValue("field"), "core.fields.saved")
}

func saveField(r *web.Request, id, done string) *web.Response {
	var sent struct {
		custom.Field
		After *string `json:"after"` // The framework turns an empty text into null.
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	sent.ID = id
	after := ""
	if sent.After != nil {
		after = *sent.After
	}

	return changeField(r, id, sent.Key, done, func(ctx context.Context, tx sdk.Tx, _ *auth.Principal, res *modules.Resource) error {
		_, err := modules.SaveField(ctx, tx, res, sent.Field, after)

		return err
	})
}

// MoveField puts a field after another one.
func MoveField(r *web.Request) *web.Response {
	var sent struct {
		After *string `json:"after"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	after := ""
	if sent.After != nil {
		after = *sent.After
	}

	return changeField(r, r.PathValue("field"), "", "core.fields.moved", func(ctx context.Context, tx sdk.Tx, p *auth.Principal, res *modules.Resource) error {
		raw, _ := modules.Core(tx)

		return custom.Move(ctx, raw, p, res.ListKey(), r.PathValue("field"), after)
	})
}

// TurnField takes a field out of use, or brings it back.
func TurnField(r *web.Request) *web.Response {
	var sent struct {
		Enabled bool `json:"enabled"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	done := "core.fields.turned_off"
	if sent.Enabled {
		done = "core.fields.turned_on"
	}

	return changeField(r, r.PathValue("field"), "", done, func(ctx context.Context, tx sdk.Tx, p *auth.Principal, res *modules.Resource) error {
		raw, _ := modules.Core(tx)
		_, err := custom.Turn(ctx, raw, p, res.ListKey(), r.PathValue("field"), !sent.Enabled, r.IP())

		return err
	})
}

// DestroyField takes a field away for good, with its values.
func DestroyField(r *web.Request) *web.Response {
	return changeField(r, r.PathValue("field"), "", "core.fields.deleted", func(ctx context.Context, tx sdk.Tx, p *auth.Principal, res *modules.Resource) error {
		raw, _ := modules.Core(tx)
		_, err := custom.Delete(ctx, raw, p, res.ListKey(), r.PathValue("field"), r.IP())

		return err
	})
}

// changeField runs fn on the kind of record of a field, or of key for a new one, while nobody else changes its fields.
func changeField(r *web.Request, id, key, done string, fn func(context.Context, sdk.Tx, *auth.Principal, *modules.Resource) error) *web.Response {
	registry, pool := services.From(r.Context()).Modules, db.From(r).Pool()
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	who := whoIn(r, principal)
	if id != "" {
		err := registry.Within(r.Context(), pool, who, func(ctx context.Context, tx sdk.Tx) (err error) {
			raw, _ := modules.Core(tx)
			key, err = custom.KeyOf(ctx, raw, principal.TenantID, id)

			return err
		})
		if errors.Is(err, auth.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if err != nil {
			return web.Fail(err)
		}
	}
	res := registry.Find(key)
	if res == nil || !res.Customs() {
		return web.Abort(http.StatusNotFound)
	}

	return change(r, page.FieldsPath+"?of="+url.QueryEscape(key), done, nil, func(p *auth.Principal) error {
		// The functions of custom write the audit trail.
		err := registry.Change(r.Context(), pool, who, res, "", "", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
			raw, _ := modules.Core(tx)
			if err := custom.Lock(ctx, raw, p.TenantID, key); err != nil {
				return "", err
			}

			return "", fn(ctx, tx, p, res)
		})
		if errors.Is(err, sdk.ErrNotFound) {
			return auth.ErrNotFound
		}

		return err
	})
}
