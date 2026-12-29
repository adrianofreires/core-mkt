// Package announcements has the pages of what the agency announces: what each person of the team reads, and, for whoever
// takes care of them, all of them (EM-95).
package announcements

import (
	"cmp"
	"context"
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/announcements"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is the page with what the person reads, and AllPath that of whoever takes care of them.
const (
	Path    = announcements.Path
	AllPath = Path + "/all"
)

func store(r *web.Request) *announcements.Store {
	all := services.From(r.Context())

	return &announcements.Store{DB: db.From(r).Pool(), Reg: all.Modules, Door: all.Portal}
}

// Mine returns what the person of the request has to read now.
func Mine(r *web.Request) ([]announcements.Item, error) {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return nil, err
	}

	return store(r).Mine(r, p)
}

// Index has what the person reads.
func Index(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	mine, err := store(r).Mine(r, p)
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "Announcements", "core.announcements.title", inertia.Props{"mine": mine, "manages": p.CanManageAnnouncements()})
}

// Mark says that the person read one, or confirmed it. Unmark takes the first of these back.
func Mark(r *web.Request) *web.Response { return Marked(r, true) }

// Unmark says that the person did not read it.
func Unmark(r *web.Request) *web.Response { return Marked(r, false) }

// Marked is for the team and for the portal. The page that asked says what happened, and has the button that takes it back.
func Marked(r *web.Request, read bool) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if err = store(r).Mark(r, p, r.PathValue("announcement"), read); errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Back()
}

// said shows a message once, with a button that takes the change back unless undo is empty.
func said(r *web.Request, to *web.Response, key string, values map[string]any, undo string) *web.Response {
	message, err := form.Text(r, key, values)
	if err != nil {
		return web.Fail(err)
	}
	to = to.With("status", message)
	if undo == "" {
		return to
	}
	label, err := form.Text(r, "core.comments.undo", nil)
	if err != nil {
		return web.Fail(err)
	}

	return to.With("offer", map[string]any{"label": label, "address": undo})
}

// desk runs fn for whoever takes care of the announcements. Without an action it changes nothing.
func desk(r *web.Request, action string, outcome *modules.Outcome, fn func(context.Context, sdk.Tx, *announcements.Desk) (string, error)) error {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return err
	}
	who, all := modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}, services.From(r.Context())
	run := func(ctx context.Context, tx sdk.Tx) (string, error) {
		return fn(ctx, tx, announcements.In(tx, all.Modules, all.Portal))
	}
	if action == "" {
		return all.Modules.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) error {
			_, err := run(ctx, tx)

			return err
		})
	}

	return all.Modules.Change(r.Context(), db.From(r).Pool(), who, all.Modules.Core(announcements.Kind), "", action, outcome, run)
}

// All has every announcement that the person takes care of.
func All(r *web.Request) *web.Response { return manage(r, nil) }

// New has the form over them. from is one to copy.
func New(r *web.Request) *web.Response {
	from := r.URL.Query().Get("from")
	if from == "" {
		return manage(r, &sdk.Target{Operation: sdk.Create})
	}

	return manage(r, &sdk.Target{Operation: sdk.Copy, ID: from})
}

// Edit has the form of one of them.
func Edit(r *web.Request) *web.Response {
	return manage(r, &sdk.Target{Operation: sdk.Edit, ID: r.PathValue("announcement")})
}

func manage(r *web.Request, target *sdk.Target) *web.Response {
	props := inertia.Props{"writing": nil, "maxTitle": announcements.MaxTitle}
	if err := desk(r, "", nil, func(ctx context.Context, tx sdk.Tx, desk *announcements.Desk) (string, error) {
		all, more, err := desk.All(ctx)
		if err != nil {
			return "", err
		}
		props["all"], props["more"] = all, more
		choices, err := desk.Choices(ctx)
		if err != nil {
			return "", err
		}
		props["choices"] = choices
		if target == nil {
			return "", nil
		}
		var one *announcements.Row
		if target.ID != "" {
			if one, err = desk.Find(ctx, target.ID); err != nil {
				return "", err
			}
			if target.Operation == sdk.Edit && one.State == announcements.Over {
				return "", sdk.ErrNotFound
			}
		}
		custom, err := modules.CustomForm(ctx, tx, services.From(r.Context()).Modules.Core(announcements.Kind), *target)
		props["writing"] = map[string]any{"announcement": one, "copy": target.Operation == sdk.Copy, "custom": custom}

		return "", err
	}); err != nil {
		return records.Failure(r, err)
	}

	return page.Render(r, "AnnouncementsAll", "core.announcements.title", props)
}

// Store keeps a new one.
func Store(r *web.Request) *web.Response { return save(r, sdk.Target{Operation: sdk.Create}) }

