package records

import (
	"context"
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/tags"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// stages has the open tab of a record whose records inside are in stages, with what the screen needs to know
// of their kind.
func (p pages) stages(ctx context.Context, tx sdk.Tx, r *web.Request, who modules.Who, stages *sdk.Stages) (inertia.Props, error) {
	resource := services.From(r.Context()).Modules.Sibling(p.Resource, stages.Kind)
	if resource == nil || !tx.Can(resource.Read) {
		return nil, nil
	}
	child := pages{resource}
	rows := []*sdk.Row{}
	for i := range stages.Cards {
		rows = append(rows, &stages.Cards[i].Row)
	}
	if err := errors.Join(child.countComments(ctx, tx, rows...), child.countTime(ctx, tx, rows...)); err != nil {
		return nil, err
	}
	if child.Timed != nil && stages.More == 0 {
		spent := map[string]int64{}
		for _, card := range stages.Cards {
			if card.Time != nil {
				spent[card.Group] += card.Time.Spent
			}
		}
		for i := range stages.List {
			one := &stages.List[i]
			minutes := spent[one.ID]
			one.Spent = &minutes
		}
	}
	statuses, err := child.StatusesIn(ctx, tx)
	if err != nil {
		return nil, err
	}
	kind := child.about(r, who)
	kind["statuses"] = statuses

	return inertia.Props{"stages": stages, "kind": kind, "colors": tags.Suggested}, nil
}
