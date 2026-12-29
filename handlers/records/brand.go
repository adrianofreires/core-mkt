package records

import (
	"context"

	"github.com/adrianofreires/core-mkt/internal/core/brand"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/sdk"
)

// BrandPath has the brand of the client of a record: see handlers/brand.
const BrandPath = "/app/brand"

// ClientFor returns the client of a record that the person sees, or nothing when it has none or they may not know which
// one it is.
func ClientFor(ctx context.Context, tx sdk.Tx, key, id string) (string, error) {
	raw, reg, who := modules.Inside(tx)
	res := reg.Find(key)
	if res == nil || res.Module == modules.CoreID || res.Files == nil {
		return "", sdk.ErrNotFound
	}
	if _, err := notices.Seen(ctx, raw, reg, who, key, id); err != nil {
		return "", err
	}
	found, err := reg.FileClients(ctx, raw, who, res, []string{id})

	return found[id], err
}

// brandOf returns the address of the brand of the client of a record, or nothing when there is nothing in it.
func (p pages) brandOf(ctx context.Context, tx sdk.Tx, id string) (string, error) {
	if p.Files == nil || p.Files.Clients == nil || p.Briefs == nil {
		return "", nil
	}
	client, err := ClientFor(ctx, tx, p.ListKey(), id)
	if err != nil || client == "" {
		return "", err
	}
	some, err := brand.In(tx).Any(ctx, client)
	if err != nil || !some {
		return "", err
	}

	return BrandPath + "/" + p.ListKey() + "/" + id, nil
}
