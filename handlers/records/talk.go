package records

import (
	"context"

	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/sdk"
)

// countComments writes how many comments each of these records has, and the parts inside them.
func (p pages) countComments(ctx context.Context, tx sdk.Tx, rows ...*sdk.Row) error {
	if p.Talk == nil {
		return nil
	}
	for _, row := range rows {
		for i := range row.Parts {
			rows = append(rows, &row.Parts[i].Row)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	counts, err := comments.Counts(ctx, tx, p.ListKey(), ids...)
	for _, row := range rows {
		row.Comments = counts[row.ID]
	}

	return err
}

// countInRecord does it for the parts of a record, and for the tab that has its own comments.
func (p pages) countInRecord(ctx context.Context, tx sdk.Tx, id string, record *sdk.Record) error {
	if p.Talk == nil {
		return nil
	}
	self := &sdk.Row{ID: id}
	rows := []*sdk.Row{self}
	for _, panel := range record.Panels {
		if panel.Parts != nil {
			for i := range panel.Parts.List {
				rows = append(rows, &panel.Parts.List[i].Row)
			}
		}
	}
	if err := p.countComments(ctx, tx, rows...); err != nil {
		return err
	}
	for i := range record.Tabs {
		if tab := &record.Tabs[i]; p.Talk.Tab != "" && tab.Name == p.Talk.Tab {
			tab.Count = &self.Comments
		}
	}

	return nil
}
