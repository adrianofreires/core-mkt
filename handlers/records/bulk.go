package records

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// FiltersPath keeps the filters that people save.
const FiltersPath = "/app/filters"

// leftNames is how many records of each reason have a name in the answer. The others are only counted.
const leftNames = 6

// bulk is a change to many records, as the screen shows it. The texts are keys.
type bulk struct {
	Name   string   `json:"name"`
	Label  string   `json:"label"`
	Title  string   `json:"title"`
	Help   string   `json:"help,omitempty"`
	Button string   `json:"button"`
	Icon   sdk.Icon `json:"icon"`
	Danger bool     `json:"danger,omitzero"`
	Only   string   `json:"only,omitempty"`
}

// bulks are the changes that a person may choose. The export comes before what takes records away.
func (p pages) bulks(r *web.Request, who modules.Who) []bulk {
	offered := []bulk{}
	exported := p.ExportMany == nil
	for _, action := range p.here(r).Bulk {
		if !p.Offers(who.Principal, action) {
			continue
		}
		if !exported && (action.Danger || action.Only != "") {
			offered, exported = append(offered, exportOf(p)), true
		}
		one := bulk{action.Name, action.Label, action.Title, action.Help, action.Button, action.Icon, action.Danger, action.Only}
		if one.Button == "" {
			one.Button = sdk.DefaultButton
		}
		offered = append(offered, one)
	}
	if !exported {
		offered = append(offered, exportOf(p))
	}

	return offered
}

func exportOf(p pages) bulk {
	return bulk{
		Name: modules.ExportMany, Label: "core.records.export_action", Title: "core.records.export", Help: p.ExportHelp,
		Button: "core.bulk.export", Icon: sdk.IconExport,
	}
}

// ids answers with the records of every page of a list, for "select all".
func (p pages) ids(r *web.Request) *web.Response {
	query := queryOf(r)
	query.After = ""
	for name, values := range r.URL.Query() {
		if with, ok := strings.CutPrefix(name, "with."); ok {
			delete(query.Filters, name)
			if !sdk.IsID(values[0]) {
				return web.Abort(http.StatusNotFound)
			}
			if query.With == nil {
				query.With = map[string]string{}
			}
			query.With[with] = values[0]
		}
	}
	var found []string

	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		found, err = p.Matching(ctx, tx, query, modules.MaxBulk)

		return err
	}, func(modules.Who) *web.Response { return web.JSON(map[string]any{"ids": found}) })
}

// left are the records that stay out for the same reason.
type left struct {
	Why   string   `json:"why"`
	Count int      `json:"count"`
	Names []string `json:"names"`
	IDs   []string `json:"ids"`
}

func leftBy(r *web.Request, records []sdk.Left) ([]left, error) {
	groups := []left{}
	for _, record := range records {
		why, err := form.Text(r, record.Why.Key, record.Why.Values)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(groups, func(group left) bool { return group.Why == why })
		if at < 0 {
			at, groups = len(groups), append(groups, left{Why: why, Names: []string{}})
		}
		group := &groups[at]
		group.Count, group.IDs = group.Count+1, append(group.IDs, record.ID)
		if record.Title != "" && len(group.Names) < leftNames {
			group.Names = append(group.Names, record.Title)
		}
	}

	return groups, nil
}

