package records

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// importBody is the largest request of an import, in bytes. A file of 10 MB fits, with what JSON adds.
const importBody = 24 << 20

// importTime is how long an import may take. The largest one takes some seconds, or more on a small server.
const importTime = 2 * time.Minute

// maxEmails is how many people one file may name by e-mail.
const maxEmails = 1000

// importRoutes are those that bring records from a file. The browser reads the file and sends the values.
func (p pages) importRoutes(route *routing.Router) {
	route.Middleware(imports{p.Resource}).Group(func(route *routing.Router) {
		route.Get(p.importPath(), p.importPage)
		route.Get(p.importPath()+"/model", p.importModel)
		route.Post(p.importPath()+"/people", p.importPeople)
		route.Timeout(importTime).Post(p.importPath()+"/undo", p.undoImport)
		large := route.Limits(web.Limits{Body: importBody}).Timeout(importTime)
		large.Post(p.importPath()+"/known", p.importKnown)
		large.Post(p.importPath(), p.storeImport)
	})
}

func (p pages) importPath() string { return p.path() + "/import" }

// imports answers 404 to whoever may not bring records of a kind.
type imports struct{ resource *modules.Resource }

func (i imports) Handle(r *web.Request, next web.Next) *web.Response {
	if who, err := whoOf(r); err != nil || !i.resource.Imports(who.Principal) {
		return web.Abort(http.StatusNotFound)
	}

	return next(r)
}

// importKind is a kind of record that a file may bring.
type importKind struct {
	// Key names it, and Into is the key of the kind that takes it.
	Key      string            `json:"key"`
	Into     string            `json:"into,omitempty"`
	Path     string            `json:"path"`
	Texts    string            `json:"texts"`
	Fields   []sdk.ImportField `json:"fields"`
	Statuses []sdk.Status      `json:"statuses"`
	// Takers are the records of the other kind that may take these.
	Takers []sdk.Option `json:"takers"`
	Parts  int          `json:"parts"`
}

func (p pages) importKind(ctx context.Context, tx sdk.Tx) (kind importKind, err error) {
	kind = importKind{Key: p.ListKey(), Path: p.path(), Texts: p.key(""), Parts: p.Import.Parts, Takers: []sdk.Option{}}
	if kind.Fields, err = p.Import.Fields(ctx, tx); err != nil {
		return kind, err
	}
	kind.Statuses, err = p.StatusesIn(ctx, tx)
	kind.Statuses = slices.DeleteFunc(slices.Clone(kind.Statuses), func(one sdk.Status) bool { return one.Aside })

	return kind, err
}

func (p pages) importPage(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	registry := services.From(r.Context()).Modules
	read := func(resource *modules.Resource, fn func(context.Context, sdk.Tx) error) error {
		return registry.Read(r.Context(), db.From(r).Pool(), who, resource, fn)
	}

	// The file may bring another kind of record than the one of this list.
	kinds := []importKind{}
	for _, resource := range registry.Resources() {
		if !resource.Imports(who.Principal) {
			continue
		}
		var kind importKind
		if err := read(resource, func(ctx context.Context, tx sdk.Tx) (err error) {
			kind, err = pages{resource}.importKind(ctx, tx)
			taker := registry.Sibling(resource, resource.Import.Into)
			if err != nil || taker == nil {
				return err
			}
			kind.Into = taker.ListKey()
			kind.Takers, err = taker.Import.Takers(ctx, tx)

			return err
		}); err != nil {
			return failure(r, err)
		}
		kinds = append(kinds, kind)
	}

	props := inertia.Props{"kind": p.ListKey(), "kinds": kinds, "path": p.path(), "max": modules.MaxImport, "days": modules.ImportDays}
	directory := registry.Core("client")
	props["createsClients"] = directory != nil && directory.Imports(who.Principal)
	if err := read(p.Resource, func(ctx context.Context, tx sdk.Tx) error {
		clients, err := tx.Clients(ctx)
		if err != nil {
			return err
		}
		names := []string{}
		for _, client := range clients {
			names = append(names, client.Name)
		}
		past, err := modules.PastImports(ctx, tx)
		if err != nil {
			return err
		}
		props["clients"], props["past"] = names, pastOf(past)

		return nil
	}); err != nil {
		return failure(r, err)
	}

	return page.Render(r, "RecordImport", "core.import.title", props)
}

