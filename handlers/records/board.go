package records

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// maxStatusEdit is more statuses than any module allows, so that nobody sends thousands.
const maxStatusEdit = 100

// period is what the calendar shows: the week or the month that has a day.
type period struct {
	At string `json:"at"`
	By string `json:"by"`
}

// boardOf reads the view that the address names, or nothing for the list.
func (p pages) boardOf(ctx context.Context, tx sdk.Tx, r *web.Request, query *sdk.ListQuery, props inertia.Props) error {
	if query.View == "" {
		return nil
	}
	shown := period{By: "month"}
	if query.View == sdk.ViewCalendar {
		if r.URL.Query().Get("by") == "week" {
			shown.By = "week"
		}
		at, err := time.Parse(time.DateOnly, r.URL.Query().Get("at"))
		if err != nil || at.Year() < 1900 || at.Year() > 9000 {
			today, err := tx.Today(ctx)
			if err != nil {
				return err
			}
			at, _ = time.Parse(time.DateOnly, today) // It comes from the database.
		}
		shown.At = at.Format(time.DateOnly)
		// The week starts on the day of the person's language, which the browser knows: these days are enough
		// for any of them.
		days := 6
		if shown.By == "month" {
			at, days = at.AddDate(0, 0, 1-at.Day()), 41
		}
		query.From, query.To = at.AddDate(0, 0, -6).Format(time.DateOnly), at.AddDate(0, 0, days).Format(time.DateOnly)
	}
	board, err := p.Board(ctx, tx, *query)
	if err != nil {
		return err
	}
	rows := []*sdk.Row{}
	for i := range board.Cards {
		rows = append(rows, &board.Cards[i].Row)
	}
	props["view"], props["board"], props["period"] = query.View, board, shown

	return p.countComments(ctx, tx, rows...)
}

// move changes a few fields of a record from a board, whose cards may be out of date. It answers 412 with a
// text, and changes nothing, when someone else changed the same fields after the person saw them.
func (p pages) move(r *web.Request) *web.Response {
	target, ok := targetOf(r, sdk.Edit)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	sent, seen, err := changeOf(r)
	if err != nil {
		return web.Fail(err)
	}
	target.Seen = seen

	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var outcome modules.Outcome
	err = p.write(r, who, p.writes(), "saved", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return p.saveSome(ctx, tx, target, sent)
	})
	if changed, ok := errors.AsType[*sdk.Changed](err); ok {
		text, err := form.Text(r, changed.Key, changed.Values)
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(map[string]string{"message": text}).WithStatus(http.StatusPreconditionFailed)
	}
	if err != nil {
		return failure(r, err)
	}

	answer := map[string]any{"saved": true}
	if outcome.Offer != nil {
		if answer["message"], err = form.Text(r, outcome.Key, outcome.Values); err != nil {
			return web.Fail(err)
		}
		if answer["offer"], err = p.offer(r, outcome.Offer); err != nil {
			return web.Fail(err)
		}
	}

	return web.JSON(answer)
}

// statuses is the screen where the agency chooses the statuses of these records.
func (p pages) statuses(r *web.Request) *web.Response {
	type status struct {
		Value string `json:"value"`
		Name  string `json:"name"`
		Kind  string `json:"kind"`
		Used  int    `json:"used"`
	}
	list := []status{}
	return p.read(r, func(ctx context.Context, tx sdk.Tx) error {
		if !tx.Can(p.StatusEditor.Permission) {
			return sdk.ErrNotFound
		}
		now, err := p.StatusesIn(ctx, tx)
		if err != nil {
			return err
		}
		used, err := p.StatusEditor.Used(ctx, tx)
		if err != nil {
			return err
		}
		for _, one := range now {
			if one.Aside {
				continue
			}
			name := one.Text
			if name == "" {
				if name, err = tx.Text(one.Label, nil); err != nil {
					return err
				}
			}
			list = append(list, status{one.Value, name, one.Kind, used[one.Value]})
		}

		return nil
	}, func(who modules.Who) *web.Response {
		return page.Settings(r, "RecordStatuses", p.key("statuses"), p.about(r, who), inertia.Props{
			"list": list, "kinds": p.StatusEditor.Kinds, "most": p.StatusEditor.Max, "address": page.StatusesPath(p.Resource),
		})
	})
}

func (p pages) saveStatuses(r *web.Request) *web.Response {
	var sent struct {
		Seen     []string `json:"seen"`
		Statuses []struct {
			Value string  `json:"value"`
			Name  *string `json:"name"`
			Kind  string  `json:"kind"`
		} `json:"statuses"`
		Moves map[string]string `json:"moves"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	if len(sent.Statuses) > maxStatusEdit || len(sent.Seen) > maxStatusEdit {
		return web.Abort(http.StatusNotFound)
	}
	change := sdk.StatusChange{Seen: sent.Seen, Moves: sent.Moves}
	for _, one := range sent.Statuses {
		status := sdk.Status{Value: clean(one.Value), Kind: one.Kind}
		if one.Name != nil {
			status.Text = clean(*one.Name)
		}
		change.Statuses = append(change.Statuses, status)
	}

	var outcome modules.Outcome
	outcome.Details = map[string]any{"statuses": change.Statuses, "moves": change.Moves}
	return p.change(r, p.StatusEditor.Permission, "statuses_changed", &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return "", p.StatusEditor.Save(ctx, tx, change)
	}, func() *web.Response { return form.Done(r, page.StatusesPath(p.Resource), "core.statuses.saved", nil) })
}

// viewOf returns the view that the address names, if these records have it.
func (p pages) viewOf(name string) sdk.View {
	if view := sdk.View(name); p.Board != nil && slices.Contains(sdk.Views, view) {
		return view
	}

	return ""
}
