package comments

import (
	"context"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// atFirst is how many records the search asks the module about, before it asks about ten times as many.
const atFirst = 100

// Search finds records of a kind by their comments, each one by its latest that has the words. It reads as the
// system which records those are, and then the module says, as the person, which of them they see. Only then it
// reads the text of a comment: the others leave no trace.
func Search(ctx context.Context, tx sdk.Tx, res *modules.Resource, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	type comment struct{ id, record, body string }
	raw, reg, who := modules.Inside(tx)
	key, tenant := res.ListKey(), who.Principal.TenantID
	var found []comment
	err := rls.AsSystem(ctx, raw, func() error {
		where := sdk.NewWhere(tenant, key)
		where.And(sdk.InWords("c.words"), q.Words())
		rows, err := raw.QueryContext(ctx, `
			SELECT id::text, record_id::text FROM (
				SELECT DISTINCT ON (c.record_id) c.id, c.record_id FROM core.comments c
				WHERE c.tenant_id = $1 AND c.record_key = $2 AND c.deleted_at IS NULL`+where.String()+`
				ORDER BY c.record_id, c.id DESC) latest
			ORDER BY id DESC`, where.Args...)
		found, err = sdk.Collect(rows, err, func(row sdk.Scanner, c *comment) error { return row.Scan(&c.id, &c.record) })

		return err
	})
	if err != nil {
		return nil, err
	}

	result := &sdk.SearchResult{Hits: []sdk.Hit{}}
	var chosen []comment
	for size := atFirst; len(found) > 0 && !result.More; size *= 10 {
		some := found[:min(size, len(found))]
		found = found[len(some):]
		records := []string{}
		for _, one := range some {
			records = append(records, one.record)
		}
		seen, err := reg.Briefs(ctx, raw, who, key, records)
		if err != nil {
			return nil, err
		}
		for _, one := range some {
			brief, sees := seen[one.record]
			if !sees {
				continue
			}
			if result.More = len(chosen) == q.Limit; result.More {
				break
			}
			chosen = append(chosen, one)
			result.Hits = append(result.Hits, sdk.Hit{
				ID: one.record, Title: brief.Title, In: sdk.InComment,
				Href: "/app/" + res.Path + "/" + one.record + notices.CommentQuery(res, one.id),
			})
		}
	}

	return result, rls.AsSystem(ctx, raw, func() error {
		called := []string{}
		for i := range chosen {
			one := &chosen[i]
			if err := raw.QueryRowContext(ctx, `SELECT body FROM core.comments WHERE tenant_id = $1 AND id = $2`, tenant, one.id).Scan(&one.body); err != nil {
				return err
			}
			called = append(called, sdk.RichMentions(one.body)...)
		}
		names, err := notices.CalledNames(ctx, raw, reg, who, called)
		for i, one := range chosen {
			result.Hits[i].Excerpt = sdk.Excerpt(sdk.PlainText(sdk.RichTalk(one.body, names)), q.Words())
		}

		return err
	})
}
