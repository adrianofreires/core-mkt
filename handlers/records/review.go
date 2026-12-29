package records

import (
	"context"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/reviews"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has the versions and the decisions of the records that the team approves (EM-88).

// contentsOf reads a version from a form. That of a new record comes with its fields.
func contentsOf(r *web.Request) (reviews.Contents, error) {
	var sent struct {
		Contents struct {
			Items []struct {
				File *string `json:"file"` // The framework turns an empty text into null.
				URL  *string `json:"url"`
			} `json:"items"`
			Caption  *string  `json:"caption"`
			Note     *string  `json:"note"`
			Resolves []string `json:"resolves"`
			Send     bool     `json:"send"`
			Seen     int      `json:"seen"`
		} `json:"contents"`
	}
	if err := r.BindInto(&sent); err != nil {
		return reviews.Contents{}, err
	}
	text := textOf
	from := sent.Contents
	c := reviews.Contents{Caption: text(from.Caption), Note: text(from.Note), Resolves: from.Resolves, Send: from.Send, Seen: from.Seen}
	for _, one := range from.Items {
		c.Items = append(c.Items, reviews.Item{File: text(one.File), URL: text(one.URL)})
	}

	return c, nil
}

// startReview keeps the first version of a new record.
func (p pages) startReview(ctx context.Context, tx sdk.Tx, id string, c reviews.Contents) error {
	if p.Review == nil {
		return nil
	}
	c.Resolves, c.Seen = nil, 0

	return reviews.Put(ctx, tx, p.Resource, id, c)
}

// putVersion sends a version of a record, or keeps it as a draft.
func (p pages) putVersion(r *web.Request) *web.Response {
	id := r.PathValue("record")
	contents, err := contentsOf(r)
	if err != nil {
		return web.Fail(err)
	}
	if !sdk.IsID(id) {
		return failure(r, sdk.ErrNotFound)
	}
	action := "version_kept"
	if contents.Send {
		action = "version_sent"
	}
	var outcome modules.Outcome

	return p.change(r, "", action, &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return id, reviews.Put(ctx, tx, p.Resource, id, contents)
	}, func() *web.Response { return p.back(r, outcome, "core.reviews.kept", nil) })
}

