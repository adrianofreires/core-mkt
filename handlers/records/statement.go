package records

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// statementBody is the largest request of a statement, in bytes.
const statementBody = 4 << 20

// statementRoutes compare the records with what a bank says (EM-125). The browser reads the file and sends its lines.
func (p pages) statementRoutes(route *routing.Router) {
	path := p.statementPath()
	route.Get(path, p.statementPage)
	route.Timeout(importTime).Post(path+"/undo", p.undoStatement)
	large := route.Limits(web.Limits{Body: statementBody}).Timeout(importTime)
	large.Post(path+"/read", p.readStatement)
	large.Post(path, p.storeStatement)
	route.Post(path+"/pool", p.poolStatement)
}

func (p pages) statementPath() string { return p.path() + "/statement" }

// comparing runs fn for whoever may bring a statement. For the others there is nothing here.
func (p pages) comparing(r *web.Request, fn func(context.Context, sdk.Tx) error) func(context.Context, sdk.Tx) error {
	return func(ctx context.Context, tx sdk.Tx) error {
		if who, err := whoOf(r); err != nil || !p.Compares(who.Principal) || !p.Statement.Sees(tx) {
			return sdk.ErrNotFound
		}

		return fn(ctx, tx)
	}
}

func (p pages) statementPage(r *web.Request) *web.Response {
	var accounts []sdk.Option
	var past []sdk.PastStatement

	return p.read(r, p.comparing(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if accounts, err = p.Statement.Accounts(ctx, tx); err != nil {
			return err
		}
		past, err = p.Statement.Past(ctx, tx)

		return err
	}), func(modules.Who) *web.Response {
		return page.Render(r, "RecordStatement", p.key("statement"), inertia.Props{
			"path": p.path(), "texts": p.key(""), "accounts": accounts, "past": past, "account": r.URL.Query().Get("account"), "max": modules.MaxStatement, "days": modules.ImportDays,
		})
	})
}

// sentStatement is a file with the answers for its lines. It comes as one text, as an import does.
type sentStatement struct {
	ID      string            `json:"id"`
	File    sdk.StatementFile `json:"file"`
	Answers map[int]string    `json:"answers"`
}

func statementOf(r *web.Request) (one sentStatement, err error) {
	var sent struct {
		Statement string `json:"statement"`
	}
	if err := r.BindInto(&sent); err != nil {
		return one, err
	}
	if json.Unmarshal([]byte(sent.Statement), &one) != nil {
		return one, sdk.ErrNotFound
	}

	return one, modules.CheckStatement(&one.File)
}

// refusedStatement answers with the reason for a file, or for one of its lines, and with a failure for anything else.
func refusedStatement(r *web.Request, err error) *web.Response {
	one, row := refusedRow{Row: -1}, (*sdk.RowError)(nil)
	refused, ok := errors.AsType[*sdk.FieldError](err)
	if row, ok = errors.AsType[*sdk.RowError](err); ok {
		one.Row, refused = row.Row, &row.FieldError
	}
	if refused == nil {
		return failure(r, err)
	}
	message, err := form.Text(r, refused.Key, refused.Values)
	if err != nil {
		return web.Fail(err)
	}
	one.Field, one.Message = refused.Field, message

	return web.JSON(map[string]any{"refused": one})
}

func (p pages) readStatement(r *web.Request) *web.Response {
	sent, err := statementOf(r)
	if err != nil {
		return failure(r, err)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var reading *sdk.StatementReading
	if err := services.From(r.Context()).Modules.Read(r.Context(), db.From(r).Pool(), who, p.Resource, p.comparing(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		reading, err = p.Statement.Read(ctx, tx, sent.File)

		return err
	})); err != nil {
		return refusedStatement(r, err)
	}

	return web.JSON(map[string]any{"reading": reading})
}

// poolStatement has what one line may be together with others.
func (p pages) poolStatement(r *web.Request) *web.Response {
	sent, err := statementOf(r)
	if err != nil {
		return failure(r, err)
	}
	if len(sent.File.Lines) != 1 {
		return web.Abort(http.StatusNotFound)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var pool *sdk.StatementPool
	if err := services.From(r.Context()).Modules.Read(r.Context(), db.From(r).Pool(), who, p.Resource, p.comparing(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		pool, err = p.Statement.Pool(ctx, tx, sent.File)

		return err
	})); err != nil {
		return refusedStatement(r, err)
	}

	return web.JSON(map[string]any{"pool": pool})
}

func (p pages) storeStatement(r *web.Request) *web.Response {
	sent, err := statementOf(r)
	if err != nil {
		return failure(r, err)
	}
	if !sdk.IsID(sent.ID) || len(sent.Answers) == 0 {
		return web.Abort(http.StatusNotFound)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	said := []sdk.Notice{}
	outcome := &modules.Outcome{Details: map[string]any{"lines": len(sent.Answers)}}
	if err := p.write(r, who, p.Write, "statement", outcome, p.comparingID(r, sent.ID, func(ctx context.Context, tx sdk.Tx) (err error) {
		said, err = p.SaveStatement(ctx, tx, sent.ID, sent.File, sent.Answers)

		return err
	})); err != nil {
		return refusedStatement(r, err)
	}

	return web.JSON(map[string]any{"id": sent.ID, "said": said})
}

func (p pages) comparingID(r *web.Request, id string, fn func(context.Context, sdk.Tx) error) func(context.Context, sdk.Tx) (string, error) {
	return func(ctx context.Context, tx sdk.Tx) (string, error) { return id, p.comparing(r, fn)(ctx, tx) }
}

// undoStatement takes back what a statement brought. The answer has what stays, by reason.
func (p pages) undoStatement(r *web.Request) *web.Response {
	var sent struct {
		ID string `json:"id"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	if !sdk.IsID(sent.ID) {
		return web.Abort(http.StatusNotFound)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var stay []sdk.Left
	if err := p.write(r, who, p.Write, "statement_undone", &modules.Outcome{}, p.comparingID(r, sent.ID, func(ctx context.Context, tx sdk.Tx) (err error) {
		stay, err = p.Statement.Undo(ctx, tx, sent.ID)

		return err
	})); err != nil {
		return failure(r, err)
	}
	groups, err := leftBy(r, stay)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"left": groups})
}
