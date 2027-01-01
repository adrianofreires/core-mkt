package feature_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const reportFile = financeReports + "/file"

func (a *agencyTeam) download(browser *laraveltest.Client, query url.Values, format, items string) *webtest.Response {
	a.t.Helper()

	return browser.Post(a.url(reportFile+"?"+query.Encode()), url.Values{"items": {items}, "format": {format}})
}

func (a *agencyTeam) filed(browser *laraveltest.Client, query url.Values) sdk.FileLook {
	a.t.Helper()
	var answer struct{ Look sdk.FileLook }
	if err := json.Unmarshal([]byte(a.open(browser, reportFile+"?"+query.Encode()).AssertOK().Body), &answer); err != nil {
		a.t.Fatal(err)
	}

	return answer.Look
}

var columnName = regexp.MustCompile("^[A-Z]+")

// tabs reads a spreadsheet: the lines of each tab, by the name of the tab.
func tabs(t *testing.T, file string) (names []string, all map[string][][]string) {
	t.Helper()
	archive, err := zip.NewReader(strings.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatalf("the spreadsheet does not open: %v", err)
	}
	read := func(name string, into any) {
		entry, err := archive.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(entry)
		if err == nil {
			err = xml.NewDecoder(bytes.NewReader(content)).Decode(into)
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var book struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
		} `xml:"sheets>sheet"`
	}
	read("xl/workbook.xml", &book)
	all = map[string][][]string{}
	for at, one := range book.Sheets {
		var sheet struct {
			Rows []struct {
				Cells []struct {
					At    string `xml:"r,attr"`
					Value string `xml:"v"`
					Text  string `xml:"is>t"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		read("xl/worksheets/sheet"+strconv.Itoa(at+1)+".xml", &sheet)
		lines := [][]string{}
		for _, row := range sheet.Rows {
			line := []string{}
			for _, cell := range row.Cells {
				column := 0
				for _, letter := range columnName.FindString(cell.At) {
					column = column*26 + int(letter-'A') + 1
				}
				for len(line) < column {
					line = append(line, "")
				}
				line[column-1] = cell.Value + cell.Text
			}
			lines = append(lines, line)
		}
		names, all[one.Name] = append(names, one.Name), lines
	}

	return names, all
}

// columnsIn are the lines below the one with the names of the columns, and where each one is.
func columnsIn(t *testing.T, lines [][]string, first string) (at map[string]int, rows [][]string) {
	t.Helper()
	head := slices.IndexFunc(lines, func(line []string) bool { return slices.Contains(line, first) })
	if head < 0 {
		t.Fatalf("no column is called %q in %v", first, lines)
	}
	at = map[string]int{}
	for n, name := range lines[head] {
		at[name] = n
	}

	return at, lines[head+1:]
}

// theEntriesAddUp checks that the entries of each account are its number in the statement of the same file.
func theEntriesAddUp(t *testing.T, file string) (rows [][]string) {
	t.Helper()
	_, all := tabs(t, file)
	in, entries := columnsIn(t, all["Entries"], "Amount")
	sums := map[string]float64{}
	for _, row := range entries {
		amount, err := strconv.ParseFloat(row[in["Amount"]], 64)
		if err != nil {
			t.Fatalf("the amount of %v: %v", row, err)
		}
		sums[row[in["Account"]]] += amount
	}
	of, lines := columnsIn(t, all["Detailed income statement"], "Total")
	found := 0
	for _, row := range lines {
		if len(row) <= of["Total"] {
			break // What comes below the table.
		}
		worth, entered := sums[row[1]]
		if !entered {
			continue
		}
		found++
		if total, _ := strconv.ParseFloat(row[of["Total"]], 64); math.Abs(total-worth) > 0.001 {
			t.Errorf("the entries of %q are worth %v, and the statement says %v", row[1], worth, total)
		}
	}
	if found != len(sums) || found == 0 {
		t.Errorf("the statement has %d of the accounts %v", found, sums)
	}

	return entries
}

func TestTheFileForTheAccountant(t *testing.T) {
	a := newFinanceTeam(t)
	a.open(a.owner, reportFile).AssertNotFound()
	itau := a.newAccount("Itaú", "1000 BRL")
	client := a.newClient(a.owner, "Padaria Sol")
	earned := func(title, amount, category, day string, more url.Values) {
		fields := url.Values{"kind": {"in"}, "title": {title}, "account": {idIn(itau)}, "amount": {amount}, "category_in": {category}, "client": {idIn(client)}, "paid": {"yes"}, "paid_on": {day}}
		for name, value := range more {
			fields[name] = value
		}
		a.newEntry(a.owner, fields)
	}
	earned("Mensalidade", "1000.50", "retainers", yearBack(1, 1, 5), nil)
	earned("Site", "500", "projects", yearBack(1, 4, 5), url.Values{"belongs": {yearBack(1, 3, 1)}})
	earned("Aporte", "700", "partners-money", yearBack(1, 6, 1), nil)
	earned("Anúncios", "400", "client-ads", yearBack(1, 7, 2), nil)
	a.newEntry(a.owner, spent(itau, "=1+1", "200", "rent", url.Values{"paid_on": {yearBack(1, 2, 10)}, "supplier": {"Imóveis & Cia"}}))
	a.newEntry(a.owner, spent(itau, "Ainda aberto", "90", "rent", url.Values{"paid": {"no"}, "due_on": {yearBack(1, 12, 10)}}))
	a.newEntry(a.owner, spent(itau, "Salário da Bia", "300", "salaries", url.Values{"paid_on": {yearBack(1, 1, 28)}}))

	year := yearBack(1, 1, 1)[:4]
	q := url.Values{"year": {year}}
	look := a.filed(a.owner, q)
	if len(look.Choices) != 2 || len(look.Says) != 1 || look.Says[0].Text.Key != "finance.file.open" || look.Says[0].Text.Values["count"] != float64(12) {
		t.Errorf("the form of the file is %+v", look)
	}
	a.closes(yearBack(1, 1, 1))
	if count := a.filed(a.owner, q).Says[0].Text.Values["count"]; count != float64(11) {
		t.Errorf("with a closed month, %v are open", count)
	}

	answer := a.download(a.owner, q, "xlsx", "full,short,rows,cash,abc,risks").AssertOK()
	if name := answer.Header.Get("Content-Disposition"); !strings.Contains(name, "finances-"+year+".xlsx") {
		t.Errorf("the file is called %q", name)
	}
	names, all := tabs(t, answer.Body)
	assertText(t, "the tabs", strings.Join(names, ", "), "Detailed income statement, Short income statement, Entries, Cash flow, ABC curve, Risks")
	rows := theEntriesAddUp(t, answer.Body)
	if len(rows) != 6 { // Five of the result, and one of the partners. Money of a client is in no result.
		t.Errorf("the entries are %v", rows)
	}
	in, _ := columnsIn(t, all["Entries"], "Amount")
	for _, row := range rows {
		switch row[in["Description"]] {
		case "Site": // Of March, and paid in April, as a spreadsheet counts the days.
			if row[in["Client"]] != "Padaria Sol" || row[in["Month of the work"]] == "" || row[in["Month of the work"]] >= row[in["Day of the money"]] {
				t.Errorf("the site is %v", row)
			}
		case "Ainda aberto":
			if row[in["Day of the money"]] != "" {
				t.Errorf("what is open was paid: %v", row)
			}
		case "=1+1":
			if row[in["Supplier"]] != "Imóveis & Cia" || row[in["Amount"]] != "-200.00" || row[in["Bank account or card"]] != "Itaú" {
				t.Errorf("the rent is %v", row)
			}
		}
	}
	if !strings.Contains(all["Entries"][1][0], "accrual") || !strings.Contains(strings.Join(all["Risks"][1], ""), "every company") {
		t.Errorf("the sheets say %v and %v", all["Entries"][1], all["Risks"][1])
	}

	money := url.Values{"year": {year}, "by": {"money"}}
	if rows := theEntriesAddUp(t, a.download(a.owner, money, "xlsx", "full,rows").AssertOK().Body); len(rows) != 5 {
		t.Errorf("by the day of the money the entries are %v", rows)
	}
	if file := a.download(a.owner, q, "pdf", "full,rows,risks").AssertOK().Body; !strings.HasPrefix(file, "%PDF") {
		t.Error("the PDF is not one")
	}
	a.download(a.owner, q, "xlsx", "full,invented").AssertNotFound()
	a.download(a.owner, q, "xlsx", "").AssertNotFound()
	a.download(a.owner, q, "exe", "full").AssertNotFound()
	assertAudited(t, a.domain, "finance.entry.exported_reports")
}

// A purchase with a card is in the file once in its month, and by the day of the money in each bill that somebody paid.
func TestTheFileWithACard(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	card := a.newCard("Cartão", itau)
	a.newEntry(a.owner, bought(card, "Monitor", "100", "3", yearBack(1, 3, 10), "equipment"))
	paths, _ := a.bills(a.owner, card)
	a.pay(paths[0], yearBack(1, 4, 5), "33.34", "", itau)
	read := func(by string) string {
		file := a.download(a.owner, url.Values{"year": {yearBack(1, 1, 1)[:4]}, "by": {by}}, "xlsx", "full,rows").AssertOK().Body
		_, all := tabs(t, file)
		in, _ := columnsIn(t, all["Entries"], "Amount")
		found := []string{}
		for _, row := range theEntriesAddUp(t, file) {
			paid := "paid"
			if row[in["Day of the money"]] == "" {
				paid = "open"
			}
			found = append(found, row[in["Amount"]]+" "+paid)
		}

		return strings.Join(found, ", ")
	}
	assertText(t, "by the work", read(""), "-100.00 open")
	assertText(t, "by the money", read("money"), "-33.34 paid")
	a.pay(paths[1], yearBack(1, 5, 5), "33.33", "", itau)
	a.pay(paths[2], yearBack(1, 6, 5), "33.33", "", itau)
	assertText(t, "by the work, after all of the bills", read(""), "-100.00 paid")
	assertText(t, "by the money, after all of the bills", read("money"), "-33.34 paid, -33.33 paid, -33.33 paid")
}

func TestTheFileHidesTheTeam(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "1000 BRL")
	a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", url.Values{"paid_on": {yearBack(1, 1, 5)}}))
	a.newEntry(a.owner, spent(itau, "Pagamento da Bia", "3000", "salaries", url.Values{"paid_on": {yearBack(1, 3, 5)}}))
	a.newEntry(a.owner, spent(itau, "Pagamento do Léo", "2000", "salaries", url.Values{"paid_on": {yearBack(1, 3, 6)}}))
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.results")
	year := yearBack(1, 1, 1)[:4]
	for _, by := range []string{"", "money"} {
		q := url.Values{"year": {year}, "by": {by}}
		file := a.download(bia, q, "xlsx", "full,short,rows,cash,abc,risks").AssertOK().Body
		_, all := tabs(t, file)
		for name, lines := range all {
			for _, line := range lines {
				if text := strings.Join(line, " "); strings.Contains(text, "Pagamento") || strings.Contains(text, "Salaries") || strings.Contains(text, "-3000") {
					t.Errorf("%s says %q", name, text)
				}
			}
		}
		if rows := theEntriesAddUp(t, file); len(rows) != 2 {
			t.Errorf("the entries are %v", rows)
		}
	}
	a.allow("Team member", "finance.read", "finance.salaries")
	a.open(bia, reportFile).AssertNotFound()
	a.download(bia, nil, "xlsx", "full").AssertNotFound()
	a.allow("Team member", "finance.read", "finance.results")
	a.giveAccess(a.owner, a.member("bia"), a.role("Team member"), "assigned_accounts")
	a.download(bia, nil, "xlsx", "full").AssertNotFound()
}
