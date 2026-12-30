package records

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/tags"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// libraryRoutes adds the screens of the templates of a module: see sdk.Library. Each one checks the permission.
func (p pages) libraryRoutes(route *routing.Router) {
	base := page.LibraryPath(p.Resource)
	route.Get(base, p.templates)
	route.Get(base+"/{shelf}/new", p.template)
	route.Get(base+"/{shelf}/edit/{template}", p.template)
	route.Post(base+"/{shelf}", p.saveTemplate)
	route.Put(base+"/{shelf}/{template}", p.saveTemplate)
	route.Post(base+"/{shelf}/{template}/copy", p.changeTemplate("template_copied", p.Library.Copy))
	route.Delete(base+"/{shelf}/{template}", p.changeTemplate("template_deleted", p.Library.Delete))
}

// shelf returns the one of the address, or the first one when the address has none.
func (p pages) shelf(name string) (sdk.Shelf, bool) {
	if name == "" {
		return p.Library.Shelves[0], true
	}
	at := slices.IndexFunc(p.Library.Shelves, func(shelf sdk.Shelf) bool { return shelf.Name == name })
	if at < 0 {
		return sdk.Shelf{}, false
	}

	return p.Library.Shelves[at], true
}

// shelfOf also reads the ID of a template, which is empty for a new one.
func (p pages) shelfOf(r *web.Request) (shelf sdk.Shelf, id string, ok bool) {
	id = r.PathValue("template")
	shelf, ok = p.shelf(r.PathValue("shelf"))

	return shelf, id, ok && (id == "" || sdk.IsID(id))
}

func (p pages) templates(r *web.Request) *web.Response {
	open, ok := p.shelf(r.URL.Query().Get("shelf"))
	if !ok {
		open = p.Library.Shelves[0]
	}
	var list []sdk.Template
	counts := map[string]int{}
	return p.read(r, func(ctx context.Context, tx sdk.Tx) error {
		if !tx.Can(p.Library.Permission) {
			return sdk.ErrNotFound
		}
		for _, shelf := range p.Library.Shelves {
			all, err := p.Library.List(ctx, tx, shelf.Name)
			if err != nil {
				return err
			}
			if counts[shelf.Name] = len(all); shelf.Name == open.Name {
				list = all
			}
		}

		return nil
	}, func(who modules.Who) *web.Response {
		type tab struct {
			Name  string   `json:"name"`
			Icon  sdk.Icon `json:"icon"`
			Count int      `json:"count"`
			// Use opens the form of a new record, which gets the ID of the template at the end.
			Use string `json:"use,omitempty"`
		}
		shelves := []tab{}
		for _, shelf := range p.Library.Shelves {
			one := tab{Name: shelf.Name, Icon: shelf.Icon, Count: counts[shelf.Name]}
			if kind := p.starting(r, shelf); kind != nil && who.Principal.HasPermission(kind.Write) {
				one.Use = pages{kind}.path() + "/new?" + sdk.TemplateField + "="
				if kind.Inline {
					one.Use = pages{kind}.path() + "?new=1&" + sdk.TemplateField + "="
				}
			}
			shelves = append(shelves, one)
		}

		letterhead := ""
		if p.Paper != nil && who.Principal.CanManageAgency() {
			letterhead = page.PapersPath
		}

		return page.Settings(r, "Templates", p.key("templates"), p.about(r, who), inertia.Props{
			"shelves": shelves, "shelf": open.Name, "list": list, "address": page.LibraryPath(p.Resource), "letterhead": letterhead,
		})
	})
}

// starting is the kind of record that starts with the templates of a shelf, or nil.
func (p pages) starting(r *web.Request, shelf sdk.Shelf) *modules.Resource {
	switch shelf.Kind {
	case "":
		return nil
	case p.Kind:
		return p.Resource
	}

	return services.From(r.Context()).Modules.Sibling(p.Resource, shelf.Kind)
}

func (p pages) template(r *web.Request) *web.Response {
	shelf, id, ok := p.shelfOf(r)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	var name string
	var fields []sdk.Field
	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if !tx.Can(p.Library.Permission) {
			return sdk.ErrNotFound
		}
		name, fields, err = p.Library.Form(ctx, tx, shelf.Name, id)

		return err
	}, func(who modules.Who) *web.Response {
		return page.Settings(r, "Template", p.key("templates"), p.about(r, who), inertia.Props{
			"shelf": shelf.Name, "id": id, "name": name, "fields": fields, "address": page.LibraryPath(p.Resource), "colors": tags.Suggested,
		})
	})
}

func (p pages) saveTemplate(r *web.Request) *web.Response {
	shelf, id, ok := p.shelfOf(r)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	sent, err := valuesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	next := page.LibraryPath(p.Resource) + "?shelf=" + shelf.Name
	if id != "" {
		next = page.LibraryPath(p.Resource) + "/" + shelf.Name + "/edit/" + id
	}

	var name string
	var outcome modules.Outcome
	return p.change(r, p.Library.Permission, "template_saved", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		_, fields, err := p.Library.Form(ctx, tx, shelf.Name, id)
		if err != nil {
			return "", err
		}
		values, invalid := modules.CheckForm(fields, sent)
		if len(invalid) > 0 {
			return "", refusal(invalid)
		}
		name, err = p.Library.Save(ctx, tx, shelf.Name, id, values)
		outcome.Details = map[string]any{"shelf": shelf.Name, "name": name}

		return id, err
	}, func() *web.Response {
		return form.Done(r, next, "core.templates.saved", map[string]any{"name": name})
	})
}

// changeTemplate answers for a change that needs nothing but the template.
func (p pages) changeTemplate(action string, run func(ctx context.Context, tx sdk.Tx, shelf, id string) (string, error)) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		shelf, id, ok := p.shelfOf(r)
		if !ok {
			return web.Abort(http.StatusNotFound)
		}
		var name string
		var outcome modules.Outcome
		return p.change(r, p.Library.Permission, action, &outcome, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
			name, err = run(ctx, tx, shelf.Name, id)
			outcome.Details = map[string]any{"shelf": shelf.Name, "name": name}

			return id, err
		}, func() *web.Response {
			return form.Done(r, page.LibraryPath(p.Resource)+"?shelf="+shelf.Name, "core.templates."+action, map[string]any{"name": name})
		})
	}
}
