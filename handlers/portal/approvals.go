package portal

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/reviews"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has what the agency sent to approve (EM-91). The same pages serve who has an account, below /portal, and who
// came by a link, below /g: the context says who asks, and never the address.

func theirs(r *web.Request) *reviews.Store {
	return &reviews.Store{Files: files.StoreOf(r), Door: services.From(r.Context()).Portal}
}

// approvalsOf is the kind of record as the pages know it.
func approvalsOf(r *web.Request, res *modules.Resource) works {
	base := Path
	if _, ok := guest.InsideOf(r.Context()); ok {
		base = GuestPath
	}

	return works{Path: base + "/" + res.Review.Client.Path, Texts: res.Key(res.Module, ""), Group: groupAnswers}
}

// turnsOf has the records of a kind that wait for the contact.
func turnsOf(ctx context.Context, tx *sql.Tx, r *web.Request, who modules.Who, res *modules.Resource) ([]reviews.Theirs, error) {
	list, err := theirs(r).List(ctx, tx, who, res)

	return append([]reviews.Theirs{}, slices.DeleteFunc(list, func(one reviews.Theirs) bool { return !one.Turn })...), err
}

func answered(r *web.Request) (res *modules.Resource, id string) {
	return registry(r).Answered(r.PathValue("kind")), r.PathValue("record")
}

// approvalsAtHome has what waits for the contact, on the first page.
func approvalsAtHome(r *web.Request) (all []map[string]any, err error) {
	all = []map[string]any{}
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil || !p.SeesArea(auth.AreaApprovals) {
		return all, err
	}

	return all, read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		kinds, err := registry(r).AllAnswered(ctx, tx, who)
		if err != nil {
			return err
		}
		for _, res := range kinds {
			turns, err := turnsOf(ctx, tx, r, who, res)
			if err != nil {
				return err
			}
			all = append(all, map[string]any{"kind": approvalsOf(r, res), "list": turns})
		}

		return nil
	})
}

// approvals lists what the client received of a kind of record.
func approvals(r *web.Request, res *modules.Resource) *web.Response {
	var list []reviews.Theirs
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) (err error) {
		// The list is empty for a client with nothing, and does not exist for who may not see the area.
		if _, err := registry(r).ReadOut(ctx, tx, who, res); err != nil {
			return err
		}
		list, err = theirs(r).List(ctx, tx, who, res)

		return err
	}); err != nil {
		return failed(r, err)
	}

	return page.Render(r, "PortalApprovals", res.Key(res.Module, "portal_title"), inertia.Props{"kind": approvalsOf(r, res), "list": list})
}

// approval is the page of one record that the client answers about.
func approval(r *web.Request, res *modules.Resource, id string) *web.Response {
	props := inertia.Props{"kind": approvalsOf(r, res)}
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		sheet, err := theirs(r).Sheet(ctx, tx, who, res, id)
		if err != nil {
			return err
		}
		props["sheet"] = sheet
		props["custom"], err = registry(r).CustomOut(ctx, tx, who, res, id)

		return err
	}); err != nil {
		return failed(r, err)
	}
	opened(r, res.ListKey(), id)

	return page.Render(r, "PortalApproval", res.Key(res.Module, "portal_title"), props)
}

func plain(text *string) string {
	if text == nil { // The framework turns an empty text into null.
		return ""
	}

	return strings.ToValidUTF8(strings.ReplaceAll(*text, "\x00", ""), "")
}

// changed answers a change of a contact. What they may not do any more is said on the page, which shows how things are now.
func changed(r *web.Request, err error, done string) *web.Response {
	if refused, ok := errors.AsType[*sdk.FieldError](err); ok {
		return form.RefuseField(r, refused.Field, refused.Key, refused.Values)
	}
	if moved, ok := errors.AsType[*sdk.Changed](err); ok {
		return form.RefuseField(r, "conflict", moved.Key, moved.Values)
	}
	if err != nil {
		return failed(r, err)
	}
	if done == "" {
		return web.Back()
	}
	message, err := form.Text(r, done, nil)
	if err != nil {
		return web.Fail(err)
	}

	return web.Back().With("status", message)
}

// AnswerApproval keeps the answer of a contact, which nobody changes from then on.
func AnswerApproval(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Sending string   `json:"sending"`
		Kind    string   `json:"kind"`
		Reasons []string `json:"reasons"`
		Message *string  `json:"message"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	res, id := answered(r)
	if res == nil {
		return Missing(r)
	}

	return changed(r, theirs(r).Answer(r.Context(), who, res, id, reviews.Answer{Sending: fields.Sending, Kind: fields.Kind, Message: plain(fields.Message), Reasons: fields.Reasons}), "")
}

// CommentApproval keeps a comment of a contact about the version that they answer.
func CommentApproval(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Sending string          `json:"sending"`
		Place   *comments.Place `json:"place"`
		Text    *string         `json:"text"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	res, id := answered(r)
	if res == nil {
		return Missing(r)
	}
	return changed(r, theirs(r).Comment(r.Context(), who, res, id, fields.Sending, fields.Place, plain(fields.Text)), "")
}

// EraseApprovalComment takes back a comment that nobody answered.
func EraseApprovalComment(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	res, id := answered(r)
	if res == nil || !sdk.IsID(r.PathValue("note")) {
		return Missing(r)
	}

	return changed(r, theirs(r).Erase(r.Context(), who, res, id, r.URL.Query().Get("sending"), r.PathValue("note")), "core.reviews.theirs_erased")
}

// ApprovalFile goes to the storage, which shows or saves a file of a version that the client received.
func ApprovalFile(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	res, id := answered(r)
	if res == nil || !sdk.IsID(r.PathValue("file")) {
		return Missing(r)
	}
	address, err := theirs(r).Open(r.Context(), who, res, id, r.PathValue("file"), r.URL.Query().Has("download"))
	if err != nil {
		return failed(r, err)
	}

	return web.Redirect(address).WithHeader("Cache-Control", "no-store").WithHeader("Referrer-Policy", "no-referrer")
}
