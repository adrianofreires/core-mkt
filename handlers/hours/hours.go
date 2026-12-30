// Package hours has the timer, what people log, and the load of the team (EM-66). The lists of entries are
// those of the package records.
package hours

import (
	"cmp"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// The addresses.
const (
	Path        = hours.Path
	TimerPath   = Path + "/timer"
	EntriesPath = Path + "/entries"
)

func store(r *web.Request) *hours.Store {
	return &hours.Store{DB: db.From(r).Pool(), Reg: services.From(r.Context()).Modules}
}

// with runs a handler for the person who asks. It answers 404 for what is not theirs, and gives the reason why
// something was not saved to its field.
func with(r *web.Request, fn func(modules.Who) (*web.Response, error)) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	response, err := fn(modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()})
	if refused, ok := errors.AsType[*hours.Refused](err); ok {
		return form.RefuseField(r, refused.Field, refused.Key, refused.Values)
	}
	if errors.Is(err, sdk.ErrNotFound) || errors.Is(err, sdk.ErrOutOfScope) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return response
}

// Clocked is the message after a change, with what the person may do next.
type Clocked struct {
	Text string `json:"text"`
	// Entry is the one that a timer left, for the person to say what they did.
	Entry *hours.Entry `json:"entry,omitempty"`
	// Undo is the address that brings back a deleted entry.
	Undo string `json:"undo,omitempty"`
}

// back returns to the page where the person was and says what happened.
func back(r *web.Request, said Clocked, key string, values map[string]any) (*web.Response, error) {
	var err error
	said.Text, err = form.Text(r, key, values)

	return web.Back().With("clocked", said), err
}

// titled is the name of a record, which the person may not see any more.
func titled(r *web.Request, title string) (string, error) {
	if title != "" {
		return title, nil
	}

	return form.Text(r, "core.hours.unseen", nil)
}

// Index shows how much work waits for the team.
func Index(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		query := r.URL.Query()
		load, err := store(r).Load(r.Context(), who, query.Get("at"), query.Get("by") == "week")
		if err != nil {
			return nil, err
		}

		return page.Render(r, "Hours", "core.hours.title", inertia.Props{
			"load": load, "pages": hours.Pages(services.From(r.Context()).Modules, who.Principal),
		}), nil
	})
}

type timed struct {
	Key string `json:"key"`
	ID  string `json:"id"`
	// Minutes answers how much of a long timer was work.
	Minutes *int64 `json:"minutes"`
	// Place says where the time goes, for a timer that nobody said what it was about.
	Place *struct {
		Key  string  `json:"key"`
		ID   string  `json:"id"`
		Note *string `json:"note"` // The framework turns an empty text into null.
	} `json:"place"`
}

func (t timed) answer() (answer hours.Answer) {
	if t.Minutes != nil {
		answer.Given, answer.Minutes = true, *t.Minutes
	}
	if t.Place != nil && sdk.IsID(t.Place.ID) {
		answer.Key, answer.Record, answer.Note = t.Place.Key, t.Place.ID, clean(*cmp.Or(t.Place.Note, new(string)))
	}

	return answer
}

// Begin starts a timer without a record.
func Begin(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		if err := store(r).Begin(r.Context(), who); err != nil {
			return nil, err
		}

		return back(r, Clocked{}, "core.hours.began", nil)
	})
}

// Assign says what the timer without a record is about.
func Assign(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var fields timed
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if !sdk.IsID(fields.ID) {
			return nil, &hours.Refused{Field: "record", Key: "core.hours.record_missing"}
		}
		title, err := store(r).Assign(r.Context(), who, fields.Key, fields.ID)
		if err != nil {
			return nil, err
		}

		return back(r, Clocked{}, "core.hours.assigned", map[string]any{"name": title})
	})
}

// Resume brings back the timer without a record that the person has just thrown away.
func Resume(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		since, err := strconv.ParseInt(r.PathValue("since"), 10, 64)
		if err != nil {
			return nil, sdk.ErrNotFound
		}

		return web.Back(), store(r).Resume(r.Context(), who, time.Unix(since, 0))
	})
}

// Start starts the timer, and saves the time of the one that was running.
func Start(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var fields timed
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if !sdk.IsID(fields.ID) {
			return nil, sdk.ErrNotFound
		}
		title, left, err := store(r).Start(r.Context(), who, fields.Key, fields.ID, fields.answer())
		if err != nil || left == nil {
			return web.Back(), err
		}
		if left.Since != "" {
			return back(r, Clocked{}, "core.hours.switched_dropped", map[string]any{"name": title})
		}
		before, err := titled(r, left.Title)
		if err != nil {
			return nil, err
		}
		if left.Entry == nil {
			return back(r, Clocked{}, "core.hours.switched_short", map[string]any{"name": title, "before": before})
		}

		return back(r, Clocked{}, "core.hours.switched", map[string]any{"name": title, "before": before, "time": sdk.Clock(left.Entry.Minutes)})
	})
}

