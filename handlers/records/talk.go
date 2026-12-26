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
	rows = withParts(rows)
	if len(rows) == 0 {
		return nil
	}
	counts, err := comments.Counts(ctx, tx, p.ListKey(), idsOf(rows)...)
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
	if err := p.countComments(ctx, tx, append(partsOf(record), self)...); err != nil {
		return err
	}
	for i := range record.Tabs {
		if tab := &record.Tabs[i]; p.Talk.Tab != "" && tab.Name == p.Talk.Tab {
			tab.Count = &self.Comments
		}
	}

	return nil
}
