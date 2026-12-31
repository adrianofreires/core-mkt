package records

import (
	"context"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// maxNames is more than any module allows, so that nobody sends thousands.
const maxNames = 200

// names is the screen where the agency chooses the names that a field offers: see sdk.ListEditor.
func (p pages) names(r *web.Request) *web.Response {
	var list []sdk.ListItem
	switches := []sdk.Switch{}
	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if !tx.Can(p.ListEditor.Permission) {
			return sdk.ErrNotFound
		}
		if list, err = p.ListEditor.Items(ctx, tx); err != nil || p.ListEditor.Switches == nil {
			return err
		}
		switches, err = p.ListEditor.Switches(ctx, tx)

		return err
	}, func(who modules.Who) *web.Response {
		return page.Settings(r, "RecordNames", p.key(p.ListEditor.Name), p.about(r, who), inertia.Props{
			"list": list, "most": p.ListEditor.Max, "address": page.ListPath(p.Resource), "about": p.key(p.ListEditor.Name), "switches": switches, "groups": p.ListEditor.Groups, "optional": p.ListEditor.Optional,
		})
	})
}

func (p pages) saveNames(r *web.Request) *web.Response {
	type item struct {
		Value string  `json:"value"`
		Name  *string `json:"name"`
		Off   bool    `json:"off"`
		Group string  `json:"group"`
	}
	var sent struct {
		Seen  []item `json:"seen"`
		Items []item `json:"items"`
		// Switches are the rules above the list, if there are any.
		Switches []sdk.Switch `json:"switches"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	if len(sent.Seen) > maxNames || len(sent.Items) > maxNames || len(sent.Switches) > maxNames {
		return web.Abort(http.StatusNotFound)
	}
	read := func(items []item) []sdk.ListItem {
		all := []sdk.ListItem{}
		for _, one := range items {
			next := sdk.ListItem{Value: clean(one.Value), Off: one.Off, Group: clean(one.Group)}
			if one.Name != nil { // The framework makes an empty text null.
				next.Name = clean(*one.Name)
			}
			all = append(all, next)
		}

		return all
	}
	change := sdk.ListChange{Seen: read(sent.Seen), Items: read(sent.Items), Switches: sent.Switches}

	var outcome modules.Outcome
	outcome.Details = map[string]any{p.ListEditor.Name: change.Items}
	if len(change.Switches) > 0 {
		outcome.Details["switches"] = change.Switches
	}
	return p.change(r, p.ListEditor.Permission, p.ListEditor.Name+"_changed", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return "", p.ListEditor.Save(ctx, tx, change)
	}, func() *web.Response { return form.Done(r, page.ListPath(p.Resource), "core.lists.saved", nil) })
}
