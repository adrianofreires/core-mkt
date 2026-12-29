// Package comments receives what the team writes about records (EM-64). The pages of the records show it.
package comments

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is where the pages send comments.
const Path = "/app/comments"

func store(r *web.Request) *comments.Store {
	return &comments.Store{DB: db.From(r).Pool(), Reg: services.From(r.Context()).Modules}
}

// with runs a handler for the person who asks. It answers 404 for what is not theirs, and gives the reason
// why a comment was not saved to the field that they wrote in.
func with(r *web.Request, fn func(modules.Who) (*web.Response, error)) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	response, err := fn(modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()})
	if refused, ok := errors.AsType[*comments.Refused](err); ok {
		return form.RefuseField(r, "comment", refused.Key, refused.Values)
	}
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return response
}

// on is with for one comment.
func on(r *web.Request, fn func(who modules.Who, id string) (*web.Response, error)) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		id := r.PathValue("comment")
		if !sdk.IsID(id) {
			return nil, sdk.ErrNotFound
		}

		return fn(who, id)
	})
}

// Of returns the comments for the page of a record. The address may ask for more conversations, in "talk", and
// for one comment.
func Of(r *web.Request, who modules.Who, key, id string) (*comments.Talk, error) {
	query := comments.Query{Comment: r.URL.Query().Get("comment")}
	query.Conversations, _ = strconv.Atoi(r.URL.Query().Get("talk")) // Anything else is the usual number.
	if !sdk.IsID(query.Comment) {
		query.Comment = ""
	}

	return store(r).Of(r.Context(), who, key, id, query)
}

// Count is how many comments a record has, for whoever sees it.
func Count(r *web.Request, who modules.Who, key, id string) (count int, err error) {
	registry := services.From(r.Context()).Modules
	err = registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) error {
		counts, err := comments.Counts(ctx, tx, key, id)
		count = counts[id]

		return err
	})

	return count, err
}

// People answers who may be called in a comment on a record.
func People(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		id := r.URL.Query().Get("id")
		if !sdk.IsID(id) {
			return nil, sdk.ErrNotFound
		}
		circle, err := store(r).Circle(r.Context(), who, r.URL.Query().Get("key"), id)

		return web.JSON(circle), err
	})
}

// Store saves a comment, or an answer.
func Store(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var fields struct {
			Key  string  `json:"key"`
			ID   string  `json:"id"`
			Root *string `json:"root"` // The framework turns an empty text into null.
			Text *string `json:"text"`
			// At is for a comment about a version (EM-88).
			At *comments.At `json:"at"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		root := text(fields.Root)
		if !sdk.IsID(fields.ID) || root != "" && !sdk.IsID(root) {
			return nil, sdk.ErrNotFound
		}
		_, err := store(r).Add(r.Context(), who, fields.Key, fields.ID, root, text(fields.Text), fields.At)

		return web.Back(), err
	})
}

// Update changes the text of a comment.
func Update(r *web.Request) *web.Response {
	return on(r, func(who modules.Who, id string) (*web.Response, error) {
		var fields struct {
			Text *string `json:"text"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}

		return web.Back(), store(r).Edit(r.Context(), who, id, text(fields.Text))
	})
}

// Destroy deletes a comment, and offers to bring it back.
func Destroy(r *web.Request) *web.Response {
	return on(r, func(who modules.Who, id string) (*web.Response, error) {
		answered, err := store(r).Delete(r.Context(), who, id)
		if err != nil {
			return nil, err
		}
		key := "core.comments.deleted"
		if answered {
			key = "core.comments.deleted_answered"
		}
		message, err := form.Text(r, key, nil)
		if err != nil {
			return nil, err
		}
		undo, err := form.Text(r, "core.comments.undo", nil)

		return web.Back().With("status", message).With("offer", map[string]any{"label": undo, "address": Path + "/" + id + "/restore"}), err
	})
}

// Restore brings back what the person has just deleted.
func Restore(r *web.Request) *web.Response {
	return on(r, func(who modules.Who, id string) (*web.Response, error) {
		return web.Back(), store(r).Restore(r.Context(), who, id)
	})
}

// Mark says that the person has seen a comment, or not any more.
func Mark(r *web.Request) *web.Response {
	return on(r, func(who modules.Who, id string) (*web.Response, error) {
		var fields struct {
			Aware bool `json:"aware"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}

		return web.Back(), store(r).Mark(r.Context(), who, id, fields.Aware)
	})
}

// Resolve says that a conversation about a version is done, or opens it again.
func Resolve(r *web.Request) *web.Response {
	return on(r, func(who modules.Who, id string) (*web.Response, error) {
		var fields struct {
			Resolved bool `json:"resolved"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}

		return web.Back(), store(r).Resolve(r.Context(), who, id, fields.Resolved)
	})
}

// text reads what someone wrote, without what PostgreSQL does not store.
func text(value *string) string {
	if value == nil {
		return ""
	}

	return strings.ReplaceAll(strings.ToValidUTF8(*value, ""), "\x00", "")
}
