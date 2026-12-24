// Package records has the screens of the modules' records: the list, one record, and its form. The
// module says what they show (sdk.Resource), and the pages here are the same for all of them.
package records

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// maxQuery is the longest search or filter that a list accepts.
const maxQuery = 100

// pages answers for one kind of record.
type pages struct{ *modules.Resource }

// Routes adds the screens of every module, for whoever signed in. A person who may not read a kind of
// record, or whose agency turned the module off, gets 404.
func Routes(route *routing.Router, registry *modules.Registry) {
	for _, resource := range registry.Resources() {
		p := pages{resource}
		route.Middleware(middleware.RequireModule{Permission: resource.Read}).Group(func(route *routing.Router) {
			route.Get(p.path(), p.index)
			route.Get(p.path()+"/{record}", p.show)
			// Each action has its own permission, which run checks.
			route.Post(p.path()+"/{record}/actions/{action}", p.run)
			if resource.Export != nil {
				route.Get(p.path()+"/{record}/export", p.export)
			}
			route.Middleware(middleware.RequireModule{Permission: resource.Write}).Group(func(route *routing.Router) {
				route.Get(p.path()+"/new", p.create)
				route.Post(p.path(), p.store)
				route.Get(p.path()+"/{record}/edit", p.edit)
				route.Put(p.path()+"/{record}", p.update)
				route.Get(p.path()+"/{record}/copy", p.copy)
				route.Post(p.path()+"/{record}/copy", p.storeCopy)
				if resource.SetStatus != nil {
					route.Put(p.path()+"/{record}/status", p.setStatus)
				}
			})
		})
	}
}

// MenuItem is a page of a module in the sidebar.
type MenuItem struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	// Label is the key of its text.
	Label string   `json:"label"`
	Icon  sdk.Icon `json:"icon"`
}

// Menu lists the kinds of records that a person reads.
func Menu(registry *modules.Registry, principal *auth.Principal) []MenuItem {
	items := []MenuItem{}
	for _, resource := range registry.Resources() {
		if principal.HasPermission(resource.Read) {
			items = append(items, MenuItem{resource.Path, pages{resource}.path(), resource.Key(resource.Module, "title"), resource.Icon})
		}
	}

	return items
}

func (p pages) path() string { return "/app/" + p.Path }

func (p pages) key(name string) string { return p.Key(p.Module, name) }

func (p pages) index(r *web.Request) *web.Response {
	query := sdk.ListQuery{Filters: map[string]string{}}
	for name, values := range r.URL.Query() {
		value := clean(values[0])
		if len(value) > maxQuery*4 { // Bytes: enough for any search of maxQuery characters.
			value = ""
		}
		switch name {
		case "search":
			query.Search = strings.TrimSpace(value)
		case "after":
			if sdk.IsID(value) {
				query.After = value
			}
		default:
			query.Filters[name] = value
		}
	}

	var list *sdk.List
	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		list, err = p.List(ctx, tx, query)

		return err
	}, func(who modules.Who) *web.Response {
		return p.render(r, who, "RecordList", inertia.Props{
			"list": list, "search": query.Search, "laterPage": query.After != "",
		})
	})
}

func (p pages) show(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}

	var record *sdk.Record
	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		record, err = p.Show(ctx, tx, id, r.URL.Query().Get("tab"))

		return err
	}, func(who modules.Who) *web.Response {
		return p.render(r, who, "Record", inertia.Props{"id": id, "record": record, "exports": p.Exports})
	})
}

func (p pages) create(r *web.Request) *web.Response { return p.form(r, sdk.Create) }
func (p pages) edit(r *web.Request) *web.Response   { return p.form(r, sdk.Edit) }
func (p pages) copy(r *web.Request) *web.Response   { return p.form(r, sdk.Copy) }

func (p pages) form(r *web.Request, operation sdk.Operation) *web.Response {
	target, ok := targetOf(r, operation)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	var fields []sdk.Field
	var title string
	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if target.ID != "" {
			record, err := p.Show(ctx, tx, target.ID, "")
			if err != nil {
				return err
			}
			title = record.Title
		}
		fields, err = p.Form(ctx, tx, target)

		return err
	}, func(who modules.Who) *web.Response {
		return p.render(r, who, "RecordForm", inertia.Props{
			"operation": operation, "id": target.ID, "title": title, "fields": fields,
		})
	})
}

func (p pages) store(r *web.Request) *web.Response     { return p.save(r, sdk.Create) }
func (p pages) update(r *web.Request) *web.Response    { return p.save(r, sdk.Edit) }
func (p pages) storeCopy(r *web.Request) *web.Response { return p.save(r, sdk.Copy) }

func (p pages) save(r *web.Request, operation sdk.Operation) *web.Response {
	target, ok := targetOf(r, operation)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	sent, err := valuesOf(r)
	if err != nil {
		return web.Fail(err)
	}

	var id string
	action, done := "created", "created"
	switch operation {
	case sdk.Edit:
		action, done = "saved", "saved"
	case sdk.Copy:
		action = "copied"
	}
	return p.change(r, p.Write, action, func(ctx context.Context, tx sdk.Tx) (string, error) {
		// The same fields that the person saw, with the choices that they have.
		fields, err := p.Form(ctx, tx, target)
		if err != nil {
			return "", err
		}
		values, invalid := modules.CheckForm(fields, sent)
		if len(invalid) > 0 {
			return "", refusal(invalid)
		}
		id, err = p.Save(ctx, tx, target, values)

		return id, err
	}, func() *web.Response { return form.Done(r, p.path()+"/"+id, p.key(done), nil) })
}

