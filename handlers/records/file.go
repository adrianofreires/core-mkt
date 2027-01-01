package records

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/paper"
	"github.com/adrianofreires/core-mkt/internal/core/sheets"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
)

// formats of sdk.ReportFile.
const (
	asSheets = "xlsx"
	asPaper  = "pdf"
)

// fileLook answers with what there is to choose for a file of the reports.
func (p pages) fileLook(r *web.Request) *web.Response {
	var look *sdk.FileLook

	return p.read(r, func(ctx context.Context, tx sdk.Tx) (err error) {
		if !p.Reports.Sees(tx) {
			return sdk.ErrNotFound
		}
		look, err = p.Reports.File.Look(ctx, tx, sumsQuery(r))

		return err
	}, func(modules.Who) *web.Response { return web.JSON(map[string]any{"look": look}) })
}

// reportFile downloads the sheets that the person chose. The browser itself sends the form, because the answer is a file.
func (p pages) reportFile(r *web.Request) *web.Response {
	var sent struct {
		Items  string `json:"items"`
		Format string `json:"format"`
	}
	if err := r.BindInto(&sent); err != nil {
		return web.Fail(err)
	}
	items := strings.Split(sent.Items, ",")
	known := func(name string) bool {
		return slices.ContainsFunc(p.Reports.File.Items, func(one sdk.FileItem) bool { return one.Name == name })
	}
	if slices.ContainsFunc(items, func(name string) bool { return !known(name) }) || sent.Format != asSheets && sent.Format != asPaper {
		return web.Abort(http.StatusNotFound)
	}

	q := sumsQuery(r)
	var name, day string
	var all []sdk.FileSheet
	outcome := &modules.Outcome{Details: map[string]any{"items": items, "format": sent.Format}}

	return p.change(r, "", "exported_reports", outcome, func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		if !p.Reports.Sees(tx) {
			return "", sdk.ErrNotFound
		}
		today, err := tx.Today(ctx)
		if err != nil {
			return "", err
		}
		if day, err = tx.Date(today); err != nil {
			return "", err
		}
		name, all, err = p.Reports.File.Read(ctx, tx, q, items)

		return "", err
	}, func() *web.Response {
		b := &binder{r: r, places: map[string]int{}}
		book := b.book(all)
		if b.err != nil {
			return web.Fail(b.err)
		}
		if sent.Format == asSheets {
			made, err := form.Text(r, "core.reports.made", map[string]any{"date": day})
			if err != nil {
				return web.Fail(err)
			}
			for n := range book.Sheets {
				book.Sheets[n].Notes = append(book.Sheets[n].Notes, made)
			}
			file, err := sheets.XLSX(book)
			if err != nil {
				return web.Fail(err)
			}

			return web.Attachment(name+".xlsx", bytes.NewReader(file))
		}
		around, err := sheetOf(r, day)
		if err != nil {
			return web.Fail(err)
		}
		file, err := paper.Tables(name, book, around)
		if err != nil {
			return web.Fail(err)
		}

		return web.Attachment(name+".pdf", bytes.NewReader(file))
	})
}

// binder writes reports in the language of the person. It keeps the first error, for the end.
type binder struct {
	r      *web.Request
	places map[string]int
	err    error
}

func (b *binder) text(key string, values map[string]any) string {
	text, err := form.Text(b.r, key, values)
	if err != nil && b.err == nil {
		b.err = err
	}

	return text
}

func (b *binder) say(text sdk.Notice) string { return b.text(text.Key, text.Values) }

func (b *binder) lines(all []sdk.Notice) (texts []string) {
	for _, one := range all {
		texts = append(texts, b.say(one))
	}

	return texts
}

func (b *binder) book(all []sdk.FileSheet) (book sheets.Book) {
	for _, one := range all {
		sheet := sheets.Sheet{Name: b.say(one.Name), Title: b.say(one.Report.Title)}
		if one.Report.About != nil {
			sheet.Notes = append(sheet.Notes, b.say(*one.Report.About))
		}
		for _, block := range one.Report.Blocks {
			lines := b.lines(block.Lines)
			for _, one := range block.Says {
				lines = append(lines, b.say(one.Text))
			}
			if block.Explain != nil {
				lines = append(append(lines, b.say(block.Explain.Label)), b.lines(block.Explain.Lines)...)
			}
			switch {
			case block.Table != nil:
				table := b.table(*block.Table, one.Report.Currency)
				if block.Title != nil {
					table.Title = b.say(*block.Title)
				}
				table.After = lines
				sheet.Tables = append(sheet.Tables, table)
			case len(sheet.Tables) == 0:
				sheet.Notes = append(sheet.Notes, lines...)
			default:
				last := &sheet.Tables[len(sheet.Tables)-1]
				last.After = append(last.After, lines...)
			}
		}
		book.Sheets = append(book.Sheets, sheet)
	}

	return book
}