// Stop stops the timer and saves its time.
func Stop(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var fields timed
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		left, err := store(r).Stop(r.Context(), who, fields.answer())
		if err != nil || left == nil {
			return web.Back(), err
		}
		if left.Entry == nil {
			if fields.Minutes != nil {
				said := Clocked{}
				if since, err := time.Parse(time.RFC3339, left.Since); err == nil {
					said.Undo = TimerPath + "/resume/" + strconv.FormatInt(since.Unix(), 10)
				}

				return back(r, said, "core.hours.timer_dropped", nil)
			}

			return back(r, Clocked{}, "core.hours.too_short", nil)
		}
		entry, err := store(r).Entry(r.Context(), who, left.Entry.ID)
		if err != nil {
			return nil, err
		}
		name, err := titled(r, left.Title)
		if err != nil {
			return nil, err
		}

		return back(r, Clocked{Entry: entry}, "core.hours.stopped", map[string]any{"name": name, "time": sdk.Clock(left.Entry.Minutes)})
	})
}

func draftOf(r *web.Request) (hours.Draft, error) {
	var fields struct {
		Key      string  `json:"key"`
		ID       string  `json:"id"`
		Person   *string `json:"person"` // The framework turns an empty text into null.
		Day      *string `json:"day"`
		Minutes  *int64  `json:"minutes"`
		Note     *string `json:"note"`
		Billable bool    `json:"billable"`
		Sure     bool    `json:"sure"`
	}
	err := r.BindInto(&fields)
	if err == nil && !sdk.IsID(fields.ID) {
		err = &hours.Refused{Field: "record", Key: "core.hours.record_missing"}
	}

	return hours.Draft{
		Key: fields.Key, Record: fields.ID, Member: *cmp.Or(fields.Person, new(string)), Day: *cmp.Or(fields.Day, new(string)),
		Minutes: *cmp.Or(fields.Minutes, new(int64)), Note: clean(*cmp.Or(fields.Note, new(string))), Billable: fields.Billable, Sure: fields.Sure,
	}, err
}

// Store logs time that someone worked.
func Store(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		draft, err := draftOf(r)
		if err != nil {
			return nil, err
		}
		saved, err := store(r).Add(r.Context(), who, draft)
		if err != nil {
			return nil, err
		}
		values := map[string]any{"name": saved.Title, "time": sdk.Clock(saved.Minutes), "person": saved.Name}
		if saved.Name != "" {
			return back(r, Clocked{}, "core.hours.added_for", values)
		}

		return back(r, Clocked{}, "core.hours.added", values)
	})
}

// Update changes an entry.
func Update(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		draft, err := draftOf(r)
		if err != nil {
			return nil, err
		}
		if _, err := store(r).Edit(r.Context(), who, r.PathValue("entry"), draft); err != nil {
			return nil, err
		}

		return back(r, Clocked{}, "core.hours.saved", nil)
	})
}

// Destroy deletes an entry, and offers to bring it back.
func Destroy(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		id := r.PathValue("entry")
		saved, err := store(r).Drop(r.Context(), who, id)
		if err != nil {
			return nil, err
		}
		name, err := titled(r, saved.Title)
		if err != nil {
			return nil, err
		}

		return back(r, Clocked{Undo: EntriesPath + "/" + id + "/restore"}, "core.hours.deleted", map[string]any{"name": name, "time": sdk.Clock(saved.Minutes)})
	})
}

// Restore brings back what the person has just deleted.
func Restore(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		if err := store(r).Restore(r.Context(), who, r.PathValue("entry")); err != nil {
			return nil, err
		}

		return back(r, Clocked{}, "core.hours.restored", nil)
	})
}

// Records answers the search of the dialog.
func Records(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		query := r.URL.Query()
		text := []rune(clean(query.Get("search")))
		found, err := store(r).Search(r.Context(), who, strings.TrimSpace(string(text[:min(len(text), 100)])), query.Get("person"))

		return web.JSON(map[string]any{"records": found}), err
	})
}

// Offer answers who may log time on a record, and what an hour of it is worth.
func Offer(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		query := r.URL.Query()
		id := query.Get("id")
		if id != "" && !sdk.IsID(id) {
			return nil, sdk.ErrNotFound
		}
		offer, err := store(r).Offer(r.Context(), who, query.Get("key"), id, query.Get("person"))

		return web.JSON(offer), err
	})
}

// Value changes what the hours of a record, or of a group, are worth.
func Value(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var fields struct {
			Key      string    `json:"key"`
			ID       string    `json:"id"`
			Billable bool      `json:"billable"`
			Rate     sdk.Money `json:"rate"`
			Past     bool      `json:"past"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if err := store(r).SetValue(r.Context(), who, fields.Key, fields.ID, timesheet.Value{Billable: fields.Billable, Rate: fields.Rate}, fields.Past); err != nil {
			return nil, err
		}
		if fields.Past {
			return back(r, Clocked{}, "core.hours.value_saved_past", nil)
		}

		return back(r, Clocked{}, "core.hours.value_saved", nil)
	})
}

// clean drops what PostgreSQL does not store in a text.
func clean(text string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", "")
}
