package records

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	talks "github.com/adrianofreires/core-mkt/internal/core/showing"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// MessagesPath is where the team writes to the clients (EM-90). Showing a record is one of its actions.
const MessagesPath = "/app/messages"

func showing(r *web.Request) *talks.Store {
	all := services.From(r.Context())

	return &talks.Store{DB: db.From(r).Pool(), Reg: all.Modules, Door: all.Portal, Links: Signings(r)}
}

// Asked reads a number of the address, or 0.
func Asked(r *web.Request, name string) int {
	count, _ := strconv.Atoi(r.URL.Query().Get(name)) // Anything else is the usual number.

	return count
}

// inPortal marks the records of a list that the client sees.
func (p pages) inPortal(ctx context.Context, tx sdk.Tx, r *web.Request, rows ...*sdk.Row) error {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	views, err := modules.PortalViews(ctx, tx, p.here(r).Resource, ids...)
	for _, row := range rows {
		switch view := views[row.ID]; {
		case view.Shown:
			row.Portal = "shown"
		case view.Marked:
			row.Portal = "held"
		}
	}

	return err
}

// messages runs a change to a conversation with a client. Everything about it answers 404 while the portal is closed.
func messages(r *web.Request, done string, fn func(who modules.Who, store *talks.Store) error) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	err = fn(who, showing(r))
	if refused, ok := errors.AsType[*talks.Refused](err); ok {
		return form.RefuseField(r, "message", refused.Key, refused.Values)
	}
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	message, err := form.Text(r, done, nil)
	if err != nil {
		return web.Fail(err)
	}

	return web.Back().With("status", message)
}

// SendMessage writes to the client of a record.
func SendMessage(r *web.Request) *web.Response {
	var fields struct {
		Key  string  `json:"key"`
		ID   string  `json:"id"`
		Text *string `json:"text"` // The framework turns an empty text into null.
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return messages(r, "core.showing.sent", func(who modules.Who, store *talks.Store) error {
		if !sdk.IsID(fields.ID) {
			return sdk.ErrNotFound
		}
		text := ""
		if fields.Text != nil {
			text = clean(*fields.Text)
		}

		return store.Write(r.Context(), who, fields.Key, fields.ID, text)
	})
}

// EraseMessage takes the text of a message away, for whoever wrote it.
func EraseMessage(r *web.Request) *web.Response {
	return messages(r, "core.showing.erased", func(who modules.Who, store *talks.Store) error {
		id := r.PathValue("message")
		if !sdk.IsID(id) {
			return sdk.ErrNotFound
		}

		return store.Erase(r.Context(), who, id)
	})
}
