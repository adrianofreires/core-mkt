package records

import (
	"context"
	"slices"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/sdk"
)

// countFiles writes how many files a record has, for the tab that shows them.
func (p pages) countFiles(ctx context.Context, r *web.Request, tx sdk.Tx, id string, record *sdk.Record) error {
	if p.Files == nil || p.Files.Tab == "" {
		return nil
	}
	// Without the tab, the person does not know of the files, so there is nothing to count.
	at := slices.IndexFunc(record.Tabs, func(t sdk.Tab) bool { return t.Name == p.Files.Tab })
	if at < 0 {
		return nil
	}
	count, err := files.CountIn(ctx, r, tx, p.ListKey(), id)
	record.Tabs[at].Count = &count

	return err
}