// brought is how many records of a kind an import created. Texts is the start of the keys of the kind.
type brought struct {
	Texts string `json:"texts"`
	Path  string `json:"path"`
	Count int    `json:"count"`
}

func countsOf(counts []modules.ImportCount) []brought {
	all := []brought{}
	for _, count := range counts {
		of := pages{count.Resource}
		all = append(all, brought{of.key(""), of.path(), count.Count})
	}

	return all
}

type pastImport struct {
	ID     string    `json:"id"`
	Path   string    `json:"path"`
	File   string    `json:"file"`
	At     string    `json:"at"`
	Undone bool      `json:"undone"`
	Counts []brought `json:"counts"`
}

func pastOf(past []modules.PastImport) []pastImport {
	all := []pastImport{}
	for _, one := range past {
		all = append(all, pastImport{one.ID, pages{one.Resource}.path(), one.File, one.At, one.Undone, countsOf(one.Counts)})
	}

	return all
}

// importPeople finds in the team the addresses that a file has.
func (p pages) importPeople(r *web.Request) *web.Response {
	var sent struct {
		Emails []string `json:"emails"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	emails := sent.Emails[:min(len(sent.Emails), maxEmails)]
	for i, email := range emails {
		emails[i] = strings.ToLower(clean(email))
	}
	var found map[string]string

	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		found, err = modules.PeopleByEmail(ctx, tx, emails)

		return err
	}, func(modules.Who) *web.Response { return web.JSON(map[string]any{"people": found}) })
}

// batchOf reads the rows. They come as one text, because the framework limits how many fields a request has
// and would turn each empty text into null.
func batchOf(r *web.Request) (batch modules.ImportBatch, err error) {
	var sent struct {
		Batch string `json:"batch"`
	}
	if err := r.BindInto(&sent); err != nil {
		return batch, err
	}
	if json.Unmarshal([]byte(sent.Batch), &batch) != nil {
		return batch, sdk.ErrNotFound
	}
	batch.File = clean(batch.File)
	for i := range batch.Into {
		batch.Into[i].Name, batch.Into[i].Client = clean(batch.Into[i].Name), clean(batch.Into[i].Client)
	}
	for _, row := range batch.Rows {
		for _, values := range row.Values {
			for i := range values {
				values[i] = clean(values[i])
			}
		}
	}
	for i := range batch.Rows {
		batch.Rows[i].Client = clean(batch.Rows[i].Client)
	}

	return batch, nil
}

// importKnown answers with the positions of the rows that the system already has.
func (p pages) importKnown(r *web.Request) *web.Response {
	batch, err := batchOf(r)
	if err != nil {
		return failure(r, err)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	known, err := services.From(r.Context()).Modules.KnownRows(r.Context(), db.From(r).Pool(), who, p.Resource, batch)
	if err != nil {
		return failure(r, err)
	}
	if known == nil {
		known = []int{}
	}

	return web.JSON(map[string]any{"known": known})
}

// refusedRow is a value of a row that keeps the file out. Row is -1 when it is about the whole file.
type refusedRow struct {
	Row     int    `json:"row"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (p pages) storeImport(r *web.Request) *web.Response {
	batch, err := batchOf(r)
	if err != nil {
		return failure(r, err)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	counts, err := services.From(r.Context()).Modules.Import(r.Context(), db.From(r).Pool(), who, p.Resource, batch)
	refused := []refusedRow{}
	if reasons, ok := errors.AsType[modules.ImportRefused](err); ok {
		for _, one := range reasons {
			message, err := form.Text(r, one.Key, one.Values)
			if err != nil {
				return web.Fail(err)
			}
			refused = append(refused, refusedRow{one.Row, one.Field, message})
		}
	} else if err != nil {
		return failure(r, err)
	}

	return web.JSON(map[string]any{"counts": countsOf(counts), "errors": refused})
}

// undoImport takes back what an import brought. The answer has what stays, by reason.
func (p pages) undoImport(r *web.Request) *web.Response {
	var sent struct {
		ID string `json:"id"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	stay, err := services.From(r.Context()).Modules.UndoImport(r.Context(), db.From(r).Pool(), who, p.Resource, sent.ID)
	if err != nil {
		return failure(r, err)
	}
	groups, err := leftBy(r, stay)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"left": groups})
}

// importModel downloads a spreadsheet with the names of the columns and one row as an example.
func (p pages) importModel(r *web.Request) *web.Response {
	var names, example []string
	return p.read(r, func(ctx context.Context, tx sdk.Tx) error {
		fields, err := p.Import.Fields(ctx, tx)
		if err != nil {
			return err
		}
		today, err := tx.Today(ctx)
		if err != nil {
			return err
		}
		for _, field := range fields {
			if slices.Contains([]sdk.ImportRole{sdk.ImportFinished, sdk.ImportArchived}, field.Role) {
				continue
			}
			name := field.Text
			if name == "" {
				if name, err = form.Text(r, field.Label, nil); err != nil {
					return err
				}
			}
			value := ""
			switch {
			case field.Example != "":
				value, err = form.Text(r, field.Example, nil)
			case field.Kind == sdk.FieldDate:
				value = today
			case field.Kind == sdk.FieldHours:
				value = "4"
			case field.Kind == sdk.FieldAmounts && len(field.Options) > 0:
				if value = field.Options[0].Text; value == "" {
					value, err = form.Text(r, field.Options[0].Label, nil)
				}
				value += ": 2"
			case field.Text != "":
				value = customExample(field)
			case field.Kind == sdk.FieldSelect && len(field.Options) > 0:
				if value = field.Options[0].Text; value == "" {
					value, err = form.Text(r, field.Options[0].Label, nil)
				}
			}
			if err != nil {
				return err
			}
			names, example = append(names, name), append(example, value)
		}

		return nil
	}, func(modules.Who) *web.Response {
		file, err := workbook(names, example)
		if err != nil {
			return web.Fail(err)
		}

		return web.Attachment(p.Path+"-"+middleware.CurrentLocale(r.Context())+".xlsx", bytes.NewReader(file))
	})
}

// customExample is a value for a custom field, or empty where its name already says what goes there. A date goes with
// the others.
func customExample(field sdk.ImportField) string {
	if field.Format != nil {
		return field.Format.Example
	}
	for _, option := range field.Options {
		if option.Value != "" && option.Text != "" {
			return option.Text
		}
	}

	return map[sdk.FieldKind]string{
		sdk.FieldDecimal: "100", sdk.FieldMoney: "100", sdk.FieldTime: "09:00", sdk.FieldColor: "#0F6B5C", sdk.FieldEmail: "maria@example.com",
		sdk.FieldLink: "https://example.com", sdk.FieldPeriod: "2026-01-01/2026-12-31", sdk.FieldMoment: "2026-01-01 09:00",
	}[field.Kind]
}

const (
	sheetSpace   = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"`
	relationSpec = `xmlns="http://schemas.openxmlformats.org/package/2006/relationships"`
	officeSpec   = `http://schemas.openxmlformats.org/officeDocument/2006/relationships`
	mainType     = `application/vnd.openxmlformats-officedocument.spreadsheetml`
)

// workbook writes a spreadsheet of Excel with one sheet, whose cells are texts.
func workbook(rows ...[]string) ([]byte, error) {
	var sheet strings.Builder
	sheet.WriteString(xml.Header + `<worksheet ` + sheetSpace + `><cols><col min="1" max="50" width="22" customWidth="1"/></cols><sheetData>`)
	for _, row := range rows {
		sheet.WriteString(`<row>`)
		for _, cell := range row {
			sheet.WriteString(`<c t="inlineStr"><is><t xml:space="preserve">`)
			if err := xml.EscapeText(&sheet, []byte(cell)); err != nil {
				return nil, err
			}
			sheet.WriteString(`</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)

	var file bytes.Buffer
	archive := zip.NewWriter(&file)
	for _, part := range [][2]string{
		{"[Content_Types].xml", xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Override PartName="/xl/workbook.xml" ContentType="` + mainType + `.sheet.main+xml"/>` +
			`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="` + mainType + `.worksheet+xml"/></Types>`},
		{"_rels/.rels", xml.Header + `<Relationships ` + relationSpec + `><Relationship Id="rId1" Type="` + officeSpec + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", xml.Header + `<workbook ` + sheetSpace + ` xmlns:r="` + officeSpec + `"><sheets><sheet name="1" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", xml.Header + `<Relationships ` + relationSpec + `><Relationship Id="rId1" Type="` + officeSpec + `/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
		{"xl/worksheets/sheet1.xml", sheet.String()},
	} {
		w, err := archive.Create(part[0])
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(part[1])); err != nil {
			return nil, err
		}
	}
	err := archive.Close()

	return file.Bytes(), err
}
