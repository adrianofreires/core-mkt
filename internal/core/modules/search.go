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

func (r *Registry) searched(p *auth.Principal) (found []*Resource) {
	for _, res := range r.Resources() {
		if res.Search != nil && res.Allows(p) {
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
		wait.Go(func() { answers[i] = r.searchIn(ctx, db, who, res, text) })
	}
	wait.Wait()

	found := []Found{}
	for _, one := range answers {
		if one.Failed || len(one.Hits) > 0 {
			found = append(found, one)
		}
	}

	return found
}

func (r *Registry) searchIn(ctx context.Context, db *sql.DB, who Who, res *Resource, text string) (found Found) {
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
		result, err = res.Search(ctx, tx, sdk.SearchQuery{Text: text, Limit: hitsShown})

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
