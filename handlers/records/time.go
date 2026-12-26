package records

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// countTime writes how much of its estimate each of these records took, and the parts inside them.
func (p pages) countTime(ctx context.Context, tx sdk.Tx, rows ...*sdk.Row) error {
	if p.Timed == nil {
		return nil
	}
	rows = withParts(rows)
	if len(rows) == 0 {
		return nil
	}
	marks, err := hours.Marks(ctx, tx, p.ListKey(), idsOf(rows)...)
	for _, row := range rows {
		if mark, ok := marks[row.ID]; ok {
			row.Time = &mark
		}
	}

	return err
}

// timeInRecord does it for the parts of a record, and adds the hours to the fact of a group that shows them.
func (p pages) timeInRecord(ctx context.Context, tx sdk.Tx, id string, record *sdk.Record) error {
	if err := p.countTime(ctx, tx, partsOf(record)...); err != nil {
		return err
	}
	for i := range record.Facts {
		cell := &record.Facts[i].Cell
		if cell.Kind != "spent" {
			continue
		}
		spent, err := hours.Spent(ctx, tx, p.ListKey(), id)
		if err != nil {
			return err
		}
		cell.Number = spent
	}

	return nil
}

func withParts(rows []*sdk.Row) []*sdk.Row {
	for _, row := range rows {
		for i := range row.Parts {
			rows = append(rows, &row.Parts[i].Row)
		}
	}

	return rows
}

func idsOf(rows []*sdk.Row) []string {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}

	return ids
}

// partsOf returns the parts that the panels of a record show.
func partsOf(record *sdk.Record) (rows []*sdk.Row) {
	for _, panel := range record.Panels {
		if panel.Parts != nil {
			for i := range panel.Parts.List {
				rows = append(rows, &panel.Parts.List[i].Row)
			}
		}
	}

	return rows
}

// hoursOf adds the card of a record, or what the tab of a group shows.
func (p pages) hoursOf(r *web.Request, who modules.Who, id, tab string, props inertia.Props) (err error) {
	store := &hours.Store{DB: db.From(r).Pool(), Reg: services.From(r.Context()).Modules}
	if p.Timed != nil {
		props["hours"], err = store.Of(r.Context(), who, p.ListKey(), id)

		return err
	}
	if held := store.Reg.TimedIn(p.ListKey()); held != nil && tab == held.Timed.GroupTab {
		props["groupHours"], err = store.Group(r.Context(), who, p.ListKey(), id)
	}

	return err
}
