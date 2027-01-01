package records

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/paper"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
)

// export downloads the parts of a record that the person chose. The audit trail records it.
func (p pages) export(r *web.Request) *web.Response {
	id, format := r.PathValue("record"), r.URL.Query().Get("format")
	var parts []string
	for _, part := range p.Exports {
		if slices.Contains(r.URL.Query()["parts"], part.Value) {
			parts = append(parts, part.Value)
		}
	}
	if !sdk.IsID(id) || len(parts) == 0 || !slices.Contains([]string{"csv", "json"}, format) && (format != "pdf" || p.Document == nil) {
		return web.Abort(http.StatusNotFound)
	}

	var name, day string
	var tables []sdk.Table
	var document *sdk.Document
	own := slices.DeleteFunc(slices.Clone(parts), func(part string) bool { return part == sdk.CustomFieldsName })
	return p.change(r, "", "exported", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		if day, err = tx.Today(ctx); err != nil {
			return "", err
		}
		name = strings.ReplaceAll(p.Path, "/", "-") + "-" + day
		if day, err = tx.Date(day); err != nil {
			return "", err
		}
		out := &sdk.Exported{}
		switch {
		case len(own) == 0 && format == "pdf": // Only the custom fields, which the module does not know.
			record, err := p.Show(ctx, tx, id, "")
			if err != nil {
				return "", err
			}
			out.Document = &sdk.Document{Title: record.Title}
		case format == "pdf":
			name, out.Document, err = p.Document(ctx, tx, id, own)
		case len(own) > 0:
			name, out.Tables, err = p.Export(ctx, tx, id, own)
		}
		if err == nil && len(own) < len(parts) {
			err = modules.ExportCustomOf(ctx, tx, p.Resource, id, out)
		}
		tables, document = out.Tables, out.Document

		return id, err
	}, func() *web.Response {
		if document != nil {
			file, err := Draw(r, document, day)
			if err != nil {
				return web.Fail(err)
			}

			return web.Attachment(name+".pdf", bytes.NewReader(file))
		}
		file, extension, err := encode(tables, format, middleware.CurrentLocale(r.Context()))
		if err != nil {
			return web.Fail(err)
		}

		return web.Attachment(name+extension, bytes.NewReader(file))
	})
}

// forClient downloads what a client may read of a record. The audit trail records it, as any export.
func (p pages) forClient(r *web.Request) *web.Response {
	id := r.PathValue("record")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var name, day string
	var document *sdk.Document

	return p.change(r, "", "exported", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		if day, err = tx.Today(ctx); err != nil {
			return "", err
		}
		if day, err = tx.Date(day); err != nil {
			return "", err
		}
		name, document, err = p.ForClient(ctx, tx, id)

		return id, err
	}, func() *web.Response {
		file, err := Draw(r, document, day)
		if err != nil {
			return web.Fail(err)
		}

		return web.Attachment(name+".pdf", bytes.NewReader(file))
	})
}

// Draw makes the PDF of a document, with the name of the agency and the date on it.
func Draw(r *web.Request, document *sdk.Document, day string) ([]byte, error) {
	around, err := sheetOf(r, day)
	if err != nil {
		return nil, err
	}

	return paper.Draw(document, around)
}

// sheetOf is what the Core writes around a document.
func sheetOf(r *web.Request, day string) (paper.Sheet, error) {
	tenant, err := tenancy.MustFromContext(r.Context())
	if err != nil {
		return paper.Sheet{}, err
	}
	numbers, err := form.Text(r, "core.records.paper_page", map[string]any{"page": "{page}", "pages": "{pages}"})

	return paper.Sheet{Agency: tenant.DisplayName, Date: day, Page: numbers, Lang: middleware.CurrentLocale(r.Context()), Made: time.Now()}, err
}

func encode(tables []sdk.Table, format, locale string) (file []byte, extension string, err error) {
	switch {
	case format == "json":
		file, err = toJSON(tables)

		return file, ".json", err
	case len(tables) == 1:
		file, err = toCSV(tables[0], locale)

		return file, ".csv", err
	}
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, table := range tables {
		entry, err := archive.Create(table.Name + ".csv")
		if err != nil {
			return nil, "", err
		}
		sheet, err := toCSV(table, locale)
		if err != nil {
			return nil, "", err
		}
		if _, err := entry.Write(sheet); err != nil {
			return nil, "", err
		}
	}
	err = archive.Close()

	return out.Bytes(), ".zip", err
}

func toJSON(tables []sdk.Table) ([]byte, error) {
	document := map[string][]map[string]string{}
	for _, table := range tables {
		rows := []map[string]string{}
		for _, row := range table.Rows {
			record := map[string]string{}
			for i, column := range table.Columns {
				record[column] = row[i]
			}
			rows = append(rows, record)
		}
		document[table.Name] = rows
	}

	return json.MarshalIndent(document, "", "  ")
}

// toCSV writes a file that a spreadsheet opens with a double click: with the mark that tells Excel the
// encoding, and with the separator that it expects where the comma is for decimals.
func toCSV(table sdk.Table, locale string) ([]byte, error) {
	var out bytes.Buffer
	out.WriteString("\ufeff")
	sheet := csv.NewWriter(&out)
	if strings.HasPrefix(locale, "pt") {
		sheet.Comma = ';'
	}
	if err := sheet.Write(table.Columns); err != nil {
		return nil, err
	}
	for _, row := range table.Rows {
		safe := make([]string, len(row))
		for i, value := range row {
			safe[i] = asText(value)
		}
		if err := sheet.Write(safe); err != nil {
			return nil, err
		}
	}
	sheet.Flush()

	return out.Bytes(), sheet.Error()
}

// asText stops a spreadsheet from running what someone typed as a formula.
func asText(value string) string {
	if value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
		return "'" + value
	}

	return value
}
