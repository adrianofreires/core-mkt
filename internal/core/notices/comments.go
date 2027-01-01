package notices

import (
	"context"
	"database/sql"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// quoteLength is how much of a comment a notice shows, in characters.
const quoteLength = 160

func (d Details) last() string {
	if len(d.Comments) == 0 {
		return ""
	}

	return d.Comments[len(d.Comments)-1]
}

// commentIn is what goes after the address of a record to open it at the comment of a notice.
func commentIn(reg *modules.Registry, key string, details Details) string {
	res := reg.Find(key)
	if details.last() == "" || res == nil || res.Talk == nil {
		return ""
	}

	return CommentQuery(res, details.last())
}

// circleOf opens the conversation with the client on the page of the record (EM-90), or the accesses (EM-94) or the channels
// (EM-143) of the client.
func circleOf(kind string) string {
	switch kind {
	case ClientWrote:
		return "?circle=client"
	case AccessSent, AccessChanged, AccessErased:
		return "/accesses"
	case ChannelsChanged:
		return "/channels"
	}

	return ""
}

// CommentQuery is the query of the address of a comment, on the page of its record.
func CommentQuery(res *modules.Resource, id string) string {
	query := "?comment=" + id
	if res.Talk.Tab != "" {
		query += "&tab=" + url.QueryEscape(res.Talk.Tab)
	}

	return query
}

func isThere(ctx context.Context, tx *sql.Tx, tenant, comment string) (there bool, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM core.comments WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL)`, tenant, comment).Scan(&there)

	return there, err
}

// quotesOf reads the start of comments of records that the person sees.
func quotesOf(ctx context.Context, tx *sql.Tx, reg *modules.Registry, person modules.Who, ids []string) (quotes map[string]string, err error) {
	quotes = map[string]string{}
	if len(ids) == 0 {
		return quotes, nil
	}
	tenant := person.Principal.TenantID
	err = rls.AsSystem(ctx, tx, func() error {
		type comment struct{ id, body string }
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, body FROM core.comments WHERE tenant_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL`, tenant, ids)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *comment) error { return row.Scan(&c.id, &c.body) })
		if err != nil {
			return err
		}
		called := []string{}
		for _, one := range found {
			called = append(called, sdk.RichMentions(one.body)...)
		}
		names, err := CalledNames(ctx, tx, reg, person, called)
		for _, one := range found {
			quotes[one.id] = quote(sdk.PlainText(sdk.RichTalk(one.body, names)))
		}

		return err
	})

	return quotes, err
}

func quote(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= quoteLength {
		return text
	}

	return strings.TrimSpace(string([]rune(text)[:quoteLength-1])) + "…"
}

// CalledNames returns the names for [sdk.RichTalk], with that of everyone in the language of the person.
func CalledNames(ctx context.Context, tx *sql.Tx, reg *modules.Registry, person modules.Who, ids []string) (map[string]string, error) {
	names, err := NamesOf(ctx, tx, person.Principal.TenantID, ids)
	if err != nil {
		return nil, err
	}
	names[sdk.EveryoneID], err = reg.Texts().Translate(person.Locale, "core.comments.everyone", nil)

	return names, err
}

// ForgetComment takes a deleted comment out of the notices, and those that have no other. tx is of the system.
func ForgetComment(ctx context.Context, tx *sql.Tx, tenant, key, record, comment string) error {
	rows, err := tx.QueryContext(ctx, `
		UPDATE core.notifications SET details = JSONB_SET(details, '{comments}', (details->'comments') - $4)
		WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND details->'comments' ? $4 RETURNING membership_id::text`, tenant, key, record, comment)
	people, err := sdk.Collect(rows, err, scanText)
	if err != nil || len(people) == 0 {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM core.notifications WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND details->'comments' = '[]'`, tenant, key, record); err != nil {
		return err
	}
	topics := []string{}
	for _, one := range slices.Compact(slices.Sorted(slices.Values(people))) {
		topics = append(topics, live.ToMember(one))
	}

	return live.Tell(ctx, tx, tenant, topics...)
}

// tidyComments takes away what somebody deleted before a moment. A comment with answers keeps its place, but
// not its text.
func tidyComments(ctx context.Context, tx *sql.Tx, tenant string, before time.Time) error {
	for _, query := range []string{
		`DELETE FROM core.comments WHERE tenant_id = $1 AND deleted_at < $2 AND root_id IS NOT NULL`,
		`DELETE FROM core.comments c WHERE c.tenant_id = $1 AND c.deleted_at < $2 AND c.root_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM core.comments r WHERE r.tenant_id = c.tenant_id AND r.root_id = c.id)`,
		`UPDATE core.comments SET body = '' WHERE tenant_id = $1 AND deleted_at < $2 AND body <> ''`,
	} {
		if _, err := tx.ExecContext(ctx, query, tenant, before); err != nil {
			return err
		}
	}

	return nil
}
