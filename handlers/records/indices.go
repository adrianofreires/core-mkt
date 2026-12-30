package records

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file searches price indices when somebody presses the button of a form (EM-110): see sdk.FieldIndex. The form says which
// months it needs, and the browser only which form it is.

// Limits on the searches, for a service that is free.
var (
	indicesPerPerson = rate.PerMinute(20)
	indicesPerAgency = rate.PerMinute(60)
)

// foundIndex is the answer about one index.
type foundIndex struct {
	Name      string `json:"name"`
	Publisher string `json:"publisher"`
	Texts     string `json:"texts"`
	// Result is found, late, while some month is not out, busy, or down.
	Result string `json:"result"`
	// Last is the last month with a number, or empty.
	Last string `json:"last,omitempty"`
	// Run is that of a form with one span, and Back the same number of months, up to the last one that is out.
	Run  *indexRun `json:"run,omitempty"`
	Back *indexRun `json:"back,omitempty"`
}

type indexRun struct {
	sdk.IndexRun
	// Value is the percentage as a field takes it, such as 3.65.
	Value string `json:"value"`
}

func (p pages) askFind(ask sdk.Ask) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		id := r.PathValue("record")
		if !sdk.IsID(id) {
			return web.Abort(http.StatusNotFound)
		}
		who, err := whoOf(r)
		if err != nil {
			return web.Fail(err)
		}
		var asked *sdk.AskForm
		if err := services.From(r.Context()).Modules.Read(r.Context(), db.From(r).Pool(), who, p.Resource, func(ctx context.Context, tx sdk.Tx) (err error) {
			asked, err = ask.Form(ctx, tx, id)

			return err
		}); err != nil {
			return failure(r, err)
		}

		return p.find(r, who, asked.Fields)
	}
}

func (p pages) bulkFind(r *web.Request) *web.Response {
	var sent struct {
		Action string   `json:"action"`
		IDs    []string `json:"ids"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	fields, err := services.From(r.Context()).Modules.BulkFields(r.Context(), db.From(r).Pool(), who, p.Resource, sent.Action, sent.IDs)
	if err != nil {
		return failure(r, err)
	}

	return p.find(r, who, fields)
}

// find asks for the indices of a form, outside of any transaction, and keeps the months that came.
func (p pages) find(r *web.Request, who modules.Who, fields []sdk.Field) *web.Response {
	at := slices.IndexFunc(fields, func(field sdk.Field) bool { return field.Kind == sdk.FieldIndex })
	if at < 0 {
		return web.Abort(http.StatusNotFound)
	}
	all := services.From(r.Context())
	pool, found := db.From(r).Pool(), []foundIndex{}
	var searches []modules.IndexSearch
	if err := all.Modules.Within(r.Context(), pool, who, func(ctx context.Context, tx sdk.Tx) (err error) {
		searches, err = all.Modules.IndexSearches(ctx, tx, fields[at].Spans)

		return err
	}); err != nil {
		return web.Fail(err)
	}
	busy, err := tooMany(r, who)
	if err != nil {
		return web.Fail(err)
	}
	for _, search := range searches {
		span := search.Spans[0]
		one := foundIndex{Name: span.Name, Publisher: span.Publisher, Texts: span.Texts, Result: "busy"}
		if !busy {
			start := time.Now()
			months, err := all.Lookups.Index(r.Context(), search.Service, search.Index, search.From, search.To)
			if err != nil {
				slog.WarnContext(r.Context(), "A search of an index failed", "index", span.Name, "after", time.Since(start), "error", err)
				one.Result = "down"
			} else if err := all.Modules.Writing(r.Context(), pool, who, func(ctx context.Context, tx sdk.Tx) error {
				if err := modules.KeepIndex(ctx, tx, search, months); err != nil {
					return err
				}

				return one.read(ctx, tx, search, months)
			}); err != nil {
				return web.Fail(err)
			}
		}
		found = append(found, one)
	}

	return web.JSON(map[string]any{"indices": found}).WithHeader("Cache-Control", "no-store")
}

// read completes the answer with what the months say.
func (one *foundIndex) read(ctx context.Context, tx sdk.Tx, search modules.IndexSearch, months []sdk.IndexMonth) error {
	for _, month := range months {
		one.Last = max(one.Last, month.Month)
	}
	one.Result = "found"
	for i, span := range search.Spans {
		run, err := tx.IndexRun(ctx, span)
		if err != nil {
			return err
		}
		if run.Missing != "" {
			one.Result = "late"
		}
		if i > 0 || len(search.Spans) > 1 {
			continue
		}
		one.Run = &indexRun{run, sdk.PercentText(run.Percent)}
		for back := 1; one.Result == "late" && !span.Fixed && back <= sdk.IndexBack && one.Back == nil; back++ {
			earlier, err := tx.IndexRun(ctx, span.Back(back))
			if err != nil {
				return err
			}
			if earlier.Missing == "" {
				one.Back = &indexRun{earlier, sdk.PercentText(earlier.Percent)}
			}
		}
	}

	return nil
}

func tooMany(r *web.Request, who modules.Who) (bool, error) {
	for _, limit := range []form.Limit{
		{Key: form.Key("indices", who.Principal.TenantID, who.Principal.MembershipID), Per: indicesPerPerson},
		{Key: form.Key("indices", who.Principal.TenantID), Per: indicesPerAgency},
	} {
		_, err := rate.Attempt(r, limit.Key, limit.Per)
		if _, refused := errors.AsType[*rate.TooManyAttemptsError](err); refused {
			return true, nil
		}
		if err != nil {
			return false, err
		}
	}

	return false, nil
}
