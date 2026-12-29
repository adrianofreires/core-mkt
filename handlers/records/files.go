package records

import (
	"context"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/sdk"
)

// countFiles writes how many files a record has, for the tab that shows them.
func (p pages) countFiles(ctx context.Context, r *web.Request, tx sdk.Tx, id string, record *sdk.Record) error {
	if p.Files == nil || p.Files.Tab == "" {
		return nil
	}
	count, err := files.CountIn(ctx, r, tx, p.ListKey(), id)
	for i := range record.Tabs {
		if tab := &record.Tabs[i]; tab.Name == p.Files.Tab {
			tab.Count = &count
		}
	}

	return err
}
