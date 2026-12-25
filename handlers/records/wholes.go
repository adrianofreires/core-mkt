package records

import (
	"context"
	"net/http"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// wholes lists the records that may take one inside them, and why some of them may not.
func (p pages) wholes(r *web.Request) *web.Response {
	id, search := r.PathValue("record"), clean(r.URL.Query().Get("search"))
	if !sdk.IsID(id) || len(search) > maxQuery*4 {
		return web.Abort(http.StatusNotFound)
	}
	type option struct {
		sdk.WholeOption
		Why string `json:"why,omitempty"`
	}

	options := []option{}
	return p.read(r, func(ctx context.Context, tx sdk.Tx) error {
		found, err := p.Wholes(ctx, tx, id, search)
		for _, one := range found {
			next := option{WholeOption: one}
			if one.Why != nil {
				if next.Why, err = form.Text(r, one.Why.Key, one.Why.Values); err != nil {
					return err
				}
			}
			options = append(options, next)
		}

		return err
	}, func(modules.Who) *web.Response { return web.JSON(map[string]any{"options": options}) })
}