// decide keeps what a reviewer decided, and offers the next record that waits for them.
func (p pages) decide(r *web.Request) *web.Response {
	id := r.PathValue("record")
	var sent struct {
		Decision string   `json:"decision"`
		Reasons  []string `json:"reasons"`
		Message  *string  `json:"message"`
		Seen     int      `json:"seen"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	action, ok := map[string]string{"approve": "approved", "change": "changes_asked", "reopen": "reopened"}[sent.Decision]
	if !ok || !sdk.IsID(id) {
		return failure(r, sdk.ErrNotFound)
	}
	verdict := reviews.Verdict{Kind: sent.Decision, Reasons: sent.Reasons, Seen: sent.Seen}
	if sent.Message != nil {
		verdict.Message = clean(*sent.Message)
	}
	var outcome modules.Outcome

	return p.change(r, "", action, &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		if err := reviews.Decide(ctx, tx, p.Resource, id, verdict); err != nil || sent.Decision == "reopen" {
			return id, err
		}
		waiting, err := p.Review.Waiting(ctx, tx)
		if len(waiting) > 0 {
			tx.Offer(sdk.Offer{Label: "core.reviews.next", ID: waiting[0]})
		}

		return id, err
	}, func() *web.Response {
		return p.back(r, outcome, "core.reviews.done_"+action, map[string]any{"version": sent.Seen})
	})
}

// covers writes the small image of each record of a list.
func (p pages) covers(ctx context.Context, r *web.Request, tx sdk.Tx, rows []*sdk.Row) error {
	if p.Review == nil {
		return nil
	}
	found, err := reviews.Covers(ctx, tx, files.StoreOf(r), p.ListKey(), idsOf(rows)...)
	for _, row := range rows {
		row.Cover = found[row.ID]
	}

	return err
}

// tray adds what the form of a new record needs to send files.
func (p pages) tray(ctx context.Context, r *web.Request, tx sdk.Tx, props inertia.Props) (err error) {
	if p.Review != nil {
		props["tray"], err = reviews.TrayOf(ctx, tx, files.StoreOf(r))
	}

	return err
}

// besides lists the records of other modules that also show on the page of this one: see sdk.Resource.Beside. The form of a
// new one opens there, while the address has its path in "new".
func (p pages) besides(ctx context.Context, tx sdk.Tx, r *web.Request, id string) ([]inertia.Props, error) {
	raw, registry, who := modules.Inside(tx)
	all := []inertia.Props{}
	for _, resource := range registry.BesideOf(p.Resource, who) {
		child := pages{resource}
		as := registry.Inside(raw, who, resource)
		with := modules.Beside(p.ListKey(), id)
		list, _, err := child.list(ctx, as, sdk.ListQuery{Filters: map[string][]string{}, With: with})
		if err != nil {
			return nil, err
		}
		rows := []*sdk.Row{}
		for i := range list.Rows {
			rows = append(rows, &list.Rows[i])
		}
		if err := child.covers(ctx, r, as, rows); err != nil {
			return nil, err
		}
		props := child.about(r, who)
		if props["statuses"], err = child.StatusesIn(ctx, as); err != nil {
			return nil, err
		}
		props["rows"], props["total"], props["reviews"] = list.Rows, list.Total, child.Review != nil
		if child.Inline && as.Can(child.Write) && r.URL.Query().Get("new") == child.Path {
			if props["form"], err = child.Form(ctx, as, sdk.Target{Operation: sdk.Create, With: with}); err != nil {
				return nil, err
			}
			if err := child.tray(ctx, r, as, props); err != nil {
				return nil, err
			}
		}
		all = append(all, props)
	}

	return all, nil
}

// reviewOf is the review of a record, for its page.
func (p pages) reviewOf(ctx context.Context, tx sdk.Tx, r *web.Request, id string) (*reviews.Page, error) {
	if p.Review == nil {
		return nil, nil
	}

	return outwards(r).Of(ctx, tx, services.From(r.Context()).Modules.Find(p.ListKey()), id)
}

func outwards(r *web.Request) *reviews.Store {
	return &reviews.Store{Files: files.StoreOf(r), Door: services.From(r.Context()).Portal}
}

// toClient has what the team does with the client of a record (EM-91). The store checks the permission of each one.
func (p pages) toClient(route *routing.Router) {
	base := p.path() + "/{record}/client"
	route.Middleware(middleware.RequirePortal{}).Group(func(route *routing.Router) {
		route.Post(base, p.sendOut)
		route.Delete(base, p.takeBack)
		route.Post(base+"/answers", p.registerAnswer)
		route.Post(base+"/links", p.linkOut)
		route.Post(base+"/reminder", p.remindClient)
		route.Post(base+"/mails/{contact}", p.mailAgain)
		route.Post(base+"/notes/{note}", p.answerNote)
		route.Put(base+"/notes/{note}/resolved", p.resolveNote)
	})
}

// outward runs one of those changes, which says itself what it did.
func (p pages) outward(r *web.Request, action string, fn func(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error) *web.Response {
	id, res := r.PathValue("record"), p.here(r).Resource
	if !sdk.IsID(id) || res.Review == nil || res.Review.Client == nil {
		return failure(r, sdk.ErrNotFound)
	}
	var outcome modules.Outcome

	return p.change(r, "", action, &outcome, func(ctx context.Context, tx sdk.Tx) (string, error) { return id, fn(ctx, tx, res, id) },
		func() *web.Response { return p.back(r, outcome, "", nil) })
}

func (p pages) sendOut(r *web.Request) *web.Response {
	var sent struct {
		To      []string `json:"to"`
		All     bool     `json:"all"`
		Due     *string  `json:"due"`
		Message *string  `json:"message"`
		Seen    int      `json:"seen"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}

	return p.outward(r, "sent_to_client", func(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error {
		return outwards(r).Send(ctx, tx, res, id, reviews.Sending{To: sent.To, All: sent.All, Due: textOf(sent.Due), Message: textOf(sent.Message), Seen: sent.Seen})
	})
}

func (p pages) takeBack(r *web.Request) *web.Response {
	return p.outward(r, "taken_from_client", reviews.Withdraw)
}

func (p pages) registerAnswer(r *web.Request) *web.Response {
	var sent struct {
		Contact string  `json:"contact"`
		Kind    string  `json:"kind"`
		Message *string `json:"message"`
		Seen    int     `json:"seen"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}

	return p.outward(r, "client_answer_registered", func(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error {
		return reviews.Register(ctx, tx, res, id, reviews.Registered{Contact: sent.Contact, Kind: sent.Kind, Message: textOf(sent.Message), Seen: sent.Seen})
	})
}

// linkOut answers with a new link for a contact, once: nothing else ever has it.
func (p pages) linkOut(r *web.Request) *web.Response {
	var sent struct {
		Contact string `json:"contact"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	root, err := middleware.PortalRoot(r)
	if err != nil {
		return web.Fail(err)
	}
	var token string

	id, res := r.PathValue("record"), p.here(r).Resource
	if !sdk.IsID(id) || res.Review == nil || res.Review.Client == nil {
		return failure(r, sdk.ErrNotFound)
	}
	var outcome modules.Outcome

	return p.change(r, "", "client_link", &outcome, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		token, err = outwards(r).Link(ctx, tx, res, id, sent.Contact)

		return id, err
	}, func() *web.Response {
		return web.JSON(map[string]string{"link": root + "/g#" + token}).WithHeader("Cache-Control", "no-store")
	})
}

// remindClient asks once more for the answers that are missing.
func (p pages) remindClient(r *web.Request) *web.Response {
	return p.outward(r, "client_reminded", func(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error {
		return outwards(r).Remind(ctx, tx, res, id)
	})
}

// mailAgain tries once more an e-mail that did not go to a contact.
func (p pages) mailAgain(r *web.Request) *web.Response {
	return p.outward(r, "client_mailed_again", func(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error {
		if !sdk.IsID(r.PathValue("contact")) {
			return sdk.ErrNotFound
		}

		return outwards(r).MailAgain(ctx, tx, res, id, r.PathValue("contact"))
	})
}

func (p pages) answerNote(r *web.Request) *web.Response {
	var sent struct {
		Text *string `json:"text"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}

	return p.outward(r, "client_answered", func(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error {
		if !sdk.IsID(r.PathValue("note")) {
			return sdk.ErrNotFound
		}

		return reviews.Reply(ctx, tx, res, id, r.PathValue("note"), textOf(sent.Text))
	})
}

func (p pages) resolveNote(r *web.Request) *web.Response {
	var sent struct {
		Resolved bool `json:"resolved"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}

	return p.outward(r, "client_note_resolved", func(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string) error {
		if !sdk.IsID(r.PathValue("note")) {
			return sdk.ErrNotFound
		}

		return reviews.Resolve(ctx, tx, res, id, r.PathValue("note"), sent.Resolved)
	})
}

// textOf reads a text of a form, because the framework turns an empty one into null.
func textOf(value *string) string {
	if value == nil {
		return ""
	}

	return clean(*value)
}
