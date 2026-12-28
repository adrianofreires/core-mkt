package modules

import (
	"cmp"
	"context"
	"database/sql"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// searchTime is how long each kind of record may take. A slow one never holds the others back.
	searchTime = 3 * time.Second
	hitsShown  = 5
	// textsShown is how many records the search shows of each place inside them, such as their descriptions.
	textsShown = 3
)

// Found is what a search found of one kind of record.
type Found struct {
	Key string `json:"key"`
	// Title is the key of the name of these records, and Path the address of their list.
	Title string   `json:"title"`
	Path  string   `json:"path"`
	Icon  sdk.Icon `json:"icon"`
	sdk.SearchResult
	// Failed reports that this kind did not answer, and that the others are complete.
	Failed bool `json:"failed,omitzero"`
}

// Searched returns the keys of the names of what the person may search for, in the order of the menu.
func (r *Registry) Searched(p *auth.Principal) []string {
	titles := []string{}
	for _, res := range r.searched(p) {
		titles = append(titles, res.found().Title)
	}

	return titles
}

func (r *Registry) searched(p *auth.Principal) []*Resource {
	return slices.DeleteFunc(r.byMenu(p), func(res *Resource) bool { return res.Search == nil })
}

// byMenu returns what the person reads.
func (r *Registry) byMenu(p *auth.Principal) (found []*Resource) {
	for _, res := range r.Resources() {
		if res.Allows(p) {
			found = append(found, res)
		}
	}
	// The clients come first, as in the menu.
	slices.SortStableFunc(found, func(a, b *Resource) int { return cmp.Compare(fromModule(a), fromModule(b)) })

	return found
}

func fromModule(r *Resource) int {
	if r.Module == CoreID {
		return 0
	}

	return 1
}

func (r *Resource) found() Found {
	return Found{Key: r.ListKey(), Title: r.Key(r.Module, "title"), Path: "/app/" + r.Path, Icon: r.Icon, SearchResult: sdk.SearchResult{Hits: []sdk.Hit{}}}
}

// Search looks for a text in every kind of record that the person reads, each one in a transaction of its own as
// that person. It leaves out the kinds without records.
func (r *Registry) Search(ctx context.Context, db *sql.DB, who Who, text string) []Found {
	if !sdk.Searchable(text) {
		return []Found{}
	}
	kinds := r.searched(who.Principal)
	answers := make([]Found, len(kinds))
	var wait sync.WaitGroup
	for i, res := range kinds {
		wait.Go(func() {
			answers[i] = r.searchIn(ctx, db, who, res, res.Search, sdk.SearchQuery{Text: text, Limit: hitsShown})
		})
	}
	wait.Wait()

	return withHits(answers)
}

// SearchTexts looks for a text inside the records: in what their modules say, and in the comments, which comments
// finds as the person in the transaction that it gets.
func (r *Registry) SearchTexts(ctx context.Context, db *sql.DB, who Who, text string, comments CommentSearch) []Found {
	if !sdk.Searchable(text) {
		return []Found{}
	}
	q := sdk.SearchQuery{Text: text, Limit: textsShown}
	var kinds []*Resource
	var searches []sdk.Search
	for _, res := range r.byMenu(who.Principal) {
		if res.SearchTexts != nil {
			kinds, searches = append(kinds, res), append(searches, res.SearchTexts)
		}
		if res.Talk != nil && res.Briefs != nil {
			kinds, searches = append(kinds, res), append(searches, func(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
				return comments(ctx, tx, res, q)
			})
		}
	}
	answers := make([]Found, len(kinds))
	var wait sync.WaitGroup
	for i, res := range kinds {
		wait.Go(func() { answers[i] = r.searchIn(ctx, db, who, res, searches[i], q) })
	}
	wait.Wait()

	return withHits(answers)
}

// CommentSearch finds the records of a kind by their comments, and only those that the person sees.
type CommentSearch func(ctx context.Context, tx sdk.Tx, res *Resource, q sdk.SearchQuery) (*sdk.SearchResult, error)

func withHits(answers []Found) []Found {
	found := []Found{}
	for _, one := range answers {
		if one.Failed || len(one.Hits) > 0 {
			found = append(found, one)
		}
	}

	return found
}

func (r *Registry) searchIn(ctx context.Context, db *sql.DB, who Who, res *Resource, search sdk.Search, q sdk.SearchQuery) (found Found) {
	found = res.found()
	limited, cancel := context.WithTimeout(ctx, searchTime)
	defer cancel()
	// This runs outside of what recovers a request: a module that breaks here would stop the whole application.
	defer func() {
		if wrong := recover(); wrong != nil {
			slog.ErrorContext(ctx, "modules: a search broke", "records", res.ListKey(), "error", wrong)
			found = res.found()
			found.Failed = true
		}
	}()

	var result *sdk.SearchResult
	err := r.Read(limited, db, who, res, func(ctx context.Context, tx sdk.Tx) (err error) {
		result, err = search(ctx, tx, q)

		return err
	})
	switch {
	case err == nil:
		found.SearchResult = *result
	case ctx.Err() == nil: // Otherwise the person went on typing, and nobody waits for this answer.
		slog.ErrorContext(ctx, "modules: a search failed", "records", res.ListKey(), "error", err)
		fallthrough
	default:
		found.Failed = true
	}

	return found
}