func (p pages) setStatus(r *web.Request) *web.Response {
	var fields struct {
		Status string `json:"status"`
	}
	if err := r.ValidateInto(&fields, rule.Field(&fields.Status, rule.Required)); err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("record")
	at := slices.IndexFunc(p.Statuses, func(status sdk.Status) bool { return status.Value == fields.Status })
	if !sdk.IsID(id) || at < 0 {
		return web.Abort(http.StatusNotFound)
	}

	var title string
	return p.change(r, p.Write, "status_changed", func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		title, err = p.SetStatus(ctx, tx, id, fields.Status)

		return id, err
	}, func() *web.Response {
		label, err := form.Text(r, p.Statuses[at].Label, nil)
		if err != nil {
			return web.Fail(err)
		}

		return back(r, "core.records.status_saved", map[string]any{"name": title, "status": label})
	})
}

func (p pages) run(r *web.Request) *web.Response {
	id, name := r.PathValue("record"), r.PathValue("action")
	at := slices.IndexFunc(p.Actions, func(action sdk.Action) bool { return action.Name == name })
	if !sdk.IsID(id) || at < 0 {
		return web.Abort(http.StatusNotFound)
	}
	values, err := valuesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	action := p.Actions[at]

	return p.change(r, action.Permission, action.Name, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return id, action.Run(ctx, tx, id, values)
	}, func() *web.Response { return back(r, p.key(action.Name+"_done"), nil) })
}

// render adds what the three pages share. The browser composes the keys of the texts from "texts".
func (p pages) render(r *web.Request, who modules.Who, component string, props inertia.Props) *web.Response {
	return page.Render(r, component, p.key("title"), inertia.Props{
		"path": p.path(), "texts": p.key(""), "statuses": p.Statuses, "canWrite": who.Principal.HasPermission(p.Write),
	}, props)
}

func (p pages) read(r *web.Request, fn func(context.Context, sdk.Tx) error, done func(modules.Who) *web.Response) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := services.From(r.Context()).Modules.Read(r.Context(), db.From(r).Pool(), who, p.Resource, fn); err != nil {
		return failure(r, err)
	}

	return done(who)
}

func (p pages) change(r *web.Request, permission, action string, fn func(context.Context, sdk.Tx) (string, error), done func() *web.Response) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := services.From(r.Context()).Modules.Change(r.Context(), db.From(r).Pool(), who, p.Resource, permission, action, fn); err != nil {
		return failure(r, err)
	}

	return done()
}

func whoOf(r *web.Request) (modules.Who, error) {
	principal, err := auth.MustPrincipalFromContext(r.Context())

	return modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}, err
}

func targetOf(r *web.Request, operation sdk.Operation) (sdk.Target, bool) {
	id := r.PathValue("record")

	return sdk.Target{Operation: operation, ID: id}, operation == sdk.Create || sdk.IsID(id)
}

// valuesOf reads the fields of a form, each one as a list.
func valuesOf(r *web.Request) (sdk.Values, error) {
	var sent struct {
		// The framework turns an empty text into null.
		Values map[string][]*string `json:"values"`
	}
	if err := r.BindInto(&sent); err != nil {
		return nil, err
	}
	fields := sdk.Values{}
	for name, values := range sent.Values {
		for _, value := range values {
			if value != nil {
				fields[name] = append(fields[name], clean(*value))
			}
		}
	}

	return fields, nil
}

// clean drops what PostgreSQL does not store in a text.
func clean(text string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", "")
}

// refusal carries every value that a form refused out of the transaction, which ends without changes.
type refusal []modules.Invalid

func (refusal) Error() string { return "records: the form has invalid values" }

// failure answers 404 for what the person may not see, as if it did not exist (ADR-01).
func failure(r *web.Request, err error) *web.Response {
	if invalid, ok := errors.AsType[refusal](err); ok {
		var messages validation.Errors
		for _, one := range invalid {
			message, err := form.Text(r, one.Key, one.Values)
			if err != nil {
				return web.Fail(err)
			}
			messages.Add(one.Field, message)
		}

		return web.InvalidErrors(messages)
	}
	if refused, ok := errors.AsType[*sdk.FieldError](err); ok {
		return form.RefuseField(r, refused.Field, refused.Key, nil)
	}
	if errors.Is(err, sdk.ErrNotFound) || errors.Is(err, sdk.ErrOutOfScope) {
		return web.Abort(http.StatusNotFound)
	}

	return web.Fail(err)
}

func back(r *web.Request, key string, values map[string]any) *web.Response {
	message, err := form.Text(r, key, values)
	if err != nil {
		return web.Fail(err)
	}

	return web.Back().With("status", message)
}