// many checks a change to many records, or runs it. The answer says which ones stay out, and why.
func (p pages) many(r *web.Request) *web.Response {
	var sent struct {
		Action string   `json:"action"`
		IDs    []string `json:"ids"`
		// Null while the dialog only asks for its fields. The framework turns an empty text into null.
		Values  *map[string][]*string `json:"values"`
		Check   bool                  `json:"check"`
		Confirm int                   `json:"confirm"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	var values sdk.Values
	if sent.Values != nil {
		values = cleanValues(*sent.Values)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}

	var result modules.BulkResult
	if sent.Action == modules.ExportMany && sent.Check {
		result, err = p.checkExport(r, who, sent.IDs)
	} else {
		result, err = services.From(r.Context()).Modules.Bulk(r.Context(), db.From(r).Pool(), who, p.Resource, sent.Action, sent.IDs, values, sent.Check, sent.Confirm)
	}
	if err != nil {
		return failure(r, err)
	}

	answer := map[string]any{"fields": result.Fields, "count": result.Count, "seen": result.Seen}
	errors := map[string]string{}
	for _, invalid := range result.Invalid {
		if errors[invalid.Field], err = form.Text(r, invalid.Key, invalid.Values); err != nil {
			return web.Fail(err)
		}
	}
	answer["errors"] = errors
	if answer["left"], err = leftBy(r, result.Left); err != nil {
		return web.Fail(err)
	}
	if result.Notice.Key != "" && (sent.Check || result.Count > 0) {
		records, err := form.Text(r, p.key("count"), map[string]any{"count": result.Count})
		if err != nil {
			return web.Fail(err)
		}
		said := map[string]any{"records": records, "count": result.Count}
		maps.Copy(said, result.Notice.Values)
		if answer["notice"], err = form.Text(r, result.Notice.Key, said); err != nil {
			return web.Fail(err)
		}
	}

	return web.JSON(answer)
}

func (p pages) checkExport(r *web.Request, who modules.Who, ids []string) (result modules.BulkResult, err error) {
	if !p.exportable(ids) {
		return result, sdk.ErrNotFound
	}
	err = services.From(r.Context()).Modules.Read(r.Context(), db.From(r).Pool(), who, p.Resource, func(ctx context.Context, tx sdk.Tx) error {
		out, err := p.ExportMany(ctx, tx, ids, false)
		if err != nil {
			return err
		}
		result.Left = out.Left
		for _, table := range out.Tables {
			result.Count += len(table.Rows)
		}

		return nil
	})

	return result, err
}

func (p pages) exportable(ids []string) bool {
	return p.ExportMany != nil && len(ids) > 0 && len(ids) <= modules.MaxBulk && !slices.ContainsFunc(ids, func(id string) bool { return !sdk.IsID(id) })
}

// exportMany downloads the chosen records. The browser itself sends the form, because the answer is a file.
func (p pages) exportMany(r *web.Request) *web.Response {
	var sent struct {
		IDs    string `json:"ids"`
		Format string `json:"format"`
		// Custom adds the custom fields.
		Custom string `json:"custom"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	ids := strings.Split(sent.IDs, ",")
	if !p.exportable(ids) || !slices.Contains([]string{"csv", "json", "pdf"}, sent.Format) {
		return web.Abort(http.StatusNotFound)
	}

	var out *sdk.Exported
	var name, day string
	outcome := &modules.Outcome{Details: map[string]any{"records": ids, "format": sent.Format}}
	return p.change(r, "", "exported_many", outcome, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		today, err := tx.Today(ctx)
		if err != nil {
			return "", err
		}
		if day, err = tx.Date(today); err != nil {
			return "", err
		}
		name = strings.ReplaceAll(p.Path, "/", "-") + "-" + today
		if out, err = p.ExportMany(ctx, tx, ids, sent.Format == "pdf"); err != nil {
			return "", err
		}
		if out.Document == nil && len(out.Tables) == 0 {
			return "", sdk.ErrNotFound // Every one of them stays.
		}
		if sent.Custom != "" && p.Customs() {
			return "", modules.ExportCustom(ctx, tx, p.Resource, out)
		}

		return "", nil
	}, func() *web.Response {
		if out.Document != nil {
			file, err := draw(r, out.Document, day)
			if err != nil {
				return web.Fail(err)
			}

			return web.Attachment(name+".pdf", bytes.NewReader(file))
		}
		file, extension, err := encode(out.Tables, sent.Format, middleware.CurrentLocale(r.Context()))
		if err != nil {
			return web.Fail(err)
		}

		return web.Attachment(name+extension, bytes.NewReader(file))
	})
}

// saved adds the filters that the person saved, for the panel of a list.
func (p pages) saved(ctx context.Context, tx sdk.Tx, props inertia.Props) (err error) {
	props["listKey"] = p.ListKey()
	props["saved"], err = modules.SavedFilters(ctx, tx, p.Resource)

	return err
}

func storeFilter(registry *modules.Registry) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		var sent struct {
			List   string              `json:"list"`
			Name   string              `json:"name"`
			Values map[string][]string `json:"values"`
		}
		if err := r.BindInto(&sent); err != nil {
			return web.Fail(err)
		}
		at := slices.IndexFunc(registry.Resources(), func(resource *modules.Resource) bool { return resource.ListKey() == sent.List })
		if at < 0 {
			return web.Abort(http.StatusNotFound)
		}
		who, err := whoOf(r)
		if err != nil {
			return web.Fail(err)
		}
		if err := modules.SaveFilter(r.Context(), db.From(r).Pool(), who, registry.Resources()[at], clean(sent.Name), sent.Values); err != nil {
			return failure(r, err)
		}

		return web.Back()
	}
}

func destroyFilter(r *web.Request) *web.Response {
	id := r.PathValue("filter")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := modules.DeleteFilter(r.Context(), db.From(r).Pool(), who, id); err != nil {
		return failure(r, err)
	}

	return web.Back()
}