// Update changes one.
func Update(r *web.Request) *web.Response {
	return save(r, sdk.Target{Operation: sdk.Edit, ID: r.PathValue("announcement")})
}

func save(r *web.Request, target sdk.Target) *web.Response {
	var fields struct {
		Title    *string            `json:"title"` // The framework turns an empty text into null.
		HTML     *string            `json:"html"`
		Team     *announcements.For `json:"team"`
		Clients  *announcements.For `json:"clients"`
		From     *string            `json:"from"`
		Until    *string            `json:"until"`
		Loud     bool               `json:"loud"`
		Confirms bool               `json:"confirms"`
		ByMail   bool               `json:"byMail"`
		Draft    bool               `json:"draft"`
		Again    bool               `json:"again"`
		Revision int                `json:"revision"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	custom, err := records.CustomOf(r)
	if err != nil {
		return web.Fail(err)
	}
	none := new(string)
	params := &announcements.Params{
		Title: *cmp.Or(fields.Title, none), HTML: *cmp.Or(fields.HTML, none), Team: fields.Team, Clients: fields.Clients,
		From: *cmp.Or(fields.From, none), Until: *cmp.Or(fields.Until, none), Loud: fields.Loud, Confirms: fields.Confirms, ByMail: fields.ByMail,
		Draft: fields.Draft, Again: fields.Again, Revision: fields.Revision,
	}
	action := "created"
	if target.ID != "" {
		action = "changed"
	}
	var state announcements.State
	outcome := &modules.Outcome{}
	if err := desk(r, action, outcome, func(ctx context.Context, tx sdk.Tx, desk *announcements.Desk) (string, error) {
		invalid, err := desk.Check(ctx, target.ID, params)
		if err != nil {
			return "", err
		}

		return records.SaveWithCustom(ctx, tx, services.From(r.Context()).Modules.Core(announcements.Kind), target, custom, invalid, func() (string, error) {
			id, now, err := desk.Save(ctx, target.ID, params)
			state = now
			outcome.Details = map[string]any{"state": string(now), "team": params.Team != nil, "clients": params.Clients != nil}

			return id, err
		})
	}); err != nil {
		return records.Failure(r, err)
	}
	done := map[announcements.State]string{announcements.On: "on_done", announcements.Next: "next_done", announcements.Drafts: "draft_done"}[state]
	if params.Again {
		done = "again_done"
	}

	return form.Done(r, AllPath, "core.announcements."+done, nil)
}

// act changes one of them, and says it.
func act(r *web.Request, action, done, undo string, fn func(context.Context, *announcements.Desk, string) (map[string]any, error)) *web.Response {
	var values map[string]any
	id := r.PathValue("announcement")
	if err := desk(r, action, &modules.Outcome{}, func(ctx context.Context, _ sdk.Tx, desk *announcements.Desk) (_ string, err error) {
		values, err = fn(ctx, desk, id)

		return id, err
	}); err != nil {
		return records.Failure(r, err)
	}
	if undo != "" {
		undo = Path + "/" + id + undo
	}

	return said(r, web.Redirect(AllPath), "core.announcements."+done, values, undo)
}

// End takes one from everybody, and offers to bring it back.
func End(r *web.Request) *web.Response {
	return act(r, "ended", "ended_done", "/end/undo", func(ctx context.Context, desk *announcements.Desk, id string) (map[string]any, error) {
		return nil, desk.End(ctx, id)
	})
}

// Resume brings it back.
func Resume(r *web.Request) *web.Response {
	return act(r, "resumed", "on_done", "", func(ctx context.Context, desk *announcements.Desk, id string) (map[string]any, error) {
		return nil, desk.Resume(ctx, id)
	})
}

// Destroy erases one.
func Destroy(r *web.Request) *web.Response {
	return act(r, "deleted", "deleted_done", "", func(ctx context.Context, desk *announcements.Desk, id string) (map[string]any, error) {
		return nil, desk.Delete(ctx, id)
	})
}

// Remind reminds who has not confirmed it.
func Remind(r *web.Request) *web.Response {
	return act(r, "reminded", "reminded_done", "", func(ctx context.Context, desk *announcements.Desk, id string) (map[string]any, error) {
		count, err := desk.Remind(ctx, id)

		return map[string]any{"count": count}, err
	})
}

// Readers answers who confirmed one, and who is missing.
func Readers(r *web.Request) *web.Response {
	var all announcements.Readers
	if err := desk(r, "", nil, func(ctx context.Context, _ sdk.Tx, desk *announcements.Desk) (_ string, err error) {
		all, err = desk.Readers(ctx, r.PathValue("announcement"))

		return "", err
	}); err != nil {
		return records.Failure(r, err)
	}

	return web.JSON(all).WithHeader("Cache-Control", "no-store")
}