// table gives the numbers of the lines, their percentages, and what is to know about them each a column of its own, so that a
// spreadsheet adds up and filters every one.
func (b *binder) table(from sdk.ReportTable, currency string) sheets.Table {
	to := sheets.Table{List: from.List, Lead: 1}
	if from.About != nil {
		to.Notes = []string{b.say(*from.About)}
	}
	numbered := slices.ContainsFunc(from.Rows, func(row sdk.ReportRow) bool { return row.Number != "" })
	noted := slices.ContainsFunc(from.Rows, func(row sdk.ReportRow) bool { return row.About != nil || row.Tag != nil })
	if numbered {
		to.Lead = 2
		to.Columns = append(to.Columns, sheets.Column{Name: b.text("core.reports.number", nil), Words: true})
	}
	first := sheets.Column{Name: b.text("core.reports.line", nil), Words: true}
	if from.First != nil {
		first.Name = b.say(*from.First)
	}
	to.Columns = append(to.Columns, first)
	both := make([]bool, len(from.Columns))
	for at, column := range from.Columns {
		name := column.Text
		switch {
		case column.Month != "":
			name = b.day(column.Month[:len("2026-03")])
		case column.Label != nil:
			name = b.say(*column.Label)
		}
		full := name
		if column.About != nil {
			full += " (" + b.say(*column.About) + ")"
		}
		to.Columns = append(to.Columns, sheets.Column{Name: full, Words: column.Words, Apart: column.Apart})
		both[at] = slices.ContainsFunc(from.Rows, func(row sdk.ReportRow) bool {
			return at < len(row.Cells) && row.Cells[at].Amount != nil && row.Cells[at].Permille != nil
		})
		if both[at] {
			to.Columns = append(to.Columns, sheets.Column{Name: b.text("core.reports.percent_of", map[string]any{"name": name})})
		}
	}
	if noted {
		to.Columns = append(to.Columns, sheets.Column{Name: b.text("core.reports.note", nil), Words: true})
	}
	for _, row := range from.Rows {
		line := sheets.Row{Kind: row.Kind}
		if numbered {
			line.Cells = append(line.Cells, sheets.Cell{Text: row.Number})
		}
		name := row.Text
		if name == "" && row.Label != nil {
			name = b.say(*row.Label)
		}
		line.Cells = append(line.Cells, sheets.Cell{Text: name})
		for at := range from.Columns {
			cell := sdk.ReportCell{Empty: true}
			if at < len(row.Cells) {
				cell = row.Cells[at]
			}
			line.Cells = append(line.Cells, b.cell(cell, currency))
			if both[at] {
				line.Cells = append(line.Cells, b.cell(sdk.ReportCell{Permille: cell.Permille, Empty: true}, currency))
			}
		}
		if noted {
			notes := []string{}
			if row.Tag != nil {
				notes = append(notes, b.say(row.Tag.Text))
			}
			if row.About != nil {
				notes = append(notes, b.say(*row.About))
			}
			line.Cells = append(line.Cells, sheets.Cell{Text: strings.Join(notes, ". ")})
		}
		to.Rows = append(to.Rows, line)
	}

	return to
}

func (b *binder) cell(from sdk.ReportCell, currency string) sheets.Cell {
	number := func(plain string, places int) sheets.Cell {
		return sheets.Cell{Number: plain, Places: places, Text: modules.Number(middleware.CurrentLocale(b.r.Context()), plain, places)}
	}
	switch {
	case from.Amount != nil:
		places, known := b.places[currency]
		if !known {
			places = sdk.CurrencyPlaces(currency)
			b.places[currency] = places
		}

		return number(sdk.AmountText(*from.Amount, currency), places)
	case from.Permille != nil:
		cell := number(sdk.PointText(*from.Permille, 1), 1)
		cell.Text, cell.Number, cell.Percent = cell.Text+"%", sdk.PointText(*from.Permille, 3), true

		return cell
	case from.Ratio != nil:
		return number(sdk.PointText(*from.Ratio, 2), 2)
	case from.Day != "":
		return sheets.Cell{Day: from.Day, Text: b.day(from.Day)}
	case from.Text != "":
		return sheets.Cell{Text: from.Text}
	case len(from.Texts) > 0:
		return sheets.Cell{Text: strings.Join(b.lines(from.Texts), "; ")}
	case from.Empty || from.Texts != nil:
		return sheets.Cell{}
	}

	return sheets.Cell{Text: "–"}
}

// day writes a date, or a month.
func (b *binder) day(day string) string {
	if len(day) == len("2026-03") {
		return b.text("core.reports.month", map[string]any{"year": day[:4], "month": day[5:]})
	}

	return b.text("core.format.date", map[string]any{"year": day[:4], "month": day[5:7], "day": day[8:]})
}
