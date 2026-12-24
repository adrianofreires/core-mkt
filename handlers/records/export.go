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

	"go.laravel.com/web"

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
	if !sdk.IsID(id) || len(parts) == 0 || format != "csv" && format != "json" {
		return web.Abort(http.StatusNotFound)
	}

	var name string
	var tables []sdk.Table
	return p.change(r, "", "exported", func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		name, tables, err = p.Export(ctx, tx, id, parts)

		return id, err
	}, func() *web.Response {
		file, extension, err := encode(tables, format, middleware.CurrentLocale(r.Context()))
		if err != nil {
			return web.Fail(err)
		}

		return web.Attachment(name+extension, bytes.NewReader(file))
	})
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
